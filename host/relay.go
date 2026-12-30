package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// sing-box binds the profile's inbounds after validation. A TCP port can
// therefore look free while already claimed by the mixed or VPN listener.
// Hold conflicting ephemeral candidates until we have obtained a distinct
// socket. External listeners and connections are never closed here.
func planListener(cfg map[string]any) (net.Listener, error) {
	return chooseListener(cfg, localListener)
}
func chooseListener(cfg map[string]any, open func(int) (net.Listener, error)) (net.Listener, error) {
	used := map[int]bool{}
	for _, v := range arr(cfg["inbounds"]) {
		n, err := strconv.Atoi(fmt.Sprint(asMap(v)["listen_port"]))
		if err == nil && n > 0 {
			used[n] = true
		}
	}
	for tries := 0; tries < 16; tries++ {
		l, err := open(0)
		if err != nil {
			return nil, err
		}
		if !used[l.Addr().(*net.TCPAddr).Port] {
			return l, nil
		}
		defer l.Close()
	}
	return nil, errors.New("无法为内部服务分配独立的本地端口")
}

type pool struct {
	lookupMu     sync.Mutex // Apple publishes the DNS router after the extension has started.
	lookupExit   exitLookup
	exits        *exitBook
	linkSample   func(string, time.Time, string)
	quicAliases  map[string]string
	chains       map[string]*chainPath
	chainIngress map[string]*engine
	quicUsers    map[string][]*engine
	flows        flowBook
	dispatchTag  string
	testCheck    func(context.Context, string) bool // private test fixture only
	ctx          context.Context
	cancel       context.CancelFunc
	engines      []*engine
	dispatch     string
	pass         string
	users        map[string]string
	noUDP        map[string]bool
	domainNodes  map[string]bool
	probeSlots   chan struct{}
}

// UDP carriage and the underlying transport are distinct: H2 can carry
// capsules over TCP, while Trust Tunnel over H3 still accepts only TCP here.
func canRelayHTTP(n map[string]any) bool {
	return n["type"] == "http" && n["infin_udp"] == true && (n["infin_connect"] == "h2" || n["infin_connect"] == "masque")
}
func httpUsesQUIC(n map[string]any) bool {
	return n["type"] == "http" && (n["infin_connect"] == "masque" || n["infin_connect"] == "trust-h3")
}

func tcpOnlyPeer(n map[string]any) bool {
	if n["network"] == "tcp" {
		return true
	}
	switch n["type"] {
	case "ssh":
		return true
	case "http":
		return !canRelayHTTP(n)
	case "socks":
		return n["version"] == "4" || n["version"] == "4a" || asMap(n["tls"])["enabled"] == true && n["network"] == nil
	}
	return false
}

func newPool() *pool {
	ctx, cancel := context.WithCancel(context.Background())
	return &pool{ctx: ctx, probeSlots: make(chan struct{}, 3), cancel: cancel, users: map[string]string{}, noUDP: map[string]bool{}, pass: randomToken()}
}
func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func arr(v any) []any            { a, _ := v.([]any); return a }

// sing-box 1.14 maps VMess auto to zero under TLS. Some WebSocket
// servers reject that mode. Resolve auto only on the runtime copy shared
// by normal connections and isolated probes, preserving explicit choices.
func resolveVMessWS(m map[string]any) {
	out := arr(m["outbounds"])
	var resolved []any
	for i, raw := range out {
		node := asMap(raw)
		if node["type"] != "vmess" || asMap(node["transport"])["type"] != "ws" || asMap(node["tls"])["enabled"] != true {
			continue
		}
		if security, ok := node["security"]; ok && security != "auto" && security != "" {
			continue
		}
		if resolved == nil {
			resolved = slices.Clone(out)
			m["outbounds"] = resolved
		}
		copyNode := maps.Clone(node)
		copyNode["security"] = "aes-128-gcm"
		resolved[i] = copyNode
	}
}

func (p *pool) configure(m map[string]any, plans []GroupPlan) error {
	guards, err := p.bindExits(m, plans)
	if err != nil {
		return err
	}
	if err := p.expandChains(m, plans); err != nil {
		return err
	}
	resolveVMessWS(m)
	list := arr(m["outbounds"])
	p.domainNodes = make(map[string]bool)
	nodes := map[string]int{}
	selectors := map[string]map[string]bool{}
	for i, r := range list {
		v := asMap(r)
		name, _ := v["tag"].(string)
		switch v["type"] {
		case "socks", "http", "shadowsocks", "trojan", "vless", "vmess", "hysteria2", "tuic", "snell", "ssh", "anytls":
			if name != "" {
				nodes[name] = i
				p.noUDP[name] = tcpOnlyPeer(v)
				// WireGuard endpoints and SOCKS4 resolve locally. Only a
				// domain-capable final outbound can be reported as "node".
				p.domainNodes[name] = v["type"] != "socks" || v["version"] != "4"
			}
		case "selector":
			selectors[name] = map[string]bool{}
			for _, a := range arr(v["outbounds"]) {
				if tag, ok := a.(string); ok {
					selectors[name][tag] = true
				}
			}
		}
	}
	for i, ep := range arr(m["endpoints"]) {
		n := asMap(ep)
		if !wireEndpoint(n) {
			return badPlan
		}
		name := n["tag"].(string)
		if _, ok := nodes[name]; ok {
			return badPlan
		}
		nodes[name] = len(list) + i
	}
	if len(plans) > 48 {
		return badPlan
	}
	if len(nodes) == 0 && len(plans) == 0 {
		return nil
	}
	route := asMap(m["route"])
	if route == nil {
		route = map[string]any{}
		m["route"] = route
	}
	tag := "infin-" + randomToken()[:16]
	p.dispatchTag = tag
	// A single private ingress dispatches each authenticated account to exactly
	// one outbound. Neither the UI nor subscribers can choose the account.
	var rules, users []any
	for n := range nodes {
		u := randomToken()[:24]
		p.users[n] = u
		users = append(users, map[string]any{"username": u, "password": p.pass})
		rules = append(rules, map[string]any{"inbound": tag, "auth_user": u, "action": "route", "outbound": n})
	}
	rules = append(rules, map[string]any{"inbound": tag, "action": "reject"})
	route["rules"] = append(rules, arr(route["rules"])...)
	l, err := planListener(m)
	if err != nil {
		return err
	}
	defer l.Close()
	p.dispatch = l.Addr().String()
	// sing-box starts inbounds in declaration order. Bring up the private
	// authenticated path before any TUN or public client can reach a group.
	// The user's own listeners keep their relative order.
	ingress := map[string]any{"type": "socks", "tag": tag, "listen": "127.0.0.1", "listen_port": l.Addr().(*net.TCPAddr).Port, "users": users}
	m["inbounds"] = append([]any{ingress}, arr(m["inbounds"])...)
	for _, pl := range plans {
		sel, ok := selectors[pl.Tag]
		if err := validatePriority(pl.Priority); err != nil {
			return err
		}
		if !pl.validTestParams() || (pl.Priority != "" && pl.Type != "smart") || !ok || len(pl.Outbounds) == 0 || len(pl.Outbounds) > 1024 || pl.Tolerance < 0 || pl.Tolerance > 10000 || pl.Interval < 0 || pl.Interval > 86400 {
			return badPlan
		}
		if pl.Type != "chain" && pl.Type != "smart" && pl.Type != "urltest" && pl.Type != "fallback" && pl.Type != "load-balance" {
			return badPlan
		}
		for _, n := range pl.Outbounds {
			if _, ok := nodes[n]; !ok || !sel[n] {
				return badPlan
			}
			delete(sel, n)
		}
		if len(sel) != 0 {
			return badPlan
		}
		delete(selectors, pl.Tag)
		e := newEngine(pl)
		e.exit = guards[pl.Tag]
		if pl.Type == "smart" {
			// A UDP ASSOCIATE to the local ingress may succeed before the
			// selected proxy even sees a packet. Filter by the original
			// profile first, including encapsulated UDP over HTTP/2.
			e.udpNodes = make([]string, 0, len(pl.Outbounds))
			for _, name := range pl.Outbounds {
				if !p.noUDP[name] {
					e.udpNodes = append(e.udpNodes, name)
				}
			}
		}
		p.engines = append(p.engines, e)
		listener, err := planListener(m)
		if err != nil {
			return err
		}
		user, pass := "infin-flow-"+randomToken(), randomToken()
		go p.serve(listener, e, user, pass)
		for i, r := range list {
			if asMap(r)["tag"] == pl.Tag {
				list[i] = map[string]any{"tag": pl.Tag, "type": "socks", "server": "127.0.0.1", "server_port": listener.Addr().(*net.TCPAddr).Port, "version": "5", "username": user, "password": pass}
			}
		}
	}
	if err := p.configureTelemetry(m, nodes, tag); err != nil {
		return err
	}
	return p.bindChains(m, nodes)
}

var badSOCKS = errors.New("本机策略通道握手未通过")

func recv(r io.Reader, n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}
func field(r io.Reader) ([]byte, error) {
	l, err := recv(r, 1)
	if err != nil || l[0] == 0 {
		return nil, badSOCKS
	}
	return recv(r, int(l[0]))
}
func readDest(r io.Reader) ([]byte, string, error) {
	t, err := recv(r, 1)
	if err != nil {
		return nil, "", err
	}
	var host string
	var addr []byte
	switch t[0] {
	case 1, 4:
		addr, err = recv(r, map[byte]int{1: 4, 4: 16}[t[0]])
		host = net.IP(addr).String()
	case 3:
		addr, err = field(r)
		host = string(addr)
		t = append(t, byte(len(addr)))
	default:
		return nil, "", badSOCKS
	}
	if err != nil {
		return nil, "", err
	}
	port, err := recv(r, 2)
	return append(append(t, addr...), port...), host, err
}
func encodeDest(address string) ([]byte, error) {
	h, p, err := net.SplitHostPort(address)
	if err != nil || len(h) > 255 {
		return nil, badSOCKS
	}
	port, err := strconv.Atoi(p)
	if err != nil || port < 1 || port > 65535 {
		return nil, badSOCKS
	}
	ip := net.ParseIP(h)
	var b []byte
	if ip.To4() != nil {
		b = append([]byte{1}, ip.To4()...)
	} else if ip != nil {
		b = append([]byte{4}, ip...)
	} else {
		b = append([]byte{3, byte(len(h))}, h...)
	}
	return binary.BigEndian.AppendUint16(b, uint16(port)), nil
}
func (p *pool) dialSingle(ctx context.Context, node string, cmd byte, dst []byte) (net.Conn, []byte, error) {
	user := p.users[node]
	if user == "" {
		return nil, nil, badPlan
	}
	c, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp4", p.dispatch)
	if err != nil {
		return nil, nil, err
	}
	stopCancel := context.AfterFunc(ctx, func() { c.Close() })
	defer stopCancel()
	done := false
	defer func() {
		if !done {
			c.Close()
		}
	}()
	c.SetDeadline(time.Now().Add(6 * time.Second))
	c.Write([]byte{5, 1, 2})
	a, err := recv(c, 2)
	if err != nil || a[0] != 5 || a[1] != 2 {
		return nil, nil, badSOCKS
	}
	msg := append([]byte{1, byte(len(user))}, user...)
	c.Write(append(append(msg, byte(len(p.pass))), p.pass...))
	a, err = recv(c, 2)
	if err != nil || a[0] != 1 || a[1] != 0 {
		return nil, nil, badSOCKS
	}
	c.Write(append([]byte{5, cmd, 0}, dst...))
	a, err = recv(c, 3)
	if err != nil || a[0] != 5 || a[1] != 0 {
		return nil, nil, badSOCKS
	}
	bound, _, err := readDest(c)
	if err != nil {
		return nil, nil, err
	}
	c.SetDeadline(time.Time{})
	if !stopCancel() {
		return nil, nil, ctx.Err()
	}
	done = true
	return c, bound, nil
}

func (p *pool) relayDNSMode(node, host string, resolved bool) string {
	if net.ParseIP(host) != nil {
		return "ip"
	}
	if resolved {
		return "exit"
	}
	if p.domainNodes[node] && explainSite(host) != "" {
		return "node"
	}
	return ""
}

func (p *pool) serve(l net.Listener, e *engine, user, pass string) {
	stop := context.AfterFunc(p.ctx, func() { l.Close() })
	defer stop()
	capacity := make(chan struct{}, 512)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		select {
		case capacity <- struct{}{}:
			go func() {
				defer func() { <-capacity; c.Close() }()
				end := context.AfterFunc(p.ctx, func() { c.Close() })
				defer end()
				p.accept(c, e, user, pass)
			}()
		default:
			c.Close()
		}
	}
}
func (p *pool) accept(c net.Conn, e *engine, user, pass string) {
	c.SetDeadline(time.Now().Add(8 * time.Second))
	a, err := recv(c, 2)
	if err != nil || a[0] != 5 {
		return
	}
	methods, err := recv(c, int(a[1]))
	if err != nil {
		return
	}
	has := false
	for _, m := range methods {
		if m == 2 {
			has = true
		}
	}
	if !has {
		c.Write([]byte{5, 255})
		return
	}
	c.Write([]byte{5, 2})
	a, err = recv(c, 1)
	if err != nil || a[0] != 1 {
		return
	}
	u, err := field(c)
	if err != nil {
		return
	}
	pw, err := field(c)
	if e == nil {
		user, e = p.chainUser(u)
		if e == nil {
			c.Write([]byte{1, 1})
			return
		}
	}
	id, auth := authenticateFlow(u, pw, user, pass)
	if err != nil || !auth {
		c.Write([]byte{1, 1})
		return
	}
	c.Write([]byte{1, 0})
	a, err = recv(c, 3)
	if err != nil || a[0] != 5 || a[2] != 0 {
		return
	}
	dst, host, err := readDest(c)
	if err != nil {
		return
	}
	c.SetDeadline(time.Time{})
	flow := p.flows.start(id, e)
	if a[1] == 3 {
		p.packetFlow(c, e, flow)
		return
	}
	if a[1] != 1 {
		return
	}
	started := time.Now()
	feedback := p.linkSample
	if e.plan.Type == "chain" || e.plan.NoAlert {
		feedback = nil
	}
	var destination *exitDestination
	want := exitBoth
	if e.exit != nil {
		p.lookupMu.Lock()
		lookup := p.lookupExit
		p.lookupMu.Unlock()
		destination = makeExitDestination(host, dst, lookup)
		if destination == nil {
			c.Write([]byte{5, 4, 0, 1, 0, 0, 0, 0, 0, 0})
			return
		}
		want = destination.want
	}
	if !p.beforeUseFor(e, want) {
		if feedback != nil && p.ctx.Err() == nil {
			feedback(e.siteKey(host), started, "gate")
		}
		c.Write([]byte{5, 4, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	site := e.siteKey(host)
	started = time.Now()
	winner, ok := chooseConnectionFlow(p.ctx, e, site, flow, want, func(ctx context.Context, node string, proof exitProof) (net.Conn, exitProof, error) {
		if e.exit != nil {
			return destination.dial(ctx, p, e.exit, node, proof)
		}
		conn, _, err := p.dial(ctx, node, 1, dst)
		return conn, proof, err
	})
	if !ok {
		if feedback != nil && p.ctx.Err() == nil {
			feedback(site, started, "connect")
		}
		c.Write([]byte{5, 4, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	upstream, node := winner.conn, winner.node
	defer upstream.Close()
	if c, ok := upstream.(*exitConn); ok && !c.g.valid(c.name, c.proof) {
		return
	}
	if flow != nil {
		flow.sentTo(node, p.relayDNSMode(node, host, destination != nil && destination.name != ""))
	}
	end := context.AfterFunc(p.ctx, func() { upstream.Close() })
	defer end()
	if _, err = c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
		return
	}
	watch := &firstResponseWatch{linkSample: feedback, ctx: p.ctx, e: e, site: site, node: node, flow: flow, started: winner.start, ready: time.Now()}
	go watch.upload(upstream, c)
	buf := make([]byte, 16384)
	n, _ := upstream.Read(buf)
	now := time.Now()
	watch.finish(n > 0, now)
	if n == 0 {
		return
	}
	var sample func(time.Duration)
	if e.plan.Type == "smart" {
		sample = func(elapsed time.Duration) {
			if p.ctx.Err() == nil {
				e.recordTransferFrom(site, node, elapsed, winner.start)
			}
		}
	}
	forwardResponseBuffer(c, upstream, buf[:n], buf, now, sample)
}

// A pending request may influence *new* connections to that same site. It
// never interrupts this stream or retries bytes. Count at most one failure
// after application bytes are written, even if the peer later disconnects.
// Do not penalize idle browser preconnects or a continuously active upload.
const smartResponseWait = 3 * time.Second

type firstResponseWatch struct {
	linkSample                                 func(string, time.Time, string)
	timedOut                                   bool
	mu                                         sync.Mutex
	done                                       atomic.Bool
	ctx                                        context.Context
	e                                          *engine
	site, node                                 string
	flow                                       *flowRecord
	started, ready, first, firstSent, lastSent time.Time
	timer                                      *time.Timer
}

func (w *firstResponseWatch) submitted(at time.Time) {
	w.mu.Lock()
	if !w.done.Load() && w.first.IsZero() {
		w.first = at
	}
	w.mu.Unlock()
}

func (w *firstResponseWatch) sent() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done.Load() {
		return
	}
	w.lastSent = time.Now()
	if w.firstSent.IsZero() {
		w.firstSent = w.lastSent
	}
	if w.timer == nil {
		w.timer = time.AfterFunc(smartResponseWait, w.quiet)
	}
}

func (w *firstResponseWatch) quiet() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done.Load() || w.ctx.Err() != nil {
		return
	}
	now := time.Now()
	if left := smartResponseWait - now.Sub(w.lastSent); left > 0 {
		w.timer.Reset(left)
		return
	}
	if !w.timedOut && w.e.noteQuietTCP(w.site, w.node, w.started, w.lastSent, now) {
		w.timedOut = true
		if w.linkSample != nil {
			w.linkSample(w.site, w.started, "silent")
		}
		w.flow.silence(now.Sub(w.first), false)
	}
}

// During startup the relay time counts. Idle time between SOCKS success
// and an actual application request is excluded from latency scoring.
func (w *firstResponseWatch) finish(answered bool, now time.Time) {
	w.mu.Lock()
	if w.done.Swap(true) {
		w.mu.Unlock()
		return
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	first := w.first
	// Deadline and response may race on a busy or waking device.
	if !w.timedOut && w.ctx.Err() == nil && !w.lastSent.IsZero() && now.Sub(w.lastSent) >= smartResponseWait && w.e.noteQuietTCP(w.site, w.node, w.started, w.lastSent, now) {
		w.timedOut = true
		if w.linkSample != nil {
			w.linkSample(w.site, w.started, "silent")
		}
		w.flow.silence(now.Sub(first), false)
	}
	expired := w.timedOut
	// Exclude the interval spent feeding a multi-chunk request. A large
	// upload or a pause in the client is not a slow first response.
	var uploading time.Duration
	if !w.firstSent.IsZero() && w.lastSent.After(w.firstSent) {
		uploading = w.lastSent.Sub(w.firstSent)
	}
	w.mu.Unlock()
	if w.ctx.Err() != nil || !answered && first.IsZero() {
		return
	}
	delay := now.Sub(w.started) - uploading
	if !first.IsZero() {
		if first.After(w.ready) {
			delay -= first.Sub(w.ready)
		}
		if answered && now.Sub(first) >= smartResponseWait {
			w.flow.silence(now.Sub(first), true)
		}
	}
	if !expired {
		if w.linkSample != nil {
			kind := "ok"
			if !answered {
				kind = "closed"
			} else if w.ready.Sub(w.started) > 2*time.Second {
				kind = "slow"
			}
			w.linkSample(w.site, w.started, kind)
		}
		w.e.observe("tcp", w.site, w.node, max(delay, time.Microsecond), answered, now, w.started)
	}
}

func (w *firstResponseWatch) upload(upstream, c net.Conn) {
	buf := make([]byte, 16384)
	first := true
	for {
		if w.done.Load() {
			io.Copy(upstream, c)
			break
		}
		n, err := c.Read(buf)
		if n > 0 {
			if first {
				w.submitted(time.Now())
				first = false
			}
			if written, writeErr := upstream.Write(buf[:n]); writeErr != nil || written != n {
				break
			}
			if w.e.plan.Type == "smart" && !w.done.Load() {
				w.sent()
			}
		}
		if err != nil {
			break
		}
		if w.e.plan.Type != "smart" {
			io.Copy(upstream, c)
			break
		}
	}
	if t, ok := upstream.(*net.TCPConn); ok {
		t.CloseWrite()
	}
	upstream.SetReadDeadline(time.Now().Add(20 * time.Second))
}

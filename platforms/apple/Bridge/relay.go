// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"sync/atomic"
	"time"
)

type pool struct {
	testCheck  func(context.Context, string) bool // private test fixture only
	ctx        context.Context
	cancel     context.CancelFunc
	engines    []*engine
	dispatch   string
	pass       string
	users      map[string]string
	probeSlots chan struct{}
}

func newPool() *pool {
	ctx, cancel := context.WithCancel(context.Background())
	return &pool{ctx: ctx, probeSlots: make(chan struct{}, 3), cancel: cancel, users: map[string]string{}, pass: randomToken()}
}
func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func arr(v any) []any            { a, _ := v.([]any); return a }
func (p *pool) configure(m map[string]any, plans []groupPlan) error {
	list := arr(m["outbounds"])
	nodes := map[string]int{}
	selectors := map[string]map[string]bool{}
	for i, r := range list {
		v := asMap(r)
		name, _ := v["tag"].(string)
		switch v["type"] {
		case "socks", "http", "shadowsocks", "trojan", "vless", "vmess", "hysteria2", "tuic":
			if name != "" && v["detour"] == nil {
				nodes[name] = i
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
	l, err := localListener(0)
	if err != nil {
		return err
	}
	defer l.Close()
	p.dispatch = l.Addr().String()
	m["inbounds"] = append(arr(m["inbounds"]), map[string]any{"type": "socks", "tag": tag, "listen": "127.0.0.1", "listen_port": l.Addr().(*net.TCPAddr).Port, "users": users})
	for _, pl := range plans {
		sel, ok := selectors[pl.Tag]
		if err := validatePriority(pl.Priority); err != nil {
			return err
		}
		if ((pl.Priority != "" || pl.EvaluateBeforeUse) && pl.Type != "smart") || !ok || len(pl.Outbounds) == 0 || len(pl.Outbounds) > 1024 || pl.Tolerance < 0 || pl.Tolerance > 10000 || pl.Interval < 0 || pl.Interval > 86400 {
			return badPlan
		}
		if pl.Type != "smart" && pl.Type != "fallback" && pl.Type != "load-balance" {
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
		p.engines = append(p.engines, e)
		listener, err := localListener(0)
		if err != nil {
			return err
		}
		user, pass := randomToken(), randomToken()
		go p.serve(listener, e, user, pass)
		for i, r := range list {
			if asMap(r)["tag"] == pl.Tag {
				list[i] = map[string]any{"tag": pl.Tag, "type": "socks", "server": "127.0.0.1", "server_port": listener.Addr().(*net.TCPAddr).Port, "version": "5", "username": user, "password": pass}
			}
		}
	}
	return p.configureTelemetry(m, nodes, tag)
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
func (p *pool) dial(ctx context.Context, node string, cmd byte, dst []byte) (net.Conn, []byte, error) {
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
	if err != nil || subtle.ConstantTimeCompare(u, []byte(user)) != 1 || subtle.ConstantTimeCompare(pw, []byte(pass)) != 1 {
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
	if a[1] == 3 {
		p.packet(c, e)
		return
	}
	if a[1] != 1 {
		return
	}
	if !p.beforeUse(e) {
		c.Write([]byte{5, 4, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	site := service(host)
	winner, ok := chooseConnection(p.ctx, e, site, func(ctx context.Context, node string) (net.Conn, error) {
		conn, _, err := p.dial(ctx, node, 1, dst)
		return conn, err
	})
	if !ok {
		c.Write([]byte{5, 4, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	upstream, node := winner.conn, winner.node
	defer upstream.Close()
	end := context.AfterFunc(p.ctx, func() { upstream.Close() })
	defer end()
	if _, err = c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
		return
	}
	var submitted atomic.Bool
	go func() {
		// Record the first outbound application byte before writing. CONNECT
		// and an idle browser socket do not constitute an application request.
		buf := make([]byte, 16384)
		n, err := c.Read(buf)
		if n > 0 {
			submitted.Store(true)
			if _, writeErr := upstream.Write(buf[:n]); writeErr == nil && err == nil {
				io.Copy(upstream, c)
			}
		}
		if t, ok := upstream.(*net.TCPConn); ok {
			t.CloseWrite()
		}
		upstream.SetReadDeadline(time.Now().Add(20 * time.Second))
	}()
	buf := make([]byte, 16384)
	n, _ := upstream.Read(buf)
	now := time.Now()
	if p.ctx.Err() == nil && (n > 0 || submitted.Load()) {
		e.record("tcp", site, node, now.Sub(winner.start), n > 0)
	}
	if n == 0 {
		return
	}
	var sample func(time.Duration)
	if e.plan.Type == "smart" {
		sample = func(elapsed time.Duration) {
			if p.ctx.Err() == nil {
				e.recordTransfer(site, node, elapsed)
			}
		}
	}
	forwardResponse(c, upstream, buf[:n], now, sample)
}

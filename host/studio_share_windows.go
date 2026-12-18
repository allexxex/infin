//go:build windows && !infin_router

package main

// This listener is opt-in, TCP only and lives for a single process on a
// single network. The console, its bearer token and the WireGuard gateway are
// never forwarded. No device grant is written to disk.
import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

type studioShareRequest struct {
	Action, Bind, Network, Session, IP string
	ExpectedPID                        int
	Confirm                            bool
}

type studioShare struct {
	mu   sync.Mutex
	live *studioShareRun
	// Private seams for offline tests. Production always discovers real local
	// addresses and binds just the chosen address, never a wildcard.
	snapshot func() ([]lanPort, string)
	listen   func(string) (net.Listener, error)
	watch    func() *networkWatch
}

type studioShareRun struct {
	proc             *process
	network, session string
	prefix           netip.Prefix
	listener         net.Listener
	watch            *networkWatch
	ctx              context.Context
	cancel           context.CancelFunc
	local            map[netip.Addr]bool
	allowed          map[netip.Addr]bool
	pending          map[netip.Addr]int64
	clients          map[*studioShareClient]bool
}

type studioShareClient struct {
	ip               netip.Addr
	client, upstream net.Conn
	cancel           context.CancelFunc
}

var errShareChanged = errors.New("共享会话、网络或内核已变化，请重新确认")

func (s *server) serveStudioShare(w http.ResponseWriter, r *http.Request) {
	q := studioShareRequest{Action: "status"}
	if r.Method == http.MethodPost && !decode(w, r, &q) {
		return
	}
	if r.Context().Err() != nil {
		return
	}
	status, err := s.native.share.handle(s.core, q)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	reply(w, 200, status)
}

func studioSharePrefix(raw string) (netip.Prefix, bool) {
	p, err := netip.ParsePrefix(raw)
	if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.String() != raw || !gatewayServiceAddress(p.Masked(), p.Addr()) {
		return netip.Prefix{}, false
	}
	// The whole subnet must be inside a single RFC 1918 block.
	minimum := map[byte]int{10: 8, 172: 12, 192: 16}[p.Addr().As4()[0]]
	return p, minimum != 0 && p.Bits() >= minimum
}

func (g *studioShare) inventory() ([]lanPort, string, map[netip.Addr]bool) {
	var rows []lanPort
	var network string
	local := make(map[netip.Addr]bool)
	if g.snapshot != nil {
		rows, network = g.snapshot()
	} else {
		rows, network = liveLAN(), observeNetwork().Key
		// Do not allow another address on this host, including /32 aliases
		// and virtual interfaces excluded from the list of LAN choices.
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return []lanPort{}, "", local
		}
		for _, raw := range addrs {
			if n, ok := raw.(*net.IPNet); ok {
				if address, ok := netip.AddrFromSlice(n.IP); ok {
					local[address.Unmap()] = true
				}
			}
		}
	}
	valid := []lanPort{}
	for _, row := range rows {
		if prefix, e := netip.ParsePrefix(row.Bind); e == nil {
			local[prefix.Addr()] = true
		}
		if _, ok := studioSharePrefix(row.Bind); ok && row.Name != "" {
			valid = append(valid, row)
		}
	}
	return valid, network, local
}

func studioShareBinding(rows []lanPort, bind string) bool {
	matches := 0
	for _, row := range rows {
		if row.Bind == bind {
			matches++
		}
	}
	return matches == 1
}

func studioShareCore(p *process) (pid, port int) {
	if p == nil || p.target == nil || p.mixedPort < 1 || p.mixedPort > 65535 || p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid <= 0 || p.done == nil {
		return 0, 0
	}
	return p.cmd.Process.Pid, p.mixedPort
}

func (m *studioShareRun) valid(c *console) bool {
	return m != nil && !m.watch.changed() && c.current() == m.proc
}

func (g *studioShare) running(c *console) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.live.valid(c)
}

func (m *studioShareRun) disconnect(client *studioShareClient) {
	if !m.clients[client] {
		return
	}
	delete(m.clients, client)
	client.cancel()
	client.client.Close()
	if client.upstream != nil {
		client.upstream.Close()
	}
}

// All lifetime transitions, new stream registrations and revocations use
// the same lock. A dial still in progress cannot come back after revocation.
func (g *studioShare) closeLocked(m *studioShareRun) {
	if m == nil || g.live != m {
		return
	}
	g.live = nil
	m.cancel()
	m.listener.Close()
	for client := range m.clients {
		m.disconnect(client)
	}
}

func (g *studioShare) stop(m *studioShareRun) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closeLocked(m)
}

func (g *studioShare) monitor(c *console, m *studioShareRun) {
	defer m.watch.close()
	defer g.stop(m)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.proc.done:
			return
		case <-m.watch.wake:
			return
		case <-ticker.C:
			if !m.valid(c) {
				return
			}
			rows, network, _ := g.inventory()
			if network != m.network || !studioShareBinding(rows, m.prefix.String()) {
				return
			}
		}
	}
}

func listenStudioShare(address string) (net.Listener, error) {
	// Windows SO_EXCLUSIVEADDRUSE prevents a second process from binding
	// this exact address and diverting traffic after authorization.
	lc := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var err error
		if e := raw.Control(func(fd uintptr) {
			err = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, ^windows.SO_REUSEADDR, 1)
		}); e != nil {
			return e
		}
		return err
	}}
	return lc.Listen(context.Background(), "tcp4", address)
}

func (g *studioShare) start(c *console, p *process, q studioShareRequest) error {
	pid, port := studioShareCore(p)
	if port == 0 || pid != q.ExpectedPID || !q.Confirm || q.Network == "" || g.live != nil {
		return errShareChanged
	}
	prefix, ok := studioSharePrefix(q.Bind)
	if !ok {
		return errors.New("请选择可用的局域网私有 IPv4 地址")
	}
	watch := g.watch
	if watch == nil {
		watch = watchNetwork
	}
	w := watch()
	started := false
	defer func() {
		if !started {
			w.close()
		}
	}()
	rows, network, _ := g.inventory()
	if network != q.Network || !studioShareBinding(rows, q.Bind) || c.current() != p || w.changed() {
		return errShareChanged
	}
	listen := g.listen
	if listen == nil {
		listen = listenStudioShare
	}
	ln, err := listen(net.JoinHostPort(prefix.Addr().String(), strconv.Itoa(port)))
	if err != nil {
		return errors.New("共享端口无法监听，请检查所选地址和端口占用")
	}
	rows, network, local := g.inventory()
	if network != q.Network || !studioShareBinding(rows, q.Bind) || w.changed() || c.current() != p {
		ln.Close()
		return errShareChanged
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &studioShareRun{proc: p, network: network, session: randomToken(), prefix: prefix, listener: ln, watch: w,
		ctx: ctx, cancel: cancel, local: local, allowed: make(map[netip.Addr]bool), pending: make(map[netip.Addr]int64), clients: make(map[*studioShareClient]bool)}
	g.live = m
	started = true
	go g.monitor(c, m)
	go g.accept(c, m)
	return nil
}

func (m *studioShareRun) permittedIP(ip netip.Addr) bool {
	return gatewayServiceAddress(m.prefix, ip) && !m.local[ip]
}

func (m *studioShareRun) expire(now int64) {
	for ip, t := range m.pending {
		if t < now-(5*time.Minute).Milliseconds() {
			delete(m.pending, ip)
		}
	}
}

func (g *studioShare) handle(c *console, q studioShareRequest) (result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := c.current()
	pid, port := studioShareCore(p)
	rows, network, _ := g.inventory()
	m := g.live
	if m != nil && (!m.valid(c) || network != m.network || !studioShareBinding(rows, m.prefix.String())) {
		g.closeLocked(m)
		m = nil
	}
	switch q.Action {
	case "status":
	case "start":
		if err := g.start(c, p, q); err != nil {
			return nil, err
		}
		m = g.live
	case "allow", "revoke", "stop":
		if m == nil || q.Session != m.session {
			return nil, errShareChanged
		}
		if q.Action == "stop" {
			g.closeLocked(m)
			m = nil
			break
		}
		ip, err := netip.ParseAddr(q.IP)
		if err != nil || !m.permittedIP(ip) {
			return nil, errors.New("请填写当前子网内其他设备的私有 IPv4 地址")
		}
		if q.Action == "allow" {
			if len(m.allowed) >= 32 && !m.allowed[ip] {
				return nil, errors.New("最多同时授权 32 台设备")
			}
			m.allowed[ip] = true
		} else {
			delete(m.allowed, ip)
			for client := range m.clients {
				if client.ip == ip {
					m.disconnect(client)
				}
			}
		}
		delete(m.pending, ip)
	default:
		return nil, errors.New("无效的共享操作")
	}
	pending, allowed := []result{}, []result{}
	bind, session := "", ""
	if m != nil {
		m.expire(time.Now().UnixMilli())
		bind, session = m.prefix.String(), m.session
		count := make(map[netip.Addr]int)
		for client := range m.clients {
			count[client.ip]++
		}
		for ip, at := range m.pending {
			pending = append(pending, result{"ip": ip.String(), "at": at})
		}
		for ip := range m.allowed {
			allowed = append(allowed, result{"ip": ip.String(), "active": count[ip]})
		}
		sort.Slice(pending, func(i, j int) bool { return pending[i]["at"].(int64) > pending[j]["at"].(int64) })
		sort.Slice(allowed, func(i, j int) bool { return allowed[i]["ip"].(string) < allowed[j]["ip"].(string) })
	}
	return result{"ok": true, "running": m != nil, "pid": pid, "port": port, "network": network, "interfaces": rows, "session": session, "bind": bind, "pending": pending, "allowed": allowed}, nil
}

func (g *studioShare) accept(c *console, m *studioShareRun) {
	defer g.stop(m)
	for {
		client, err := m.listener.Accept()
		if err != nil {
			return
		}
		peer, ok := client.RemoteAddr().(*net.TCPAddr)
		if !ok || !g.register(c, m, client, peer.AddrPort().Addr().Unmap()) {
			client.Close()
		}
	}
}

func (g *studioShare) register(c *console, m *studioShareRun, client net.Conn, ip netip.Addr) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.live != m || !m.valid(c) || !m.permittedIP(ip) {
		return false
	}
	if !m.allowed[ip] {
		now := time.Now().UnixMilli()
		m.expire(now)
		if _, known := m.pending[ip]; known || len(m.pending) < 64 {
			m.pending[ip] = now
		}
		return false
	}
	if len(m.clients) >= 256 {
		return false
	}
	ctx, cancel := context.WithCancel(m.ctx)
	pair := &studioShareClient{ip: ip, client: client, cancel: cancel}
	m.clients[pair] = true
	go g.relay(ctx, c, m, pair)
	return true
}

func (g *studioShare) relay(ctx context.Context, c *console, m *studioShareRun, client *studioShareClient) {
	defer func() { g.mu.Lock(); m.disconnect(client); g.mu.Unlock() }()
	if !m.valid(c) {
		return
	}
	// The only upstream is the running core's proven loopback mixed port.
	// Never use a request, peer-provided data or a persisted port for this dial.
	dialer := net.Dialer{Timeout: 3 * time.Second}
	upstream, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(m.proc.mixedPort)))
	if err != nil {
		return
	}
	g.mu.Lock()
	if g.live != m || !m.valid(c) || !m.clients[client] || !m.allowed[client.ip] {
		g.mu.Unlock()
		upstream.Close()
		return
	}
	client.upstream = upstream
	g.mu.Unlock()
	copyTCP := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if tcp, ok := dst.(*net.TCPConn); ok {
			tcp.CloseWrite()
		}
	}
	done := make(chan struct{})
	go func() { copyTCP(upstream, client.client); close(done) }()
	copyTCP(client.client, upstream)
	client.client.Close()
	upstream.Close()
	<-done
}

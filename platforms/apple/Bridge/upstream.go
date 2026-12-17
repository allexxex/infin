// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"bytes"
	"context"
	"crypto/subtle"
	"fmt"
	"io"
	"math"
	"net"
	"runtime"
	"strconv"
	"time"
)

// A dispatch socket ends at the local sing-box instance. Its loss statistics
// say nothing about the proxy. For eligible TCP transports only, put a private
// SOCKS dialer underneath the protocol so we own the actual upstream socket.
// Never terminate protocol TLS or substitute a destination chosen by the user.
type meteredEndpoint struct {
	node, address string
	dst           []byte
	groups        []*engine
	bootstrap     *bootstrapHTTPS
}

func canMeter(m map[string]any) bool {
	route := asMap(m["route"])
	if route["default_interface"] != nil || route["default_mark"] != nil || route["auto_detect_interface"] == true || route["default_network_strategy"] != nil {
		return false
	}
	for _, raw := range arr(m["inbounds"]) {
		if asMap(raw)["type"] == "tun" && runtime.GOOS != "ios" {
			return false
		}
	}
	return true
}

func meterAddress(node, config map[string]any) (string, []byte) {
	if httpUsesQUIC(node) {
		return "", nil
	}
	switch node["type"] {
	case "trojan", "vless", "vmess", "http":
	case "socks", "shadowsocks":
		if node["network"] != "tcp" {
			return "", nil
		} // preserve UDP relay
	default:
		return "", nil
	}
	switch asMap(node["transport"])["type"] {
	case nil, "", "ws", "grpc", "http", "httpupgrade":
	default:
		return "", nil
	}
	// Do not interpose a stream copier when packet or kernel TLS behavior
	// depends on how the original socket is configured or written.
	tls := asMap(node["tls"])
	for _, key := range []string{"fragment", "record_fragment", "kernel_tx", "kernel_rx"} {
		if tls[key] == true {
			return "", nil
		}
	}
	// Keep custom network/interface settings with the original core dialer.
	for _, key := range []string{"detour", "bind_interface", "inet4_bind_address", "inet6_bind_address", "bind_address_no_port", "protect_path", "routing_mark", "reuse_addr", "netns", "connect_timeout", "tcp_fast_open", "tcp_multi_path", "disable_tcp_keep_alive", "tcp_keep_alive", "tcp_keep_alive_interval", "network_strategy", "network_type", "fallback_network_type", "fallback_delay", "domain_resolver", "domain_strategy", "plugin", "tls_fragment", "system_proxy"} {
		if node[key] != nil {
			return "", nil
		}
	}
	host, _ := node["server"].(string)
	if host == "" {
		return "", nil
	}
	if net.ParseIP(host) == nil {
		// Let a non-system DNS configuration continue resolving in sing-box.
		// Do not resolve its hostnames a second time against the system resolver.
		dns := asMap(config["dns"])
		id, _ := asMap(config["route"])["default_domain_resolver"].(string)
		if id == "" || len(arr(dns["rules"])) > 0 || dns["strategy"] != nil {
			return "", nil
		}
		local := false
		for _, raw := range arr(dns["servers"]) {
			s := asMap(raw)
			if s["tag"] == id && s["type"] == "local" && len(s) == 2 {
				local = true
			}
		}
		if !local && secureBootstrap(config) == nil {
			return "", nil
		}
	}
	port, err := strconv.ParseUint(fmt.Sprint(node["server_port"]), 10, 16)
	if err != nil || port == 0 {
		return "", nil
	}
	addr := net.JoinHostPort(host, strconv.Itoa(int(port)))
	dst, err := encodeDest(addr)
	if err != nil {
		return "", nil
	}
	return addr, dst
}

func (p *pool) configureTelemetry(m map[string]any, nodes map[string]int, dispatchTag string) error {
	physical := physicalRows(m)
	can := canMeter(m)
	for _, e := range p.engines {
		for _, name := range e.plan.Outbounds {
			n := asMap(physical[nodes[name]])
			isQUIC := httpUsesQUIC(n) || n["type"] == "hysteria2" || n["type"] == "tuic" || asMap(n["transport"])["type"] == "quic"
			if isQUIC {
				p.registerQUIC(name, e)
			}
			reason := "未采集，保留原传输和解析路径"
			switch {
			case n["type"] == "wireguard":
				reason = "WireGuard 加密数据报没有外层 TCP 计数"
			case isQUIC:
				reason = "等待 QUIC 会话样本"
			case !can:
				reason = "TUN 或绑定接口由内核管理"
			case n["network"] == "udp":
				reason = "仅支持 UDP"
			case n["domain_resolver"] != nil || net.ParseIP(fmt.Sprint(n["server"])) == nil:
				reason = "由内核或自定义 DNS 解析"
			}
			e.telemetry[name] = reason
		}
	}
	if !can {
		return nil
	}
	byNode := map[string][]*engine{}
	for _, e := range p.engines {
		if e.plan.Type == "smart" {
			for _, n := range e.plan.Outbounds {
				if nodes[n] >= len(arr(m["outbounds"])) {
					continue
				}
				byNode[n] = append(byNode[n], e)
			}
		}
	}
	if len(byNode) == 0 {
		return nil
	}
	outs := arr(m["outbounds"])
	entries := map[string]meteredEndpoint{}
	password := randomToken()
	var l net.Listener
	var splits []any
	for name, groups := range byNode {
		node := asMap(outs[nodes[name]])
		// SOCKS and Shadowsocks can also carry native UDP. Give only our
		// Smart TCP ingress a metered twin. Keep the original transport for
		// datagrams, selectors, external users, and every unmodified route.
		split := (node["type"] == "socks" || node["type"] == "shadowsocks") && node["network"] == nil && node["udp_over_tcp"] == nil && node["multiplex"] == nil
		if split {
			twin := make(map[string]any, len(node)+1)
			for k, v := range node {
				twin[k] = v
			}
			twin["network"] = "tcp"
			twin["tag"] = "infin-stream-" + randomToken()[:16]
			node = twin
		}
		address, dst := meterAddress(node, m)
		if address == "" {
			continue
		}
		if l == nil {
			var err error
			l, err = planListener(m)
			if err != nil {
				return err
			}
		}
		for _, e := range groups {
			e.telemetry[name] = "尚无有效计数器样本，或系统不支持"
		}
		user := randomToken()[:24]
		tag := "infin-tcp-" + randomToken()[:16]
		ep := meteredEndpoint{node: name, address: address, dst: dst, groups: groups}
		if dst[0] == 3 {
			ep.bootstrap = secureBootstrap(m)
		}
		entries[user] = ep
		if split {
			outs = append(outs, node)
			splits = append(splits, map[string]any{"inbound": dispatchTag, "auth_user": p.users[name], "network": "tcp", "action": "route", "outbound": node["tag"]})
		}
		node["detour"] = tag
		outs = append(outs, map[string]any{"type": "socks", "tag": tag, "server": "127.0.0.1", "server_port": l.Addr().(*net.TCPAddr).Port, "version": "5", "username": user, "password": password, "network": "tcp"})
	}
	if l != nil {
		m["outbounds"] = outs
		if len(splits) > 0 {
			route := asMap(m["route"])
			route["rules"] = append(splits, arr(route["rules"])...)
		}
		go p.serveMeter(l, entries, password)
	}
	return nil
}

func (p *pool) serveMeter(l net.Listener, endpoints map[string]meteredEndpoint, password string) {
	stop := context.AfterFunc(p.ctx, func() { l.Close() })
	defer stop()
	limit := make(chan struct{}, 1024)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		select {
		case limit <- struct{}{}:
			go func() {
				defer func() { c.Close(); <-limit }()
				stop := context.AfterFunc(p.ctx, func() { c.Close() })
				defer stop()
				p.handleMeter(c, endpoints, password)
			}()
		default:
			c.Close()
		}
	}
}

func (p *pool) handleMeter(c net.Conn, endpoints map[string]meteredEndpoint, password string) {
	c.SetDeadline(time.Now().Add(10 * time.Second))
	h, err := recv(c, 2)
	if err != nil || h[0] != 5 {
		return
	}
	methods, err := recv(c, int(h[1]))
	if err != nil || !bytes.Contains(methods, []byte{2}) {
		return
	}
	c.Write([]byte{5, 2})
	if h, err = recv(c, 1); err != nil || h[0] != 1 {
		return
	}
	u, err := field(c)
	if err != nil {
		return
	}
	pw, err := field(c)
	if err != nil || subtle.ConstantTimeCompare(pw, []byte(password)) != 1 {
		return
	}
	ep, ok := endpoints[string(u)]
	if !ok {
		return
	}
	c.Write([]byte{1, 0})
	if h, err = recv(c, 3); err != nil || !bytes.Equal(h, []byte{5, 1, 0}) {
		return
	}
	dst, _, err := readDest(c)
	if err != nil || !bytes.Equal(ep.dst, dst) {
		return
	}
	// Dial the prevalidated, fixed server only. No request can direct this
	// socket to a different host, port, or a final application destination.
	started := time.Now()
	conn, err := ep.connect(p.ctx)
	if err != nil {
		c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	remote := conn.(*net.TCPConn)
	defer remote.Close()
	stop := context.AfterFunc(p.ctx, func() { remote.Close() })
	defer stop()
	c.SetDeadline(time.Time{})
	if _, err = c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
		return
	}
	go func() {
		io.Copy(remote, c)
		remote.CloseWrite()
		remote.SetReadDeadline(time.Now().Add(30 * time.Second))
	}()
	// Sample long-lived multiplexed connections too. Only publish deltas.
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		var lastSent, lastRetrans uint64
		sample := func() {
			sent, retrans := tcpCounters(remote)
			if sent <= lastSent || retrans < lastRetrans {
				return
			}
			ratio := math.Min(1, float64(retrans-lastRetrans)/float64(sent-lastSent))
			lastSent, lastRetrans = sent, retrans
			if remote.RemoteAddr().(*net.TCPAddr).IP.IsLoopback() {
				return
			}
			for _, e := range ep.groups {
				e.recordLossSince(ep.node, ratio, started)
			}
		}
		for {
			select {
			case <-done:
				sample()
				return
			case <-ticker.C:
				sample()
			}
		}
	}()
	io.Copy(c, remote)
	close(done)
	<-finished
}
func tcpCounters(c *net.TCPConn) (sent, retrans uint64) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, 0
	}
	if raw.Control(func(fd uintptr) { sent, retrans = kernelCounts(fd) }) != nil {
		return 0, 0
	}
	return sent, retrans
}

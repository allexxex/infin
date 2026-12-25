package mactun

import (
	"bytes"
	"strings"
	"sync"
	"time"
)

// The core can log credentials, destinations and user-provided names. Emit
// predefined categories only. Never store an unfiltered log or echo a line.
type Diagnostics struct {
	mu    sync.Mutex
	event func(string)
	tail  []byte
	seen  map[string]time.Time
	last  string
}

func (d *Diagnostics) LastIssue() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if time.Since(d.seen[d.last]) > 45*time.Second {
		return ""
	}
	return d.last
}

func NewDiagnostics(event func(string)) *Diagnostics {
	return NewCoreDiagnostics(func(key string) { event("Mac TUN R7 · " + key) })
}

// NewCoreDiagnostics reports only fixed categories, without a platform label.
func NewCoreDiagnostics(event func(string)) *Diagnostics {
	return &Diagnostics{event: event, seen: make(map[string]time.Time)}
}

func (d *Diagnostics) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if len(p)+len(d.tail) > 8192 {
				clear(d.tail)
				d.tail = nil
				break
			}
			d.tail = append(d.tail, p...)
			break
		}
		line := p[:i]
		p = p[i+1:]
		if len(line)+len(d.tail) <= 8192 {
			d.tail = append(d.tail, line...)
			key := failureKind(strings.ToLower(string(d.tail)))
			if key != "" && time.Since(d.seen[key]) >= 15*time.Second {
				d.seen[key] = time.Now()
				d.last = key
				d.event(key)
			}
		}
		clear(d.tail)
		d.tail = d.tail[:0]
	}
	return n, nil
}

func failureKind(line string) string {
	has := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(line, word) {
				return true
			}
		}
		return false
	}
	if !has("error", "warn", "fatal", "panic:") {
		return ""
	}
	switch {
	case has("infin-hy2-exhausted"):
		return "Hysteria2 多个地址均未连通，最后一次 UDP 无回包"
	case has("infin-hy2-silent"):
		return "Hysteria2 已发送 UDP，未收到回包"
	case has("infin-hy2-replied"):
		return "Hysteria2 已收到 UDP 回包，握手超时"
	case has("failed to protect fd", "open protect socket", "connect protect path"):
		return "VPN 出站保护失败"
	case has("context canceled", "failed to sufficiently increase receive buffer", "failed to sufficiently increase send buffer"):
		return ""
	case has("loopback connection", "loop detected", "routing loop", "recursive dial"):
		return "检测到出站回环"
	case has("cannot assign requested address", "can't assign requested address", "no such interface", "bind interface", "interface not found", "no such device", "bind:"):
		return "出口网卡或源地址绑定失败"
	case has("no default interface", "missing default interface", "no route to internet"):
		return "内核未找到默认出口网卡"
	case has("network is unreachable", "network unreachable", "no route to host"):
		where := "出站"
		switch {
		case has("dns:", "lookup ", "resolve domain", "dns exchange"):
			where = "DNS 上游"
		case has("hysteria", "tuic", "quic"):
			where = "QUIC 节点"
		case has("outbound/direct", "outbound direct"):
			where = "直连"
		case has("dial udp", "write udp", "read udp"):
			where = "UDP"
		case has("dial tcp", "write tcp", "read tcp"):
			where = "TCP"
		}
		if has("no route to host") {
			return where + "找不到主机路由"
		}
		return where + "网络不可达"
	case has("permission denied", "operation not permitted"):
		return "系统拒绝网络操作"
	case has("lookup ", "dns:", "dns exchange", "exchange failed", "resolve domain", "no such host", "name resolution", "empty result"):
		return "上游域名解析失败"
	case has("x509:", "certificate", "tls:"):
		return "TLS 或证书校验失败"
	case has("authentication failed", "auth failed", "unauthorized", "authentication rejected"):
		return "节点认证失败"
	case has("message too long", "packet too large", "mtu too small"):
		return "数据包超过路径 MTU"
	case has("timeout", "timed out", "deadline exceeded", "no recent network activity"):
		if has("quic", "hysteria", "udp", "tuic") {
			return "UDP 或 QUIC 连接超时"
		}
		return "连接超时"
	case has("connection refused"):
		return "连接被拒绝"
	case has("quic", "hysteria", "tuic"):
		return "QUIC 会话建立或传输失败"
	case has("reset by peer", "unexpected eof", "connection aborted", "broken pipe"):
		return "对端中断连接"
	case has("outbound", "dial ", "open connection"):
		return "出站连接失败"
	}
	return ""
}

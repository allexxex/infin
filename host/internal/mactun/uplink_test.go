package mactun

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLinkSnapshot(t *testing.T) {
	for _, name := range []string{"en0", "en12", "en0x", "en01", "lo0", "utun3", "awdl0", "ppp0", "bridge0", "en0;foo"} {
		got := DefaultLink("   route to: default\n gateway: 192.0.2.1\n interface: " + name + "\n")
		ok := name == "en0" || name == "en12"
		if (got == name) != ok {
			t.Fatal(name, got)
		}
	}
	if DefaultLink("gateway: link#11\ninterface: en0") != "" {
		t.Fatal("non-IP gateway")
	}
	const primary = "DNS configuration\nresolver #1\nnameserver[0] : 192.0.2.53\nnameserver[1] : 192.0.2.54\n if_index : 8 (en0)\n"
	const scoped = "DNS configuration (for scoped queries)\nresolver #1\nnameserver[0] : 192.0.2.53\n if_index : 8 (en0)\n"
	const tun = "resolver #1\n nameserver[0] : 172.19.0.2\n flags : Supplemental, Request A records\n"
	if !slices.Equal(LinkResolvers(primary+scoped, "en0"), []string{"192.0.2.53", "192.0.2.54"}) {
		t.Fatal("lost primary")
	}
	if !slices.Equal(LinkResolvers(tun+scoped, "en0"), []string{"192.0.2.53"}) {
		t.Fatal("recursion on restart")
	}
	for _, s := range []string{tun, strings.Replace(primary, "en0", "utun7", 1) + scoped, primary + "domain : private\n" + scoped, primary + "options : mdns\n" + scoped, strings.Replace(primary, "192.0.2.53", "127.0.0.1", 1) + scoped} {
		if len(LinkResolvers(s, "en0")) != 0 {
			t.Fatal("wrong upstream", s)
		}
	}
}

func TestBindOnlyFirstHop(t *testing.T) {
	link := Uplink{Name: "en0", Source: netip.MustParseAddr("192.0.2.44"), Resolvers: []string{"192.0.2.53"}}
	for _, custom := range []bool{true, false} {
		row := input(false)
		row["dns_mode"] = "hijack"
		node := map[string]any{"type": "hysteria2", "server": "test.invalid"}
		direct := map[string]any{"type": "direct", "tag": "DIRECT"}
		outs := []any{node, direct}
		for _, entry := range []map[string]any{
			{"type": "socks", "server": "127.0.0.1"}, {"type": "socks", "server": "::1"}, {"type": "selector"},
			{"type": "vless", "server": "test.invalid", "detour": "front"}, {"type": "tuic", "server": "test.invalid", "bind_interface": "en8"},
			{"type": "http", "server": "test.invalid", "network_strategy": "fallback"},
		} {
			outs = append(outs, entry)
		}
		final := "system"
		if custom {
			final = "custom"
		}
		dns := map[string]any{"final": final, "servers": []any{map[string]any{"tag": "system", "type": "local"}}}
		route := map[string]any{"default_domain_resolver": final}
		cfg := map[string]any{"inbounds": []any{row}, "outbounds": outs, "route": route, "dns": dns}
		count, physical := link.Apply(cfg)
		if count != 1 || physical == custom || node["inet4_bind_address"] != nil || node["bind_interface"] != "en0" || direct["bind_interface"] != "en0" {
			t.Fatal("invalid source binding")
		}
		for _, raw := range outs[2:] {
			out := raw.(map[string]any)
			if out["bind_interface"] == "en0" || out["inet4_bind_address"] != nil {
				t.Fatal("overrode chain or local ingress")
			}
		}
		if (dns["final"] == final) != custom || route["default_domain_resolver"] != dns["final"] {
			t.Fatal("wrong DNS priority")
		}
		if count, added := link.Apply(cfg); count != 0 || added {
			t.Fatal("not idempotent")
		}
	}
}

func TestAndroidHandshakeFailures(t *testing.T) {
	for marker, expected := range map[string]string{
		"infin-hy2-silent":    "Hysteria2 已发送 UDP，未收到回包",
		"infin-hy2-exhausted": "Hysteria2 多个地址均未连通，最后一次 UDP 无回包",
		"infin-hy2-replied":   "Hysteria2 已收到 UDP 回包，握手超时",
	} {
		d := NewCoreDiagnostics(func(string) {})
		d.Write([]byte("ERROR outbound/hysteria2[privateName]: " + marker + ": context deadline exceeded\n"))
		if d.LastIssue() != expected {
			t.Fatalf("wrong handshake diagnostic for %s", marker)
		}
	}
}

func TestCoreDiagnosticCategories(t *testing.T) {
	var events []string
	d := NewCoreDiagnostics(func(line string) { events = append(events, line) })
	for _, part := range []string{
		"WARN quic: failed to sufficiently increase receive buffer size\n",
		"ERROR outbound/hysteria2[privateMarker]: context canceled\n",
		"ERROR outbound/hysteria2[privateMarker]: authentication fai",
		"led, status code: 404\nERROR outbound/hysteria2[privateMarker]: timeout: no recent network activity\n",
		"ERROR outbound/hysteria2[privateMarker]: x509: certificate is not valid\n",
	} {
		d.Write([]byte(part))
	}
	if strings.Join(events, "/") != "节点认证失败/UDP 或 QUIC 连接超时/TLS 或证书校验失败" {
		t.Fatal("unexpected categories", events)
	}
}

func TestRedactedDiagnostics(t *testing.T) {
	var calls []string
	d := NewDiagnostics(func(line string) { calls = append(calls, line) })
	for _, line := range []string{"INFO privateMarker timeout\nERROR privateMarker qu", "ic timeout\nERROR quic timeout\n",
		"WARN dns: lookup privateMarker no such host\n", "ERROR privateMarker no route to host\n", "ERROR mystery privateMarker\n"} {
		d.Write([]byte(line))
	}
	if len(calls) != 3 || strings.Contains(strings.Join(calls, " "), "privateMarker") || d.LastIssue() != "出站找不到主机路由" {
		t.Fatal(calls)
	}
	d.seen[d.last] = time.Now().Add(-time.Minute)
	if d.LastIssue() != "" {
		t.Fatal("stale failure")
	}
}

package main

import (
	"reflect"
	"testing"
)

func TestAndroidSocketGuard(t *testing.T) {
	type obj = map[string]any
	first := obj{"type": "hysteria2", "server": "offline.test"}
	relay := obj{"type": "socks", "detour": "first"}
	direct := obj{"type": "direct"}
	loopback := obj{"type": "socks", "server": "127.0.0.1"}
	group := obj{"type": "selector"}
	cfg := obj{"outbounds": []any{first, relay, direct, loopback, group}}
	protectAndroidOutbounds(cfg, "/unexpected")
	if first["protect_path"] != nil {
		t.Fatal("untrusted path")
	}
	const guard = "@infin-01234567-89ab-cdef-0123-000000000001"
	protectAndroidOutbounds(cfg, guard)
	if first["protect_path"] != guard || direct["protect_path"] != guard || relay["protect_path"] != nil ||
		loopback["protect_path"] != nil || group["protect_path"] != nil {
		t.Fatal("wrong socket guard scope")
	}
}

func TestAndroidVPNDomainScope(t *testing.T) {
	type obj = map[string]any
	dns := obj{"servers": []any{obj{"type": "local", "tag": "system"}}, "final": "system"}
	route := obj{"default_domain_resolver": "system", "final": "DIRECT"}
	cfg := obj{"route": route, "dns": dns}
	androidVPNDomains(cfg)
	if dns["rules"] != nil {
		t.Fatal("direct mode")
	}
	route["final"] = "PROXY"
	dns["strategy"] = "ipv6_only"
	androidVPNDomains(cfg)
	if dns["rules"] != nil {
		t.Fatal("custom DNS")
	}
	delete(dns, "strategy")
	androidVPNDomains(cfg)
	androidVPNDomains(cfg)
	rules := dns["rules"].([]any)
	if len(rules) != 1 || len(dns["servers"].([]any)) != 2 || dns["final"] != "system" ||
		!reflect.DeepEqual(rules[0].(obj)["inbound"], []any{"infin-android-vpn"}) ||
		!reflect.DeepEqual(rules[0].(obj)["query_type"], []any{"A", "AAAA"}) {
		t.Fatal("wrong domain scope")
	}
}

func TestAndroidX86FirstHop(t *testing.T) {
	type obj = map[string]any
	newNode := func() obj { return obj{"type": "hysteria2", "server": "offline.test"} }
	node, ip, relay, explicit, other := newNode(), newNode(), newNode(), newNode(), newNode()
	ip["server"] = "2001:db8::1"
	relay["detour"] = "entry"
	explicit["domain_resolver"] = "custom"
	explicit["initial_packet_size"] = 1300
	other["type"] = "socks"
	dns := obj{"servers": []any{obj{"type": "local", "tag": "system"}}, "final": "system"}
	config := obj{"outbounds": []any{node, ip, relay, explicit, other}, "dns": dns, "route": obj{"final": "PROXY", "default_domain_resolver": "system"}}
	tuneAndroidX86(config)
	if node["initial_packet_size"] != 1200 || node["disable_chrome_parrot"] != true || node["disable_path_mtu_discovery"] != true ||
		!reflect.DeepEqual(node["domain_resolver"], obj{"server": "system", "strategy": "prefer_ipv4"}) {
		t.Fatal("expected conservative QUIC, with dual stack name resolution")
	}
	if ip["domain_resolver"] != nil || ip["initial_packet_size"] != 1200 || len(relay) != 3 || len(other) != 2 ||
		explicit["domain_resolver"] != "custom" || explicit["initial_packet_size"] != 1300 || len(explicit) != 4 {
		t.Fatal("changed a literal address, detour, non-QUIC node or user preference")
	}
	for _, field := range []string{"strategy", "rules", "final"} {
		custom := newNode()
		config["outbounds"] = []any{custom}
		config["dns"] = obj{"servers": dns["servers"], "final": "system"}
		config["dns"].(obj)[field] = "custom"
		tuneAndroidX86(config)
		if custom["domain_resolver"] != nil {
			t.Fatal("DNS override with", field)
		}
	}
}

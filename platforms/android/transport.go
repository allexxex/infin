package main

import (
	"net"
	"regexp"
)

var androidGuardName = regexp.MustCompile("^@infin-[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$")

// The Activity supplies this private path. Never accept protect_path from a
// subscription. Only the physical first hop owns a socket to protect.
func protectAndroidOutbounds(config map[string]any, guard string) {
	if !androidGuardName.MatchString(guard) {
		return
	}
	for _, field := range []string{"outbounds", "endpoints"} {
		rows, _ := config[field].([]any)
		for _, row := range rows {
			node, _ := row.(map[string]any)
			if node["detour"] != nil {
				continue
			}
			host, _ := node["server"].(string)
			if net.ParseIP(host).IsLoopback() || host == "localhost" {
				continue
			}
			switch node["type"] {
			case "direct", "hysteria2", "tuic", "shadowsocks", "vless", "vmess", "trojan", "socks", "http", "anytls", "ssh", "wireguard":
				node["protect_path"] = guard
			}
		}
	}
}

// Restrict automatic domain mapping to A/AAAA from HEV in global mode.
// First-hop resolution, local proxies and custom DNS keep their original path.
func androidVPNDomains(config map[string]any) {
	route, _ := config["route"].(map[string]any)
	if route["final"] != "PROXY" || !androidSystemDNS(config) {
		return
	}
	dns := config["dns"].(map[string]any)
	const tag = "infin-android-domains"
	dns["servers"] = append(dns["servers"].([]any), map[string]any{
		"type": "fakeip", "tag": tag, "inet4_range": "198.19.0.0/16", "inet6_range": "fc00:198:19::/48",
	})
	dns["rules"] = []any{map[string]any{
		"inbound": []any{"infin-android-vpn"}, "query_type": []any{"A", "AAAA"},
		"action": "route", "server": tag, "rewrite_ttl": 1,
	}}
}

func androidSystemDNS(config map[string]any) bool {
	dns, _ := config["dns"].(map[string]any)
	route, _ := config["route"].(map[string]any)
	servers, _ := dns["servers"].([]any)
	if dns["final"] != "system" || route["default_domain_resolver"] != "system" ||
		dns["strategy"] != nil || dns["rules"] != nil || len(servers) != 1 {
		return false
	}
	server, _ := servers[0].(map[string]any)
	return server["type"] == "local" && server["tag"] == "system" && len(server) == 2
}

// Operate on the decoded check/start request only, never on stored profiles.
// Virtual NICs and their NAT may not support large QUIC datagrams. The
// bundled core's Chrome preset overrides initial_packet_size unless disabled.
func tuneAndroidX86(config map[string]any) {
	stock := androidSystemDNS(config)
	nodes, _ := config["outbounds"].([]any)
	for _, item := range nodes {
		node, _ := item.(map[string]any)
		if node["type"] != "hysteria2" || node["detour"] != nil {
			continue
		}
		if node["initial_packet_size"] == nil && node["disable_chrome_parrot"] == nil && node["disable_path_mtu_discovery"] == nil {
			node["disable_chrome_parrot"] = true
			node["initial_packet_size"] = 1200
			node["disable_path_mtu_discovery"] = true
		}
		// Prefer IPv4 for the first hop only. Leave user DNS, literal IPs,
		// tunneled destinations and explicit address preferences untouched.
		host, _ := node["server"].(string)
		if stock && host != "" && net.ParseIP(host) == nil && node["domain_resolver"] == nil && node["domain_strategy"] == nil {
			node["domain_resolver"] = map[string]any{"server": "system", "strategy": "prefer_ipv4"}
		}
	}
}

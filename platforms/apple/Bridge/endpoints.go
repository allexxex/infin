// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"encoding/base64"
	"net/netip"
	"strconv"
	"strings"
)

// Application-only WireGuard. Never create a kernel interface, expose a
// listener, or apply the peer's allowed prefixes to the operating system.
func endpointFields(m map[string]any, allowed string) bool {
	if m == nil {
		return false
	}
	for k := range m {
		if !strings.Contains(" "+allowed+" ", " "+k+" ") {
			return false
		}
	}
	return true
}
func validWireKey(raw any) bool {
	s, _ := raw.(string)
	key, err := base64.StdEncoding.Strict().DecodeString(s)
	if len(key) != 32 || len(s) != 44 || err != nil {
		return false
	}
	var v byte
	for _, b := range key {
		v |= b
	}
	return v != 0
}
func validPrefixes(v any, limit int) bool {
	prefixes := arr(v)
	if s, ok := v.(string); ok {
		prefixes = []any{s}
	}
	if len(prefixes) == 0 || len(prefixes) > limit {
		return false
	}
	for _, item := range prefixes {
		s, _ := item.(string)
		if _, err := netip.ParsePrefix(s); err != nil {
			return false
		}
	}
	return true
}
func wireEndpoint(m map[string]any) bool {
	if m["type"] != "wireguard" || !endpointFields(m, "type tag address private_key peers mtu system infin_dns") || m["system"] != nil && m["system"] != false || !validWireKey(m["private_key"]) || !validPrefixes(m["address"], 8) {
		return false
	}
	if raw, ok := m["infin_dns"]; ok {
		server, _ := raw.(string)
		if _, err := netip.ParseAddr(server); err != nil {
			return false
		}
	}
	tag, _ := m["tag"].(string)
	peers := arr(m["peers"])
	if tag == "" || len(tag) > 512 || len(peers) == 0 || len(peers) > 16 {
		return false
	}
	for _, raw := range peers {
		p := asMap(raw)
		if !endpointFields(p, "address port public_key pre_shared_key allowed_ips persistent_keepalive_interval reserved") || !validWireKey(p["public_key"]) || !validPrefixes(p["allowed_ips"], 256) {
			return false
		}
		if v, ok := p["pre_shared_key"]; ok && !validWireKey(v) {
			return false
		}
		addr, _ := p["address"].(string)
		if addr == "" || len(addr) > 255 || strings.ContainsAny(addr, " \t\r\n\x00/\\@#?") {
			return false
		}
		port, ok := p["port"].(interface{ String() string })
		if !ok {
			return false
		}
		number, err := strconv.ParseUint(port.String(), 10, 16)
		if err != nil || number == 0 {
			return false
		}
	}
	return true
}
func physicalRows(m map[string]any) []any {
	list := arr(m["outbounds"])
	if len(arr(m["endpoints"])) == 0 {
		return list
	}
	return append(append(make([]any, 0, len(list)+len(arr(m["endpoints"]))), list...), arr(m["endpoints"])...)
}

func addTunnelDNS(cfg map[string]any) {
	for _, item := range arr(cfg["endpoints"]) {
		n := asMap(item)
		if address, _ := n["infin_dns"].(string); address != "" {
			dns := asMap(cfg["dns"])
			if dns == nil {
				dns = map[string]any{}
				cfg["dns"] = dns
			}
			tag, _ := n["tag"].(string)
			label := "infin-wg-dns-" + tag
			var servers []any
			for _, v := range arr(dns["servers"]) {
				if asMap(v)["tag"] != label {
					servers = append(servers, v)
				}
			}
			dns["servers"] = append(servers, map[string]any{"type": "udp", "tag": label, "server": address, "detour": tag})
		}
	}
}

package tunnel

import (
	"encoding/json"
	"net/netip"
	"strconv"
)

// ValidateWireGuard runs in the containing app before a subscription is
// committed. It never opens the device or sends a provider message.
func ValidateWireGuard(raw string) bool {
	var node map[string]any
	if len(raw) > 94<<10 || json.Unmarshal([]byte(raw), &node) != nil || node["type"] != "wireguard" {
		return false
	}
	node["tag"] = "edge-0"
	return appleWire(node)
}

// Apple's IPC JSON uses ordinary numbers. Preserve that representation in
// the rest of the validator, converting only the peer port expected by the
// shared endpoint validator. No system interface, bind, listener or gateway.
func wireInt(value any, low, high int) (int, bool) {
	switch x := value.(type) {
	case float64:
		if x >= float64(low) && x <= float64(high) && x == float64(int(x)) {
			return int(x), true
		}
	case json.Number:
		if n, err := x.Int64(); err == nil && n >= int64(low) && n <= int64(high) {
			return int(n), true
		}
	}
	return 0, false
}

func appleWire(node map[string]any) bool {
	if raw, ok := node["mtu"]; ok {
		if _, ok := wireInt(raw, 576, 9000); !ok {
			return false
		}
	}
	peers := arr(node["peers"])
	if len(peers) == 0 || len(peers) > 16 {
		return false
	}
	for _, value := range peers {
		peer := asMap(value)
		port, ok := wireInt(peer["port"], 1, 65535)
		if !ok {
			return false
		}
		peer["port"] = json.Number(strconv.Itoa(port))
		if raw, ok := peer["persistent_keepalive_interval"]; ok {
			if _, valid := wireInt(raw, 0, 65535); !valid {
				return false
			}
		}
		if raw, ok := peer["reserved"]; ok {
			parts := arr(raw)
			if len(parts) != 3 {
				return false
			}
			for _, v := range parts {
				if _, valid := wireInt(v, 0, 255); !valid {
					return false
				}
			}
		}
	}
	if !wireEndpoint(node) {
		return false
	}
	// Avoid a literal resolver which can never be routed through this peer.
	if raw, ok := node["infin_dns"]; ok {
		resolver, err := netip.ParseAddr(raw.(string))
		if err != nil || resolver.Zone() != "" || resolver.IsUnspecified() || resolver.IsMulticast() {
			return false
		}
		for _, value := range peers {
			ranges := asMap(value)["allowed_ips"]
			if s, ok := ranges.(string); ok {
				ranges = []any{s}
			}
			for _, prefix := range arr(ranges) {
				if p, err := netip.ParsePrefix(prefix.(string)); err == nil && p.Contains(resolver) {
					return true
				}
			}
		}
		return false
	}
	return true
}

// The app uses a single ordered list for edge indices. Split only after
// checking every index, group and rule. Both core namespaces use the same
// opaque tag, including for the live measurement manager.
func splitAppleEndpoints(config map[string]any) bool {
	rows := arr(config["outbounds"])
	var endpoints, ordinary []any
	for _, row := range rows {
		if asMap(row)["type"] == "wireguard" {
			endpoints = append(endpoints, row)
		} else {
			ordinary = append(ordinary, row)
		}
	}
	if len(endpoints) == 0 {
		return false
	}
	config["outbounds"] = ordinary
	config["endpoints"] = endpoints
	addTunnelDNS(config)
	return true
}

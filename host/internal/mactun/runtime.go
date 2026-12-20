package mactun

import (
	"net/netip"
	"strings"
)

func RouteUses(output, name string) bool {
	if !ValidName(name) {
		return false
	}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "interface:" {
			return fields[1] == name
		}
	}
	return false
}

func HasGateway(output, gateway string) bool {
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "gateway:" {
			return f[1] == gateway
		}
	}
	return false
}

func PhysicalRoute(output, iface string) bool {
	if !Ethernet(iface) || strings.Contains(output, "REJECT") || strings.Contains(output, "BLACKHOLE") {
		return false
	}
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "interface:" {
			return f[1] == iface
		}
	}
	return false
}

// Apply only to the two generated desktop inbounds and only to a runtime
// copy. Never edit the profile, enable DNS capture or touch mixed clients.
func ConfigureRuntime(config map[string]any) {
	rows, _ := config["inbounds"].([]any)
	route, _ := config["route"].(map[string]any)
	if route == nil {
		return
	}
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		tag, _ := row["tag"].(string)
		if row["type"] != "tun" || (tag != "infin-tun-web" && tag != "tun-in") || row["auto_route"] != true {
			continue
		}
		if row["stack"] == "system" {
			row["stack"] = "gvisor"
		}
		if route["default_interface"] == nil {
			route["auto_detect_interface"] = true
		}
		addProbe(config, route, row, tag)
		if row["dns_mode"] != "hijack" {
			continue
		}
		rules, _ := route["rules"].([]any)
		// sing-tun has no system DNS setup on an inherited macOS descriptor.
		// Handle port 53 on this interface only, including real resolver IPs.
		for _, r := range rules {
			rule, _ := r.(map[string]any)
			if rule["action"] == "hijack-dns" {
				return
			}
		}
		route["rules"] = append([]any{map[string]any{"inbound": []any{tag}, "port": []any{53}, "action": "hijack-dns"}}, rules...)
	}
}

// XNU's rt_primary_default inspects the destination, not the prefix length.
// A zero-start /1 can steal the primary scope even with the old /0 present.
// As in Darwin sing-tun, cover [1,256) in the first byte, with the local
// point-to-point address as the gateway. Keep the zero block untouched.
const (
	IPv4Peer = "172.19.0.1"
	IPv6Peer = "fdfe:dcba:9876::1"
)

func RoutePrefixes(dual bool) []netip.Prefix {
	out := make([]netip.Prefix, 0, 16)
	for _, v6 := range []bool{false, true} {
		if v6 && !dual {
			break
		}
		for bit := 0; bit < 8; bit++ {
			start := byte(1 << bit)
			addr := netip.AddrFrom4([4]byte{start})
			if v6 {
				addr = netip.AddrFrom16([16]byte{start})
			}
			out = append(out, netip.PrefixFrom(addr, 8-bit))
		}
	}
	return out
}

type SplitRoutes struct{ IPv4, IPv6 byte }

func (r *SplitRoutes) Record(prefix netip.Prefix, gateway netip.Addr) {
	if prefix.Bits() < 1 || prefix.Bits() > 8 || prefix != prefix.Masked() {
		return
	}
	segment := byte(1 << (8 - prefix.Bits()))
	if prefix.Addr().Is4() && prefix.Addr().As4() == [4]byte{segment} && gateway.String() == IPv4Peer {
		r.IPv4 |= segment
	} else if prefix.Addr().Is6() && prefix.Addr().As16() == [16]byte{segment} && gateway.String() == IPv6Peer {
		r.IPv6 |= segment
	}
}

func (r SplitRoutes) Ready(dual bool) bool {
	return r.IPv4 == 0xff && (!dual || r.IPv6 == 0xff)
}

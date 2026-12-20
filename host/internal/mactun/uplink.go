package mactun

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Only accept a physical Ethernet/Wi-Fi default. An existing VPN, bridge or
// point-to-point route is not evidence that some other interface is safe.
func Ethernet(name string) bool {
	if !strings.HasPrefix(name, "en") {
		return false
	}
	n, e := strconv.ParseUint(name[2:], 10, 32)
	return e == nil && name == "en"+strconv.FormatUint(n, 10)
}

func DefaultLink(out string) string {
	var name string
	var gateway netip.Addr
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		switch fields[0] {
		case "interface:":
			name = fields[1]
		case "gateway:":
			gateway, _ = netip.ParseAddr(fields[1])
		}
	}
	if !Ethernet(name) || !gateway.Is4() || !gateway.IsGlobalUnicast() && !gateway.IsLinkLocalUnicast() {
		return ""
	}
	return name
}

// Use the physical interface's own unicast resolvers for the built-in system
// preset. Ignore the supplemental utun resolver and all private DNS zones.
// An encrypted resolver, loopback stub or unfamiliar primary takes precedence.
func LinkResolvers(output, name string) []string {
	if !Ethernet(name) {
		return nil
	}
	var active, scoped, primary, skip, onLink, hasIf, ownDNS bool
	var ips []string
	finish := func() []string {
		if !skip && active && ((primary && !hasIf && !scoped) || onLink) && len(ips) > 0 {
			return ips
		}
		return nil
	}
	for _, line := range strings.Split(output+"\nresolver #end", "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "resolver #") || strings.HasPrefix(line, "DNS configuration (") {
			if resolved := finish(); len(resolved) > 0 {
				return resolved
			}
			if active && primary && !scoped && !ownDNS {
				// A scoped Wi-Fi DNS server must not supersede an unrelated
				// VPN, local stub or managed primary resolver.
				return nil
			}
			if strings.HasPrefix(line, "DNS configuration (") {
				scoped = strings.Contains(line, "for scoped queries")
				if !scoped {
					break
				}
				active = false
				continue
			}
			active = true
			primary = line == "resolver #1"
			skip = !primary && !scoped
			onLink = false
			hasIf = false
			ownDNS = false
			ips = nil
			continue
		}
		if !active {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case k == "if_index":
			hasIf = true
			onLink = strings.HasSuffix(v, "("+name+")")
		case k == "domain", k == "options", k == "port" && v != "53", k == "flags" && strings.Contains(v, "Supplemental"):
			skip = true
		case strings.HasPrefix(k, "nameserver["):
			ip, err := netip.ParseAddr(v)
			if err != nil || ip.IsLoopback() || ip.IsUnspecified() {
				return nil
			}
			if ip.String() == Gateway {
				ownDNS = true
				continue
			}
			if ip.Is4() && ip.IsGlobalUnicast() && len(ips) < 4 && !slices.Contains(ips, ip.String()) {
				ips = append(ips, ip.String())
			}
		}
	}
	return nil
}

type Uplink struct {
	Name      string
	Source    netip.Addr
	Resolvers []string
}

func (u Uplink) Valid() bool {
	return Ethernet(u.Name) && u.Source.Is4() && u.Source.IsGlobalUnicast() && !netip.MustParsePrefix("172.19.0.0/30").Contains(u.Source)
}

// Work on the ephemeral sing-box configuration. In particular, never bind
// the local Smart dispatcher, an explicit user binding or a chain's second hop.
func (u Uplink) Apply(config map[string]any) (count int, physicalDNS bool) {
	route, _ := config["route"].(map[string]any)
	if !u.Valid() || desktopTun(config) == nil || route == nil || route["default_interface"] != nil || route["default_network_strategy"] != nil {
		return
	}
	outs, _ := config["outbounds"].([]any)
	for _, v := range outs {
		out, _ := v.(map[string]any)
		if out == nil || hasExplicitPath(out) {
			continue
		}
		switch out["type"] {
		case "direct":
			if out["tag"] != "DIRECT" {
				continue
			}
			// Leave source address choice to the OS for local/LAN destinations.
			out["bind_interface"] = u.Name
		case "hysteria2", "tuic", "trojan", "vmess", "vless", "shadowsocks", "ssh", "snell", "anytls", "socks", "http":
			host, _ := out["server"].(string)
			if host == "" || strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
				continue
			}
			if ip, err := netip.ParseAddr(host); err == nil && (!ip.IsGlobalUnicast() || ip == u.Source) {
				continue
			}
			out["bind_interface"] = u.Name
			count++
		}
	}
	if !CaptureDNS(config) || len(u.Resolvers) == 0 || route["default_domain_resolver"] != "system" {
		return
	}
	dns, _ := config["dns"].(map[string]any)
	servers, _ := dns["servers"].([]any)
	if dns["final"] != "system" || len(servers) == 0 {
		return
	}
	system := false
	for _, s := range servers {
		row, _ := s.(map[string]any)
		tag, _ := row["tag"].(string)
		if strings.HasPrefix(tag, "infin-uplink-") {
			return
		}
		if tag == "system" && row["type"] == "local" && len(row) == 2 {
			system = true
		}
	}
	if !system {
		return
	}
	var tags []any
	for _, address := range u.Resolvers {
		ip, e := netip.ParseAddr(address)
		if e != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip == u.Source || address == Gateway {
			continue
		}
		tag := "infin-uplink-" + strconv.Itoa(len(tags))
		servers = append(servers, map[string]any{"tag": tag, "type": "udp", "server": address, "bind_interface": u.Name})
		tags = append(tags, tag)
	}
	if len(tags) == 0 {
		return
	}
	final := tags[0].(string)
	if len(tags) > 1 {
		final = "infin-uplink-dns"
		servers = append(servers, map[string]any{"tag": final, "type": "infin-profile", "servers": tags})
	}
	// Retain the system server for explicit split-DNS rules and keep user
	// overrides before the default. Never use a newly published utun for bootstrap.
	dns["servers"] = servers
	dns["final"] = final
	route["default_domain_resolver"] = final
	return count, true
}

func hasExplicitPath(row map[string]any) bool {
	for _, k := range []string{"bind_interface", "inet4_bind_address", "inet6_bind_address", "detour", "network_strategy", "network_type", "fallback_network_type", "routing_mark", "netns", "protect_path", "plugin", "bind_address_no_port"} {
		if row[k] != nil {
			return true
		}
	}
	return false
}

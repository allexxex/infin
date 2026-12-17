package tunnel

import (
	"encoding/hex"
	"net/netip"
	"sort"
	"strings"
)

// A comparable snapshot avoids treating gateway reordering as a handoff.
// The Swift monitor supplies hex-encoded IPv4/IPv6 bytes, not resolver names.
type applePath struct {
	name     string
	index    int32
	kind     string
	gateways string
}

func networkPath(name string, index int32, kind, gatewayBytes string) applePath {
	if name == "" || index < 1 || strings.HasPrefix(name, "utun") || strings.HasPrefix(name, "lo0") {
		return applePath{index: -1, kind: "other"}
	}
	switch kind {
	case "ethernet", "wifi", "cellular":
	case "unconfirmed":
		return applePath{name: name, index: index, kind: kind}
	default:
		kind = "other"
	}
	p := applePath{name: name, index: index, kind: kind}
	if len(gatewayBytes) > 16*33 {
		return p
	}
	entries := strings.Split(gatewayBytes, ",")
	if len(entries) > 16 {
		return p
	}
	var values []string
	seen := map[netip.Addr]bool{}
	for _, item := range entries {
		if len(item) != 8 && len(item) != 32 {
			continue
		}
		data, err := hex.DecodeString(item)
		if err != nil {
			continue
		}
		ip, ok := netip.AddrFromSlice(data)
		ip = ip.Unmap()
		if !ok || (!ip.IsGlobalUnicast() && !ip.IsLinkLocalUnicast()) || seen[ip] {
			continue
		}
		if ip.Is4() && (ip.As4()[0] == 0 || ip.As4()[0] >= 224) {
			continue
		}
		seen[ip] = true
		values = append(values, ip.String())
	}
	sort.Strings(values)
	p.gateways = strings.Join(values, ",")
	return p
}

func (p applePath) matches(name string, index int32) bool {
	return index > 0 && p.name == name && p.index == index && p.kind != "unconfirmed"
}

func (p applePath) details(name string, index int32) (string, []string) {
	if !p.matches(name, index) {
		return "other", nil
	}
	if p.gateways == "" {
		return p.kind, nil
	}
	return p.kind, strings.Split(p.gateways, ",")
}

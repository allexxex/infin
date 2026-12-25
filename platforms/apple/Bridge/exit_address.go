// Generated from host/fetch.go by sync.cjs
package tunnel

import (
	"net/netip"
	"strings"
)

var excludedRanges = func() []netip.Prefix {
	var p []netip.Prefix
	for _, s := range strings.Fields(`
 0.0.0.0/8 100.64.0.0/10 192.0.0.0/24 192.0.2.0/24 192.31.196.0/24
 192.52.193.0/24 192.88.99.0/24 192.175.48.0/24 198.18.0.0/15
 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 168.63.129.16/32
 2001::/23 2001:db8::/32 2002::/16 2620:4f:8000::/48 3fff::/20`) {
		p = append(p, netip.MustParsePrefix(s))
	}
	return p
}()

func publicIP(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return false
	}
	if ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return false
	}
	for _, p := range excludedRanges {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

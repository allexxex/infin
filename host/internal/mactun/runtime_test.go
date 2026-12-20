package mactun

import (
	"net/netip"
	"reflect"
	"testing"
)

func TestRuntimeScope(t *testing.T) {
	for _, tag := range []string{"tun-in", "infin-tun-web"} {
		row := input(false)
		row["tag"] = tag
		sniff := map[string]any{"action": "sniff"}
		route := map[string]any{"rules": []any{sniff}}
		config := map[string]any{"inbounds": []any{row}, "route": route}
		ConfigureRuntime(config)
		if row["stack"] != "gvisor" || route["auto_detect_interface"] != true || !reflect.DeepEqual(route["rules"], []any{sniff}) {
			t.Fatal("wrong desktop runtime", config)
		}
		row["dns_mode"] = "hijack"
		ConfigureRuntime(config)
		ConfigureRuntime(config)
		want := []any{map[string]any{"action": "hijack-dns", "inbound": []any{tag}, "port": []any{53}}, sniff}
		if !reflect.DeepEqual(route["rules"], want) {
			t.Fatal("wrong capture scope or order", route)
		}
	}
	for k, v := range map[string]any{"tag": "custom", "type": "mixed", "auto_route": false} {
		row := input(false)
		row[k] = v
		route := map[string]any{}
		ConfigureRuntime(map[string]any{"inbounds": []any{row}, "route": route})
		if len(route) != 0 || row["stack"] != "system" {
			t.Fatal("modified unrelated inbound", k)
		}
	}
	row := input(true)
	route := map[string]any{"default_interface": "en0"}
	ConfigureRuntime(map[string]any{"inbounds": []any{row}, "route": route})
	if len(route) != 1 || route["default_interface"] != "en0" {
		t.Fatal("overrode interface binding")
	}
}

func TestSplitRouteScope(t *testing.T) {
	out := "   route to: 203.0.113.1\n  interface: utun12\n      flags: <UP>\n"
	if !RouteUses(out, "utun12") || RouteUses(out, "utun1") || RouteUses("interface: en0", "en0") || RouteUses("gateway: utun12", "utun12") {
		t.Fatal("route must match exact allocated interface")
	}
	if !PhysicalRoute("interface: en0\nflags: <UP,GATEWAY>", "en0") || PhysicalRoute("interface: utun4", "en0") || PhysicalRoute("interface: en0\nflags: <UP,REJECT>", "en0") {
		t.Fatal("wrong physical route")
	}
	for _, dual := range []bool{false, true} {
		plan := RoutePrefixes(dual)
		if len(plan) != 8 && !dual || len(plan) != 16 && dual {
			t.Fatal("missing route")
		}
		for omit := -1; omit < len(plan); omit++ {
			var seen SplitRoutes
			for i, p := range plan {
				if i == omit {
					continue
				}
				if p.Addr().IsUnspecified() {
					t.Fatal("may hijack primary interface")
				}
				gw := IPv4Peer
				if p.Addr().Is6() {
					gw = IPv6Peer
				}
				seen.Record(p, netip.MustParseAddr(gw))
			}
			if seen.Ready(dual) != (omit < 0) {
				t.Fatal("unexpected route verdict", seen, omit)
			}
		}
		for i := 0; i < 256; i++ {
			n4, n6 := 0, 0
			for _, p := range plan {
				if p.Contains(netip.AddrFrom4([4]byte{byte(i), 2, 3, 4})) {
					n4++
				}
				if p.Contains(netip.AddrFrom16([16]byte{byte(i), 2, 3, 4})) {
					n6++
				}
			}
			if n4 > 1 || n6 > 1 || (n4 == 1) != (i != 0) || (n6 == 1) != (dual && i != 0) {
				t.Fatal(i, n4, n6)
			}
		}
	}
	var bad SplitRoutes
	for _, p := range []string{"0.0.0.0/1", "0.0.0.0/0", "::/1", "::/0", "64.0.0.0/3", "1.0.0.0/16"} {
		bad.Record(netip.MustParsePrefix(p), netip.MustParseAddr(IPv4Peer))
	}
	bad.Record(netip.MustParsePrefix("64.0.0.0/2"), netip.MustParseAddr("192.0.2.1"))
	if bad != (SplitRoutes{}) {
		t.Fatal("accepted a conflicting route", bad)
	}
}

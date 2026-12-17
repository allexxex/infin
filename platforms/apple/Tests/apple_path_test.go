package tunnel

import (
	"strings"
	"testing"
)

func TestNetworkPath(t *testing.T) {
	const ipv4 = "c0000201"
	const ipv6 = "fe800000000000000000000000000001"
	ethernet := networkPath("en0", 5, "ethernet", ipv4+","+ipv6)
	if kind, gateways := ethernet.details("en0", 5); kind != "ethernet" || strings.Join(gateways, ",") != "192.0.2.1,fe80::1" {
		t.Fatal("wired link or gateways lost")
	}
	if ethernet != networkPath("en0", 5, "ethernet", ipv6+","+ipv4+","+ipv4) {
		t.Fatal("order triggered a false handoff")
	}
	for _, p := range []applePath{
		networkPath("en0", 5, "wifi", ipv4+","+ipv6),
		networkPath("en0", 5, "ethernet", "c0000202"),
		networkPath("", -1, "ethernet", ipv4),
	} {
		if p == ethernet {
			t.Fatal("network change missing")
		}
	}
	if kind, entries := ethernet.details("en1", 5); kind != "other" || len(entries) != 0 {
		t.Fatal("unrelated gateway")
	}
	if kind, entries := ethernet.details("en0", 7); kind != "other" || len(entries) != 0 {
		t.Fatal("reused name")
	}
	if kind, entries := networkPath("pdp_ip0", 7, "cellular", "00000000,7f000001,ff00000c,e000000c,hostname,fe80::1").details("pdp_ip0", 7); kind != "cellular" || len(entries) != 0 {
		t.Fatal("invalid gateway accepted")
	}
	if _, entries := networkPath("", -1, "ethernet", ipv4).details("", -1); len(entries) != 0 {
		t.Fatal("offline interface retained gateway")
	}
	for _, input := range [][2]string{{"utun8", "other"}, {"lo0", "other"}, {"en0", "unconfirmed"}} {
		link := networkPath(input[0], 5, input[1], ipv4)
		if link.matches(input[0], 5) || link.gateways != "" {
			t.Fatal("uncertain, loopback or virtual path has network information")
		}
	}
}

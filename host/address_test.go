//go:build !infin_router

package main

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

func TestAddressInfo(t *testing.T) {
	s := newServer("127.0.0.1:39991", &console{})
	for _, tc := range []struct{ ip, asn, cc string }{
		{"1.1.1.1", "AS13335", "US"}, {"8.8.8.8", "AS15169", "US"},
		{"::ffff:8.8.8.8", "AS15169", "US"},
		{"2606:4700:4700::1111", "AS13335", "US"},
		{"10.12.13.15", "", ""}, {"::1", "", ""}, {"198.18.2.3", "", ""}, {"2001:db8::1", "", ""},
	} {
		r := s.expect(t, 200, "POST", "/api/address-info", fmt.Sprintf(`{"ip":%q}`, tc.ip))
		if r["asn"] != tc.asn || r["region"] != tc.cc {
			t.Errorf("%s: %v", tc.ip, r)
		}
	}
	for _, bad := range []string{"a.test", "::1%en0", "user@example.org", "127.0.0.1:9090", "https://example.invalid/token", ""} {
		s.expect(t, 400, "POST", "/api/address-info", fmt.Sprintf(`{"ip":%q}`, bad))
	}
	ip := netip.MustParseAddr("1.1.1.1")
	if n := testing.AllocsPerRun(250, func() { infinAddressValue(ip, true); infinAddressValue(ip, false) }); n != 0 {
		t.Errorf("table lookup allocated %g", n)
	}
}

// Targets below are addresses inside synthetic SOCKS requests only. Both
// exits are loopback fixtures and neither forwards data beyond the test.
func TestAddressPolicy(t *testing.T) {
	c, makeDoc := traceCore(t, false)
	dnsPort := fixtureDNS(t, 23)
	apply := func(spec string) {
		doc := makeDoc("Smart A")
		doc.Config["route"] = map[string]any{"final": "Smart B"}
		raw := fmt.Sprintf(`{"servers":[{"tag":"fixture","type":"udp","server":"127.0.0.1","server_port":%d}],"final":"fixture"}`, dnsPort)
		var dns map[string]any
		if err := json.Unmarshal([]byte(raw), &dns); err != nil {
			t.Fatal(err)
		}
		doc.Config["dns"] = dns
		var rows []any
		if err := json.Unmarshal([]byte(spec), &rows); err != nil {
			t.Fatal(err)
		}
		asMap(doc.Config["route"])["rules"] = rows
		if err := c.apply(t.Context(), doc, true); err != nil {
			t.Fatal(err)
		}
	}
	check := func(host, want string) {
		t.Helper()
		conn, err := traceClient(c.current(), host)
		if err != nil {
			t.Fatal(host, err)
		}
		defer conn.Close()
		if actual := traceRead(t, conn, 1); actual != want {
			t.Errorf("got %s for %s, want %s", actual, host, want)
		}
	}
	apply(`[{"infin_asn":["AS13335","AS65535"],"action":"route","outbound":"Smart A"}]`)
	check("1.1.1.1", "A")
	check("8.8.8.8", "B")
	check("[2606:4700:4700::1111]", "A")
	apply(`[{"type":"logical","mode":"and","rules":[{"infin_asn":["15169"]},{"infin_geoip":["US"]}],"action":"route","outbound":"Smart A"}]`)
	check("8.8.8.8", "A")
	check("1.1.1.1", "B")
	for _, key := range []string{"infin_geoip", "infin_asn"} {
		condition := strings.ReplaceAll(`{"type":"logical","mode":"or","rules":[{"RULE":["UNKNOWN"]},{"domain":["other.test"]}],"action":"route","outbound":"Smart A"}`, "RULE", key)
		apply("[" + condition + "]")
		check("unresolved.test", "B")
		check("10.0.0.3", "A")
		check("8.8.8.8", "B")
		apply(`[{"action":"resolve"},` + condition + "]")
		check("resolved.test", "A")
	}
}

//go:build windows && !infin_router

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"strings"
	"testing"
)

// Opt in explicitly: this negative control sends a random public DNS name to
// the actual Windows resolver. The test core never configures a system proxy
// or TUN, so its own leases must not be mistaken for system protection.
func TestDNSLeakWindowsSystemNegative(t *testing.T) {
	if os.Getenv("INFIN_TEST_SYSTEM_DNS_LEAK") != "1" {
		t.Skip("requires INFIN_TEST_SYSTEM_DNS_LEAK=1 for a public Windows DNS lookup")
	}
	c, makeDoc := traceCore(t, false)
	doc := makeDoc("Smart A")
	var dns map[string]any
	if err := json.Unmarshal([]byte(`{
		"servers":[
			{"type":"hosts","tag":"static","predefined":{"home.example":["192.0.2.25"]}},
			{"type":"fakeip","tag":"virtual","inet4_range":"198.18.0.0/15","inet6_range":"2001:2::/48"}
		],
		"rules":[{"query_type":["A","AAAA"],"action":"route","server":"virtual"}],
		"final":"static"
	}`), &dns); err != nil {
		t.Fatal(err)
	}
	doc.Config["dns"] = dns
	if err := c.apply(t.Context(), doc, true); err != nil {
		t.Fatal(err)
	}
	p := c.current()
	if p == nil || p.tun || p.systemProxy || p.mixedPort == 0 {
		t.Fatal("expected an isolated mixed listener")
	}
	resolver := dnsCheckResolver("leak")
	windowsLookup := resolver.system
	resolver.system = func(ctx context.Context, family, name string) ([]netip.Addr, error) {
		if !strings.HasPrefix(name, "infin-") || !strings.HasSuffix(name, ".example.org.") || strings.Count(name, ".") != 3 {
			t.Error("unexpected system DNS target")
			return nil, errors.New("probe out of scope")
		}
		return windowsLookup(ctx, family, name)
	}
	report, err := diagnosticLookup(t.Context(), dnsCheck{Kind: "leak", Name: "example.org"}, resolver, c)
	if err != nil {
		t.Fatal(err)
	}
	if report["tun"] != false {
		t.Fatal("reported TUN protection for a mixed-only runtime")
	}
	mismatch := false
	for _, check := range report["checks"].([2]result) {
		t.Logf("%s: resolver=%s, restored=%v, system=%s, state=%s", check["type"], check["resolver"], check["restored"], check["system"], check["state"])
		if check["resolver"] != "virtual" || check["restored"] != true {
			t.Fatal("expected an actual, reversible core lease")
		}
		switch check["state"] {
		case "mismatch":
			mismatch = true
		case "inconclusive":
			// One address family may be unavailable on this network.
		default:
			t.Fatalf("unexpected unprotected system result: %v", check)
		}
	}
	if !mismatch {
		t.Fatal("neither address family confirmed the negative control")
	}
}

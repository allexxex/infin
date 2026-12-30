//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDNSLeakCompare(t *testing.T) {
	lease := netip.MustParseAddr("198.18.1.1")
	for _, tc := range []struct {
		ips   []netip.Addr
		err   error
		state string
	}{
		{[]netip.Addr{lease}, nil, "match"},
		{[]netip.Addr{lease, lease.Next()}, nil, "mismatch"},
		{[]netip.Addr{netip.MustParseAddr("192.0.2.5")}, nil, "mismatch"},
		{nil, &net.DNSError{IsNotFound: true}, "mismatch"},
		{nil, context.DeadlineExceeded, "inconclusive"},
		{nil, nil, "inconclusive"},
	} {
		if got, _ := compareDNSLease(lease, tc.ips, tc.err); got != tc.state {
			t.Fatalf("got %s, want %s", got, tc.state)
		}
	}
}

func TestDNSLeakGuardAndOutcomes(t *testing.T) {
	var calls, osCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var q struct{ Name, Type string }
		if r.Method != "POST" || r.URL.Path != "/infin/dns" || r.Header.Get("Authorization") != "Bearer test" || json.NewDecoder(r.Body).Decode(&q) != nil || !strings.HasPrefix(q.Name, "infin-") {
			t.Error("unexpected diagnostic payload")
			w.WriteHeader(400)
			return
		}
		info := dnsObservation{Resolver: "virtual", Virtual: true, Restored: true, Answers: []netip.Addr{netip.MustParseAddr("198.18.2.2")}}
		if q.Type == "AAAA" {
			info.Answers[0] = netip.MustParseAddr("2001:2::a")
		}
		switch {
		case strings.HasSuffix(q.Name, ".github.com"):
			info = dnsObservation{Status: 5}
		case strings.HasSuffix(q.Name, ".google.com"):
			if q.Type == "A" {
				info.Restored = false
			} else {
				info = dnsObservation{Resolver: "smart-cn", Status: 3}
			}
		}
		_ = json.NewEncoder(w).Encode(info)
	}))
	defer srv.Close()
	p := &process{target: &target{address: strings.TrimPrefix(srv.URL, "http://"), secret: "test", tun: true}}
	c := &console{running: p, enhanced: true}
	system := subscriptionResolver{system: func(_ context.Context, family, name string) ([]netip.Addr, error) {
		osCalls.Add(1)
		if !strings.HasSuffix(name, ".example.org.") {
			t.Error("unexpected public query")
		}
		if family == "ip6" {
			return []netip.Addr{netip.MustParseAddr("2001:2::b")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("198.18.2.2")}, nil
	}}
	for _, bad := range []dnsCheck{{Kind: "leak", Name: "private.example.org"}, {Kind: "leak", Name: "https://example.org"}, {Kind: "leak", SubscriptionDoH: true}, {Kind: "leak", Type: "A"}} {
		if _, e := diagnosticLookup(t.Context(), bad, system, c); e == nil {
			t.Fatal("unsafe probe allowed")
		}
	}
	if calls.Load() != 0 || osCalls.Load() != 0 {
		t.Fatal("invalid request performed a lookup")
	}
	var previous string
	for _, tc := range []struct{ suffix, v4, v6 string }{
		{"", "match", "mismatch"}, {"example.org", "match", "mismatch"}, {"google.com", "not-restored", "not-virtual"}, {"github.com", "blocked", "blocked"},
	} {
		r, e := diagnosticLookup(t.Context(), dnsCheck{Kind: "leak", Name: tc.suffix}, system, c)
		if e != nil {
			t.Fatal(e)
		}
		rows := r["checks"].([2]result)
		if r["name"] == previous || rows[0]["state"] != tc.v4 || rows[1]["state"] != tc.v6 || r["tun"] != true {
			t.Fatalf("unexpected result: %v", r)
		}
		previous = r["name"].(string)
	}
	if calls.Load() != 8 || osCalls.Load() != 4 {
		t.Fatal("extra requests or skipped checks")
	}
	system.system = func(context.Context, string, string) ([]netip.Addr, error) { p.hot.revision.Add(1); return nil, nil }
	if _, e := diagnosticLookup(t.Context(), dnsCheck{Kind: "leak"}, system, c); !errors.Is(e, errCoreChanged) {
		t.Fatalf("stale result: %v", e)
	}
}

func TestDNSLeakLiveCore(t *testing.T) {
	c, makeDoc := traceCore(t, false)
	doc := makeDoc("Smart A")
	var dns map[string]any
	if e := json.Unmarshal([]byte(`{"servers":[{"tag":"static","type":"hosts","predefined":{"home.example":["192.0.2.25"]}},{"tag":"virtual","type":"fakeip","inet4_range":"198.18.0.0/15","inet6_range":"2001:2::/48"}],"rules":[{"query_type":["A","AAAA"],"action":"route","server":"virtual"}],"final":"static"}`), &dns); e != nil {
		t.Fatal(e)
	}
	doc.Config["dns"] = dns
	if e := c.apply(t.Context(), doc, true); e != nil {
		t.Fatal(e)
	}
	// Simulate an intercepted system resolver without touching real adapters.
	p := c.current()
	d := subscriptionResolver{system: func(ctx context.Context, family, name string) ([]netip.Addr, error) {
		kind := "A"
		if family == "ip6" {
			kind = "AAAA"
		}
		probe, e := p.observeDNS(ctx, strings.TrimSuffix(name, "."), kind)
		return probe.Answers, e
	}}
	r, e := diagnosticLookup(t.Context(), dnsCheck{Kind: "leak"}, d, c)
	if e != nil {
		t.Fatal(e)
	}
	if r["tun"] != false {
		t.Fatal("incorrect TUN claim")
	}
	for _, row := range r["checks"].([2]result) {
		if row["state"] != "match" || row["restored"] != true {
			t.Fatalf("missing mapping: %v", row)
		}
	}
}

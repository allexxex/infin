//go:build !infin_router

package main

import (
	"net"
	"os"
	"strconv"
	"testing"
)

// Exercise the instrumented core and the host relay together. All SOCKS peers
// are loopback echo fixtures: they never connect to the requested destination.
func TestFlowDNSLiveAndHistory(t *testing.T) {
	if os.Getenv("INFIN_TEST_FLOW_DNS") != "1" {
		t.Skip("set INFIN_TEST_FLOW_DNS=1 with the per-flow DNS core")
	}
	core, makeDoc := traceCore(t, false)
	doc := makeDoc("Smart A")
	doc.Plans[1].IncludeExitCountries = exitCountries{"SG"}
	doc.Config["dns"] = map[string]any{
		"servers": []any{
			map[string]any{"type": "hosts", "tag": "static", "predefined": map[string]any{
				"exit.invalid": []string{"9.9.9.9"},
				"rule.invalid": []string{"192.0.2.2"},
			}},
			map[string]any{"type": "fakeip", "tag": "virtual", "inet4_range": "198.18.0.0/15", "inet6_range": "2001:2::/48"},
		},
		"rules": []any{map[string]any{"domain": []string{"virtual.invalid"}, "query_type": []string{"A", "AAAA"}, "action": "route", "server": "virtual"}},
		"final": "static",
	}
	doc.Config["route"] = map[string]any{
		"infin_smart_dns": true,
		"rules": []any{
			map[string]any{"domain": []string{"exit.invalid"}, "action": "route", "outbound": "Smart B"},
			map[string]any{"domain": []string{"proxy.invalid"}, "action": "route", "outbound": "A"},
			map[string]any{"domain": []string{"rule.invalid"}, "action": "resolve", "server": "static", "strategy": "ipv4_only"},
		},
		"final": "Smart A",
	}
	if err := core.apply(t.Context(), doc, true); err != nil {
		t.Fatal(err, core.logLines())
	}
	p := core.current()
	// Allow the initial local health checks to finish before supplying a
	// deterministic exit location. Only the IPv4 family may be used.
	guard := p.pool.engines[1].exit
	waitExit(t, func() bool {
		guard.book.mu.Lock()
		defer guard.book.mu.Unlock()
		f := guard.paths["B"].family
		return !f[0].checked.IsZero() && !f[1].checked.IsZero()
	})
	sampleExit(guard, "B", "SG", "")
	lease, err := p.observeDNS(t.Context(), "virtual.invalid", "A")
	if err != nil || !lease.Restored || !lease.Virtual || len(lease.Answers) != 1 {
		t.Fatalf("virtual lease: %v %v", lease, err)
	}
	type sample struct {
		target, mode, decision, ruleResolver string
		virtual                              bool
	}
	expected := map[string]sample{}
	ids := map[string]string{}
	var clients []net.Conn
	for _, tc := range []sample{
		{"domain.invalid", "relay", "node", "", false},
		{lease.Answers[0].String(), "relay", "node", "", true},
		{"exit.invalid", "relay", "exit", "", false},
		{"proxy.invalid", "node", "", "", false},
		{"203.0.113.7", "ip", "ip", "", false},
		{"rule.invalid", "relay", "node", "static", false},
	} {
		c, err := traceClient(p, tc.target)
		if err != nil {
			t.Fatalf("%s: %v", tc.target, err)
		}
		t.Cleanup(func() { c.Close() })
		clients = append(clients, c)
		expected[strconv.Itoa(c.LocalAddr().(*net.TCPAddr).Port)] = tc
		traceRead(t, c, 1)
	}
	for _, closed := range []bool{false, true} {
		if closed {
			for _, c := range clients {
				c.Close()
			}
			// Revoke the pinned exit as well, so an outstanding half-close
			// cannot keep its echo stream open. History must keep the original
			// DNS handoff even after the exit is no longer eligible.
			sampleExit(guard, "B", "", "")
		}
		var rows []any
		waitExit(t, func() bool {
			resp, err := p.connections(t.Context(), closed)
			if err != nil {
				t.Fatal(err)
			}
			rows = arr(resp["connections"])
			return len(rows) == len(expected)
		})
		seen := map[string]bool{}
		for _, raw := range rows {
			row := asMap(raw)
			port, _ := asMap(row["metadata"])["sourcePort"].(string)
			tc, known := expected[port]
			id, _ := row["id"].(string)
			if !known || seen[port] || id == "" || (closed && ids[port] != id) {
				t.Fatalf("unexpected flow identity %q %q", port, id)
			}
			ids[port], seen[port] = id, true
			path := asMap(asMap(row["timeline"])["dnsPath"])
			rule, _ := path["ruleResolver"].(string)
			virtual, _ := path["virtual"].(bool)
			decision, _ := row["decision"].(flowEvidence)
			t.Logf("closed=%t target=%s mode=%s decision=%q rule=%q virtual=%t", closed, tc.target, path["mode"], decision.DNSMode, rule, virtual)
			if path["mode"] != tc.mode || virtual != tc.virtual || rule != tc.ruleResolver || decision.DNSMode != tc.decision {
				t.Errorf("closed=%t target=%s got path=%v, decision=%q; want %+v", closed, tc.target, path, decision.DNSMode, tc)
			}
		}
	}
}

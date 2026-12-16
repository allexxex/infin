package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

func scoreFixture() *engine {
	return newEngine(GroupPlan{Type: "smart", Outbounds: []string{"A", "B"}})
}

func TestPriorityRules(t *testing.T) {
	for _, bad := range []string{"A", ":1", "A:", "A:0", "A:-1", "A:NaN", "A:Inf", "A:1e3", "A:1;", "A:2;;B:3", "[:1", "A:.", "A:0.00", "A:" + strings.Repeat("9", 400), strings.Repeat("A:1;", 32) + "A:1", strings.Repeat("é", 2048) + ":1"} {
		if validatePriority(bad) == nil {
			t.Fatalf("accepted invalid weight %.40q", bad)
		}
	}
	for _, good := range []string{"", "  ", strings.Repeat("A:1;", 31) + "B:1", " (?i:HK):.5 ; 广州 : 1.25 "} {
		if err := validatePriority(good); err != nil {
			t.Fatalf("%s: %v", good, err)
		}
	}
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"basic", "香港:01", "backup"}, Priority: "香港:01:.8;香港:1.4;backup:3"})
	if e.priority["香港:01"] != .8 || e.priority["basic"] != 1 || e.priority["backup"] != 3 {
		t.Fatal(e.priority)
	}
	if first := e.order("tcp", "first")[0]; first != "香港:01" {
		t.Fatal(first)
	}
	e.record("tcp", "first", "香港:01", 0, false)
	if first := e.order("tcp", "first")[0]; first != "basic" {
		t.Fatal(first)
	}
	// One site-specific TCP failure must not poison unrelated UDP destinations.
	if first := e.order("udp", "another")[0]; first != "香港:01" {
		t.Fatal(first)
	}
	e.record("udp", "another", "香港:01", time.Millisecond, true)
	if first := e.order("udp", "site")[0]; first != "香港:01" {
		t.Fatal(first)
	}
}

func TestTCPRetransmissionScoring(t *testing.T) {
	e := scoreFixture()
	e.record("tcp", "", "A", 100*time.Millisecond, true)
	e.record("tcp", "", "B", 110*time.Millisecond, true)
	e.recordLoss("A", .01)
	m := e.metric("tcp", "A")
	if score := e.score("tcp", "A", m.LossAt); math.Abs(score-150) > .5 {
		t.Fatal(score)
	}
	for _, bad := range []float64{-1, math.NaN(), math.Inf(1), 1.01} {
		e.recordLoss("A", bad)
	}
	if m.LossRatio != .01 {
		t.Fatal(m.LossRatio)
	}
	if e.order("tcp", "site")[0] != "B" || e.order("udp", "site")[0] != "A" {
		t.Fatal("wrong protocol selected", e.snapshot())
	}
	snap := e.snapshot()
	a, b := snap["members"].([]result)[0]["tcp"].(result), snap["members"].([]result)[1]["tcp"].(result)
	if _, ok := b["lossRatio"]; ok || a["lossRatio"] != .01 {
		t.Fatal(snap)
	}
	if _, err := json.Marshal(snap); err != nil {
		t.Fatal(err)
	}
	m.LossAt = time.Now().Add(-time.Hour)
	if e.order("tcp", "new")[0] != "A" {
		t.Fatal("stale observation still counted")
	}
	e.recordLoss("A", 0)
	if m.LossRatio != 0 {
		t.Fatal("recovered route penalized")
	}
}

func TestHandshakeRaceLocalDemotion(t *testing.T) {
	e := scoreFixture()
	e.order("tcp", "video")
	e.lostRace("video", "A")
	if e.sites["tcp:video"].Member != "" {
		t.Fatal("stale affinity")
	}
	if e.order("tcp", "video")[0] != "B" || e.order("tcp", "other")[0] != "A" || e.order("udp", "video")[0] != "A" {
		t.Fatal(e.snapshot())
	}
	if e.metric("tcp", "A").Bad != 0 || e.metric("tcp", "A").Streak != 0 {
		t.Fatal("late handshake counted as hard failure")
	}
	e.sites["tcp:video"].LateUntil = time.Now().Add(-time.Second)
	e.record("tcp", "", "A", 10*time.Millisecond, true)
	if e.order("tcp", "video")[0] != "A" {
		t.Fatal("demotion should expire")
	}
}

func TestTransferSwitchAndSiteAttribution(t *testing.T) {
	for _, bothSlow := range []bool{false, true} {
		e := scoreFixture()
		e.order("tcp", "site")
		e.recordTransfer("site", "A", 100*time.Millisecond)
		e.recordTransfer("site", "A", time.Second)
		if e.order("tcp", "site")[0] != "A" {
			t.Fatal("one slow response should not evict")
		}
		e.recordTransfer("site", "A", time.Second)
		if e.order("tcp", "site")[0] != "B" || e.order("udp", "site")[0] != "A" || e.order("tcp", "elsewhere")[0] != "A" {
			t.Fatal("transfer demotion must be TCP site-local", e.snapshot())
		}
		snap := e.snapshot()
		if snap["slowSites"] != 1 || snap["members"].([]result)[0]["tcp"].(result)["firstMiBMs"] != int64(1000) {
			t.Fatal(snap)
		}
		if bothSlow {
			e.recordTransfer("site", "B", 900*time.Millisecond)
			if e.order("tcp", "site")[0] != "A" || e.snapshot()["siteLimited"] != 1 || e.snapshot()["slowSites"] != 0 {
				t.Fatal("site-wide slowdown", e.snapshot())
			}
			for i := 0; i < 5; i++ {
				e.recordTransfer("site", "A", time.Second)
			}
			if e.order("tcp", "site")[0] != "A" {
				t.Fatal("site-limited exit churn")
			}
			e.recordTransfer("site", "A", 90*time.Millisecond)
			if e.snapshot()["siteLimited"] != 0 {
				t.Fatal("site did not recover")
			}
		} else {
			e.recordTransfer("site", "B", 110*time.Millisecond)
			if e.order("tcp", "site")[0] != "B" || e.snapshot()["siteLimited"] != 0 {
				t.Fatal("better alternate ignored")
			}
			e.record("tcp", "site", "B", 0, false)
			if e.order("tcp", "site")[0] != "A" {
				t.Fatal("working slow route outranked by failed route")
			}
		}
	}
}

func TestTransferBaselineAndExpiry(t *testing.T) {
	now := time.Now()
	h := new(transferHistory)
	h.observe(now.Add(-25*time.Hour), time.Millisecond)
	h.observe(now.Add(-23*time.Hour), 200*time.Millisecond)
	if got := h.observe(now, time.Second); got != 200*time.Millisecond {
		t.Fatal(got)
	}
	if got := h.observe(now.Add(2*time.Hour), 2*time.Second); got != time.Second {
		t.Fatal(got)
	}
	e := scoreFixture()
	for i := 0; i < 5; i++ {
		e.recordTransfer("site", "A", 2*time.Second)
	}
	if e.order("tcp", "site")[0] != "A" {
		t.Fatal("always-slow site demoted")
	}
	e.recordTransfer("site", "A", 100*time.Millisecond)
	e.recordTransfer("site", "A", 2*time.Second)
	e.recordTransfer("site", "A", 120*time.Millisecond)
	e.recordTransfer("site", "A", 2*time.Second)
	if e.order("tcp", "site")[0] != "A" {
		t.Fatal("non-consecutive slowdown demoted")
	}
	e.recordTransfer("site", "A", 2*time.Second)
	if e.order("tcp", "site")[0] != "B" {
		t.Fatal("expected alternate")
	}
	e.transfers["site"].avoidUntil = now.Add(-time.Minute)
	e.record("tcp", "", "A", 10*time.Millisecond, true)
	if e.order("tcp", "site")[0] != "A" {
		t.Fatal("temporary demotion did not expire")
	}
}

func TestSelectiveProbeCoverage(t *testing.T) {
	var nodes []string
	for i := 0; i < 100; i++ {
		nodes = append(nodes, fmt.Sprintf("node-%d", i))
	}
	for _, n := range []int{1, 12, 13, 100} {
		e := newEngine(GroupPlan{Type: "smart", Outbounds: nodes[:n]})
		all := map[string]bool{}
		for round := 0; round < 20; round++ {
			e.record("udp", "site", nodes[n-1], time.Millisecond, true)
			subset := e.probeNodes()
			if len(subset) != min(n, 12) || e.snapshot()["probeCount"] != len(subset) {
				t.Fatal(subset)
			}
			seen := map[string]bool{}
			for _, name := range subset {
				if seen[name] {
					t.Fatal("duplicate probe")
				}
				seen[name], all[name] = true, true
				e.record("tcp", "", name, time.Millisecond, true)
			}
			if !seen[nodes[n-1]] {
				t.Fatal("popular route skipped", subset)
			}
		}
		if len(all) != n || len(e.sites) != 0 {
			t.Fatal("starvation or probe affinity leak", len(all), n, len(e.sites))
		}
		for _, n := range nodes[:n] {
			if e.metric("tcp", n).Used != 0 {
				t.Fatal("probe made a route popular")
			}
		}
	}
	for _, mode := range []string{"fallback", "load-balance"} {
		e := newEngine(GroupPlan{Type: mode, Outbounds: nodes})
		if len(e.probeNodes()) != len(nodes) {
			t.Fatal("changed non-Smart probe behavior")
		}
	}
}

func TestSmartTelemetryConcurrent(t *testing.T) {
	e := scoreFixture()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				node := e.order("tcp", "example")[0]
				e.record("tcp", "example", node, time.Millisecond, true)
				e.recordTransfer("example", node, time.Second)
				e.recordLoss(node, .01)
				e.lostRace("example", node)
				e.probeNodes()
				e.snapshot()
			}
		}()
	}
	wg.Wait()
}

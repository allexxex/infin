package main

import (
	"strconv"
	"testing"
	"time"
)

func TestSmartAllFailedLargeGroup(t *testing.T) {
	nodes := make([]string, 33)
	for i := range nodes {
		nodes[i] = strconv.Itoa(i)
	}
	e := newEngine(GroupPlan{Type: "smart", Outbounds: nodes})
	now := time.Now()
	a := e.siteFor("tcp", "site", now, true)
	for _, node := range nodes {
		if a.AllFailedUntil.After(now) {
			t.Fatal("triggered before every member failed")
		}
		e.observe("tcp", "site", node, 0, false, now, now)
	}
	if !a.AllFailedUntil.After(now) {
		t.Fatal("missing all-failed window")
	}
	e.observe("tcp", "site", nodes[0], time.Millisecond, true, now, now)
	if !a.AllFailedUntil.IsZero() || len(a.Failed) != 0 {
		t.Fatal("success did not reset failure window")
	}
}

func TestSmartFailureCannotRefreshLatency(t *testing.T) {
	e := scoreFixture()
	now := time.Now()
	e.observe("tcp", "", "A", time.Millisecond, true, now.Add(-2*time.Hour), time.Time{})
	e.observe("tcp", "", "A", 0, false, now, now)
	r := e.siteRank("tcp", "A", now, nil, e.metric("tcp", "A"))
	if r.known || r.protocolKnown || r.score < 999 {
		t.Fatal(r)
	}
}

func TestSmartOldNetworkLossIgnored(t *testing.T) {
	e := scoreFixture()
	now := time.Now()
	e.networkChanged = now
	e.recordLossSince("A", .01, now)
	e.recordLossSince("A", .5, now.Add(-time.Second))
	if m := e.metric("tcp", "A"); m.LossRatio != .01 {
		t.Fatal(m)
	}
}

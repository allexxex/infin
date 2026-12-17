//go:build !infin_router

package main

import (
	"testing"
	"time"
)

func TestSmartTripleSetupLive(t *testing.T) {
	core, doc := traceCore(t, false)
	a, b, c := newSmartTestNode(t, 'A'), newSmartTestNode(t, 'B'), newSmartTestNode(t, 'C')
	a.delay.Store(int64(2 * time.Second))
	b.delay.Store(int64(2 * time.Second))
	d := doc("Smart A")
	d.Plans[0].Outbounds = []string{"A", "B", "C"}
	d.Plans[0].Priority = "A:0.7;B:0.9;C:1.2"
	for _, raw := range arr(d.Config["outbounds"]) {
		out := asMap(raw)
		switch out["tag"] {
		case "Smart A":
			out["outbounds"] = []any{"A", "B", "C"}
		case "A":
			out["server_port"] = float64(a.port)
		case "B":
			out["server_port"] = float64(b.port)
		}
	}
	d.Config["outbounds"] = append(arr(d.Config["outbounds"]), map[string]any{"type": "socks", "tag": "C", "server": "127.0.0.1", "server_port": float64(c.port), "version": "5"})
	if err := core.apply(t.Context(), d, true); err != nil {
		t.Fatal(err)
	}
	p := core.current()
	e := p.pool.engines[0]
	for _, n := range []string{"A", "B"} {
		e.rememberDial(n, 20*time.Millisecond)
	}
	for i := range 2 {
		before := time.Now()
		con, err := traceClient(p, "stable.example.org")
		if err != nil {
			t.Fatal(err)
		}
		con.SetDeadline(time.Now().Add(4 * time.Second))
		if got := traceRead(t, con, 1); got != "C" {
			t.Fatalf("request %d went through %s", i, got)
		}
		con.Close()
		elapsed := time.Since(before)
		t.Logf("request %d reached C in %v", i+1, elapsed)
		if elapsed >= 1800*time.Millisecond {
			t.Fatal("setup waited for stalled routes", elapsed)
		}
	}
	time.Sleep(2300 * time.Millisecond)
	if a.payloads.Load() != 0 || b.payloads.Load() != 0 || c.payloads.Load() != 2 {
		t.Fatal("duplicate payload", a.payloads.Load(), b.payloads.Load(), c.payloads.Load())
	}
	t.Logf("business payload at A/B/C: %d/%d/%d", a.payloads.Load(), b.payloads.Load(), c.payloads.Load())
}

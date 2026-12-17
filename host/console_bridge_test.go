//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// The browser API and stream speed endpoint are excluded from the router binary.
func TestTransferSampleBoundaries(t *testing.T) {
	if r, err := streamRate(bytes.NewReader(make([]byte, 4194304)), time.Now().Add(-time.Second)); err != nil || r["bps"].(int64) < 3500000 {
		t.Fatal("sample")
	}
	if _, err := streamRate(strings.NewReader("partial"), time.Now()); err == nil {
		t.Fatal("partial")
	}
}

func TestSmartSlashAndCancel(t *testing.T) {
	p := newPool()
	defer p.cancel()
	p.users["HK/A"] = "local"
	e := newEngine(GroupPlan{Type: "smart", Tag: "s", Outbounds: []string{"HK/A", "B"}})
	p.engines = []*engine{e}
	p.testCheck = func(ctx context.Context, n string) bool { return ctx.Err() == nil && n == "HK/A" }
	s := newServer("127.0.0.1:39991", &console{running: &process{target: &target{pool: p}, done: make(chan struct{})}})
	if s.expect(t, 200, "POST", "/api/delay", `{"name":"HK/A"}`)["ok"] != true {
		t.Fatal("slash")
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := p.measureNode(ctx, "HK/A"); err == nil {
		t.Fatal("measurement not cancelled")
	}
	if m := e.metric("tcp", "HK/A"); m.Good != 1 || m.Bad != 0 {
		t.Fatal("wrong samples", m)
	}
	s.expect(t, 200, "POST", "/api/smart", `{"action":"pin","group":"s","node":"B","seconds":30}`)
	if e.order("tcp", "example.com")[0] != "B" {
		t.Fatal("pin not applied")
	}
	s.expect(t, 400, "POST", "/api/smart", `{"action":"pin","group":"s","node":"B","seconds":86401}`)
	s.expect(t, 200, "POST", "/api/smart", `{"action":"reset","group":"s"}`)
}

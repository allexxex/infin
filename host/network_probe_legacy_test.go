//go:build !infin_router

package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Simulate the OS callback without changing the runner's physical network.
func signalTestPath() bool {
	networkWatches.mu.Lock()
	source := networkWatches.current
	networkWatches.mu.Unlock()
	if source == nil {
		return false
	}
	source.signal()
	return true
}
func TestLegacyProbeInvalidation(t *testing.T) {
	testPool := newPool()
	defer testPool.cancel()
	testPool.users["A"] = "local"
	e := newEngine(GroupPlan{Type: "smart", Tag: "main", Outbounds: []string{"A", "B"}})
	testPool.engines = []*engine{e}
	p := &process{target: &target{pool: testPool}, done: make(chan struct{})}
	c := &console{running: p}
	s := newServer("127.0.0.1:21991", c)
	expectStale := func(endpoint string) {
		t.Helper()
		r := s.expect(t, 409, "POST", endpoint, `{"name":"A"}`)
		if !strings.Contains(r["error"].(string), "网络已经改变") {
			t.Fatal("unrelated error", r["error"])
		}
	}
	testPool.testCheck = func(ctx context.Context, _ string) bool {
		if !signalTestPath() {
			t.Fatal("no network watcher")
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
			t.Fatal("delay did not cancel")
			return false
		}
	}
	expectStale("/api/delay")
	if len(e.samples) != 0 {
		t.Fatal("cancelled delay became a Smart failure")
	}

	// Older cores use their own loopback API.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !signalTestPath() {
			t.Error("no fallback network watcher")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"delay":38}`))
	}))
	defer srv.Close()
	p.address = strings.TrimPrefix(srv.URL, "http://")
	delete(testPool.users, "A")
	expectStale("/api/delay")

	// All transfer streams terminate at a local listener before SOCKS auth.
	// No target URL is resolved and no traffic reaches a speed-test service.
	testPool.users["A"] = "local"
	ln, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	testPool.dispatch = ln.Addr().String()
	done := make(chan bool, 1)
	go func() {
		ln.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
		conn, err := ln.Accept()
		if err != nil {
			done <- false
			return
		}
		done <- signalTestPath()
		conn.Close()
		ln.Close()
	}()
	expectStale("/api/bandwidth")
	if !<-done || len(e.samples) != 0 {
		t.Fatal("cancelled bandwidth became a Smart observation")
	}

	// A measurement from a replaced core cannot be presented as current.
	testPool.testCheck = func(context.Context, string) bool {
		c.mu.Lock()
		c.running = nil
		c.mu.Unlock()
		return true
	}
	if r := s.expect(t, 409, "POST", "/api/delay", `{"name":"A"}`); !strings.Contains(r["error"].(string), "内核已切换") {
		t.Fatal("changed core accepted")
	}
}

func TestProbeGenerationSpeed(t *testing.T) {
	p := newPool()
	defer p.cancel()
	e := newEngine(GroupPlan{Type: "smart", Tag: "one", Outbounds: []string{"A", "B"}})
	other := newEngine(GroupPlan{Type: "smart", Tag: "two", Outbounds: []string{"X"}})
	p.engines = []*engine{e, other}
	old := time.Now().Add(-time.Second)
	e.invalidateNetwork()
	p.recordProbeSpeed("A", result{"bps": int64(999)}, old)
	if len(e.samples) != 0 {
		t.Fatal("stale speed retained")
	}
	fresh := time.Now()
	p.recordProbeSpeed("A", result{"bps": int64(500)}, fresh)
	p.recordProbeSpeed("A", result{"bps": int64(1200)}, old)
	p.recordProbeSpeed("A", result{"bps": int64(0)}, fresh)
	p.recordProbeSpeed("A", result{"error": "cancelled"}, fresh)
	if m := e.metric("tcp", "A"); m.Speed != 500 || m.SpeedAt.Before(fresh) || len(other.samples) != 0 {
		t.Fatal("wrong speed attribution")
	}
}

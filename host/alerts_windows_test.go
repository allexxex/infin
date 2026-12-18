//go:build windows && !infin_router

package main

import (
	"hash/maphash"
	"strings"
	"testing"
	"time"
)

func TestDesktopAlertEvidence(t *testing.T) {
	for _, kind := range []string{"silent", "gate", "connect", "closed", "slow"} {
		t.Run(kind, func(t *testing.T) {
			now := time.Now()
			h := &linkHealth{seed: maphash.MakeSeed()}
			step := func(site, why string) { now = now.Add(time.Second); h.observe(site, now, why, now) }
			want := func(s string) {
				t.Helper()
				if got := h.state(now); got != s {
					t.Fatalf("got %s want %s", got, s)
				}
			}
			for range 6 {
				step("a", kind)
			}
			want("ok")
			now = now.Add(16 * time.Second)
			step("b", kind)
			step("a", kind)
			want("ok")
			step("b", kind)
			want(kind)
			step("a", "ok")
			want(kind)
			step("b", "ok")
			want("ok")
			step("a", kind)
			step("b", kind)
			step("c", kind)
			want(kind)
			now = now.Add(61 * time.Second)
			want("unknown")
			prev := now
			step("", "reset")
			for _, site := range []string{"a", "b", "c"} {
				h.observe(site, prev, kind, now)
			}
			want("ok")
		})
	}
}

func TestDesktopAlertAPI(t *testing.T) {
	c := &console{}
	s := newServer("127.0.0.1:18652", c)
	get := func() string { return s.serve(s.request("GET", "/api/desktop/health", "")).Body.String() }
	if strings.Contains(get(), "link") {
		t.Fatal("standalone")
	}
	s.desktop = true
	req := s.request("GET", "/api/desktop/health", "")
	req.Header.Del("Authorization")
	if s.serve(req).Code == 200 {
		t.Fatal("unauthenticated")
	}
	if !strings.Contains(get(), "stopped") {
		t.Fatal("stopped")
	}
	c.crashed = true
	if !strings.Contains(get(), "crash") {
		t.Fatal("crash")
	}
}

func TestDesktopAlertRealRelay(t *testing.T) {
	c, doc := traceCore(t, false)
	d := doc("Smart A")
	for _, item := range arr(d.Config["outbounds"]) {
		n := asMap(item)
		if n["tag"] == "A" {
			n["server_port"] = float64(1)
		}
	}
	asMap(d.Config["route"])["rules"] = []any{}
	asMap(d.Config["route"])["final"] = "Smart A"
	if err := c.apply(t.Context(), d, true); err != nil {
		t.Fatal(err)
	}
	for i, host := range []string{"alpha.example", "alpha.example", "alpha.example", "bravo.invalid"} {
		if conn, err := traceClient(c.current(), host); err == nil {
			conn.Close()
			t.Fatal("unexpected route")
		}
		got := c.linkStatus()["link"]
		if i < 3 && got != "ok" || i == 3 && got != "connect" {
			t.Fatalf("round %d got %s", i, got)
		}
	}
	c.stop(false)
	if c.linkStatus()["link"] != "stopped" {
		t.Fatal("intentional stop")
	}
}

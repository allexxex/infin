//go:build !infin_router

package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestUsageLedger(t *testing.T) {
	s := newServer("127.0.0.1:39997", &console{})
	dir := t.TempDir()
	m := &s.usage
	m.init(t.Context(), s.core, dir)
	s.expect(t, 400, "POST", "/api/usage", `{"days":999}`)
	if v := s.expect(t, 200, "GET", "/api/usage", ""); v["days"] != float64(0) {
		t.Fatal(v)
	}
	if _, err := os.Stat(m.path); !os.IsNotExist(err) {
		t.Fatal("created file without permission")
	}
	s.expect(t, 200, "POST", "/api/usage", `{"days":7}`)
	p := &process{}
	m.mu.Lock()
	now := time.Now()
	m.count(now.Add(-48*time.Hour), p, trafficHour{0, 100, 420})
	m.count(now, p, trafficHour{0, 150, 540})
	m.count(now, p, trafficHour{0, 210, 580})
	m.count(now, &process{}, trafficHour{0, 9, 1})
	m.mu.Unlock()
	v := s.expect(t, 200, "POST", "/api/usage", `{"days":1}`)
	if len(arr(v["rows"])) != 1 || asMap(arr(v["rows"])[0])["up"] != float64(119) || asMap(arr(v["rows"])[0])["down"] != float64(161) {
		t.Fatal(v)
	}
	body, err := os.ReadFile(m.path)
	if err != nil || strings.ContainsAny(string(body), "@:/") && strings.Contains(string(body), "//") {
		t.Fatal("storage")
	}
	s2 := newServer(s.host, &console{})
	s2.usage.init(t.Context(), s2.core, dir)
	if len(arr(s2.expect(t, 200, "GET", "/api/usage", "")["rows"])) != 1 {
		t.Fatal("didn't persist")
	}
	s.expect(t, 200, "POST", "/api/usage", `{"days":0}`)
	if _, err := os.Stat(m.path); !os.IsNotExist(err) {
		t.Fatal("did not erase usage")
	}
}
func TestUsageActual(t *testing.T) {
	c, _ := traceCore(t, false)
	s := newServer("127.0.0.1:39997", c)
	s.usage.init(t.Context(), c, t.TempDir())
	client, err := traceClient(c.current(), "stable.example.org")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	traceRead(t, client, 1)
	s.expect(t, 200, "POST", "/api/usage", `{"days":7}`)
	traceRead(t, client, 65536)
	m := s.expect(t, 200, "GET", "/api/usage", "")
	if len(arr(m["rows"])) != 1 || asMap(arr(m["rows"])[0])["down"] != float64(65536) {
		t.Fatal("opt-in baseline", m)
	}
	s.expect(t, 200, "POST", "/api/usage", `{"days":7,"clear":true}`)
	if len(arr(s.expect(t, 200, "GET", "/api/usage", "")["rows"])) != 0 {
		t.Fatal("recreated erased data")
	}
}

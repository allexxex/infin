//go:build !infin_router

package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const explainPath = "/api/smart/explain"
const explainBody = `{"group":"Smart/HK","host":"private.openai.com","network":"tcp","pid":1234}`

// A synthetic process and pool only. No executable, socket or live config.
func explainServer(t *testing.T) (*server, *engine) {
	t.Helper()
	e := newEngine(GroupPlan{Type: "smart", Tag: "Smart/HK", Outbounds: []string{"A", "B"}, EvaluateBeforeUse: true})
	p := &pool{
		engines: []*engine{newEngine(GroupPlan{Type: "fallback", Tag: "other", Outbounds: []string{"secret-node"}}), e},
		pass:    "secret-proxy", users: map[string]string{"A": "secret-user"},
		testCheck: func(context.Context, string) bool {
			t.Error("preview initiated a probe")
			return false
		},
	}
	c := &console{running: &process{
		target: &target{pool: p, secret: "secret-core"},
		cmd:    &exec.Cmd{Process: &os.Process{Pid: 1234}},
		done:   make(chan struct{}),
	}}
	return newServer("127.0.0.1:39991", c), e
}

func TestExplainEndpoint(t *testing.T) {
	s, e := explainServer(t)
	r := s.serve(s.request("POST", explainPath, explainBody))
	if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(r.Code)
	}
	for _, sensitive := range []string{"secret-", s.token, "private.openai.com"} {
		if strings.Contains(r.Body.String(), sensitive) {
			t.Fatal("leaked secrets, another group or original host")
		}
	}
	p := s.expect(t, 200, "POST", explainPath, explainBody)
	if p["ok"] != true || p["pid"] != 1234. || p["group"] != "Smart/HK" || p["site"] != "@openai" ||
		p["network"] != "tcp" || p["chosen"] != "A" || p["initialCheck"] != "waiting" || p["uncertain"] != false ||
		p["total"] != 2. || len(arr(p["candidates"])) != 2 {
		t.Fatal(p)
	}
	row := asMap(arr(p["candidates"])[0])
	if row["name"] != "A" || row["score"] != 350. || row["priority"] != 1. || row["level"] != 0. ||
		row["known"] != false || row["eligible"] != true || row["lossMs"] != 0. || row["siteMs"] != 0. {
		t.Fatal(row)
	}
	p = s.expect(t, 200, "POST", explainPath, `{"group":"Smart/HK","host":"2001:0DB8::1","network":"udp"}`)
	if p["network"] != "udp" || p["site"] != "2001:db8::1" || p["pid"] != 1234. {
		t.Fatal(p)
	}
	if len(s.core.logs)+len(e.samples)+len(e.sites)+len(e.networks)+len(e.decisions) != 0 ||
		e.firstReady != nil || e.exploreIn["tcp"] != 3 || e.exploreIn["udp"] != 3 {
		t.Fatal("HTTP preview wrote to live state")
	}
}

func TestExplainEndpointBoundary(t *testing.T) {
	s, _ := explainServer(t)
	for _, tc := range []struct {
		status int
		tamper func(*http.Request)
	}{
		{401, func(r *http.Request) { r.Header.Del("Authorization") }},
		{403, func(r *http.Request) { r.Header.Set("Origin", "https://other.example") }},
		{403, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }},
		{400, func(r *http.Request) { r.Host = "other.example" }},
		{400, func(r *http.Request) { r.URL.RawQuery = "host=secret" }},
		{415, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }},
	} {
		r := s.request("POST", explainPath, explainBody)
		tc.tamper(r)
		if status := s.serve(r).Code; status != tc.status {
			t.Fatalf("status %d, want %d", status, tc.status)
		}
	}
	s.expect(t, 404, "GET", explainPath, "")
	for _, body := range []string{
		"{}", explainBody + "{}", `{"group":"Smart/HK","host":"x","network":"tcp","extra":1}`,
		strings.Replace(explainBody, "tcp", "quic", 1),
		strings.Replace(explainBody, "private.openai.com", "https://example.org/path?token=secret", 1),
		strings.Replace(explainBody, "private.openai.com", "secret@example.org", 1),
		strings.Replace(explainBody, "private.openai.com", strings.Repeat("x", 2048), 1),
		strings.Replace(explainBody, "Smart/HK", "secret", 1),
		strings.Replace(explainBody, "Smart/HK", "other", 1),
		strings.Replace(explainBody, "1234", "-1", 1),
		strings.Replace(explainBody, "1234", "0", 1),
		strings.Replace(explainBody, "1234", `"1234"`, 1),
	} {
		out := s.expect(t, 400, "POST", explainPath, body)
		if out["ok"] != false || strings.Contains(out["error"].(string), "secret") || out["candidates"] != nil {
			t.Fatal("unsafe error response", out)
		}
	}
	s.expect(t, 409, "POST", explainPath, strings.Replace(explainBody, "1234", "5678", 1))
	close(s.core.running.done)
	s.expect(t, 409, "POST", explainPath, explainBody)
}

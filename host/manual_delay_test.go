//go:build !infin_router

package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestProbeHandshakeClosed(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	dial := func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			_, _ = server.Read(make([]byte, 65536))
		}()
		return client, nil
	}
	p := newPool()
	defer p.cancel()
	_, sample, ok := p.checkResponse(ctx, "", nil, true, dial)
	if ok || sample.failure != "closed" {
		t.Fatalf("expected a closed connection during handshake, got %q", sample.failure)
	}
}

func TestManualDelayOptions(t *testing.T) {
	for _, tc := range []struct {
		payload string
		valid   bool
	}{
		{`{"kind":"delay","names":["A"],"target":{"url":"https://cp.cloudflare.com/generate_204","timeoutMS":100}}`, true},
		{`{"kind":"delay","names":["A"],"target":{"url":"https://cp.cloudflare.com/generate_204?key=secret"}}`, false},
		{`{"kind":"delay","names":["A"],"target":{"url":"https://127.0.0.1/"}}`, false},
		{`{"kind":"delay","names":["A"],"target":{"timeoutMS":99}}`, false},
		{`{"kind":"delay","names":["A"],"target":{"timeoutMS":10001}}`, false},
		{`{"kind":"udp","names":["A"],"target":{"timeoutMS":1500}}`, false},
		{`{"kind":"delay","names":["A"],"pid":34,"group":"G","target":{"timeoutMS":5000}}`, false},
		{`{"kind":"delay","names":["DIRECT"],"direct":true,"target":{"url":"https://cp.cloudflare.com/generate_204"}}`, false},
	} {
		var req probeRequest
		if json.Unmarshal([]byte(tc.payload), &req) != nil || (req.validate() == nil) != tc.valid {
			t.Errorf("invalid validation for %s", tc.payload)
		}
	}
}

func TestManualTargetsAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPool()
		defer p.cancel()
		p.users["N"] = "test"
		e := newEngine(GroupPlan{Tag: "Smart", Type: "smart", Outbounds: []string{"N"}})
		p.engines = []*engine{e}
		var req probeRequest
		if err := json.Unmarshal([]byte(`{"kind":"delay","names":["N"],"target":{"url":"https://cp.cloudflare.com/generate_204","timeoutMS":1750}}`), &req); err != nil {
			t.Fatal(err)
		}
		p.testCheck = func(ctx context.Context, _ string) bool { <-ctx.Done(); return false }
		start := time.Now()
		row := p.probeRows(p.ctx, req)[0]
		if time.Since(start) != 1750*time.Millisecond || row["failure"] != "timeout" || row["delay"] != nil {
			t.Fatalf("target or timeout ignored: %#v", row)
		}
		if e.metric("tcp", "N").Bad != 0 {
			t.Fatal("other target affected Smart")
		}
		p.testCheck = func(context.Context, string) bool { return true }
		if row = p.probeRows(p.ctx, req)[0]; row["error"] != nil || row["delay"] == nil {
			t.Fatal(row)
		}
		if e.metric("tcp", "N").Good != 0 {
			t.Fatal("unrelated success reached Smart")
		}
	})
}

func TestManualFailureStages(t *testing.T) {
	s := newStageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer s.Close()
	p := newPool()
	defer p.cancel()
	roots := x509.NewCertPool()
	dial := func(c context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(c, "tcp", s.Listener.Addr().String())
	}
	check := func(want string) {
		_, d, ok := p.checkResponse(t.Context(), "", roots, true, dial)
		if ok || d.failure != want {
			t.Errorf("got %+v want %s", d, want)
		}
	}
	check("certificate")
	roots.AddCert(s.Certificate())
	check("status")
	dial = func(context.Context, string, string) (net.Conn, error) { return nil, badPlan }
	check("connect")
}

func TestLateProbeCannotUndoRecovery(t *testing.T) {
	for _, kind := range []string{"smart", "fallback"} {
		e := newEngine(GroupPlan{Type: kind, Outbounds: []string{"N"}})
		now := time.Now()
		check := func(started time.Time, pass bool) {
			e.addTest("N", 90*time.Millisecond, pass, started)
			e.observe("tcp", "", "N", 90*time.Millisecond, pass, now, started)
		}
		check(now.Add(-3*time.Second), false)
		check(now.Add(-time.Second), true)
		check(now.Add(-2*time.Second), false)
		if s := e.metric("tcp", "N"); s.Streak != 0 || s.Bad != 1 || !s.Blocked.IsZero() {
			t.Errorf("%s: late failure restored a cooldown: %+v", kind, s)
		}
		if kind != "smart" && !e.hasPassing() {
			t.Error("late failure replaced recovered availability")
		}
	}
}

func TestSlowAutomaticRoundKeepsManualRecovery(t *testing.T) {
	p := newPool()
	defer p.cancel()
	e := newEngine(GroupPlan{Type: "fallback", Outbounds: []string{"N"}, OnDemand: true})
	done, started, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	e.health.roundDone = done
	p.testCheck = func(context.Context, string) bool { close(started); <-release; return false }
	go p.automaticRound(e, done, 0)
	<-started
	e.addTest("N", time.Millisecond, true, time.Now())
	close(release)
	<-done
	if e.health.failedRound || !e.hasPassing() {
		t.Error("the earlier automatic test displaced a manual recovery")
	}
}

//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const testStartID = "0123456789abcdef0123456789abcdef"

func TestStartControlGuard(t *testing.T) {
	s := newServer("127.0.0.1:18652", &console{})
	for _, bad := range []string{`""`, `"a"`, `"0123456789abcdef0123456789abcdeF"`, `0`, `null`} {
		s.expect(t, 400, "POST", "/api/start", `{"operationID":`+bad+`}`)
		s.expect(t, 400, "POST", "/api/start/cancel", `{"id":`+bad+`}`)
	}
	for _, bad := range []string{`null`, `-1`, `1.1`, `0`, `"1"`} {
		s.expect(t, 400, "POST", "/api/stop", `{"expectedPID":`+bad+`}`)
	}
	s.expect(t, 400, "POST", "/api/check", `{"operationID":"`+testStartID+`"}`)
	s.expect(t, 409, "POST", "/api/stop", `{"expectedPID":1}`)
	s.expect(t, 200, "POST", "/api/stop", `{}`)
	s.expect(t, 200, "POST", "/api/stop", "")
	ctx, done := s.starts.begin(t.Context(), testStartID)
	defer done()
	if !startStage(ctx, "saving") || s.starts.abort(testStartID) || ctx.Err() != nil {
		t.Fatal("a late cancel interrupted commit")
	}
}

func TestRunningNetworkFlags(t *testing.T) {
	// Configure in memory, never start a child or modify host networking.
	for _, useTun := range []bool{false, true} {
		for _, useSystem := range []bool{false, true} {
			ins := []any{map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": json.Number("2080"), "set_system_proxy": useSystem}}
			if useTun {
				ins = append(ins, map[string]any{"type": "tun"})
			}
			target, err := prepare(configRequest{Config: map[string]any{"inbounds": ins}, AllowSystemProxy: true, AllowTun: true})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(target.dispose)
			p := &process{target: target, done: make(chan struct{}), cmd: &exec.Cmd{Process: &os.Process{Pid: 86}}}
			s := newServer("127.0.0.1:18652", &console{running: p})
			state := s.expect(t, 200, "GET", "/api/status", "")
			if state["tun"] != useTun || state["systemProxy"] != useSystem {
				t.Fatal("status used consent flags or stale preferences")
			}
			s.expect(t, 409, "POST", "/api/start", `{"operationID":"`+testStartID+`"}`)
			s.expect(t, 409, "POST", "/api/stop", `{"expectedPID":87}`)
			if s.core.current() != p {
				t.Fatal("stale operation replaced a new process")
			}
			close(p.done)
			state = s.expect(t, 200, "GET", "/api/status", "")
			if state["tun"] != false || state["systemProxy"] != false {
				t.Fatal("stopped process reported live flags")
			}
		}
	}
}

func waitStartCancel(t *testing.T, s *server, path, body, stage string) {
	t.Helper()
	r := s.request("POST", path, body)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	response := make(chan *httptest.ResponseRecorder, 1)
	go func() { response <- s.serve(r.WithContext(ctx)) }()
	deadline := time.Now().Add(5 * time.Second)
	for s.starts.currentStage() != stage {
		if time.Now().After(deadline) {
			t.Fatalf("expected %s, got %s", stage, s.starts.currentStage())
		}
		time.Sleep(5 * time.Millisecond)
	}
	state := s.expect(t, 200, "GET", "/api/status", "")
	if state["startStage"] != stage || strings.Contains(fmt.Sprint(state), testStartID) {
		t.Fatal("incorrect public start status")
	}
	s.expect(t, 409, "POST", "/api/start", `{"operationID":"`+testStartID+`"}`)
	const stop = "/api/start/cancel"
	const payload = `{"id":"` + testStartID + `"}`
	req := s.request("POST", stop, payload)
	req.Header.Del("Authorization")
	if s.serve(req).Code != 401 || s.expect(t, 200, "POST", stop, strings.Replace(payload, "0", "1", 1))["cancelled"] != false {
		t.Fatal("unrelated caller cancelled startup")
	}
	if s.expect(t, 200, "POST", stop, payload)["cancelled"] != true {
		t.Fatal("matching cancel failed")
	}
	select {
	case w := <-response:
		if w.Code != 422 || !strings.Contains(w.Body.String(), "取消") {
			t.Fatal("cancel lost", w.Code, w.Body.String())
		}
	case <-time.After(4 * time.Second):
		t.Fatal("abort blocked behind startup")
	}
	if s.expect(t, 200, "POST", stop, payload)["cancelled"] != false || s.starts.currentStage() != "" {
		t.Fatal("completed operation still cancellable")
	}
}

func TestCancelQueuedStart(t *testing.T) {
	s := newServer("127.0.0.1:18652", &console{})
	s.core.op.Lock()
	defer s.core.op.Unlock()
	waitStartCancel(t, s, "/api/start", `{"operationID":"`+testStartID+`"}`, "queued")
}

func TestCancelLaunchingCore(t *testing.T) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" {
		t.Skip("requires INFIN_TEST_CORE")
	}
	c := findCore(path)
	defer c.stop(true)
	s := newServer("127.0.0.1:18652", c)
	// Keep the process waiting for a matching readiness response. No TUN,
	// system proxy, remote rules, or external connections are involved.
	version := c.version
	c.version = "never-ready"
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cfg := fmt.Sprintf(`{"operationID":"%s","config":{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"direct","tag":"DIRECT"}]}}`, testStartID, port)
	waitStartCancel(t, s, "/api/start", cfg, "starting")
	if c.current() != nil {
		t.Fatal("cancel left a core running")
	}
	c.version = version
	state := s.expect(t, 200, "POST", "/api/start", cfg)
	if state["systemProxy"] != false || state["tun"] != false {
		t.Fatal("start flags")
	}
	pid := int(state["pid"].(float64))
	s.expect(t, 409, "POST", "/api/stop", fmt.Sprintf(`{"expectedPID":%d}`, pid+1))
	state = s.expect(t, 200, "POST", "/api/stop", fmt.Sprintf(`{"expectedPID":%d}`, pid))
	if state["running"] != false || state["systemProxy"] != false || state["tun"] != false {
		t.Fatal("stop flags")
	}
}

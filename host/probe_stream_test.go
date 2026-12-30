//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Fake the controller and the node checks. The only socket below is the
// loopback HTTP connection used to verify incremental response delivery.
func streamProbeFixture(t *testing.T, check func(context.Context, string) bool) *server {
	t.Helper()
	p := newPool()
	t.Cleanup(p.cancel)
	for _, name := range []string{"A", "B", "C", "D", "E"} {
		p.users[name] = "private"
	}
	p.testCheck = check
	live := &process{target: &target{pool: p}, cmd: &exec.Cmd{Process: &os.Process{Pid: 42}}, done: make(chan struct{})}
	return newServer("127.0.0.1:29998", &console{running: live})
}

func streamProbePayload(id string, names ...string) string {
	b, _ := json.Marshal(names)
	return fmt.Sprintf(`{"kind":"delay","stream":true,"id":%q,"pid":42,"names":%s}`, id, b)
}

func TestStreamProbeCapacityAndCancel(t *testing.T) {
	started := make(chan string, 5)
	release := make(chan struct{})
	s := streamProbeFixture(t, func(ctx context.Context, name string) bool {
		started <- name
		select {
		case <-ctx.Done():
			return false
		case <-release:
			return true
		}
	})
	send := func(id string, names ...string) <-chan *httptest.ResponseRecorder {
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- s.serve(s.request("POST", probePath, streamProbePayload(id, names...))) }()
		for range names {
			select {
			case <-started:
			case w := <-done:
				t.Fatalf("rejected %s: %d %s", id, w.Code, w.Body.String())
			case <-time.After(3 * time.Second):
				t.Fatalf("%s blocked by another node", id)
			}
		}
		return done
	}
	first := send("first", "A")
	s.expect(t, 429, "POST", probePath, streamProbePayload("first", "B"))
	second := send("second", "B", "C")
	third := send("third", "D")
	s.expect(t, 429, "POST", probePath, streamProbePayload("extra", "E"))
	s.expect(t, 429, "POST", probePath, `{"kind":"bandwidth","pid":42,"names":["A"]}`)
	for id, want := range map[string]bool{"stale": false, "first": true} {
		if s.expect(t, 200, "POST", probePath+"/cancel", fmt.Sprintf(`{"id":%q}`, id))["stopped"] != want {
			t.Fatal("wrong cancellation", id)
		}
	}
	if w := <-first; w.Code != 502 || strings.Contains(w.Body.String(), `"result"`) {
		t.Fatal("cancelled sample", w.Body.String())
	}
	replacement := send("replacement", "E")
	close(release)
	for _, done := range []<-chan *httptest.ResponseRecorder{second, third, replacement} {
		w := <-done
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"phase":"done"`) {
			t.Fatal("unrelated request cancelled", w.Body.String())
		}
	}
	if s.expect(t, 200, "POST", probePath+"/cancel", `{"id":"first"}`)["stopped"] != false {
		t.Fatal("stale ID still active")
	}
	legacy := s.expect(t, 200, "POST", probePath, `{"kind":"delay","pid":42,"names":["A"]}`)
	if legacy["phase"] != nil || legacy["results"] == nil {
		t.Fatal("legacy response changed")
	}
}

func TestStreamProbeFlushAndStale(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(fmt.Sprintf("stale=%t", stale), func(t *testing.T) {
			release := make(chan struct{})
			s := streamProbeFixture(t, func(ctx context.Context, name string) bool {
				if name == "A" {
					select {
					case <-release:
					case <-ctx.Done():
						return false
					}
				}
				return true
			})
			web := httptest.NewUnstartedServer(s)
			s.host = web.Listener.Addr().String()
			web.Start()
			defer web.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, "POST", web.URL+probePath, strings.NewReader(streamProbePayload("batch", "A", "B")))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+s.token)
			resp, err := web.Client().Do(req)
			if err != nil {
				t.Fatal("response must flush before A is unblocked", err)
			}
			defer resp.Body.Close()
			if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/x-ndjson") {
				t.Fatal("no stream", resp.Status)
			}
			reader := json.NewDecoder(resp.Body)
			read := func() result {
				t.Helper()
				var row result
				if err := reader.Decode(&row); err != nil {
					t.Fatal(err)
				}
				return row
			}
			next := func(phase, name string) {
				t.Helper()
				event := read()
				node := asMap(event["result"])
				if event["phase"] != phase || event["ok"] != true || node["name"] != name || node["measuredAt"] == nil || node["network"] != event["network"] || node["delay"] == nil {
					t.Fatalf("expected %s for %s: %#v", phase, name, event)
				}
			}
			next("first", "B")
			next("result", "B")
			if stale && !signalTestPath() {
				t.Fatal("no active watcher")
			}
			close(release)
			if stale {
				if event := read(); event["ok"] != false || event["error"] == nil || event["results"] != nil {
					t.Fatal("stale sample accepted", event)
				}
				return
			}
			next("first", "A")
			next("result", "A")
			done := read()
			rows := arr(done["results"])
			if done["phase"] != "done" || len(rows) != 2 || asMap(rows[0])["name"] != "A" || asMap(rows[1])["name"] != "B" {
				t.Fatal("missing or reordered final results", done)
			}
		})
	}
}

func TestStreamProbeValidation(t *testing.T) {
	s := streamProbeFixture(t, func(context.Context, string) bool { t.Error("unexpected probe"); return false })
	for _, body := range []string{
		streamProbePayload("", "A"), streamProbePayload("bad id", "A"),
		streamProbePayload("x", "A", "B", "C", "D", "E"), streamProbePayload("x", "A", "A"),
		strings.Replace(streamProbePayload("x", "A"), "delay", "udp", 1),
		strings.Replace(streamProbePayload("x", "A"), "delay", "bandwidth", 1),
	} {
		s.expect(t, 400, "POST", probePath, body)
	}
}

func TestStreamProbeTimeout(t *testing.T) {
	s := streamProbeFixture(t, func(ctx context.Context, _ string) bool { <-ctx.Done(); return false })
	body := strings.Replace(streamProbePayload("timeout", "A"), `"pid":42`, `"pid":42,"target":{"timeoutMS":100}`, 1)
	w := s.serve(s.request("POST", probePath, body))
	decoder := json.NewDecoder(w.Body)
	for _, phase := range []string{"result", "done"} {
		var event result
		if decoder.Decode(&event) != nil || event["phase"] != phase {
			t.Fatalf("unexpected phase %v", event)
		}
		if phase == "result" {
			row := asMap(event["result"])
			if row["failure"] != "timeout" || row["delay"] != nil || row["error"] == nil {
				t.Fatal("timeout not classified", row)
			}
		}
	}
}

// Optional integration fixture. Each temporary child reaches only its own
// loopback SOCKS listener. Hold both greetings so the test proves overlap.
func TestStreamProbeIndependentChildren(t *testing.T) {
	c := probeTestCore(t)
	s := newServer("127.0.0.1:20999", c)
	start := func(id string) (net.Conn, <-chan *httptest.ResponseRecorder) {
		t.Helper()
		ln, err := localListener(0)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		port := ln.Addr().(*net.TCPAddr).Port
		body, _ := json.Marshal(result{"stream": true, "kind": "delay", "id": id, "names": []string{id}, "nodes": []any{probeFixtureNode(id, port)}})
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- s.serve(s.request("POST", probePath, string(body))) }()
		ln.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
		conn, err := ln.Accept()
		if err != nil {
			t.Fatal("isolated job did not connect to its own loopback listener", err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn, done
	}
	_, a := start("A")
	conn, b := start("B")
	if s.expect(t, 200, "POST", probePath+"/cancel", `{"id":"A"}`)["stopped"] != true {
		t.Fatal("first job not cancellable")
	}
	if w := <-a; w.Code != 502 {
		t.Fatal("cancelled child not discarded", w.Code)
	}
	conn.Close()
	w := <-b
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"phase":"done"`) || !strings.Contains(w.Body.String(), `"name":"B"`) || strings.Contains(w.Body.String(), "127.0.0.1") || c.current() != nil {
		t.Fatal("isolated jobs interfered with each other or the main proxy")
	}
}

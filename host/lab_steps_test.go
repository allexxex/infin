//go:build !infin_router

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLabManualSteps(t *testing.T) {
	ctrl, c := labFixture(t)
	var count atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		body, _ := io.ReadAll(r.Body)
		if string(body) != "my edit" || r.Method != "PATCH" || r.URL.Path != "/changed" || r.Header.Get("X-Debug-Demo") != "checked" {
			t.Error("unexpected request at loopback")
		}
		w.Header().Set("Set-Cookie", "secret_id=secret-value")
		w.Header().Set("X-Debug-Flow", "yes")
		w.WriteHeader(202)
		io.WriteString(w, "FROM PEER")
	}))
	defer origin.Close()
	spec := labSpec{Origin: origin.URL, Modules: []labModule{{Enabled: true, Content: fmt.Sprintf(`[URL Rewrite]
^%[1]s/entry %[1]s/qa header
[Header Rewrite]
http-request ^%[1]s/qa header-set X-Debug-Demo changed
[Body Rewrite]
http-request ^%[1]s/qa replace raw prepared
http-response ^%[1]s/changed replace reviewed applied
[Map Local]
^%[1]s/local data-type=text data="reply" status-code=201
`, origin.URL)}}}
	var sid string
	cmd := func(q labCmd) (result, error) {
		q.Session = sid
		return ctrl.handle(t.Context(), q, "infin.invalid", c)
	}
	must := func(q labCmd) result {
		t.Helper()
		v, err := cmd(q)
		if err != nil {
			t.Fatal(q.Action, err)
		}
		return v
	}
	sid = must(labCmd{Action: "start", Spec: spec, Confirm: true})["session"].(string)
	start := labCmd{Action: "inspect", Request: labInput{Path: "/entry?private-query=1", Method: "POST", Body: "raw body"}}
	info := must(start)["step"].(result)
	token := info["id"].(string)
	if info["phase"] != "request" || info["body"] != "prepared body" || info["headers"].(map[string]string)["X-Debug-Demo"] != "changed" || info["path"] != "/qa?private-query=1" || count.Load() != 0 {
		t.Fatal("request not paused after rewrites", info)
	}
	safe := func() {
		t.Helper()
		raw, _ := json.Marshal(must(labCmd{Action: "status"}))
		for _, value := range []string{token, "private-query", "/qa", "my edit", "FROM PEER", "secret_id", "private header", "reviewed", "X-Debug"} {
			if strings.Contains(string(raw), value) {
				t.Fatal("manual payload or handle leaked into state")
			}
		}
	}
	safe()
	large := strings.Repeat("a", labEditable+1)
	for _, edit := range []*labChanges{{URL: "https://different.invalid"}, {Method: "CONNECT"}, {Status: 200}, {Body: &large}, {Headers: map[string]string{"Authorization": "private header"}}, {Response: &labChanges{Status: 202}}} {
		if _, e := cmd(labCmd{Action: "resume", Ticket: token, Edit: edit}); e == nil {
			t.Fatal("bad request edit allowed")
		}
	}
	if count.Load() != 0 {
		t.Fatal("invalid edit released pending request")
	}
	body := "my edit"
	edit := &labChanges{Body: &body, URL: "/changed", Method: "PATCH", Headers: map[string]string{"X-Debug-Demo": "checked"}}
	// Concurrent clicks on Continue must never cause a duplicate network request.
	replies := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() { r, _ := cmd(labCmd{Action: "resume", Ticket: token, Edit: edit}); replies <- r }()
	}
	a, b := <-replies, <-replies
	if (a == nil) == (b == nil) || count.Load() != 1 {
		t.Fatal("manual continue was not exactly once")
	}
	if a == nil {
		a = b
	}
	info = a["step"].(result)
	token = info["id"].(string)
	raw, _ := json.Marshal(a)
	if strings.Contains(string(raw), "secret") || info["body"] != "FROM PEER" || info["phase"] != "response" || info["status"] != 202 || info["path"] != "/changed" {
		t.Fatal("wrong response breakpoint")
	}
	safe()
	if _, e := cmd(labCmd{Action: "resume", Ticket: token, Edit: &labChanges{URL: "/again"}}); e == nil {
		t.Fatal("response changed destination")
	}
	body = "reviewed"
	final := must(labCmd{Action: "resume", Ticket: token, Edit: &labChanges{Body: &body, Status: 203}})
	resp := final["response"].(result)
	if resp["preview"] != "applied" || resp["status"] != 203 || count.Load() != 1 || final["total"] != int64(1) {
		t.Fatal("bad final response")
	}
	safe()
	local := must(labCmd{Action: "inspect", Request: labInput{Method: "GET", Path: "/local"}})["step"].(result)
	if local["phase"] != "response" || local["local"] != true || local["body"] != "reply" {
		t.Fatal("local map reached network")
	}
	must(labCmd{Action: "discard", Ticket: local["id"].(string)})
	if _, e := cmd(labCmd{Action: "resume", Ticket: local["id"].(string)}); e == nil {
		t.Fatal("resumed discarded input")
	}
	for i := 0; i < 4; i++ {
		token = must(start)["step"].(result)["id"].(string)
	}
	if _, err := cmd(start); err != errLabSteps {
		t.Fatal("wait list unbounded")
	}
	s := ctrl.active
	s.mu.Lock()
	s.paused[token].until = time.Now().Add(-time.Second)
	s.mu.Unlock()
	if _, e := cmd(labCmd{Action: "resume", Ticket: token}); e != errLabResume {
		t.Fatal("resumed expired request")
	}
	must(labCmd{Action: "clear"})
	token = must(start)["step"].(result)["id"].(string)
	must(labCmd{Action: "clear"})
	if _, e := cmd(labCmd{Action: "resume", Ticket: token}); e != errLabResume {
		t.Fatal("resumed cleared request")
	}
	must(start)
	must(labCmd{Action: "stop"})
	if len(s.paused) > 0 || count.Load() != 1 {
		t.Fatal("stop retained pending data")
	}
}

func TestLabClearDiscardsInflight(t *testing.T) {
	ctrl, c := labFixture(t)
	ready, goOn := make(chan struct{}), make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(ready); <-goOn; io.WriteString(w, "ok") }))
	defer origin.Close()
	cmd := func(q labCmd) (result, error) { return ctrl.handle(t.Context(), q, "infin.invalid", c) }
	state, e := cmd(labCmd{Action: "start", Spec: labSpec{Origin: origin.URL}, Confirm: true})
	if e != nil {
		t.Fatal(e)
	}
	sid := state["session"].(string)
	done := make(chan error, 1)
	go func() {
		_, e := cmd(labCmd{Action: "send", Session: sid, Request: labInput{Method: "GET", Path: "/"}})
		done <- e
	}()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		close(goOn)
		t.Fatal("upstream not reached")
	}
	_, e = cmd(labCmd{Action: "clear", Session: sid})
	close(goOn)
	if e != nil || <-done != errLabStopped {
		t.Fatal("clear did not invalidate old transaction")
	}
	state, _ = cmd(labCmd{Action: "status"})
	if state["total"] != int64(0) {
		t.Fatal("old record restored after clear")
	}
}

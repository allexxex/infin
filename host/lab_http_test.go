//go:build !infin_router

package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func labFixture(t *testing.T) (*labController, *console) {
	ctrl := &labController{}
	t.Cleanup(ctrl.stop)
	return ctrl, &console{}
}
func TestLabRewriteSession(t *testing.T) {
	ctrl, c := labFixture(t)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/new" || r.Header.Get("X-Debug-Mode") != "enabled" || string(raw) != "tester" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Infin-Lab") != "" || r.Header.Get("Authorization") != "" {
			t.Error("invalid upstream")
		}
		w.Header().Set("Set-Cookie", "private=token")
		w.Header().Set("X-Debug-Result", "qa-1")
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		_, _ = z.Write([]byte("success-tester"))
		z.Close()
	}))
	defer origin.Close()
	handle := func(cmd labCmd) (result, error) { return ctrl.handle(t.Context(), cmd, "infin.test", c) }
	spec := labSpec{Origin: origin.URL, Listen: true, Modules: []labModule{{Enabled: true, Content: fmt.Sprintf(`#!name=example
[URL Rewrite]
^%[1]s/old %[1]s/new header
^%[1]s/redirect %[1]s/new 307
^%[1]s/blocked _ reject
[Header Rewrite]
http-request ^%[1]s/new header-add X-Debug-Mode enabled
http-response ^%[1]s/new header-replace-regex X-Debug-Result 1 2
[Body Rewrite]
http-request ^%[1]s/new replace hello tester
http-response ^%[1]s/new regex ^success ok
[Map Local]
^%[1]s/fake data-type=text data="local reply" status-code=201
[Panel]
panel1 = title="Lab QA",content="Here",style=info
`, origin.URL)}, {Enabled: false, Content: "[Invalid]\nignored"}}}
	if _, e := handle(labCmd{Action: "start", Spec: spec}); e == nil {
		t.Fatal("missing permission")
	}
	reply, e := handle(labCmd{Action: "start", Spec: spec, Confirm: true})
	if e != nil {
		t.Fatal(e)
	}
	id := reply["session"].(string)
	token := reply["token"].(string)
	addr := reply["address"].(string)
	client := &http.Client{Timeout: 3 * time.Second}
	send := func(p, secret string) (int, string, http.Header) {
		req, _ := http.NewRequest("POST", "http://"+addr+p, bytes.NewBufferString("hello"))
		req.Header.Set("X-Infin-Lab", secret)
		req.Header.Set("Cookie", "no")
		req.Header.Set("Authorization", "Bearer never")
		response, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer response.Body.Close()
		payload, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(payload), response.Header
	}
	if code, _, _ := send("/old", ""); code != 404 {
		t.Fatal("unauthenticated")
	}
	if code, body, h := send("/old?session=not-recorded", token); code != 200 || body != "ok-tester" || h.Get("Set-Cookie") != "" || h.Get("X-Debug-Result") != "qa-2" {
		t.Fatalf("rewrite %d: %q %v", code, body, h)
	}
	if code, body, _ := send("/fake/private-identifier", token); code != 201 || body != "local reply" {
		t.Fatal("local response")
	}
	if code, _, _ := send("/blocked", token); code != 403 {
		t.Fatal("reject")
	}
	view, e := handle(labCmd{Action: "status"})
	if e != nil || view["total"] != int64(3) {
		t.Fatal("wrong count")
	}
	buf, _ := json.Marshal(view)
	for _, private := range []string{"tester", "private-identifier", "not-recorded", "hello", token, "Bearer never", "X-Infin-Lab", "local reply"} {
		if strings.Contains(string(buf), private) {
			t.Fatal("history contains sensitive data")
		}
	}
	for _, path := range []string{"http://outside.invalid", "//outside.invalid", "/%2Fexample.org", "/foo\\bar"} {
		if _, e := handle(labCmd{Action: "send", Session: id, Request: labInput{Method: "GET", Path: path}}); e == nil {
			t.Fatal("cross-origin")
		}
	}
	if _, e := handle(labCmd{Action: "stop", Session: "old"}); e == nil {
		t.Fatal("stale token")
	}
	state, e := handle(labCmd{Action: "clear", Session: id})
	if e != nil || state["total"] != int64(0) {
		t.Fatal("clear")
	}
	if _, e := handle(labCmd{Action: "stop", Session: id}); e != nil {
		t.Fatal(e)
	}
	listener, e := net.Listen("tcp4", addr)
	if e != nil {
		t.Fatal("listener leaked")
	}
	listener.Close()
}
func TestLabScriptAndPanels(t *testing.T) {
	ctrl, c := labFixture(t)
	spec := labSpec{Modules: []labModule{{Enabled: true, Content: `[Script]
test = type=http-response,pattern=^http://echo,requires-body=true,script-path=modify.js
status = type=generic,script-path=panel.js
[Panel]
count = script-name=status, update-interval=30
`}}, Scripts: map[string]string{"modify.js": `$persistentStore.write("done","key");$done({body:$response.body.toUpperCase(),headers:{"X-Debug-Result":"yes"}})`, "panel.js": `$done({title:"QA", content:String($persistentStore.read("key"))})`}}
	run := func(v labCmd) (result, error) { return ctrl.handle(context.Background(), v, "infin.test", c) }
	cmd := labCmd{Action: "start", Spec: spec, Confirm: true}
	if _, e := run(cmd); e == nil {
		t.Fatal("no script permission")
	}
	cmd.ScriptsConfirmed = true
	reply, e := run(cmd)
	if e != nil {
		t.Fatal(e)
	}
	id := reply["session"].(string)
	out, e := run(labCmd{Action: "send", Session: id, Request: labInput{Path: "/demo", Method: "POST", Body: "example"}})
	if e != nil || out["response"].(result)["preview"] != "EXAMPLE" {
		t.Fatal(e)
	}
	current, e := run(labCmd{Action: "run", Name: "status", Session: id})
	if e != nil || current["panels"].([]labPanel)[0].Content != "done" {
		t.Fatal("script panel")
	}
	if _, e := run(labCmd{Action: "stop", Session: id}); e != nil {
		t.Fatal(e)
	}
}
func TestLabBounds(t *testing.T) {
	for _, origin := range []string{"http://outside.example.org", "http://127.0.0.1:2000", "https://127.0.0.1", "http://user@127.0.0.1:8000", "https://host.example.org/foo"} {
		if _, e := normalizedOrigin(origin, "127.0.0.1:2000", nil); e == nil {
			t.Fatal("invalid origin")
		}
	}
	for _, mod := range []string{"[Header Rewrite]\nhttp-request .* header-set Authorization bad", "[Script]\nx=type=event,script-path=https://example.org/script.js", "[Map Local]\n.* data-type=file data=private", "[MITM]\nhostname = *", "[Body Rewrite]\nhttp-request (a regex foo bar"} {
		if _, e := parseLab(t.Context(), labSpec{Modules: []labModule{{Enabled: true, Content: mod}}}); e == nil {
			t.Fatal("unsafe module")
		}
	}
	cron, e := labCron("*/5 * * * *")
	if e != nil || !labDue(cron, time.Date(2026, 1, 1, 1, 5, 0, 0, time.UTC)) || labDue(cron, time.Date(2026, 1, 1, 1, 6, 0, 0, time.UTC)) {
		t.Fatal("cron")
	}
}

package tunnel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSmartPreviewIPC(t *testing.T) {
	cfg := jsonText(sample("smart", []int{1, 2}, true))
	_, p, err := prepare(cfg, "smart", `{"names":["Private A","Private B"],"evaluateBeforeUse":true}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.cancel()
	p.testCheck = func(context.Context, string) bool {
		t.Error("preview triggered a probe")
		return false
	}
	e := p.engines[0]
	e.record("tcp", "", "edge-0", 20*time.Millisecond, true)
	e.record("tcp", "", "edge-1", 400*time.Millisecond, true)
	e.record("udp", "", "edge-1", 5*time.Millisecond, true)
	for _, bad := range []string{
		`{"action":"explain"}`, `{"action":"explain","host":null}`,
		`{"action":"explain","host":"https://secret@example.org/"}`,
		`{"action":"explain","host":"example.org:443"}`,
		`{"action":"explain","host":"example.org","node":""}`,
		`{"action":"explain","host":"example.org","seconds":0}`,
		`{"action":"explain","host":"example.org","network":"tcp"}`,
		`{"action":"explain","host":"example.org","url":"https://example.org"}`,
		`{"action":"explain","host":"example.org","host":"example.com"}`,
		`{"action":"explain","action":"reset"}`, `{"action":"explain","Host":"example.org"}`,
		`{"action":"explain","host":"example.org"}{}`, `{"action":"status","host":null}`,
		`{"action":"test","node":"edge-0","host":"example.org"}`,
		strings.Repeat(" ", 1024) + `{"action":"explain","host":"example.org"}`,
	} {
		reply := smartMessage(p, bad)
		if !strings.Contains(reply, `"error"`) || strings.Contains(reply, "secret") {
			t.Fatal("malformed or mixed request accepted or reflected", bad)
		}
	}
	const request = `{"action":"explain","host":"www.example.org"}`
	reply := smartMessage(p, request)
	var pair map[string]map[string]any
	if json.Unmarshal([]byte(reply), &pair) != nil || len(pair) != 2 ||
		strings.Contains(reply, "Private") || strings.Contains(reply, p.pass) || strings.Contains(reply, "www.example.org") {
		t.Fatal("invalid or sensitive preview")
	}
	for network, expected := range map[string]string{"tcp": "edge-0", "udp": "edge-1"} {
		route := pair[network]
		rows := arr(route["candidates"])
		if route["network"] != network || route["site"] != "example.org" || route["chosen"] != expected ||
			route["initialCheck"] != "waiting" || len(rows) != 2 || asMap(rows[0])["name"] != expected {
			t.Fatal("unexpected route preview", network)
		}
	}
	if len(e.decisions) != 0 || len(e.sites) != 0 || len(e.samples) != 3 || e.initialStatus() != "waiting" {
		t.Fatal("preview changed live routing state")
	}
	if err := e.control("pin", "edge-1", 0); err != nil {
		t.Fatal(err)
	}
	reply = smartMessage(p, `{"action":"explain","host":"2001:db8::1"}`)
	if json.Unmarshal([]byte(reply), &pair) != nil || pair["tcp"]["chosen"] != "edge-1" || pair["udp"]["chosen"] != "edge-1" {
		t.Fatal("preview did not respect pinned route")
	}
	p.cancel()
	if !strings.Contains(smartMessage(p, request), `"error"`) {
		t.Fatal("preview outlived its session")
	}
}

func TestSmartIPC(t *testing.T) {
	cfg := jsonText(sample("smart", []int{1, 2}, true))
	_, p, err := prepare(cfg, "smart", `{"names":["Private A","Private B"],"evaluateBeforeUse":true}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.cancel()
	e := p.engines[0]
	if !e.plan.EvaluateBeforeUse || e.plan.Interval != 0 {
		t.Fatal("first evaluation should not enable recurring probes")
	}
	for _, bad := range []string{
		`{"action":"unknown"}`, `{"action":"pin","node":"edge-2"}`, `{"action":"test","node":"not-a-member"}`,
		`{"action":"test","node":"edge-0","url":"https://invalid.example"}`, `{"action":"avoid","node":"edge-0","seconds":86401}`,
		`{"action":"status"}{}`, `{"action":"status","node":"edge-0"}`,
	} {
		if !strings.Contains(smartMessage(p, bad), `"error"`) {
			t.Fatal("bad request accepted", bad)
		}
	}
	send := func(req string) map[string]any {
		t.Helper()
		reply := smartMessage(p, req)
		var v map[string]any
		if json.Unmarshal([]byte(reply), &v) != nil || v["error"] != nil || strings.Contains(reply, "Private") || strings.Contains(reply, p.pass) {
			t.Fatal("invalid or sensitive IPC response", req)
		}
		return v
	}
	first := send(`{"action":"pin","node":"edge-1","seconds":900}`)
	if first["pinned"] != "edge-1" || e.order("tcp", "example.org")[0] != "edge-1" {
		t.Fatal("pin ignored")
	}
	e.record("tcp", "example.org", "edge-1", 100*time.Millisecond, true)
	send(`{"action":"reset"}`)
	avoid := send(`{"action":"avoid","node":"edge-1","seconds":60}`)
	if len(arr(avoid["avoided"])) != 1 || e.order("tcp", "example.org")[0] != "edge-0" {
		t.Fatal("avoid ignored")
	}
	e.record("tcp", "example.org", "edge-0", 10*time.Millisecond, true)
	last := send(`{"action":"unavoid","node":"edge-1"}`)
	if len(arr(last["avoided"])) != 0 || len(arr(last["decisions"])) == 0 {
		t.Fatal("unexpected decisions", last)
	}
	p.cancel()
	if !strings.Contains(smartMessage(p, `{"action":"status"}`), `"error"`) {
		t.Fatal("stale status")
	}
}

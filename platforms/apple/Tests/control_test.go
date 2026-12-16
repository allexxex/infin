package tunnel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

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

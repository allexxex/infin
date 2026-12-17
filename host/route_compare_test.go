//go:build !infin_router

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"testing"
)

func TestLiveRulePrediction(t *testing.T) {
	path := os.Getenv("INFIN_TEST_EXTENDED")
	if path == "" {
		t.Skip("enhanced core required")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node required")
	}
	c := findCore(path)
	t.Cleanup(func() { c.stop(true) })
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	a, b := echoRouteFixture(t, 'A'), echoRouteFixture(t, 'B')
	type sampleResult struct {
		Config     map[string]any
		Plans      []GroupPlan
		Prediction struct {
			RuleIndex int
			Path      []string
		}
		Comparison struct{ State, Actual string }
	}
	doc := fmt.Sprintf(`[Proxy]
A = socks5, 127.0.0.1, %d
B = socks5, 127.0.0.1, %d
[Proxy Group]
Smart-A = smart, A
Smart-B = smart, B
[Rule]
DOMAIN,unknown.invalid,REJECT
AND,((IN-PORT,%d),(SRC-IP,127.0.0.0/8),(OR,((DOMAIN-WILDCARD,*.a.invalid),(DOMAIN-SET,Listed))),(NOT,((DEST-PORT,80)))),Smart-A
DOMAIN-SUFFIX,b.invalid,Smart-B
FINAL,Smart-B
[Ruleset Listed]
listed.invalid`, a, b, port)
	run := func(name string, row map[string]any) sampleResult {
		t.Helper()
		input, _ := json.Marshal(result{"port": port, "text": doc, "row": row, "q": result{"host": name, "inbound": "mixed-in", "sourceIP": "127.0.0.1", "port": 443, "network": "tcp"}})
		cmd := exec.Command("node", "testdata-compare.cjs")
		cmd.Stdin = bytes.NewReader(input)
		out, e := cmd.CombinedOutput()
		if e != nil {
			if len(out) > 900 {
				out = out[len(out)-900:]
			}
			t.Fatalf("JS: %s", out)
		}
		d := json.NewDecoder(bytes.NewReader(out))
		d.UseNumber()
		var checked sampleResult
		if e = d.Decode(&checked); e != nil {
			t.Fatal(e)
		}
		return checked
	}
	sample := run("test.a.invalid", nil)
	for i := range sample.Plans {
		sample.Plans[i].Scheduled = false
	}
	if e := c.apply(t.Context(), configRequest{Config: sample.Config, Plans: sample.Plans}, true); e != nil {
		t.Fatal(e)
	}
	p := c.current()
	seen := map[string]bool{}
	for _, q := range []struct {
		name, want string
		index      int
	}{{"test.a.invalid", "A", 1}, {"listed.invalid", "A", 1}, {"test.b.invalid", "B", 2}, {"other.invalid", "B", -1}} {
		socket, e := traceClient(p, q.name)
		if e != nil {
			t.Fatal(e)
		}
		defer socket.Close()
		if v := traceRead(t, socket, 1); v != q.want {
			t.Fatalf("wrong route %s got %s", q.name, v)
		}
		stats, err := p.connections(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		var row map[string]any
		for _, v := range arr(stats["connections"]) {
			item := asMap(v)
			id, _ := item["id"].(string)
			if id == "" || seen[id] {
				continue
			}
			if row != nil {
				t.Fatal("unexpected duplicate")
			}
			row = item
			seen[id] = true
		}
		if row == nil {
			t.Fatal("no new UUID")
		}
		out := run(q.name, row)
		if out.Prediction.RuleIndex != q.index || out.Comparison.State != "match" || out.Comparison.Actual != "Smart-"+q.want+" → "+q.want {
			t.Fatalf("%s pred=%+v actual=%+v chain=%v time=%v decision=%v", q.name, out.Prediction, out.Comparison, row["chains"], row["timeline"], row["decision"])
		}
		t.Logf("distinct UUID, %s: rule %d, %s", q.name, out.Prediction.RuleIndex, out.Comparison.Actual)
	}
}

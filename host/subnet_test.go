//go:build !infin_router

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The HTTP control path, both Smart groups and two independent SOCKS
// responders run on the loopback interface. No network selection is changed.
func TestNetworkSelectorControl(t *testing.T) {
	c, doc := traceCore(t, false)
	type M = map[string]any
	const network = "Live network"
	d := doc(network)
	d.Config["outbounds"] = append(arr(d.Config["outbounds"]), M{
		"type": "selector", "tag": network, "outbounds": []string{"Smart A", "Smart B"}, "default": "Smart A",
		"infin_subnet": []M{{"test": "interface:infin-absent-net-66791", "target": "Smart B"}},
	}, M{"type": "selector", "tag": "Manual", "outbounds": []string{"A", "B"}, "default": "A"})
	if err := c.applyIfCurrent(t.Context(), d, true, c.current().cmd.Process.Pid, nil); err != nil {
		t.Fatal(err)
	}
	p := c.current()
	s := newServer("127.0.0.1:39991", c)
	pid := p.cmd.Process.Pid
	pick := func(group, name string, seconds, id, status int) {
		t.Helper()
		raw, _ := json.Marshal(M{"group": group, "name": name, "pid": id, "seconds": seconds})
		s.expect(t, status, "PUT", "/api/select", string(raw))
	}
	state := func(name string, rule int) {
		t.Helper()
		raw := s.expect(t, 200, "GET", "/api/proxies", "")
		value, _ := json.Marshal(raw)
		if strings.Contains(string(value), "infin-absent") {
			t.Fatal("raw interface filter leaked in status")
		}
		proxy := asMap(asMap(raw["proxies"])[network])
		sc := asMap(proxy["infin_subnet"])
		if proxy["now"] != name || sc["name"] != name || sc["rule"] != float64(rule) || len(sc) != 3 || ((sc["until"] == float64(0)) != (rule == 0)) {
			t.Fatalf("unexpected selector state %v", sc)
		}
		if c.current() != p {
			t.Fatal("a live choice restarted the kernel")
		}
	}
	state("Smart A", 0)
	first, e := traceClient(p, "stable.example.org")
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	if traceRead(t, first, 1) != "A" {
		t.Fatal("fallback did not dispatch through A")
	}
	pick(network, "Smart B", 12, pid+1, 409)
	pick(network, "", 3, pid, 400)
	pick(network, "Smart B", 86401, pid, 400)
	pick(network, "Smart B", 0, pid, 400)
	pick(network, "Smart B", 8, 0, 400)
	pick(network, "Other", 16, pid, 502)
	pick("Manual", "B", 9, pid, 502)
	state("Smart A", 0)
	pick(network, "Smart B", 60, pid, 200)
	state("Smart B", -1)
	second, e := traceClient(p, "stable.example.org")
	if e != nil {
		t.Fatal(e)
	}
	defer second.Close()
	if traceRead(t, second, 1) != "B" || traceRead(t, first, 1) != "A" {
		t.Fatal("new or previous stream changed unexpectedly")
	}
	pick(network, "", 0, pid, 200)
	state("Smart A", 0)
	pick(network, "Smart B", 1, pid, 200)
	state("Smart B", -1)
	time.Sleep(1100 * time.Millisecond)
	state("Smart A", 0)
	third, e := traceClient(p, "stable.example.org")
	if e != nil {
		t.Fatal(e)
	}
	defer third.Close()
	if traceRead(t, third, 1) != "A" || traceRead(t, second, 1) != "B" || traceRead(t, first, 1) != "A" {
		t.Fatal("timeout lost a stream")
	}
}

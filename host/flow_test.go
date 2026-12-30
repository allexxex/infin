//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFlowAuth(t *testing.T) {
	user := "infin-flow-" + randomToken()
	pass := randomToken()
	id := "ff910095-bae0-498f-9524-e93a0812dec5"
	for _, tc := range []struct {
		u, p, id string
		ok       bool
	}{
		{user, pass, "", true}, {user + ":" + id, pass, id, true}, {user + ":" + id, "x", "", false}, {user + ":" + id + ":1", pass, "", false}, {user + ":", pass, "", false}, {user + "x:" + id, pass, "", false}} {
		got, ok := authenticateFlow([]byte(tc.u), []byte(tc.p), user, pass)
		if ok != tc.ok || got != tc.id {
			t.Fatal("account validation")
		}
	}
}
func echoRouteFixture(t *testing.T, tag byte) int {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(28 * time.Second))
				h, err := recv(c, 2)
				if err != nil {
					return
				}
				recv(c, int(h[1]))
				c.Write([]byte{5, 0})
				if _, err := recv(c, 3); err != nil {
					return
				}
				if _, _, err := readDest(c); err != nil {
					return
				}
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				for {
					v, err := recv(c, 1)
					if err != nil {
						return
					}
					if v[0] == 2 {
						time.Sleep(100 * time.Millisecond)
						c.Write(bytes.Repeat([]byte{tag}, 65536))
					} else {
						c.Write([]byte{tag})
					}
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}
func traceCore(t *testing.T, udp bool) (*console, func(string) configRequest) {
	name := os.Getenv("INFIN_TEST_EXTENDED")
	if name == "" {
		t.Skip("set INFIN_TEST_EXTENDED for the instrumented kernel")
	}
	c := findCore(name)
	if !c.enhanced {
		t.Fatal("not an infin build")
	}
	t.Cleanup(func() { c.stop(true) })
	a, b := 0, 0
	if udp {
		a, b = fixture(t, "A", false), fixture(t, "B", false)
	} else {
		a, b = echoRouteFixture(t, 'A'), echoRouteFixture(t, 'B')
	}
	l, _ := localListener(0)
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cfg := func(to string) configRequest {
		raw := fmt.Sprintf(`{"config":{"inbounds":[{"type":"mixed","tag":"test","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"selector","tag":"Smart A","outbounds":["A"]},{"type":"selector","tag":"Smart B","outbounds":["B"]},{"type":"selector","tag":"Parallel","outbounds":["A","B"]},{"type":"socks","tag":"A","server":"127.0.0.1","server_port":%d,"version":"5"},{"type":"socks","tag":"B","server":"127.0.0.1","server_port":%d,"version":"5"}],"route":{"rules":[{"domain":["stable.example.org"],"action":"route","outbound":%q}],"final":"Parallel"}},"plans":[{"tag":"Smart A","type":"smart","outbounds":["A"]},{"tag":"Smart B","type":"smart","outbounds":["B"]},{"tag":"Parallel","type":"load-balance","outbounds":["A","B"]}]}`, port, a, b, to)
		var input configRequest
		d := json.NewDecoder(strings.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&input); err != nil {
			t.Fatal(err)
		}
		return input
	}
	if err := c.apply(t.Context(), cfg("Smart A"), true); err != nil {
		t.Fatal(err)
	}
	return c, cfg
}
func traceClient(p *process, host string) (net.Conn, error) {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p.port), time.Second*4)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(25 * time.Second))
	c.Write([]byte{5, 1, 0})
	recv(c, 2)
	dst, _ := encodeDest(host + ":443")
	c.Write(append([]byte{5, 1, 0}, dst...))
	h, err := recv(c, 3)
	if err != nil || h[1] != 0 {
		c.Close()
		return nil, errors.New("negotiation")
	}
	if _, _, err := readDest(c); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
func traceRead(t *testing.T, c net.Conn, n int) string {
	t.Helper()
	v := byte(1)
	if n > 1 {
		v = 2
	}
	c.Write([]byte{v})
	data, err := recv(c, n)
	if err != nil {
		t.Fatal(err)
	}
	return string(data[:1])
}
func TestHotLiveRules(t *testing.T) {
	core, cfg := traceCore(t, false)
	p := core.current()
	pid := p.cmd.Process.Pid
	connect := func() net.Conn {
		c, err := traceClient(p, "stable.example.org")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	old := connect()
	if traceRead(t, old, 1) != "A" {
		t.Fatal("old route")
	}
	for _, prev := range []int{0, pid - 1, pid} {
		same := cfg("Smart A")
		same.HotOnly = true
		if core.applyIfCurrent(t.Context(), same, true, prev, nil) == nil || core.current() != p {
			t.Fatal("hot-only request unexpectedly restarted core")
		}
	}
	changed := cfg("Smart B")
	changed.HotOnly = true
	if err := core.applyIfCurrent(context.Background(), changed, true, pid, nil); err != nil {
		t.Fatal(err)
	}
	if core.current() != p || p.hot.revision.Load() != 1 {
		t.Fatal("restarted")
	}
	fresh := connect()
	if traceRead(t, old, 1) != "A" || traceRead(t, fresh, 65536) != "B" {
		t.Fatal("crossed rules")
	}
	stats, err := p.connections(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	rows := arr(stats["connections"])
	if len(rows) != 2 {
		t.Fatalf("double counting %d", len(rows))
	}
	for _, raw := range rows {
		row := asMap(raw)
		v, ok := row["decision"].(flowEvidence)
		tm := asMap(row["timeline"])
		if !ok || v.Winner == "" || tm["ruleIndex"] != 0 || tm["connectedUs"] == nil || tm["receivedUs"] == nil {
			t.Fatalf("trace incomplete: %v", row)
		}
		if v.Winner == "B" && (tm["generation"] != float64(1) || tm["blockUs"] == nil || tm["receivedUs"].(float64)-tm["sentUs"].(float64) < 85000) {
			t.Fatalf("slow origin not timed: %v", tm)
		}
	}
	t.Logf("same process, 2 user flows, old A, new B, %v/%v bytes up/down", stats["uploadTotal"], stats["downloadTotal"])
	err = core.applyIfCurrent(t.Context(), cfg("Smart A"), true, pid, func() error { return errors.New("storage unavailable") })
	if err == nil || core.current() != p || traceRead(t, connect(), 1) != "B" || traceRead(t, old, 1) != "A" {
		t.Fatalf("rollback: %v", err)
	}
	if core.applyIfCurrent(t.Context(), cfg("missing"), true, pid, nil) == nil || traceRead(t, connect(), 1) != "B" {
		t.Fatal("invalid rule changed runtime")
	}
	if err := core.applyIfCurrent(t.Context(), cfg("Smart A"), true, pid, nil); err != nil || traceRead(t, connect(), 1) != "A" {
		t.Fatalf("retry failed: %v", err)
	}
}
func TestFlowSameSite(t *testing.T) {
	core, _ := traceCore(t, false)
	p := core.current()
	const count = 40
	var wg sync.WaitGroup
	clients := make([]net.Conn, count)
	for i := range clients {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, err := traceClient(p, "concurrent.example.org")
			if err != nil {
				t.Error(err)
				return
			}
			clients[i] = c
		}(i)
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	expected := map[string]string{}
	for _, c := range clients {
		defer c.Close()
		expected[strconv.Itoa(c.LocalAddr().(*net.TCPAddr).Port)] = traceRead(t, c, 1)
	}
	verify := func(closed bool) {
		stats, err := p.connections(t.Context(), closed)
		if err != nil {
			t.Fatal(err)
		}
		rows := arr(stats["connections"])
		seen := map[any]bool{}
		counts := map[string]int{}
		for _, raw := range rows {
			r := asMap(raw)
			id := r["id"]
			k := asMap(r["metadata"])["sourcePort"].(string)
			d, ok := r["decision"].(flowEvidence)
			if seen[id] || !ok || d.Winner != expected[k] || d.Group != "Parallel" || d.DNSMode != "node" {
				t.Fatalf("bad match %v %v", expected[k], r)
			}
			seen[id] = true
			counts[d.Winner]++
		}
		t.Logf("closed=%v connections=%d actual=%v", closed, len(rows), counts)
		if len(rows) != count || counts["A"] != counts["B"] {
			t.Fatalf("unexpected count: %v", counts)
		}
		if !closed && (stats["uploadTotal"] != float64(count) || stats["downloadTotal"] != float64(count)) {
			t.Fatal("wrong totals")
		}
	}
	verify(false)
	for _, c := range clients {
		c.Close()
	}
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		v, _ := p.connections(t.Context(), true)
		if len(arr(v["connections"])) == count {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	verify(true)
	s := newServer("127.0.0.1:39991", core)
	s.expect(t, 200, "DELETE", "/api/history", "")
	if len(arr(s.expect(t, 200, "GET", "/api/history", "")["connections"])) != 0 {
		t.Fatal("clear failed")
	}
}
func TestUDPTrace(t *testing.T) {
	t.Run("IPv4", func(t *testing.T) { testUDPTrace(t, "203.0.113.17:443", "ip") })
	t.Run("Domain", func(t *testing.T) { testUDPTrace(t, "stable.example.org:443", "node") })
}

func testUDPTrace(t *testing.T, address, want string) {
	core, _ := traceCore(t, true)
	p := core.current()
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", p.port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(7 * time.Second))
	c.Write([]byte{5, 1, 0})
	recv(c, 2)
	c.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	recv(c, 3)
	bound, _, err := readDest(c)
	if err != nil {
		t.Fatal(err)
	}
	s, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(bound[len(bound)-2:]))})
	if err != nil {
		t.Fatal(err)
	}
	s.SetDeadline(time.Now().Add(5 * time.Second))
	defer s.Close()
	dst, _ := encodeDest(address)
	s.Write(append(append([]byte{0, 0, 0}, dst...), "echo-test"...))
	msg := make([]byte, 1000)
	if n, err := s.Read(msg); err != nil || !bytes.HasSuffix(msg[:n], []byte("echo-test")) {
		t.Fatalf("UDP: %v", err)
	}
	stats, err := p.connections(t.Context(), false)
	if err != nil || len(arr(stats["connections"])) != 1 {
		t.Fatalf("UDP stats %v %v", stats, err)
	}
	row := asMap(arr(stats["connections"])[0])
	d, ok := row["decision"].(flowEvidence)
	if !ok || d.Winner == "" || d.Attempts[0].State != "answered" || d.DNSMode != want {
		t.Fatalf("UDP: %v", row)
	}
}

func TestFlowDNSHandoff(t *testing.T) {
	p := newPool()
	defer p.cancel()
	cfg := map[string]any{"outbounds": []any{
		map[string]any{"tag": "A", "type": "socks", "version": "5"},
		map[string]any{"tag": "B", "type": "socks", "version": "4"},
	}}
	if err := p.configure(cfg, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		node, target, want string
		exit               bool
	}{
		{"A", "example.org", "node", false},
		{"A", "203.0.113.5", "ip", false},
		{"A", "example.org", "exit", true},
		{"A", "2001:db8::2", "ip", true},
		{"B", "example.org", "", false},
		{"unknown", "example.org", "", false},
	} {
		if got := p.relayDNSMode(c.node, c.target, c.exit); got != c.want {
			t.Errorf("%s %s got %q, want %q", c.node, c.target, got, c.want)
		}
	}
	row := p.flows.start("a", newEngine(GroupPlan{Tag: "group", Type: "smart"}))
	row.udp("first")
	row.step("A", "forwarded", false)
	row.sentTo("A", "node")
	row.sentTo("B", "ip")
	if snapshot, _ := p.flows.snapshot("a"); snapshot.DNSMode != "node" {
		t.Fatal("unrelated attempt replaced winner evidence")
	}
	row.udp("second")
	row.step("B", "forwarded", false)
	row.sentTo("B", "ip")
	if snapshot, _ := p.flows.snapshot("a"); !snapshot.Multiple || snapshot.DNSMode != "" || snapshot.Winner != "" {
		t.Fatal("ambiguous datagram destinations kept a single DNS mode")
	}
}

func TestFlowDNSInternalRelay(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var rows []any
		for _, tag := range []string{"Smart", "chain", "external"} {
			rows = append(rows, result{
				"chains":   []string{tag, "selector"},
				"timeline": result{"dnsPath": result{"mode": "node"}},
			})
		}
		reply(w, 200, result{"connections": rows})
	}))
	defer srv.Close()
	p := newPool()
	defer p.cancel()
	p.engines = []*engine{newEngine(GroupPlan{Tag: "Smart", Type: "smart"})}
	p.chainIngress = map[string]*engine{"private": newEngine(GroupPlan{Tag: "chain", Type: "chain"})}
	proc := &process{target: &target{pool: p, address: strings.TrimPrefix(srv.URL, "http://"), secret: "test"}}
	for _, closed := range []bool{false, true} {
		stats, err := proc.connections(t.Context(), closed)
		if err != nil || len(arr(stats["connections"])) != 3 {
			t.Fatal("missing records", err)
		}
		for i, raw := range arr(stats["connections"]) {
			mode := asMap(asMap(asMap(raw)["timeline"])["dnsPath"])["mode"]
			if mode != []string{"relay", "relay", "node"}[i] {
				t.Fatalf("row %d: %v", i, mode)
			}
		}
	}
}

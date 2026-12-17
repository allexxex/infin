//go:build !infin_router

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRuleNotifications(t *testing.T) {
	c, doc := traceCore(t, false)
	s := newServer("127.0.0.1:22001", c)
	const path = "/api/rule-notices"
	req := s.request("GET", path, "")
	req.Header.Del("Authorization")
	if s.serve(req).Code != 401 {
		t.Fatal("private feed is not authenticated")
	}
	if len(arr(s.expect(t, 200, "GET", path, "")["rows"])) != 0 {
		t.Fatal("unmarked default")
	}
	dnsPort := fixtureDNS(t, 23)
	cfg := func(out string) configRequest {
		d := doc(out)
		for k, v := range map[string]string{
			"dns": fmt.Sprintf(`{"servers":[{"tag":"fixture","type":"udp","server":"127.0.0.1","server_port":%d}],"rules":[{"domain":["deny.test"],"action":"reject","infin_notice":{"rule":2,"text":"拒绝","seconds":300}}],"final":"fixture"}`, dnsPort),
			"route": fmt.Sprintf(`{"rules":[
    {"domain":["deny.test"],"action":"reject","infin_notice":{"rule":2,"text":"拒绝","seconds":300}},
    {"domain":["quiet.test"],"action":"reject","infin_notice":{"rule":4,"text":"短连接","seconds":0}},
    {"type":"logical","mode":"or","rules":[{"domain":["stable.example.org"]},{"domain":["fast.test"]}],"outbound":"Smart %s","action":"route","infin_notice":{"rule":1,"text":"组 %s","seconds":2}}
   ],"final":"Smart B","infin_final_notice":{"rule":0,"text":"其他","seconds":300}}`, out, out),
		} {
			var o map[string]any
			if json.Unmarshal([]byte(v), &o) != nil {
				t.Fatal("test document")
			}
			d.Config[k] = o
		}
		return d
	}
	if err := c.apply(t.Context(), cfg("A"), true); err != nil {
		t.Fatal(err)
	}
	p := c.current()
	if s.expect(t, 200, "GET", "/api/status", "")["ruleNotices"] != true {
		t.Fatal("not armed")
	}
	read := func(method string, expected int) []any {
		t.Helper()
		page := s.expect(t, 200, method, path, "")
		rows := arr(page["rows"])
		if len(rows) != expected {
			t.Fatalf("got %d notices, want %d (%v)", len(rows), expected, page)
		}
		raw, _ := json.Marshal(page)
		if strings.Contains(string(raw), ".test") || strings.Contains(string(raw), "127.0.0.1") || strings.Contains(string(raw), "example.org") {
			t.Fatal("trace data in feed")
		}
		for i, row := range rows {
			if i > 0 && asMap(row)["id"].(float64)+1 != asMap(rows[i-1])["id"] {
				t.Fatal("unstable event order")
			}
		}
		return rows
	}
	send := func(host, want string) {
		t.Helper()
		conn, err := traceClient(p, host)
		if err != nil {
			if want == "" {
				return
			}
			t.Fatal(err)
		}
		defer conn.Close()
		if want == "" {
			conn.SetDeadline(time.Now().Add(2 * time.Second))
			conn.Write([]byte{1})
			if _, err := recv(conn, 1); err == nil {
				t.Fatal("unexpected reply to rejected connection")
			}
			return
		}
		if traceRead(t, conn, 1) != want {
			t.Fatal("changed forwarding")
		}
	}
	read("GET", 0)
	if _, err := p.call(t.Context(), "POST", "/infin/dns", []byte(`{"name":"deny.test","type":"A"}`)); err != nil {
		t.Log("DNS reject returned non-success")
	}
	n := asMap(read("GET", 1)[0])
	if n["rule"] != float64(2) || n["dns"] != true || n["text"] != "拒绝" {
		t.Fatal("incorrect DNS alert")
	}
	send("deny.test", "")
	read("GET", 1)
	send("stable.example.org", "A")
	send("fast.test", "A")
	send("fallback.test", "B")
	rows := read("GET", 3)
	if asMap(rows[0])["rule"] != float64(0) || asMap(rows[1])["text"] != "组 A" {
		t.Fatal("FINAL or OR not reported")
	}
	read("DELETE", 0)
	send("deny.test", "")
	send("fallback.test", "B")
	read("GET", 0)
	time.Sleep(2100 * time.Millisecond)
	send("stable.example.org", "A")
	read("GET", 1)
	for i := 0; i < 35; i++ {
		send("quiet.test", "")
	}
	read("GET", 32)
	next := cfg("B")
	next.HotOnly = true
	if err := c.applyIfCurrent(t.Context(), next, true, p.cmd.Process.Pid, nil); err != nil {
		t.Fatal(err)
	}
	if c.current() != p || p.hot.revision.Load() != 1 {
		t.Fatal("restarted")
	}
	read("GET", 0)
	send("stable.example.org", "B")
	newest := asMap(read("GET", 1)[0])
	if newest["text"] != "组 B" || newest["id"] != float64(1) {
		t.Fatal("previous notification leaked into new table")
	}
}

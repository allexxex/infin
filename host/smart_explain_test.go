package main

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func previewForTest(t *testing.T, e *engine, network, host string) (result, []result) {
	t.Helper()
	p, err := e.explain(network, host)
	if err != nil {
		t.Fatal(err)
	}
	rows := p["candidates"].([]result)
	if p["ok"] != true || p["network"] != network || p["group"] != e.plan.Tag ||
		len(rows) == 0 || rows[0]["name"] != p["chosen"] || rows[0]["eligible"] != true {
		t.Fatal("inconsistent preview", p)
	}
	return p, rows
}

func TestExplainReadOnly(t *testing.T) {
	// Include expired entries in full caches. Previewing must not clean them
	// up, evict other sites, or replace them with new entries.
	old := time.Now().Add(-time.Minute)
	fixture := func() *engine {
		e := scoreFixture()
		e.exploreIn["tcp"] = 0
		e.pin, e.pinEnd, e.avoid["A"] = "B", old, old
		e.sites["tcp:1.1.1.1"] = &affinity{Until: old, Member: "B", Chosen: "B"}
		e.networks["tcp:"+asnSite("1.1.1.1")] = &networkAffinity{until: old, member: "B"}
		for i := 1; i < 4096; i++ {
			key := fmt.Sprint(i)
			e.sites[key] = &affinity{Until: old}
			if i < 1024 {
				e.networks[key] = &networkAffinity{until: old}
			}
		}
		return e
	}
	e, want := fixture(), fixture()
	for range 10 {
		for _, host := range []string{"1.1.1.1", "openai.com"} {
			p, rows := previewForTest(t, e, "tcp", host)
			if p["uncertain"] != true || p["chosen"] != "A" || p["pinned"] != "" ||
				rows[0]["level"] != 0 || rows[0]["known"] != false || math.Abs(rows[0]["score"].(float64)-385) > .001 {
				t.Fatal(p)
			}
			p, _ = previewForTest(t, e, "udp", host)
			if p["uncertain"] != false || p["chosen"] != "A" {
				t.Fatal(p)
			}
		}
	}
	if !reflect.DeepEqual(e, want) {
		t.Fatal("preview modified the engine")
	}
	// With only one close alternative the real exploration is predictable.
	if first := e.order("tcp", "1.1.1.1")[0]; first != "B" || e.exploreIn["tcp"] == 0 {
		t.Fatal("preview consumed exploration")
	}
}

func TestExplainMatchesSiteRanking(t *testing.T) {
	e := newEngine(GroupPlan{Tag: "S", Type: "smart", Outbounds: []string{"A", "B"}, Priority: "A:0.9", Tolerance: 8})
	e.record("tcp", "", "A", 100*time.Millisecond, true)
	e.record("tcp", "", "B", 115*time.Millisecond, true)
	e.order("tcp", "@openai")
	e.record("tcp", "@openai", "A", 90*time.Millisecond, true)
	e.recordLoss("A", .01)
	p, rows := previewForTest(t, e, "tcp", "Api.ChatGPT.COM.")
	a := rows[0]
	if p["site"] != "@openai" || p["chosen"] != "A" || p["reason"] != "沿用站点线路" || p["tolerance"] != 8 ||
		a["score"].(float64) <= rows[1]["score"].(float64) || a["siteMs"] != 90. || a["priority"] != .9 ||
		math.Abs(a["lossMs"].(float64)-50) > 1 || a["known"] != true {
		t.Fatal(p)
	}
	if e.order("tcp", "@openai")[0] != p["chosen"] {
		t.Fatal("affinity diverged")
	}
	p, _ = previewForTest(t, e, "tcp", "other.example")
	if p["chosen"] != "B" || p["chosen"] != e.order("tcp", "other.example")[0] {
		t.Fatal("site isolation", p)
	}
	p, rows = previewForTest(t, e, "udp", "www.openai.com")
	if p["chosen"] != "A" || p["chosen"] != e.order("udp", "@openai")[0] ||
		rows[0]["known"] != true || rows[0]["lossMs"] != 0. || rows[0]["siteMs"] != 0. {
		t.Fatal("UDP inherited TCP site history or retransmissions", p)
	}
	for range 2 {
		e.record("tcp", "@openai", "A", time.Second, true)
	}
	p, rows = previewForTest(t, e, "tcp", "api.openai.com")
	if rows[1]["level"] != 1 || rows[1]["reason"] != "站点连续慢响应" || p["reason"] != rows[1]["reason"] ||
		p["chosen"] != "B" || p["chosen"] != e.order("tcp", "@openai")[0] {
		t.Fatal("missed site demotion", p)
	}
}

func TestExplainControlsAndLevels(t *testing.T) {
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"avoid", "fail", "late", "unknown", "ok"}, EvaluateBeforeUse: true})
	e.record("tcp", "", "ok", 550*time.Millisecond, true)
	e.order("tcp", "site.test")
	e.lostRace("site.test", "late")
	e.record("tcp", "site.test", "fail", 0, false)
	if err := e.control("avoid", "avoid", 0); err != nil {
		t.Fatal(err)
	}
	p, rows := previewForTest(t, e, "tcp", "site.test")
	if p["initialCheck"] != "waiting" || e.firstReady != nil || p["evaluateBeforeUse"] != true {
		t.Fatal("started first-use checks", p)
	}
	order, regular := e.orderedCandidates("tcp", "site.test")
	if regular != 4 || !reflect.DeepEqual(order, []string{"ok", "unknown", "late", "fail", "avoid"}) {
		t.Fatal(order, regular)
	}
	for i, name := range order {
		if rows[i]["name"] != name || rows[i]["level"] != []int{0, 0, 1, 2, 3}[i] || rows[i]["eligible"] != true ||
			rows[i]["reason"] != []string{"", "", "建立连接慢", "连接失败", "临时避开"}[i] {
			t.Fatal(p)
		}
	}
	if err := e.control("pin", "fail", 60); err != nil {
		t.Fatal(err)
	}
	p, rows = previewForTest(t, e, "tcp", "site.test")
	if p["pinned"] != "fail" || p["chosen"] != "fail" || p["reason"] != "临时固定" ||
		p["uncertain"] != false || len(e.order("tcp", "site.test")) != 1 {
		t.Fatal(p)
	}
	for _, row := range rows[1:] {
		if row["eligible"] != false {
			t.Fatal("pin allowed fallback", p)
		}
	}
}

func TestExplainASAndSlowTransfers(t *testing.T) {
	e := scoreFixture()
	e.order("tcp", "1.1.1.1")
	e.exploreIn["tcp"] = 0
	p, _ := previewForTest(t, e, "tcp", "1.0.0.1")
	if p["reason"] != "同自治系统复用" || p["chosen"] != "A" || p["uncertain"] != false {
		t.Fatal(p)
	}
	e.recordTransfer("1.1.1.1", "A", 100*time.Millisecond)
	for range 2 {
		e.recordTransfer("1.1.1.1", "A", time.Second)
	}
	p, rows := previewForTest(t, e, "tcp", "1.1.1.1")
	if rows[1]["reason"] != "下载持续变慢" || p["chosen"] != "B" || p["chosen"] != e.order("tcp", "1.1.1.1")[0] {
		t.Fatal(p)
	}
	e.recordTransfer("1.1.1.1", "B", time.Second)
	p, _ = previewForTest(t, e, "tcp", "1.1.1.1")
	u, _ := previewForTest(t, e, "udp", "1.1.1.1")
	if p["limited"] != true || u["limited"] != false {
		t.Fatal(p, u)
	}
}

func TestExplainBoundedOutputAndConcurrency(t *testing.T) {
	var names []string
	for i := range 1024 {
		names = append(names, fmt.Sprint(i))
	}
	e := newEngine(GroupPlan{Type: "smart", Outbounds: names})
	e.record("tcp", "", "1023", time.Millisecond, true)
	p, rows := previewForTest(t, e, "tcp", "large.example")
	if p["total"] != 1024 || len(rows) != 64 || p["chosen"] != "1023" {
		t.Fatal("result truncated before ranking")
	}
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				if i == 0 {
					n := e.order("tcp", "large.example")[0]
					e.record("tcp", "large.example", n, 20*time.Millisecond, true)
				} else if p, err := e.explain("tcp", "large.example"); err != nil || p["chosen"] != "1023" {
					t.Errorf("inconsistent concurrent preview: %v %v", err, p["chosen"])
				}
			}
		}()
	}
	wg.Wait()
}

func TestExplainSiteValidation(t *testing.T) {
	for host, site := range map[string]string{
		"localhost": "localhost", "www.google.co.uk.": "@google", "office.com": "@ms",
		"xn--fsq.com": "xn--fsq.com", "p.Example.co.uk": "example.co.uk",
		"192.0.2.1": "192.0.2.1", "2001:0DB8::1": "2001:db8::1", "::ffff:192.0.2.1": "192.0.2.1",
	} {
		if got := explainSite(host); got != site {
			t.Errorf("%q: %q, want %q", host, got, site)
		}
	}
	for _, bad := range []string{
		"", ".", "..", "example.org..", ".example", "a..com", "x_.com", "a.-b", "x-.com", "例.com",
		" a.com", "a.com ", "a.com\n", "a\x00.com", "a\\b.com", "@google", "https://a.com", "a.com:443",
		"[::1]", "[::1]:53", "fe80::1%en0", "192.0.2.1.", "1.2.3.999", "127.1", "0001", "x.123",
		"a.com/path", "user@a.com", "a.com?token=x", "a.com#secret", "a%2Fb.com", "*.example",
		strings.Repeat("a", 64) + ".test", strings.Repeat("a.", 127) + "b",
	} {
		if got := explainSite(bad); got != "" {
			t.Errorf("invalid host accepted: %q", bad)
		}
	}
}

func TestExplainRescue(t *testing.T) {
	e := newEngine(GroupPlan{Tag: "smart", Type: "smart", Outbounds: []string{"A", "B"}, Tolerance: 50})
	e.exploreIn["tcp"], e.exploreIn["udp"] = 3, 3
	check := func(network, mode, next string, delay int64, alternatives int) {
		t.Helper()
		got, _ := previewForTest(t, e, network, "www.example.org")
		want := result{"mode": mode, "next": next, "delayMs": delay, "alternatives": alternatives}
		if !reflect.DeepEqual(got["rescue"], want) {
			t.Fatalf("%s: rescue %v, want %v", network, got["rescue"], want)
		}
	}
	check("tcp", "parallel", "B", 800, 0)
	for _, row := range []struct{ ms, want int64 }{{1, 120}, {160, 240}, {5000, 2500}} {
		e.handshake = nil
		e.rememberDial("A", time.Duration(row.ms)*time.Millisecond)
		check("tcp", "parallel", "B", row.want, 0)
	}
	check("udp", "udp", "B", 0, 0)
	e.avoid["B"] = time.Now().Add(time.Hour)
	check("tcp", "serial", "B", 0, 0)
	e.pin = "B"
	e.pinEnd = time.Now().Add(time.Hour)
	check("tcp", "pinned", "", 0, 0)
	check("udp", "pinned", "", 0, 0)
	e.pin = ""
	delete(e.avoid, "B")
	e.exploreIn["tcp"] = 0
	check("tcp", "explore", "", 0, 1)
	if e.exploreIn["tcp"] != 0 {
		t.Fatal("explanation consumed exploration")
	}
	e = newEngine(GroupPlan{Tag: "single", Type: "smart", Outbounds: []string{"Only"}})
	check("udp", "single", "", 0, 0)
	check("tcp", "single", "", 0, 0)
}

func TestExplainUDPDistinguishesTCPHint(t *testing.T) {
	e := newEngine(GroupPlan{Tag: "smart", Type: "smart", Outbounds: []string{"A"}})
	check := func(protocolKnown, hint bool) {
		t.Helper()
		_, rows := previewForTest(t, e, "udp", "example.org")
		if rows[0]["protocolKnown"] != protocolKnown || rows[0]["tcpHint"] != hint {
			t.Fatalf("bad UDP evidence %v", rows)
		}
	}
	check(false, false)
	e.record("tcp", "example.org", "A", 20*time.Millisecond, true)
	check(false, true)
	e.order("udp", "example.org")
	e.record("udp", "example.org", "A", 0, false)
	// A site-local failure demotes the route for this destination only.
	check(false, true)
	_, rows := previewForTest(t, e, "udp", "example.org")
	if rows[0]["level"] != 2 {
		t.Fatal("site failure missing")
	}
	e.record("udp", "other.example", "A", 0, false)
	check(false, false)
	e.record("udp", "example.org", "A", 30*time.Millisecond, true)
	check(true, false)
}

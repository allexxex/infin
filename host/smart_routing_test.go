package main

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestSmartSiteIsolation(t *testing.T) {
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"A", "B"}, Tolerance: 50})
	e.record("tcp", "", "A", 100*time.Millisecond, true)
	e.record("tcp", "", "B", 105*time.Millisecond, true)
	for _, site := range []string{"video.example", "mail.example"} {
		if n := e.order("tcp", site)[0]; n != "A" {
			t.Fatalf("%s chose %s", site, n)
		}
	}
	e.record("tcp", "video.example", "A", time.Second, true)
	if e.order("tcp", "video.example")[0] != "A" || e.order("tcp", "mail.example")[0] != "A" {
		t.Fatal("a single late reply moved a site", e.snapshot())
	}
	e.record("tcp", "video.example", "A", time.Second, true)
	if e.order("tcp", "video.example")[0] != "B" || e.order("tcp", "mail.example")[0] != "A" {
		t.Fatal("confirmed degradation must be site specific", e.snapshot())
	}
	e.record("tcp", "video.example", "B", 85*time.Millisecond, true)
	events := e.snapshot()["decisions"].([]result)
	last := events[0]
	if last["from"] != "A" || last["to"] != "B" || last["site"] != "video.example" || last["ms"] != int64(85) || last["reason"] != "站点连续慢响应" {
		t.Fatal("wrong decision details", last)
	}
	if e.metric("tcp", "A").Ms > 101 {
		t.Fatal("spike escaped into global mean")
	}
	if e.order("udp", "video.example")[0] != "A" {
		t.Fatal("TCP site history leaked to UDP")
	}
}

func TestSmartIsolateFailures(t *testing.T) {
	e := scoreFixture()
	for _, site := range []string{"a.test", "b.test"} {
		e.order("tcp", site)
	}
	e.record("tcp", "a.test", "A", 0, false)
	if e.order("tcp", "a.test")[0] != "B" || e.order("tcp", "b.test")[0] != "A" || e.metric("tcp", "A").Blocked.After(time.Now()) {
		t.Fatal("single host failure penalized all locations", e.snapshot())
	}
	e.record("tcp", "b.test", "A", 0, false)
	if !e.metric("tcp", "A").Blocked.After(time.Now()) {
		t.Fatal("unrelated failures must corroborate each other")
	}
	e.record("tcp", "", "A", 25*time.Millisecond, true)
	if e.metric("tcp", "A").Blocked.After(time.Now()) {
		t.Fatal("probe did not restore node eligibility")
	}
	if e.order("tcp", "a.test")[0] != "B" {
		t.Fatal("general probe forgot site-specific outage")
	}
}

func TestSmartUnhealthyLatency(t *testing.T) {
	e := scoreFixture()
	e.order("tcp", "stream.example")
	for i := 0; i < 3; i++ {
		e.record("tcp", "stream.example", "A", 10*time.Second, true)
		if i < 2 && e.metric("tcp", "A").Blocked.After(time.Now()) {
			t.Fatal("quarantined too early")
		}
	}
	if !e.metric("tcp", "A").Blocked.After(time.Now()) || e.order("tcp", "new.site")[0] != "B" {
		t.Fatal("chronically slow route stayed eligible")
	}
	if e.metric("tcp", "A").Bad != 0 {
		t.Fatal("successful slow responses counted as errors")
	}
	e.record("tcp", "", "A", 10*time.Millisecond, true)
	if e.metric("tcp", "A").Blocked.After(time.Now()) {
		t.Fatal("normal delay did not clear cooldown")
	}
}

func TestSmartExplorationAndConcurrentAffinity(t *testing.T) {
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"A", "B", "far"}})
	for _, ms := range []int{3, 100} {
		e = newEngine(e.plan)
		e.record("tcp", "", "A", time.Duration(ms)*time.Millisecond, true)
		e.record("tcp", "", "B", time.Duration(float64(ms)*1.05*1e6), true)
		e.record("tcp", "", "far", time.Second, true)
		counts := map[string]int{}
		for i := 0; i < 100; i++ {
			site := fmt.Sprintf("site-%d", i)
			first := e.order("tcp", site)[0]
			counts[first]++
			if e.order("tcp", site)[0] != first {
				t.Fatal("exploration immediately changed route")
			}
		}
		if counts["A"] == 0 || counts["B"] == 0 || counts["far"] != 0 {
			t.Fatal("wrong candidate distribution", counts)
		}
		t.Logf("nearby candidates at %d ms, 100 new sites: %v", ms, counts)
	}
	e.exploreIn["tcp"] = 0
	var wg sync.WaitGroup
	answers := make(chan string, 40)
	for range 40 {
		wg.Add(1)
		go func() { defer wg.Done(); answers <- e.order("tcp", "parallel.example")[0] }()
	}
	wg.Wait()
	close(answers)
	first := <-answers
	for member := range answers {
		if first != member {
			t.Fatal("same site used multiple simultaneous exits")
		}
	}
	if len(e.snapshot()["decisions"].([]result)) != 80 {
		t.Fatal("decision retention limit")
	}
}

func TestSmartValidatedProbePreference(t *testing.T) {
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"unknown", "verified"}, EvaluateBeforeUse: true})
	e.record("tcp", "", "verified", 510*time.Millisecond, true)
	for i := 0; i < 30; i++ {
		if e.order("tcp", fmt.Sprint(i))[0] != "verified" {
			t.Fatal("untested route beat a valid check")
		}
	}
	e.record("tcp", "", "verified", time.Second, false)
	if e.order("tcp", "rescue")[0] != "unknown" {
		t.Fatal("failed checks should not trap new requests")
	}
}

func TestSmartManualBandwidthHint(t *testing.T) {
	e := scoreFixture()
	e.record("tcp", "", "A", 100*time.Millisecond, true)
	e.record("tcp", "", "B", 100*time.Millisecond, true)
	e.recordSpeed("A", 65_536)
	e.recordSpeed("B", 8<<20)
	now := time.Now()
	a, b := e.score("tcp", "A", now), e.score("tcp", "B", now)
	if a <= b || a > 109 || b < 91 || len(e.transfers) != 0 || e.order("tcp", "fresh")[0] != "B" {
		t.Fatal("speed hint must stay weak, independent of site data", a, b)
	}
	before := e.metric("tcp", "A").Speed
	e.recordSpeed("A", 0)
	if e.metric("tcp", "A").Speed != before {
		t.Fatal("partial sample overwrote valid speed")
	}
	e.metric("tcp", "A").SpeedAt = now.Add(-time.Hour)
	if e.score("tcp", "A", now) > 100.5 {
		t.Fatal("stale hint still weighted")
	}
}

func TestSmartControlsAndExpiry(t *testing.T) {
	e := scoreFixture()
	for _, invalid := range []struct {
		action, node string
		seconds      int
	}{
		{"pin", "C", 0}, {"pin", "A", -1}, {"avoid", "B", 86401}, {"reset", "B", 0}, {"unknown", "B", 0}} {
		if e.control(invalid.action, invalid.node, invalid.seconds) == nil {
			t.Fatal("invalid control was accepted", invalid)
		}
	}
	e.order("tcp", "site")
	if err := e.control("pin", "B", 20); err != nil {
		t.Fatal(err)
	}
	if order := e.order("tcp", "site"); len(order) != 1 || order[0] != "B" {
		t.Fatal("pin was not strict", order)
	}
	if e.snapshot()["pinnedUntil"].(int64) <= time.Now().UnixMilli() {
		t.Fatal("pin expiration missing")
	}
	e.pinEnd = time.Now().Add(-time.Second)
	if e.order("tcp", "site")[0] != "A" || e.snapshot()["pinned"] != "" {
		t.Fatal("expired pin persisted")
	}
	if err := e.control("avoid", "A", 30); err != nil {
		t.Fatal(err)
	}
	e.record("tcp", "", "B", 0, false)
	if order := e.order("tcp", "site"); order[0] != "B" || order[1] != "A" {
		t.Fatal("avoided member must be last resort")
	}
	e.avoid["A"] = time.Now().Add(-time.Second)
	if e.order("tcp", "site")[0] != "A" || len(e.snapshot()["avoided"].([]string)) != 0 {
		t.Fatal("avoid did not expire")
	}
	if err := e.control("pin", "A", 0); err != nil {
		t.Fatal(err)
	}
	if err := e.control("avoid", "A", 0); err != nil {
		t.Fatal(err)
	}
	if e.snapshot()["pinned"] != "" {
		t.Fatal("conflicting pin remained")
	}
	if err := e.control("reset", "", 0); err != nil || len(e.snapshot()["avoided"].([]string)) != 0 {
		t.Fatal("failed to reset controls")
	}
}

func TestSmartNetworkAffinity(t *testing.T) {
	const a, b, c = "1.1.1.1", "1.0.0.1", "1.1.1.2"
	if asnSite(a) == "" || asnSite(a) != asnSite(b) || asnSite(a) != asnSite(c) {
		t.Fatal("ASN fixture addresses no longer match")
	}
	if service(a) != a || service(b) != b {
		t.Fatal("per-IP identity lost")
	}
	e := scoreFixture()
	e.order("tcp", a)
	e.exploreIn["tcp"] = 0
	if e.order("tcp", b)[0] != "A" {
		t.Fatal("ASN was split during exploration")
	}
	e.record("tcp", a, "A", 0, false)
	if e.order("tcp", a)[0] != "B" || e.order("tcp", b)[0] != "A" {
		t.Fatal("one IP affected its peers")
	}
	e.record("tcp", b, "A", 0, false)
	if e.order("tcp", c)[0] != "B" || e.metric("tcp", "A").Blocked.After(time.Now()) {
		t.Fatal("could not isolate same-ASN failure")
	}
}

func TestSmartRegisteredServices(t *testing.T) {
	for _, host := range []string{"www.google.co.jp", "www.google.co.uk", "google.com.br", "google.fr", "youtube.com", "i.ytimg.com"} {
		if service(host) != "@google" {
			t.Fatal(host)
		}
	}
	if service("mail.google.invalid") == "@google" || service("a.appspot.com") == service("b.appspot.com") || service("x.web.app") == service("y.web.app") || service("google.com.example.org") == "@google" {
		t.Fatal("unrelated sites merged")
	}
}

func TestSmartServiceNames(t *testing.T) {
	for key, domains := range map[string][]string{
		"@google": {"FONTS.GOOGLEAPIS.COM.", "www.googleapis.com", "oauth2.googleapis.com", "youtube.com", "rr1.googlevideo.com", "www.recaptcha.net", "google.co.uk"},
		"@ms":     {"login.microsoftonline.com", "my.sharepoint.com", "account.microsoft.com", "login.live.com", "my.outlook.com", "office.com"},
		"@openai": {"auth.openai.com", "chatgpt.com", "cdn.oaistatic.com", "files.oaiusercontent.com"},
	} {
		for _, website := range domains {
			if got := service(website); got != key {
				t.Errorf("service(%q) = %q, expected %q", website, got, key)
			}
		}
	}
	for _, domain := range []string{"appspot.com", "web.app", "azurewebsites.net", "github.io"} {
		if service("a."+domain) == service("b."+domain) {
			t.Errorf("third-party sites merged on %s", domain)
		}
	}
	for _, domain := range []string{"notgoogleapis.com", "foo.googleapis.com.invalid", "googleapis.example.com", "www.google.example", "live.com.example", "apps.web.app"} {
		if got := service(domain); got == "@google" || got == "@ms" || got == "@openai" {
			t.Errorf("incorrect service alias for %s: %s", domain, got)
		}
	}
	load := newEngine(GroupPlan{Type: "load-balance", Strategy: "persistent", Outbounds: []string{"a", "b"}})
	if load.siteKey("fonts.googleapis.com") == load.siteKey("www.googleapis.com") {
		t.Fatal("persistent load balancing must use the full hostname")
	}
}

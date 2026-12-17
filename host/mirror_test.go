package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestGuardRemote(t *testing.T) {
	var doc configRequest
	err := json.Unmarshal([]byte(`{"config":{"route":{"rule_set":[{"tag":"bad","url":"https://127.0.0.1/rules","type":"remote","format":"source"}]}}}`), &doc)
	if err != nil {
		t.Fatal(err)
	}
	if target, err := prepare(doc); err == nil {
		target.dispose()
		t.Fatal("private URL accepted")
	}
}
func TestPublicRules(t *testing.T) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" || os.Getenv("INFIN_TEST_PUBLIC_DOH") != "1" {
		t.Skip("opt-in public sample only")
	}
	prev := subscriptionDoH
	subscriptionDoH = true
	defer func() { subscriptionDoH = prev }()
	var req configRequest
	d := json.NewDecoder(strings.NewReader(`{"config":{"outbounds":[{"type":"direct","tag":"DIRECT"}],"route":{"final":"DIRECT","rules":[{"rule_set":"Github","outbound":"DIRECT","action":"route"}],"rule_set":[{"tag":"Github","type":"remote","format":"binary","url":"https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-github.srs","update_interval":"1h","http_client":{"detour":"DIRECT"}}]}}}`))
	d.UseNumber()
	if err := d.Decode(&req); err != nil {
		t.Fatal(err)
	}
	// Exercise the same version detection, validating cache, mirror and
	// readiness path as a normal launch. No stored data from a previous run.
	c := findCore(path)
	defer c.stop(true)
	c.resources.init(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	if err := c.apply(ctx, req, true); err != nil {
		st := c.resources.snapshot(false)["entries"].([]ruleStatus)
		if len(st) > 0 {
			t.Fatalf("public rule-set: %v (%s)", err, st[0].Reason)
		}
		t.Fatal(err)
	}
	p := c.current()
	if p == nil {
		t.Fatal("public rule-set: no live kernel")
	}
	if _, err := p.call(ctx, "GET", "/proxies", nil); err != nil {
		t.Fatal("public rule-set: controller unavailable")
	}
	snapshot := c.resources.snapshot(false)
	rows := snapshot["entries"].([]ruleStatus)
	if len(rows) != 1 || rows[0].Fallback || rows[0].Reason != "" || len(rows[0].SHA256) != 64 || rows[0].Tag != "Github" || !rows[0].Stored || snapshot["files"] != 1 {
		t.Fatal("public rule-set was not validated and cached as a fresh response")
	}
	t.Logf("public sample verified, stored %d bytes", snapshot["bytes"])
}

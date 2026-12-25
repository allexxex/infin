package tunnel

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fileProfile(ports []int) (map[string]any, map[string]any) {
	m := sample("smart", ports, true)
	out := arr(m["outbounds"])
	sel := func(i int, members ...string) map[string]any {
		return map[string]any{"type": "selector", "tag": fmt.Sprintf("group-%d", i), "outbounds": members, "default": members[0]}
	}
	m["outbounds"] = []any{out[0], out[1], sel(0, "edge-0", "edge-1"), sel(1, "edge-1", "edge-0"), sel(2, "group-0", "group-1", "direct"), out[3]}
	route := asMap(m["route"])
	route["final"] = "group-2"
	route["rules"] = append(arr(route["rules"]), map[string]any{"domain_suffix": []string{"example.org"}, "outbound": "group-1", "action": "route"})
	asMap(arr(asMap(m["dns"])["servers"])[1])["detour"] = "group-2"
	settings := map[string]any{
		"names": []string{"Hidden A", "Hidden B"},
		"kinds": []string{"smart", "smart", "selector"},
		"plans": []any{
			map[string]any{"tag": "group-0", "type": "smart", "outbounds": []string{"edge-0", "edge-1"}, "interval": 300, "priority": "Hidden B:0.7"},
			map[string]any{"tag": "group-1", "type": "smart", "outbounds": []string{"edge-1", "edge-0"}, "interval": 0, "scheduled": false},
		},
	}
	return m, settings
}

func checkAppleConfig(t *testing.T, config string) {
	t.Helper()
	if core := os.Getenv("SING_BOX_TEST"); core != "" {
		cmd := exec.Command(core, "check", "-c", "stdin")
		cmd.Stdin = strings.NewReader(config)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("core check failed %v %s", err, out)
		}
	}
}

// Stock 1.14.9 deliberately rejects infin_* fields. Keep the contract tests
// running without a binary, but never report their external check as passed.
func checkExtendedAppleConfig(t *testing.T, config string) {
	t.Helper()
	t.Run("infin-core", func(t *testing.T) {
		core := os.Getenv("SING_BOX_EXTENDED_TEST")
		if core == "" {
			t.Skip("SING_BOX_EXTENDED_TEST not set: generated configuration checked by the bridge only")
		}
		cmd := exec.Command(core, "check", "-c", "stdin")
		cmd.Stdin = strings.NewReader(config)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("extended core check failed %v %s", err, out)
		}
	})
}

func TestFilePolicyScopes(t *testing.T) {
	m, s := fileProfile([]int{12345, 12346})
	run, p, err := prepare(jsonText(m), "rules", jsonText(s))
	if err != nil || p == nil {
		t.Fatal(err)
	}
	defer p.cancel()
	if len(p.engines) != 2 || p.engines[0].priority["edge-1"] != 0.7 || p.engines[1].priority["edge-1"] == 0.7 {
		t.Fatal("priority leaked")
	}
	if strings.Contains(run, "Hidden") {
		t.Fatal("private names in runtime")
	}
	checkAppleConfig(t, run)
	for _, req := range []string{
		`{"action":"status"}`, `{"action":"reset","group":"group-2"}`,
		`{"action":"pin","group":"not-a-group","node":"edge-1"}`,
		`{"action":"pin","group":"group-0","node":"edge-2"}`,
		`{"action":"pin","group":"group-0","group":"group-1","node":"edge-0"}`,
		`{"action":"explain","host":"example.org"}`,
	} {
		if !strings.Contains(smartMessage(p, req), `"error"`) {
			t.Fatal("mistargeted command accepted", req)
		}
	}
	for _, pair := range []struct{ g, n string }{{"group-0", "edge-0"}, {"group-1", "edge-1"}} {
		msg := smartMessage(p, fmt.Sprintf(`{"action":"pin","group":"%s","node":"%s"}`, pair.g, pair.n))
		if strings.Contains(msg, `"error"`) || !strings.Contains(msg, `"pinned":"`+pair.n+`"`) {
			t.Fatal(msg)
		}
	}
	for i, e := range p.engines {
		msg := smartMessage(p, fmt.Sprintf(`{"action":"explain","host":"example.org","group":"group-%d"}`, i))
		want := fmt.Sprintf("edge-%d", i)
		if strings.Count(msg, `"chosen":"`+want+`"`) != 2 || strings.Contains(msg, "Hidden") || e.order("tcp", "example.org")[0] != want {
			t.Fatal("incorrect scope", msg)
		}
	}
	smartMessage(p, `{"action":"reset","group":"group-0"}`)
	if !strings.Contains(smartMessage(p, `{"action":"status","group":"group-1"}`), `"pinned":"edge-1"`) {
		t.Fatal("reset leaked")
	}
}
func TestFilePolicySafety(t *testing.T) {
	for i, change := range []func(map[string]any, map[string]any){
		func(m, s map[string]any) { asMap(arr(m["outbounds"])[0])["detour"] = "group-0" },
		func(m, s map[string]any) { asMap(arr(m["outbounds"])[0])["detour"] = "edge-6" },
		func(m, s map[string]any) { asMap(arr(m["outbounds"])[0])["detour"] = "direct" },
		func(m, s map[string]any) {
			asMap(arr(s["plans"])[0])["smartProbe"] = map[string]any{"url": "https://untrusted.invalid/generate_204"}
		},
		func(m, s map[string]any) { asMap(arr(m["outbounds"])[4])["outbounds"] = []string{"group-0", "group-2"} },
		func(m, s map[string]any) { asMap(arr(m["outbounds"])[4])["default"] = "edge-0" },
		func(m, s map[string]any) { asMap(arr(m["outbounds"])[2])["outbounds"] = []string{"edge-1", "edge-0"} },
		func(m, s map[string]any) { asMap(arr(asMap(m["route"])["rules"])[3])["outbound"] = "unknown" },
		func(m, s map[string]any) { asMap(arr(asMap(m["route"])["rules"])[3])["action"] = "hijack-dns" },
		func(m, s map[string]any) { asMap(arr(asMap(m["dns"])["servers"])[1])["detour"] = "group-1" },
		func(m, s map[string]any) { asMap(arr(s["plans"])[0])["priority"] = "(:1" },
		func(m, s map[string]any) { asMap(arr(s["plans"])[0])["tag"] = "group-1" },
		func(m, s map[string]any) { asMap(arr(s["plans"])[0])["outbounds"] = []string{"edge-1", "edge-0"} },
		func(m, s map[string]any) { s["plans"] = arr(s["plans"])[:1] },
		func(m, s map[string]any) { s["unknown"] = true },
		func(m, s map[string]any) { asMap(arr(m["inbounds"])[0])["listen"] = "127.0.0.1" },
	} {
		m, s := fileProfile([]int{1, 2})
		change(m, s)
		if _, p, err := prepare(jsonText(m), "rules", jsonText(s)); p != nil || err == nil {
			if p != nil {
				p.cancel()
			}
			t.Fatalf("malformed policy accepted %d", i)
		}
	}
}

// Check the three link-import variants against the extension's allowlist.
// prepare validates and compiles the configuration without launching a core.
func TestWebImportChains(t *testing.T) {
	dir := os.Getenv("INFIN_APPLE_TEST_DIR")
	if dir == "" {
		t.Skip("run Tests/offline.cjs --fixture to generate web chain fixtures")
	}
	data, err := os.ReadFile(filepath.Join(dir, "web-chains.json"))
	if err != nil {
		t.Fatal(err)
	}
	var chains []struct {
		Outbounds, Rules []any
		Settings         map[string]any
		Final            string
	}
	if err := json.Unmarshal(data, &chains); err != nil || len(chains) != 6 {
		t.Fatal("missing web import fixtures", err)
	}
	for i, chain := range chains {
		m := sample("smart", []int{12345, 12346}, true)
		m["outbounds"] = chain.Outbounds
		route := asMap(m["route"])
		route["final"] = chain.Final
		route["rules"] = append(arr(route["rules"]), chain.Rules...)
		asMap(arr(asMap(m["dns"])["servers"])[1])["detour"] = chain.Final
		run, p, err := prepare(jsonText(m), "rules", jsonText(chain.Settings))
		if err != nil || p == nil {
			t.Fatalf("import %d rejected: %v", i, err)
		}
		p.cancel()
		var generated map[string]any
		if json.Unmarshal([]byte(run), &generated) != nil || strings.Contains(run, "JP-01") {
			t.Fatalf("import %d has invalid output or leaked a node label", i)
		}
		if (p.exits != nil) != (i >= 3) {
			t.Fatalf("unexpected exit state for import %d", i)
		}
		linked := 0
		for _, item := range arr(generated["outbounds"]) {
			if asMap(item)["detour"] != nil {
				linked++
			}
		}
		if linked < []int{1, 2, 1, 2, 2, 1}[i] {
			t.Fatalf("import %d lost a chain hop", i)
		}
		checkAppleConfig(t, run)
	}
}

func TestFileChainSwiftContract(t *testing.T) {
	dir := os.Getenv("INFIN_APPLE_TEST_DIR")
	if dir == "" {
		t.Skip("run test.sh to generate Foundation fixtures")
	}
	read := func(kind string) string {
		b, err := os.ReadFile(filepath.Join(dir, kind+"-chain.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	run, p, err := prepare(read("runtime"), "rules", read("settings"))
	if err != nil || p == nil {
		t.Fatal("chain rejected", err)
	}
	defer p.cancel()
	checkAppleConfig(t, run)
	if len(p.engines) != 2 || p.users["edge-3"] == "" || strings.Contains(run, "Relay") {
		t.Fatal("wrong chain mapping")
	}
	target := p.engines[1].plan.probeTarget("edge-3")
	if target.URL != "https://cp.cloudflare.com/generate_204" || target.TimeoutMS != 1250 {
		t.Fatal("lost probe settings")
	}
}

// Cross-language contract exercised by test.sh. Only the synthetic example
// generated by FileLayoutTests is read, never a profile from the device.
func TestFilePolicySwiftContract(t *testing.T) {
	dir := os.Getenv("INFIN_APPLE_TEST_DIR")
	if dir == "" {
		t.Skip("run test.sh to generate Foundation fixtures")
	}
	for _, scheduled := range []string{"true", "false"} {
		read := func(kind string) string {
			b, err := os.ReadFile(filepath.Join(dir, kind+"-rules-"+scheduled+".json"))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		run, p, err := prepare(read("runtime"), "rules", read("settings"))
		if err != nil || p == nil {
			t.Fatal(scheduled, err)
		}
		defer p.cancel()
		checkAppleConfig(t, run)
		if len(p.engines) != 3 || p.engines[0].plan.Scheduled != (scheduled == "true") || p.engines[1].plan.Scheduled != (scheduled == "true") ||
			!p.engines[2].plan.OnDemand || p.engines[0].priority["edge-1"] != 0.8 {
			t.Fatal("group options changed")
		}
	}
}

func TestFilePolicyRealRoutes(t *testing.T) {
	core := os.Getenv("SING_BOX_TEST")
	if core == "" {
		t.Skip("SING_BOX_TEST not set")
	}
	m, s := fileProfile([]int{fixture(t, "A", false), fixture(t, "B", false)})
	raw, p, err := prepare(jsonText(m), "rules", jsonText(s))
	if err != nil || p == nil {
		t.Fatal(err)
	}
	defer p.cancel()
	var run map[string]any
	if json.Unmarshal([]byte(raw), &run) != nil {
		t.Fatal("invalid runtime")
	}
	for i := 0; i < 2; i++ {
		if strings.Contains(smartMessage(p, fmt.Sprintf(`{"action":"pin","group":"group-%d","node":"edge-%d"}`, i, i)), `"error"`) {
			t.Fatal("pin")
		}
	}
	// Substitute an isolated SOCKS listener for the mobile TUN, retaining
	// both Smart dispatch routes, the file rule and the nested selector.
	addr := testDevice(t, run)
	rt := asMap(run["route"])
	var rules []any
	for _, r := range arr(rt["rules"]) {
		if asMap(r)["action"] == "route" && asMap(r)["ip_is_private"] == nil {
			rules = append(rules, r)
		}
	}
	rt["rules"] = rules
	delete(rt, "default_domain_resolver")
	delete(run, "dns")
	cmd := exec.Command(core, "run", "-c", "stdin")
	cmd.Stdin = strings.NewReader(jsonText(run))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	request := func(host string) string {
		var c net.Conn
		for i := 0; i < 80; i++ {
			c, err = net.DialTimeout("tcp", addr, 200*time.Millisecond)
			if err == nil {
				break
			}
			time.Sleep(40 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(6 * time.Second))
		_, _ = c.Write([]byte{5, 1, 0})
		if _, err = recv(c, 2); err != nil {
			t.Fatal(err)
		}
		dst, err := encodeDest(host + ":443")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = c.Write(append([]byte{5, 1, 0}, dst...))
		if h, err := recv(c, 3); err != nil || h[1] != 0 {
			t.Fatal("request refused")
		}
		if _, _, err = readDest(c); err != nil {
			t.Fatal(err)
		}
		_, _ = c.Write([]byte("synthetic"))
		b, err := recv(c, 1)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if request("www.example.org") != "B" || request("unmatched.test") != "A" {
		t.Fatal("wrong rule or FINAL")
	}
	smartMessage(p, `{"action":"pin","group":"group-1","node":"edge-0"}`)
	if request("www.example.org") != "A" || request("unmatched.test") != "A" {
		t.Fatal("changing one group affected another")
	}
}

func TestFilePolicyNames(t *testing.T) {
	m, s := fileProfile([]int{12345, 12346})
	r := asMap(m["route"])
	r["rules"] = append(arr(r["rules"])[:2],
		map[string]any{"domain": []any{"blocked.test"}, "action": "reject", "no_drop": true, "infin_pre": true},
		map[string]any{"port": []any{float64(23)}, "action": "reject", "method": "drop", "infin_pre": true},
		map[string]any{"domain_suffix": []any{"original.test"}, "action": "route", "outbound": "group-0", "infin_domain": "either"},
		map[string]any{"action": "resolve", "infin_dns_failed": true})
	config, p, err := prepare(jsonText(m), "rules", jsonText(s))
	if err != nil || p == nil {
		t.Fatal(err)
	}
	defer p.cancel()
	var output map[string]any
	if err = json.Unmarshal([]byte(config), &output); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(config, "infin_pre") || !strings.Contains(config, "infin_dns_failed") {
		t.Fatal("invalid activation")
	}
	checkExtendedAppleConfig(t, config)
	if len(arr(asMap(output["dns"])["rules"])) != 1 {
		t.Fatal("inappropriate DNS reach")
	}
	if strings.Index(config, "blocked.test") > strings.LastIndex(config, "sniff") {
		t.Fatal("late reject")
	}
	for _, extra := range []map[string]any{
		{"action": "route", "outbound": "edge-0", "domain": []any{"test"}, "infin_pre": true},
		{"action": "reject", "method": "drop", "no_drop": true, "domain": []any{"test"}},
		{"action": "resolve", "infin_dns_failed": false},
		{"action": "reject", "domain": []any{"test"}, "infin_domain": "other"},
	} {
		r["rules"] = append(arr(r["rules"])[:2], extra)
		if _, p, err := prepare(jsonText(m), "rules", jsonText(s)); err == nil {
			if p != nil {
				p.cancel()
			}
			t.Fatal("accepted malformed activation")
		}
	}
}

// A reject final must stay closed. DNS is allowed to use a different
// configured group only when the app also supplied that exact choice.
func TestFilePolicyRejectAndDNS(t *testing.T) {
	type M = map[string]any
	for _, tc := range []struct {
		name, tag, kind, via, opt string
		allowed                   bool
	}{
		{"default", "reject", "block", "reject", "", true},
		{"group", "reject", "block", "group-0", "group-0", true},
		{"node", "reject", "block", "edge-1", "edge-1", true},
		{"label", "other", "block", "reject", "", false},
		{"type", "reject", "direct", "reject", "", false},
		{"missing-detour", "reject", "block", "group-0", "", false},
		{"different-detour", "reject", "block", "group-0", "group-1", false},
		{"unknown-detour", "reject", "block", "other", "other", false},
		{"direct-detour", "reject", "block", "direct", "direct", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, opts := fileProfile([]int{12345, 12346})
			out := arr(cfg["outbounds"])
			last := out[len(out)-1]
			cfg["outbounds"] = append(out[:len(out)-1], M{"type": tc.kind, "tag": tc.tag}, last)
			asMap(cfg["route"])["final"] = "reject"
			asMap(arr(asMap(cfg["dns"])["servers"])[1])["detour"] = tc.via
			if tc.opt != "" {
				opts["dnsDetour"] = tc.opt
			}
			body, p, err := prepare(jsonText(cfg), "rules", jsonText(opts))
			if p != nil {
				defer p.cancel()
			}
			if (err == nil) != tc.allowed {
				t.Fatalf("validation %v", err)
			}
			if err == nil {
				checkAppleConfig(t, body)
				var installed M
				if json.Unmarshal([]byte(body), &installed) != nil || asMap(installed["route"])["final"] != "reject" || asMap(arr(asMap(installed["dns"])["servers"])[1])["detour"] != tc.via {
					t.Fatal("changed final route or DNS detour")
				}
			}
		})
	}
}

func TestFilePolicyNotice(t *testing.T) {
	type M = map[string]any
	cfg, opts := fileProfile([]int{12345, 12346})
	route := asMap(cfg["route"])
	route["infin_final_notice"] = M{"rule": 0, "seconds": 300, "text": "final"}
	signal := M{"rule": 1, "seconds": 0, "text": "notice"}
	block := M{"domain": []string{"deny.test"}, "action": "reject", "infin_pre": true, "infin_notice": signal}
	route["rules"] = append(arr(route["rules"]), block)
	body, p, err := prepare(jsonText(cfg), "rules", jsonText(opts))
	if err != nil || p == nil {
		t.Fatal(err)
	}
	defer p.cancel()
	if strings.Count(body, "infin_notice") != 2 || !strings.Contains(body, "infin_final_notice") {
		t.Fatal("route, final or DNS notice missing")
	}
	checkExtendedAppleConfig(t, body)
	for _, invalid := range []M{
		{"rule": 0, "seconds": 3, "text": "x"},
		{"rule": 513, "seconds": 3, "text": "x"},
		{"rule": 2, "seconds": -1, "text": "x"},
		{"rule": 2, "seconds": 0.5, "text": "x"},
		{"rule": 2, "seconds": 3, "text": "\u202e"},
		{"rule": 2, "seconds": 3, "text": "test", "action": "url"},
	} {
		block["infin_notice"] = invalid
		if _, p, err := prepare(jsonText(cfg), "rules", jsonText(opts)); err == nil {
			if p != nil {
				p.cancel()
			}
			t.Fatal("malformed notice allowed")
		}
	}
}

func TestFileHTTPRuleValidation(t *testing.T) {
	type M = map[string]any
	run := func(rule M, valid bool) {
		t.Helper()
		cfg, opts := fileProfile([]int{12345, 12346})
		route := asMap(cfg["route"])
		route["rules"] = append(arr(route["rules"]), rule)
		body, p, err := prepare(jsonText(cfg), "rules", jsonText(opts))
		if p != nil {
			defer p.cancel()
		}
		if valid && (err != nil || !strings.Contains(body, "infin_http_")) {
			t.Fatalf("HTTP rule rejected: %v", err)
		}
		if !valid && err == nil {
			t.Fatal("invalid HTTP rule accepted")
		}
	}
	run(M{"infin_http_agent": "Demo*", "action": "reject"}, true)
	run(M{"infin_http_url": "^http://sample[.]test/", "infin_http_alternate": true, "action": "reject"}, true)
	for _, rule := range []M{
		{"infin_http_agent": "Demo?", "infin_http_alternate": true},
		{"infin_http_url": "(?=x)"},
		{"infin_http_agent": "x", "infin_http_url": "y"},
		{"infin_http_url": "z", "infin_pre": true},
		{"infin_http_alternate": true},
		{"type": "logical", "mode": "or", "infin_pre": true, "rules": []M{{"domain": []string{"sample.test"}}, {"infin_http_agent": "Demo?"}}},
	} {
		rule["action"] = "reject"
		run(rule, false)
	}
}

package tunnel

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func appleWirePair(t *testing.T) (string, string) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
}

func appleWireFixture(t *testing.T, tag string) map[string]any {
	t.Helper()
	local, _ := appleWirePair(t)
	_, peer := appleWirePair(t)
	return map[string]any{"tag": tag, "type": "wireguard", "address": []any{"10.90.1.2/32"},
		"private_key": local, "infin_dns": "10.90.1.1", "mtu": float64(1400),
		"peers": []any{map[string]any{"address": "127.0.0.1", "port": float64(51820),
			"public_key": peer, "allowed_ips": []any{"10.90.1.1/32"}, "reserved": []any{float64(1), float64(2), float64(3)}}}}
}

func TestAppleWireSafety(t *testing.T) {
	node := appleWireFixture(t, "local")
	if !ValidateWireGuard(jsonText(node)) {
		t.Fatal("valid app-only WireGuard")
	}
	r := measureRequest{Action: "delay", Node: node}
	if decoded, ok := parseMeasure(jsonText(r)); !ok || decoded.Node["tag"] != "measure" {
		t.Fatal("isolated WireGuard")
	}
	for name, mutate := range map[string]func(map[string]any){
		"system":              func(n map[string]any) { n["system"] = true },
		"listener":            func(n map[string]any) { n["listen_port"] = 51820 },
		"address":             func(n map[string]any) { n["address"] = []any{"invalid"} },
		"gateway":             func(n map[string]any) { n["infin_bind"] = "0.0.0.0/0" },
		"detour":              func(n map[string]any) { n["detour"] = "direct" },
		"key path":            func(n map[string]any) { n["private_key_path"] = "no-file" },
		"zero key":            func(n map[string]any) { n["private_key"] = base64.StdEncoding.EncodeToString(make([]byte, 32)) },
		"unroutable resolver": func(n map[string]any) { n["infin_dns"] = "192.0.2.1" },
		"mtu":                 func(n map[string]any) { n["mtu"] = 20000 },
		"reserved":            func(n map[string]any) { asMap(arr(n["peers"])[0])["reserved"] = []int{1, 2, 299} },
		"port":                func(n map[string]any) { asMap(arr(n["peers"])[0])["port"] = 123.5 },
		"keepalive":           func(n map[string]any) { asMap(arr(n["peers"])[0])["persistent_keepalive_interval"] = 65536 },
		"proxy":               func(n map[string]any) { asMap(arr(n["peers"])[0])["detour"] = "arbitrary" },
	} {
		n := appleWireFixture(t, "edge-0")
		mutate(n)
		if ValidateWireGuard(jsonText(n)) {
			t.Errorf("%s accepted", name)
		}
		if _, ok := parseMeasure(jsonText(measureRequest{Action: "delay", Node: n})); ok {
			t.Errorf("%s bypassed measurement validation", name)
		}
		cfg := sample("manual", []int{1}, false)
		arr(cfg["outbounds"])[0] = n
		if _, _, err := prepare(jsonText(cfg), "manual", ""); err == nil {
			t.Errorf("%s bypassed provider validation", name)
		}
	}
}

func TestAppleWirePolicy(t *testing.T) {
	for _, mode := range []string{"manual", "smart", "urltest", "fallback", "load-balance", "rules"} {
		t.Run(mode, func(t *testing.T) {
			cfg := sample(mode, []int{1234, 1235}, true)
			settings := ""
			if mode == "rules" {
				c, s := fileProfile([]int{1234, 1235})
				cfg, settings = c, jsonText(s)
			}
			arr(cfg["outbounds"])[0] = appleWireFixture(t, "edge-0")
			output, p, err := prepare(jsonText(cfg), mode, settings)
			if err != nil {
				t.Fatal(err)
			}
			if p != nil {
				defer p.cancel()
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(output), &m); err != nil {
				t.Fatal(err)
			}
			endpoints := arr(m["endpoints"])
			if len(endpoints) != 1 || asMap(endpoints[0])["tag"] != "edge-0" {
				t.Fatal("lost WireGuard tag")
			}
			for _, o := range arr(m["outbounds"]) {
				if asMap(o)["type"] == "wireguard" || asMap(o)["tag"] == "edge-0" {
					t.Fatal("duplicate endpoint")
				}
			}
			servers := arr(asMap(m["dns"])["servers"])
			last := asMap(servers[len(servers)-1])
			if last["tag"] != "infin-wg-dns-edge-0" || last["server"] != "10.90.1.1" || last["detour"] != "edge-0" {
				t.Fatal("unscoped DNS")
			}
			if p != nil {
				if p.users["edge-0"] == "" || p.users["edge-1"] == "" || p.noUDP["edge-0"] {
					t.Fatal("missing WireGuard dispatch")
				}
				for _, e := range p.engines {
					if len(e.plan.Outbounds) != 2 {
						t.Fatal("lost Smart members")
					}
				}
			}
		})
	}
}

func TestApplePreflight(t *testing.T) {
	for _, valid := range []string{`{"priority":"(?i)node:0.7"}`, `{"plans":[{"priority":"alpha:0.7"},{"priority":"beta:1.1"}]}`} {
		if !ValidatePriorities(valid) {
			t.Fatal("valid RE2 priority")
		}
	}
	for _, invalid := range []string{`{"priority":"(?=a)node:0.7"}`, `{"plans":[{"priority":"ok:1"},{"priority":"(a)\\1:1"}]}`, `{"priority":"bad:0"}`, `{}{}`} {
		if ValidatePriorities(invalid) {
			t.Fatal("invalid RE2 priority")
		}
	}
	n := map[string]any{"type": "ssh", "tag": "local", "server": "127.0.0.1", "server_port": 22, "user": "demo",
		"private_key_passphrase": "fixture", "private_key": []string{"first", "second", "last"}, "host_key": []string{"synthetic"}}
	if _, ok := parseMeasure(jsonText(measureRequest{Action: "delay", Node: n})); !ok {
		t.Fatal("inline SSH passphrase blocked")
	}
	for _, key := range []string{"private_key", "host_key"} {
		old := n[key]
		delete(n, key)
		if _, ok := parseMeasure(jsonText(measureRequest{Action: "delay", Node: n})); ok {
			t.Fatal("unbound SSH passphrase")
		}
		n[key] = old
	}
	n["private_key_path"] = "bad"
	if _, ok := parseMeasure(jsonText(measureRequest{Action: "delay", Node: n})); ok {
		t.Fatal("path accepted")
	}
	if ValidateWireGuard(strings.Repeat("x", 95<<10)) {
		t.Fatal("oversized WireGuard input")
	}
}

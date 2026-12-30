//go:build windows && !infin_router

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestSmartDNSDesktopCompiler(t *testing.T) {
	path := os.Getenv("INFIN_TEST_EXTENDED")
	if path == "" {
		t.Skip("requires INFIN_TEST_EXTENDED for a check-only TUN validation")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("requires node for the desktop compiler")
	}
	const script = `
const fs = require('node:fs')
const policy = fs.readFileSync('../src/policy.js','utf8')
const desktop = fs.readFileSync('../src/desktop.js','utf8')
const {apply,defaults} = eval(policy + ';InfinPolicy')
const selectionPlan = () => []
const currentModel = ({policy,mode}) => apply({outbounds:[
 {type:'selector',tag:'PROXY',outbounds:['node']},
 {type:'socks',tag:'node',server:'127.0.0.1',server_port:1,version:'5'},
 {type:'direct',tag:'DIRECT'}
]},policy,mode)
const state = {mode:0,system:false,probe:false,policy:{
 ...defaults(),tun:true,tunDNS:false,tunDomains:false,smartDNS:true,
 rules:[{type:'domain_suffix',value:'local.example.org',target:'DIRECT'},
        {type:'domain_suffix',value:'blocked.example.org',target:'REJECT'}]
}}
console.log(JSON.stringify(eval(desktop + ';deskWindowsRecord(state)')))
`
	raw, err := exec.Command("node", "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("compile desktop snapshot: %v %s", err, raw)
	}
	rec, err := parseNative(raw)
	if err != nil || rec.Runtime == nil {
		t.Fatal("invalid desktop record", err)
	}
	c := findCore(path)
	for _, mode := range []int{0, 1, 2, 0} {
		if err := rec.changeMode(mode); err != nil {
			t.Fatal(mode, err)
		}
		if err := rec.checkSmartDNS(); err != nil {
			t.Fatal(mode, err)
		}
		// Reparse just as a real launch would, without starting a TUN adapter.
		data, err := json.Marshal(rec.Runtime)
		if err != nil {
			t.Fatal(err)
		}
		var req configRequest
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		if err := decoder.Decode(&req); err != nil {
			t.Fatal(err)
		}
		req.AllowTun = true
		if err := c.apply(t.Context(), req, false); err != nil {
			t.Fatal(mode, err)
		}
	}
}

func TestSmartDNSNativeMode(t *testing.T) {
	// Use an in-memory record only. No adapter or system proxy is created.
	input := strings.TrimSuffix(strings.TrimPrefix(nativeModeFixture(18099), `{"record":`), "}")
	rec, err := parseNative([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	asMap(rec.Model["policy"])["smartDNS"] = true
	tun := map[string]any{"type": "tun", "dns_mode": "hijack", "tag": "infin-tun-web"}
	rec.Runtime.Config["inbounds"] = []any{tun}
	intercept := map[string]any{"action": "hijack-dns", "port": []any{json.Number("53")}}
	for i, route := range rec.Routes {
		route["infin_smart_dns"] = true
		route["infin_mode_dns"] = map[string]any{"final": []string{"rules", "proxy", "direct"}[i], "servers": []any{map[string]any{"type": "local"}}}
		route["rules"] = append([]any{intercept}, arr(route["rules"])...)
	}
	for _, mode := range []int{0, 1, 2, 0, 2, 1} {
		if err := rec.changeMode(mode); err != nil {
			t.Fatal(mode, err)
		}
		if err := rec.checkSmartDNS(); err != nil {
			t.Fatal(mode, err)
		}
		cfg := rec.Runtime.Config
		if asMap(cfg["route"])["infin_mode_dns"] != nil || cfg["dns"] == nil || !reflect.DeepEqual(cfg["dns"], rec.Routes[mode]["infin_mode_dns"]) {
			t.Fatal("stale DNS plan or private field passed to core", mode)
		}
	}
	tun["dns_mode"] = "disabled"
	if rec.checkSmartDNS() == nil {
		t.Fatal("stale TUN DNS settings accepted")
	}
	tun["dns_mode"] = "hijack"
	intercept["port"] = []any{json.Number("53"), json.Number("443")}
	if rec.checkSmartDNS() == nil || rec.changeMode(2) == nil {
		t.Fatal("DNS interception leaked to unrelated ports")
	}
	intercept["port"] = []any{json.Number("53")}
	delete(rec.Routes[0], "infin_mode_dns")
	if rec.changeMode(0) == nil || rec.Mode != 1 {
		t.Fatal("reused a previous DNS plan")
	}
	delete(rec.Runtime.Config, "dns")
	if rec.checkSmartDNS() == nil {
		t.Fatal("missing DNS accepted")
	}
}

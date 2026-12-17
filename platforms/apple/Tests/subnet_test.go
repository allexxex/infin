package tunnel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetworkGroup(t *testing.T) {
	for _, change := range []string{"", "omit", "unknown", "broken", "extra", "standalone", "plan", "cycle", "missing-member", "wrong-flag", "duplicate", "nested"} {
		t.Run("case_"+change, func(t *testing.T) {
			m, s := fileProfile([]int{12345, 12346})
			out := arr(m["outbounds"])
			g := asMap(out[4])
			s["kinds"] = []string{"smart", "smart", "subnet"}
			routes := []any{
				map[string]any{"test": "type:ethernet", "target": "group-1"},
				map[string]any{"test": "ssid:Home*", "target": "direct"},
				map[string]any{"test": "cidr:192.0.2.0/24", "target": "reject"},
			}
			g["infin_subnet"] = routes
			g["outbounds"] = []string{"group-0", "group-1", "direct", "reject"}
			m["outbounds"] = append(out[:5:5], map[string]any{"tag": "reject", "type": "block"}, out[5])
			switch change {
			case "omit":
				delete(g, "infin_subnet")
			case "unknown":
				asMap(routes[0])["test"] = "script:Home"
			case "broken":
				asMap(routes[2])["test"] = "cidr:10.0.0.0/100"
			case "extra":
				asMap(routes[0])["url"] = "ignored"
			case "standalone":
				g["extension"] = false
			case "plan":
				s["plans"] = append(arr(s["plans"]), map[string]any{"tag": "group-2", "type": "subnet", "outbounds": g["outbounds"], "interval": 300})
			case "cycle":
				g["outbounds"] = []string{"group-0", "group-1", "group-2", "reject"}
				asMap(routes[1])["target"] = "group-2"
			case "missing-member":
				asMap(routes[1])["target"] = "edge-0"
			case "wrong-flag":
				s["kinds"] = []string{"smart", "smart", "selector"}
			case "duplicate":
				asMap(routes[1])["test"] = "type:ethernet"
			case "nested":
				asMap(routes[0])["test"] = map[string]any{"foo": 1}
			}
			raw, p, err := prepare(jsonText(m), "rules", jsonText(s))
			if p != nil {
				defer p.cancel()
			}
			if change != "" {
				if err == nil {
					t.Fatal("unsafe or malformed network group accepted")
				}
				return
			}
			if err != nil || p == nil || len(p.engines) != 2 || !strings.Contains(raw, "infin_subnet") || !strings.Contains(raw, "group-1") {
				t.Fatalf("layout not preserved %v", err)
			}
			checkExtendedAppleConfig(t, raw)
		})
	}
}

func TestAppleNetworkRuleValidation(t *testing.T) {
	for _, check := range []struct {
		key   string
		value any
		valid bool
	}{
		{"network_type", []any{"ethernet"}, true},
		{"network_type", []any{"vpn"}, false},
		{"default_interface_address", []any{"192.0.2.0/24"}, true},
		{"default_interface_address", []any{"2001:db8::/64"}, true},
		{"default_interface_address", []any{"2001:db8::/150"}, false},
		{"infin_network", "gateway:192.0.2.1", true},
		{"infin_network", "gateway:fe80::1%en0", false},
		{"infin_network", "gateway:ignored.invalid", false},
		{"infin_network", "interface:en?", true},
		{"infin_network", "interface:", false},
		{"infin_network", "interface:bad\nvalue", false},
		{"infin_network", "ssid:Office", false},
		{"infin_network", []any{"gateway:192.0.2.1"}, false},
	} {
		r := map[string]any{check.key: check.value, "action": "reject"}
		if appleCondition(r, 0, nil) != check.valid {
			t.Fatalf("unexpected acceptance of %s with value %v", check.key, check.value)
		}
	}
}

// Verify the actual JavaScript → FileLayout → Network Extension hand-off,
// including fallback and reject. No device profiles are read.
func TestNetworkSwiftContract(t *testing.T) {
	dir := os.Getenv("INFIN_APPLE_TEST_DIR")
	if dir == "" {
		t.Skip("run test.sh to generate Foundation fixtures")
	}
	readFile := func(kind string) string {
		data, err := os.ReadFile(filepath.Join(dir, "network-"+kind+".json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	raw, p, err := prepare(readFile("runtime"), "rules", readFile("settings"))
	if err != nil || p == nil {
		t.Fatalf("network layout: %v", err)
	}
	defer p.cancel()
	var config map[string]any
	if json.Unmarshal([]byte(raw), &config) != nil || len(p.engines) != 3 || asMap(config["route"])["final"] != "group-5" {
		t.Fatal("switching networks lost the active policy")
	}
	found := false
	for _, entry := range arr(config["outbounds"]) {
		out := asMap(entry)
		if out["tag"] != "group-5" {
			continue
		}
		mapping := arr(out["infin_subnet"])
		if found || out["default"] != "group-1" || len(mapping) != 3 {
			t.Fatal("bad network selector or default")
		}
		for i, pair := range [][2]string{{"type:ethernet", "group-2"}, {"ssid:Test*", "direct"}, {"type:other", "reject"}} {
			if rule := asMap(mapping[i]); rule["test"] != pair[0] || rule["target"] != pair[1] {
				t.Fatalf("network rule %d lost its test or target", i)
			}
		}
		found = true
	}
	if !found {
		t.Fatal("network selector missing")
	}
	for _, field := range []string{"interface:en*", "gateway:192.0.2.1", "192.0.2.0/24", "2001:db8::/64", "cellular"} {
		if !strings.Contains(raw, field) {
			t.Fatalf("lost network condition %s", field)
		}
	}
	checkExtendedAppleConfig(t, raw)
}

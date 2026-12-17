package tunnel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The inputs come from the bundled JS parser and real Swift profile builder.
// The module source, display names and subscription addresses stay in the app.
func TestLocalModulesSwiftContract(t *testing.T) {
	dir := os.Getenv("INFIN_APPLE_TEST_DIR")
	if dir == "" {
		t.Skip("run test.sh to generate Foundation fixtures")
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(dir, "modules-"+name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	config, p, err := prepare(read("runtime"), "rules", read("settings"))
	if err != nil || p == nil {
		t.Fatalf("module layout rejected: %v", err)
	}
	defer p.cancel()
	var doc map[string]any
	if json.Unmarshal([]byte(config), &doc) != nil || strings.Contains(config, "#!name") || strings.Contains(config, "上班") {
		t.Fatal("invalid module hand-off")
	}
	route := asMap(doc["route"])
	if route["final"] != "group-3" || len(p.engines) != 3 {
		t.Fatal("base group or final overwritten")
	}
	var work []map[string]any
	early, sniff, nested, base := -1, -1, -1, -1
	resolved := 0
	for i, entry := range arr(route["rules"]) {
		r := asMap(entry)
		switch r["action"] {
		case "resolve":
			resolved++
		case "sniff":
			sniff = i
		}
		if domain := arr(r["domain"]); len(domain) == 1 {
			switch domain[0] {
			case "work.test":
				work = append(work, r)
			case "bad.test":
				if r["action"] == "reject" {
					early = i
				}
			}
		}
		if suffix := arr(r["domain_suffix"]); len(suffix) == 1 {
			switch suffix[0] {
			case "internal.test":
				if r["outbound"] == "edge-1" {
					nested = i
				}
			case "example.org":
				if r["outbound"] == "group-1" {
					base = i
				}
			}
		}
	}
	if early < 0 || early >= sniff || nested <= sniff || nested >= base || resolved != 1 ||
		len(work) != 2 || work[0]["outbound"] != "direct" || work[1]["outbound"] != "group-1" ||
		asMap(work[1]["infin_notice"])["rule"] != float64(2) {
		t.Fatal("module priority, notice, early block, inline list or base rule lost")
	}
	checkExtendedAppleConfig(t, config)
}

//go:build windows && !infin_router

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The browser fixture supplies a record in the same format as desktop/state,
// without using a real workspace or opening a listener for system traffic.
func TestExitWindowsRecord(t *testing.T) {
	path := os.Getenv("INFIN_TEST_EXIT_RECORD")
	core := os.Getenv("INFIN_TEST_EXTENDED")
	if path == "" || core == "" {
		t.Skip("requires synthetic Windows fixture and bundled kernel")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := parseNative(raw)
	if err != nil || rec.Runtime == nil {
		t.Fatal("native record rejected", err)
	}
	doc := map[string]any{"format": "infin-runtime-v1", "config": rec.Runtime.Config, "plans": rec.Runtime.Plans, "probe": false}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "profile.json")
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	in, err := readProfile(file, false, false)
	if err != nil || len(in.Plans) != 2 || !in.Plans[1].restricted() || len(in.Plans[1].ExitSources) != 2 {
		t.Fatal("bad runtime", err)
	}
	for _, r := range arr(in.Config["inbounds"]) {
		if asMap(r)["type"] == "tun" {
			t.Fatal("unexpected TUN fixture")
		}
		delete(asMap(r), "set_system_proxy")
	}
	c := findCore(core)
	defer c.stop(true)
	if err := c.apply(t.Context(), in, false); err != nil {
		t.Fatal(err)
	}
	if c.current() != nil {
		t.Fatal("validation started a core")
	}
}

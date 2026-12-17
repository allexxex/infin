//go:build windows && !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const (
	nativeStatePath   = "/api/desktop/state"
	nativeSummaryPath = "/api/desktop/summary"
	nativeActionPath  = "/api/desktop/action"
)

func newNativeTest(t *testing.T) (*server, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	s := newServer("127.0.0.1:18652", &console{})
	s.desktop = true
	return s, filepath.Join(root, "infin", "native", "state.bin")
}

func nativeFixture(port int, smart bool) string {
	plans := "[]"
	if smart {
		plans = `[{"tag":"PROXY","type":"smart","outbounds":["HK/A","测试 B"],"interval":0,"tolerance":50}]`
	}
	return fmt.Sprintf(`{"record":{"mode":1,"system":false,"model":{"profiles":[{"name":"Home","enabled":true,"url":"https://example.org/sub/not-for-summary"},{"name":"Disabled","enabled":false}],"picked":"HK/A","auto":false,"policy":{"port":%d}},"runtime":{"config":{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"selector","tag":"PROXY","outbounds":["HK/A","测试 B"],"default":"HK/A"},{"type":"socks","tag":"HK/A","server":"127.0.0.1","server_port":1,"version":"5"},{"type":"socks","tag":"测试 B","server":"127.0.0.1","server_port":2,"version":"5"}],"route":{"final":"PROXY"}},"plans":%s,"probe":false}}}`, port, port, plans)
}

func TestNativeStateWindows(t *testing.T) {
	s, path := newNativeTest(t)
	original := nativeFixture(17890, false)
	for _, request := range []struct{ method, path, body string }{{"GET", nativeStatePath, ""}, {"GET", nativeSummaryPath, ""}, {"POST", nativeStatePath, original}, {"POST", nativeActionPath, `{"action":"start"}`}} {
		r := s.request(request.method, request.path, request.body)
		r.Header.Del("Authorization")
		if s.serve(r).Code != 401 {
			t.Fatal("missing authentication")
		}
		s.desktop = false
		s.expect(t, 404, request.method, request.path, request.body)
		s.desktop = true
	}
	if s.expect(t, 200, "GET", nativeStatePath, "")["record"] != nil {
		t.Fatal("initial cache")
	}
	s.expect(t, 200, "POST", nativeStatePath, original)
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 || bytes.Contains(b, []byte("not-for-summary")) || json.Valid(b) {
		t.Fatal("cache should contain ciphertext")
	}
	record := s.expect(t, 200, "GET", nativeStatePath, "")["record"]
	var want map[string]any
	json.Unmarshal([]byte(original), &want)
	if !reflect.DeepEqual(record, want["record"]) {
		t.Fatal("state did not survive DPAPI round trip")
	}
	summary := s.expect(t, 200, "GET", nativeSummaryPath, "")
	if summary["ready"] != true || summary["smart"] != false || summary["port"] != float64(17890) || summary["mode"] != float64(1) || summary["picked"] != "HK/A" || !reflect.DeepEqual(summary["nodes"], []any{"HK/A", "测试 B"}) || !reflect.DeepEqual(summary["profiles"], []any{"Home"}) {
		t.Fatal("summary", summary)
	}
	if strings.Contains(fmt.Sprint(summary), "not-for-summary") {
		t.Fatal("summary contains private data")
	}
	info := s.native.file
	for range 10 {
		s.expect(t, 200, "GET", nativeSummaryPath, "")
	}
	if info == nil || s.native.file != info {
		t.Fatal("summary cache churn")
	}
	for _, bad := range []string{`{}`, `{"record":"bad"}`, `{"record":{"model":null}}`, `{"record":{"model":{},"mode":1,"system":false}}`, `{"record":{"model":{},"mode":1,"runtime":null}}`, `{"record":{"model":{},"system":false,"runtime":null}}`, strings.Replace(original, `"mode":1`, `"mode":3`, 1), strings.Replace(original, `"config":`, `"allowTun":true,"config":`, 1)} {
		s.expect(t, 400, "POST", nativeStatePath, bad)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(b, after) {
		t.Fatal("bad input replaced cache")
	}
	// A failed rename must leave the existing cache intact and no staging file.
	name, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer windows.CloseHandle(h)
		s.expect(t, 422, "POST", nativeStatePath, nativeFixture(17891, false))
	}()
	if after, _ := os.ReadFile(path); !bytes.Equal(b, after) {
		t.Fatal("failed replacement changed cache")
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Fatal("staging file left behind")
	}
	b[len(b)-1] ^= 1
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	s.expect(t, 422, "GET", nativeStatePath, "")
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"start"}`)
	for range 2 {
		s.expect(t, 200, "POST", nativeStatePath, `{"record":null}`)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("locked state retained")
	}
	if s.expect(t, 200, "GET", nativeSummaryPath, "")["ready"] != false {
		t.Fatal("cached summary survived lock")
	}
}

func TestNativeModuleScheduleWindows(t *testing.T) {
	for _, tc := range []struct {
		enabled bool
		period  int
		want    bool
	}{
		{true, 1, true}, {true, 0, false}, {false, 1, false},
	} {
		now := time.Now().UnixMilli()
		text := fmt.Sprintf(`{"mode":0,"system":false,"model":{"modules":[{"text":"private-module","enabled":%t,"url":"https://example.invalid/secret","period":%d,"at":%d}]},"runtime":null}`, tc.enabled, tc.period, now)
		rec, err := parseNative([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		info := rec.summary()
		if info["scheduled"] != tc.want || tc.want && info["refreshAt"] != now+60000 || strings.Contains(fmt.Sprint(info), "secret") || strings.Contains(fmt.Sprint(info), "private-module") {
			t.Fatal("module time or privacy")
		}
	}
}
func TestNativeSummaryScheduleWindows(t *testing.T) {
	if got := (*nativeRecord)(nil).summary(); got["scheduled"] != false || got["strategy"] != "" {
		t.Fatal("empty state", got)
	}
	for _, tc := range []struct {
		profiles string
		want     bool
	}{
		{`[]`, false},
		{`[{"enabled":true,"url":"https://example.org/private","period":1}]`, true},
		{`[{"enabled":true,"url":"https://example.org/private","period":" 15 "},{"enabled":false}]`, true},
		{`[{"enabled":true,"period":1},{"enabled":true,"url":"https://example.org/private","period":"1"}]`, true},
		{`[{"enabled":false,"url":"https://example.org/private","period":15},{"enabled":true,"url":"","period":1}]`, false},
		{`[{"enabled":true,"url":"https://example.org/private","period":0.9},{"enabled":true,"url":"https://example.org/private","period":"0"}]`, false},
		{`[{"enabled":true,"url":"https://example.org/private","period":"bad"},{"enabled":true,"url":"https://example.org/private"}]`, false},
	} {
		// Schedules are valid even before a subscription has loaded any nodes.
		rec, err := parseNative([]byte(fmt.Sprintf(`{"mode":0,"system":false,"model":{"profiles":%s},"runtime":null}`, tc.profiles)))
		if err != nil {
			t.Fatal(err)
		}
		got := rec.summary()
		if got["scheduled"] != tc.want || strings.Contains(fmt.Sprint(got), "private") {
			t.Fatalf("profiles %s: unexpected summary %v", tc.profiles, got)
		}
	}
}

func TestNativeSummaryStrategyWindows(t *testing.T) {
	s, _ := newNativeTest(t)
	for _, strategy := range []string{"", "fallback", "load-balance", "smart"} {
		doc := nativeFixture(17891, strategy != "")
		doc = strings.Replace(doc, `"type":"smart"`, `"type":"`+strategy+`"`, 1)
		doc = strings.Replace(doc, `"enabled":true`, `"enabled":true,"period":"30"`, 1)
		s.expect(t, 200, "POST", nativeStatePath, doc)
		got := s.expect(t, 200, "GET", nativeSummaryPath, "")
		if got["strategy"] != strategy || got["smart"] != (strategy == "smart") || got["scheduled"] != true {
			t.Fatalf("strategy %q: %v", strategy, got)
		}
		if strategy != "" && got["picked"] != "" {
			t.Fatal("dynamic strategy displayed a manual selection", got)
		}
	}
	doc := strings.Replace(nativeFixture(17891, false), `"default":"HK/A"`, `"default":"AUTO"`, 1)
	s.expect(t, 200, "POST", nativeStatePath, doc)
	if got := s.expect(t, 200, "GET", nativeSummaryPath, ""); got["strategy"] != "" || got["picked"] != "AUTO" {
		t.Fatal("automatic test selector", got)
	}
}

func TestNativeSummaryPinExpiryWindows(t *testing.T) {
	s, path := newNativeTest(t)
	s.expect(t, 200, "POST", nativeStatePath, nativeFixture(17891, true))
	// Updating a temporary Smart pin must not require invalidating the
	// cached disk summary. Advance the deadline without sleeping.
	e := &engine{plan: GroupPlan{Tag: "PROXY", Type: "smart"}, pin: "测试 B", pinEnd: time.Now().Add(time.Minute)}
	s.core.running = &process{target: &target{pool: &pool{engines: []*engine{e}}}, done: make(chan struct{})}
	if got := s.expect(t, 200, "GET", nativeSummaryPath, ""); got["smartActive"] == true || got["picked"] != "" {
		t.Fatal("unbound staged policy showed a pin")
	}
	rec, err := loadNative(path)
	if err != nil {
		t.Fatal(err)
	}
	s.native.applied = nativeBinding{digest: rec.binding.digest, done: s.core.running.done}
	if got := s.expect(t, 200, "GET", nativeSummaryPath, ""); got["picked"] != "测试 B" {
		t.Fatal("missing temporary pin", got)
	}
	info := s.native.file
	e.pinEnd = time.Now().Add(-time.Minute)
	got := s.expect(t, 200, "GET", nativeSummaryPath, "")
	if got["picked"] != "" || got["smart"] != true || info == nil || s.native.file != info {
		t.Fatal("expired pin should return to automatic selection", got)
	}
}

func TestNativeOfflineWindows(t *testing.T) {
	s, _ := newNativeTest(t)
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"start"}`)
	s.expect(t, 200, "POST", nativeStatePath, `{"record":{"mode":0,"system":false,"model":{"profiles":[]},"runtime":null}}`)
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"start"}`)
	doc := nativeFixture(17891, false)
	s.expect(t, 200, "POST", nativeStatePath, doc)
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"select","node":"unknown"}`)
	s.expect(t, 200, "POST", nativeActionPath, `{"action":"select","node":"测试 B"}`)
	if s.expect(t, 200, "GET", nativeSummaryPath, "")["picked"] != "测试 B" {
		t.Fatal("selection")
	}
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"system"}`)
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"system","enable":true}`)
	s.expect(t, 200, "POST", nativeActionPath, `{"action":"system","enable":true,"allowSystemProxy":true}`)
	rec := asMap(s.expect(t, 200, "GET", nativeStatePath, "")["record"])
	model := asMap(rec["model"])
	if model["system"] != true || rec["system"] != true || model["picked"] != "测试 B" || model["auto"] != false || s.core.current() != nil {
		t.Fatal("system or picked mismatch")
	}
	if !strings.Contains(s.expect(t, 422, "POST", nativeActionPath, `{"action":"start"}`)["error"].(string), "系统代理") {
		t.Fatal("no proxy confirmation")
	}
	s.expect(t, 200, "POST", nativeActionPath, `{"action":"system","enable":false}`)
	if s.expect(t, 200, "GET", nativeSummaryPath, "")["system"] != false {
		t.Fatal("disable")
	}
	doc = strings.Replace(doc, `"inbounds":[`, `"inbounds":[{"type":"tun"},`, 1)
	s.expect(t, 200, "POST", nativeStatePath, doc)
	if !strings.Contains(s.expect(t, 422, "POST", nativeActionPath, `{"action":"start"}`)["error"].(string), "TUN") {
		t.Fatal("no TUN confirmation")
	}
	if s.expect(t, 200, "GET", nativeSummaryPath, "")["tun"] != true {
		t.Fatal("TUN state")
	}
	s.expect(t, 200, "POST", nativeStatePath, nativeFixture(17891, true))
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"select","node":"测试 B"}`)
}

func expectNativeApplied(t *testing.T, s *server, want bool) {
	t.Helper()
	pid, ok := s.expect(t, 200, "GET", nativeStatePath, "")["appliedPid"]
	if ok != want || ok && pid != float64(s.core.current().cmd.Process.Pid) {
		t.Fatalf("appliedPid=%v, expected applied=%t", pid, want)
	}
}

func TestNativeAppliedIdentityWindows(t *testing.T) {
	s, path := newNativeTest(t)
	doc := nativeFixture(17892, true)
	s.expect(t, 200, "POST", nativeStatePath, doc)
	rec, err := loadNative(path)
	if err != nil {
		t.Fatal(err)
	}
	newProcess := func() *process {
		return &process{cmd: &exec.Cmd{Process: &os.Process{Pid: 123}}, done: make(chan struct{})}
	}
	s.core.running = newProcess()
	expectNativeApplied(t, s, false)
	s.native.applied = nativeBinding{done: s.core.running.done, digest: rec.binding.digest}
	expectNativeApplied(t, s, true)
	s.core.running = newProcess() // Same PID, different launch.
	expectNativeApplied(t, s, false)
	s.native.applied.done = s.core.running.done
	expectNativeApplied(t, s, true)

	// File replacement outside this server must also invalidate the marker.
	rec.Model["picked"] = "测试 B"
	temp, err := stageNative(path, rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := commitNative(temp, path); err != nil {
		t.Fatal(err)
	}
	expectNativeApplied(t, s, false)
	s.native.applied.digest = rec.binding.digest
	expectNativeApplied(t, s, true)
	s.expect(t, 200, "POST", nativeStatePath, doc)
	expectNativeApplied(t, s, false)
	if s.native.applied.done != nil {
		t.Fatal("save retained applied marker")
	}
}

func TestNativeLiveWindows(t *testing.T) {
	exe := os.Getenv("INFIN_TEST_CORE")
	if exe == "" {
		t.Skip("requires INFIN_TEST_CORE")
	}
	s, path := newNativeTest(t)
	s.core = findCore(exe)
	defer s.core.stop(true)
	for _, smart := range []bool{false, true} {
		ln, err := localListener(0)
		if err != nil {
			t.Fatal(err)
		}
		original := nativeFixture(ln.Addr().(*net.TCPAddr).Port, smart)
		ln.Close()
		s.expect(t, 200, "POST", nativeStatePath, original)
		s.expect(t, 200, "POST", nativeActionPath, `{"action":"start"}`)
		expectNativeApplied(t, s, true)
		s.expect(t, 200, "POST", nativeActionPath, `{"action":"select","node":"测试 B"}`)
		expectNativeApplied(t, s, true)
		summary := s.expect(t, 200, "GET", nativeSummaryPath, "")
		if summary["running"] != true || summary["smart"] != smart || summary["picked"] != "测试 B" {
			t.Fatal(summary)
		}
		rec, err := loadNative(path)
		if err != nil {
			t.Fatal(err)
		}
		if smart {
			if rec.selector()["default"] != "HK/A" || rec.strategy() != "smart" || rec.Model["picked"] != "HK/A" {
				t.Fatal("pin mutated configuration")
			}
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			raw, e := s.core.current().call(ctx, "GET", "/proxies/PROXY", nil)
			cancel()
			var current struct{ Now string }
			if e != nil || json.Unmarshal(raw, &current) != nil || current.Now != "测试 B" || rec.selector()["default"] != "测试 B" {
				t.Fatal("runtime selector mismatch")
			}
			s.expect(t, 200, "PUT", "/api/select", `{"group":"PROXY","name":"HK/A"}`)
			expectNativeApplied(t, s, false)
			s.expect(t, 200, "POST", nativeActionPath, `{"action":"system","enable":false}`)
			expectNativeApplied(t, s, true)
			s.expect(t, 200, "POST", nativeStatePath, original)
			s.expect(t, 200, "POST", nativeActionPath, `{"action":"select","node":"测试 B"}`)
			expectNativeApplied(t, s, false)
		}
		s.expect(t, 200, "POST", "/api/stop", "")
		expectNativeApplied(t, s, false)
		state := s.expect(t, 200, "GET", nativeSummaryPath, "")
		if state["running"] != false || smart && state["picked"] != "" {
			t.Fatal("stop did not clear temporary state")
		}
	}
}

func nativeModeFixture(port int) string {
	doc := nativeFixture(port, false)
	doc = strings.Replace(doc, `"mode":1`, `"mode":1,"routes":[{"final":"PROXY","rules":[{"domain":["example.invalid"],"outbound":"DIRECT"}]},{"final":"PROXY","rules":[]},{"final":"DIRECT","rules":[]}]`, 1)
	return strings.Replace(doc, `"outbounds":[{"type":"selector"`, `"outbounds":[{"type":"direct","tag":"DIRECT"},{"type":"selector"`, 1)
}

func TestNativeModeWindows(t *testing.T) {
	s, path := newNativeTest(t)
	doc := nativeModeFixture(17893)
	s.expect(t, 200, "POST", nativeStatePath, doc)
	for _, action := range []string{`{"action":"mode"}`, `{"action":"mode","mode":3}`, `{"action":"mode","mode":-1}`} {
		s.expect(t, 422, "POST", nativeActionPath, action)
	}
	for _, mode := range []int{0, 2, 1} {
		s.expect(t, 200, "POST", nativeActionPath, fmt.Sprintf(`{"action":"mode","mode":%d}`, mode))
		rec, err := loadNative(path)
		if err != nil || rec.Mode != mode || rec.Model["mode"] != json.Number(fmt.Sprint(mode)) || !reflect.DeepEqual(rec.Runtime.Config["route"], rec.Routes[mode]) || s.core.current() != nil {
			t.Fatal("offline mode", mode, err)
		}
	}
	empty := `{"record":{"mode":0,"system":false,"model":{"mode":0,"profiles":[]},"runtime":null,"routes":[null,null,{"final":"DIRECT","rules":[]}],"directRuntime":{"config":{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":18924}],"outbounds":[{"type":"selector","tag":"PROXY","outbounds":["DIRECT"],"default":"DIRECT"},{"type":"direct","tag":"DIRECT"}],"route":{"final":"DIRECT","rules":[]}},"plans":[],"probe":false}}}`
	s.expect(t, 200, "POST", nativeStatePath, empty)
	if s.expect(t, 200, "GET", nativeSummaryPath, "")["ready"] != false {
		t.Fatal("direct mode was not confirmed")
	}
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"mode","mode":1}`)
	s.expect(t, 200, "POST", nativeActionPath, `{"action":"mode","mode":2}`)
	state := s.expect(t, 200, "GET", nativeSummaryPath, "")
	if state["ready"] != true || state["mode"] != float64(2) || state["running"] != false {
		t.Fatalf("direct not ready %v", state)
	}
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"mode","mode":0}`)
	s.expect(t, 200, "POST", nativeStatePath, strings.Replace(doc, `"final":"DIRECT","rules":[]`, `"final":"PROXY","rules":[]`, 1))
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"mode","mode":2}`)
	s.expect(t, 200, "POST", nativeStatePath, nativeFixture(17893, false))
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"mode","mode":2}`)
}

func TestNativeModeLiveWindows(t *testing.T) {
	exe := os.Getenv("INFIN_TEST_CORE")
	if exe == "" {
		t.Skip("requires INFIN_TEST_CORE")
	}
	s, path := newNativeTest(t)
	s.core = findCore(exe)
	defer s.core.stop(true)
	ln, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	doc := nativeModeFixture(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()
	s.expect(t, 200, "POST", nativeStatePath, doc)
	s.expect(t, 200, "POST", nativeActionPath, `{"action":"start"}`)
	for _, mode := range []int{2, 0, 1} {
		prev := s.core.current()
		s.expect(t, 200, "POST", nativeActionPath, fmt.Sprintf(`{"action":"mode","mode":%d}`, mode))
		expectNativeApplied(t, s, true)
		rec, err := loadNative(path)
		live := s.core.current()
		if err != nil || live == nil || prev == live || rec.Mode != mode || rec.Runtime.Config["experimental"] != nil {
			t.Fatal("mode did not reapply cleanly", mode, err)
		}
		var applied map[string]any
		data, err := os.ReadFile(filepath.Join(live.dir, "config.json"))
		if err != nil || json.Unmarshal(data, &applied) != nil {
			t.Fatal("runtime config missing")
		}
		route := asMap(applied["route"])
		// Core-specific private dispatch and telemetry rules are prepended.
		var userRules []any
		for _, raw := range arr(route["rules"]) {
			if asMap(raw)["inbound"] == nil {
				userRules = append(userRules, raw)
			}
		}
		want := arr(rec.Routes[mode]["rules"])
		if route["final"] != rec.Routes[mode]["final"] || len(userRules) != len(want) || len(want) > 0 && !reflect.DeepEqual(userRules, want) {
			t.Fatal("wrong route", mode, route["final"], len(userRules))
		}
	}
	// Force a sharing violation during atomic replacement and verify the
	// live selector as well as the encrypted record return to the old value.
	name, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer windows.CloseHandle(h)
		s.expect(t, 422, "POST", nativeActionPath, `{"action":"select","node":"测试 B"}`)
	}()
	var val struct{ Now string }
	data, err := s.core.current().call(context.Background(), "GET", "/proxies/PROXY", nil)
	if err != nil || json.Unmarshal(data, &val) != nil || val.Now != "HK/A" || s.expect(t, 200, "GET", nativeSummaryPath, "")["picked"] != "HK/A" {
		t.Fatal("failed selection did not roll back")
	}
	// Neither pre-existing ownership nor a saved choice grants new privileges.
	pending := strings.Replace(doc, `"inbounds":[`, `"inbounds":[{"type":"tun"},`, 1)
	s.expect(t, 200, "POST", nativeStatePath, pending)
	prev := s.core.current()
	e := s.expect(t, 422, "POST", nativeActionPath, `{"action":"mode","mode":2}`)
	if !strings.Contains(e["error"].(string), "TUN") || s.core.current() != prev || s.expect(t, 200, "GET", nativeSummaryPath, "")["mode"] != float64(1) {
		t.Fatal("unapproved TUN applied")
	}
}

func TestNativeRefreshDeadlinesWindows(t *testing.T) {
	const now = int64(1770000000000)
	row := map[string]any{"enabled": true, "url": "https://example.invalid/conf", "period": " 15 ", "at": now - 30001}
	check := func(want int64, rule bool) {
		t.Helper()
		if got := nativeSourceTime(row, now, rule); got != want {
			t.Fatalf("want %d got %d", want, got)
		}
	}
	check(now+900000-30001, false)
	row["at"] = now - 901000
	check(now, false)
	row["failedAt"] = now - 5000
	row["failures"] = 3
	check(now+235000, false)
	row["failures"] = 16
	check(now+895000, false)
	row["seconds"] = 90
	check(now+85000, false)
	check(0, true)
	row["format"] = "domains"
	check(now+85000, true)
	row["enabled"] = false
	check(0, false)
	row["at"] = now + 1e9
	check(now+90000, true)
	row["format"] = "binary"
	check(0, true)
	row["format"] = "surge"
	row["seconds"] = 1
	check(0, true)
	delete(row, "seconds")
	delete(row, "failedAt")
	row["seconds"] = 7200
	row["at"] = now - 7200001
	check(now, true)
	row["failedAt"] = now
	check(now+3600000, true)
}

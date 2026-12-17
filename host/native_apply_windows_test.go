//go:build windows && !infin_router

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

const nativeApplyPath = "/api/desktop/apply"

func withExpectedPID(doc string, pid int) string {
	return fmt.Sprintf(`{"expectedPID":%d,`, pid) + doc[1:]
}

func TestNativeApplyGuardWindows(t *testing.T) {
	s, path := newNativeTest(t)
	doc := nativeFixture(17890, false)
	valid := withExpectedPID(doc, 1)
	r := s.request("POST", nativeApplyPath, valid)
	r.Header.Del("Authorization")
	if s.serve(r).Code != 401 {
		t.Fatal("live import without authentication")
	}
	s.desktop = false
	s.expect(t, 404, "POST", nativeApplyPath, valid)
	s.desktop = true
	for _, bad := range []string{doc, withExpectedPID(doc, 0), withExpectedPID(doc, -1),
		`{"expectedPID":1}`, `{"expectedPID":1,"record":null}`,
		`{"expectedPID":1,"record":{"mode":0,"system":false,"model":{},"runtime":null}}`,
		strings.Replace(valid, `"config":`, `"allowTun":true,"config":`, 1)} {
		s.expect(t, 400, "POST", nativeApplyPath, bad)
	}
	s.expect(t, 409, "POST", nativeApplyPath, valid)
	s.expect(t, 400, "POST", nativeStatePath, valid) // state alone must never apply
	if _, err := os.Stat(path); !os.IsNotExist(err) || s.core.current() != nil {
		t.Fatal("rejected request changed disk or started the core")
	}
}

func TestNativeApplyLiveWindows(t *testing.T) {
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
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	original := nativeFixture(port, false)
	s.expect(t, 200, "POST", nativeStatePath, original)
	s.expect(t, 200, "POST", nativeActionPath, `{"action":"start"}`)
	expectNativeApplied(t, s, true)
	prev := s.core.current()
	pid := prev.cmd.Process.Pid
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		if b, err := os.ReadFile(path); err != nil || !bytes.Equal(before, b) {
			t.Fatal("failed live import changed the encrypted profile")
		}
		if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
			t.Fatal("staging file leaked")
		}
	}
	next := strings.Replace(nativeFixture(port, true), `"mode":1`, `"mode":0`, 1)
	next = strings.Replace(next, `"route":{"final":"PROXY"}`, `"route":{"final":"PROXY","rules":[{"domain":["ai.example.invalid"],"action":"route","outbound":"PROXY"}]}`, 1)
	s.expect(t, 409, "POST", nativeApplyPath, withExpectedPID(next, pid+1))
	for _, tc := range []struct{ from, to, reason string }{
		{`"inbounds":[`, `"inbounds":[{"type":"tun"},`, "TUN"},
		{`"listen":`, `"set_system_proxy":true,"listen":`, "系统代理"},
		{`"domain":`, `"invalid_rule_field":`, "检查失败"},
	} {
		bad := strings.Replace(next, tc.from, tc.to, 1)
		result := s.expect(t, 422, "POST", nativeApplyPath, withExpectedPID(bad, pid))
		if !strings.Contains(result["error"].(string), tc.reason) || s.core.current() != prev {
			t.Fatal("failed preflight interrupted the old core", tc.reason)
		}
		unchanged()
		expectNativeApplied(t, s, true)
	}
	// Refuse the final atomic rename after a successful launch. The original
	// target must be restarted, keeping its own runtime and applied identity.
	name, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer windows.CloseHandle(h)
		result := s.expect(t, 422, "POST", nativeApplyPath, withExpectedPID(next, pid))
		if !strings.Contains(result["error"].(string), "已恢复") {
			t.Fatal("missing rollback result")
		}
	}()
	unchanged()
	restored := s.core.current()
	if restored == nil || restored == prev || restored.target != prev.target {
		t.Fatal("wrong core after failed save")
	}
	expectNativeApplied(t, s, true)
	summary := s.expect(t, 200, "GET", nativeSummaryPath, "")
	if summary["smart"] != false {
		t.Fatal("changed summary on failed commit")
	}
	body := withExpectedPID(next, restored.cmd.Process.Pid)
	result := s.expect(t, 200, "POST", nativeApplyPath, body)
	current := s.core.current()
	if current == nil || current == restored || result["running"] != true || result["pid"] != float64(current.cmd.Process.Pid) || len(current.pool.engines) != 1 {
		t.Fatal("replacement was not running")
	}
	expectNativeApplied(t, s, true)
	rec, err := loadNative(path)
	if err != nil || rec.Mode != 0 || rec.Runtime.Config["experimental"] != nil || len(arr(asMap(rec.Runtime.Config["route"])["rules"])) != 1 {
		t.Fatal("wrong saved route or leaked runtime-only state")
	}
	b, err := os.ReadFile(path)
	if err != nil || bytes.Contains(b, []byte("ai.example.invalid")) || json.Valid(b) {
		t.Fatal("live import lost encryption")
	}
	if s.expect(t, 200, "GET", nativeSummaryPath, "")["smart"] != true {
		t.Fatal("stale desktop summary")
	}
	s.expect(t, 409, "POST", nativeApplyPath, body)
	if s.core.current() != current {
		t.Fatal("repeated stale request changed the core")
	}
}

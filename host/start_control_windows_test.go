//go:build windows && !infin_router

package main

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
)

func TestCancelDesktopApplyQueued(t *testing.T) {
	s, file := newNativeTest(t)
	s.native.mu.Lock()
	defer s.native.mu.Unlock()
	doc := `{"operationID":"` + testStartID + `","startStopped":true,` + nativeFixture(17890, false)[1:]
	waitStartCancel(t, s, nativeApplyPath, doc, "queued")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("cancelled desktop startup wrote a profile")
	}
}

func TestDesktopCancelledSwitchRestoresRun(t *testing.T) {
	core := os.Getenv("INFIN_TEST_CORE")
	if core == "" {
		t.Skip("requires INFIN_TEST_CORE")
	}
	s, file := newNativeTest(t)
	s.core = findCore(core)
	defer s.core.stop(true)
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	original := `{"operationID":"` + testStartID + `","startStopped":true,` + nativeFixture(port, false)[1:]
	state := s.expect(t, 200, "POST", nativeApplyPath, original)
	if state["systemProxy"] != false || state["tun"] != false {
		t.Fatal("missing desktop runtime flags")
	}
	prev := s.core.current()
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const nextID = "abcdefffffffffffffffffffffffffff"
	pid := prev.cmd.Process.Pid
	request := func(port int) string {
		return withExpectedPID(`{"operationID":"`+nextID+`",`+nativeFixture(port, true)[1:], pid)
	}
	occupied, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	busyPort := occupied.Addr().(*net.TCPAddr).Port
	conflict := s.expect(t, 422, "POST", nativeApplyPath, request(busyPort))
	if s.core.current() != prev || !strings.Contains(conflict["error"].(string), fmt.Sprint(busyPort)) {
		t.Fatal("port preflight disrupted previous run", conflict)
	}
	// Cancel precisely after detaching the old process. Rollback must use a
	// separate deadline and re-bind the unchanged encrypted state.
	s.core.onStopping = func(p *process) {
		s.core.onStopping = nil
		if p != prev || !s.starts.abort(nextID) {
			t.Error("failed to cancel a pending replacement")
		}
	}
	res := s.expect(t, 422, "POST", nativeApplyPath, request(port))
	restored := s.core.current()
	if restored == nil || restored == prev || restored.target != prev.target || !strings.Contains(res["error"].(string), "已取消启动，已恢复") {
		t.Fatal("cancel did not restore previous run", res)
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("cancel committed replacement")
	}
	expectNativeApplied(t, s, true)
}

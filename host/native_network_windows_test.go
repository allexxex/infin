//go:build windows && !infin_router

package main

import (
	"fmt"
	"net"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestNativeNetworkSelectorWindows(t *testing.T) {
	exe := os.Getenv("INFIN_TEST_EXTENDED")
	if exe == "" {
		t.Skip("requires INFIN_TEST_EXTENDED")
	}
	s, _ := newNativeTest(t)
	s.core = findCore(exe)
	defer s.core.stop(true)
	ls, e := localListener(0)
	if e != nil {
		t.Fatal(e)
	}
	doc := nativeFixture(ls.Addr().(*net.TCPAddr).Port, false)
	ls.Close()
	// An independent group referenced by only one rule must be testable.
	doc = strings.Replace(doc, `"outbounds":["HK/A","测试 B"],"default":"HK/A"`, `"outbounds":["HK/A","Home"],"default":"Home"},
 {"type":"selector","tag":"Rule only","outbounds":["测试 B"],"default":"测试 B"},
 {"type":"selector","tag":"Home","outbounds":["HK/A","Rule only"],"infin_subnet":[{"test":"interface:infin-impossible-1","target":"Rule only"}],"default":"HK/A"`, 1)
	doc = strings.Replace(doc, `"route":{"final":"PROXY"}`, `"route":{"final":"PROXY","rules":[{"action":"route","domain":["demo.invalid"],"outbound":"Rule only"}]}`, 1)
	launch := `{"startStopped":true,` + doc[1:]
	s.expect(t, 200, "POST", nativeApplyPath, launch)
	expectNativeApplied(t, s, true)
	p := s.core.current()
	pid := p.cmd.Process.Pid
	check := func(want string, rule float64) {
		t.Helper()
		m := s.expect(t, 200, "GET", nativeSummaryPath, "")
		if m["policyGroup"] != "Home" || m["strategy"] != "subnet" || m["networkChoice"] != want || m["networkRule"] != rule || m["picked"] != "" || !reflect.DeepEqual(asMap(m["nodeScopes"])["Rule only"], []any{"测试 B"}) {
			t.Fatalf("wrong network strategy %v", m)
		}
	}
	check("HK/A", 0)
	s.expect(t, 409, "POST", nativeApplyPath, launch)
	s.expect(t, 400, "POST", nativeApplyPath, withExpectedPID(launch, pid))
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"select","node":"HK/A","group":""}`)
	s.expect(t, 200, "PUT", "/api/select", fmt.Sprintf(`{"group":"Home","name":"Rule only","seconds":15,"pid":%d}`, pid))
	check("Rule only", -1)
	s.expect(t, 200, "PUT", "/api/select", fmt.Sprintf(`{"group":"Home","name":"","seconds":0,"pid":%d}`, pid))
	check("HK/A", 0)
	if s.core.current() != p {
		t.Fatal("selector update restarted the kernel")
	}
}

func TestNativeSelectionRebindWindows(t *testing.T) {
	exe := os.Getenv("INFIN_TEST_EXTENDED")
	if exe == "" {
		t.Skip("requires INFIN_TEST_EXTENDED")
	}
	s, _ := newNativeTest(t)
	s.core = findCore(exe)
	defer s.core.stop(true)
	ls, e := localListener(0)
	if e != nil {
		t.Fatal(e)
	}
	doc := nativeFixture(ls.Addr().(*net.TCPAddr).Port, false)
	ls.Close()
	s.expect(t, 200, "POST", nativeApplyPath, `{"startStopped":true,`+doc[1:])
	p := s.core.current()
	pid := p.cmd.Process.Pid
	expectNativeApplied(t, s, true)
	s.expect(t, 200, "PUT", "/api/select", `{"group":"PROXY","name":"测试 B"}`)
	expectNativeApplied(t, s, false)
	if m := s.expect(t, 200, "GET", nativeSummaryPath, ""); m["picked"] != "" || m["stalePolicy"] != true {
		t.Fatal("stale manual preference shown as current")
	}
	changed := strings.Replace(doc, `"default":"HK/A"`, `"default":"测试 B"`, 1)
	changed = strings.Replace(changed, `"picked":"HK/A"`, `"picked":"测试 B"`, 1)
	save := func(doc string) {
		s.expect(t, 200, "POST", nativeStatePath, fmt.Sprintf(`{"livePID":%d,`, pid)+doc[1:])
	}
	save(changed)
	expectNativeApplied(t, s, true)
	if m := s.expect(t, 200, "GET", nativeSummaryPath, ""); m["picked"] != "测试 B" || m["stalePolicy"] == true {
		t.Fatal("verified live change marked stale")
	}
	save(strings.Replace(changed, `"server_port":1`, `"server_port":3`, 1))
	expectNativeApplied(t, s, false)
	if s.core.current() != p {
		t.Fatal("autosave restarted the kernel")
	}
}

func TestNativeRuleDestinationWindows(t *testing.T) {
	exe := os.Getenv("INFIN_TEST_EXTENDED")
	if exe == "" {
		t.Skip("set INFIN_TEST_EXTENDED")
	}
	for _, kind := range []string{"subnet", "selector", "smart", "node"} {
		t.Run(kind, func(t *testing.T) {
			s, _ := newNativeTest(t)
			s.core = findCore(exe)
			defer s.core.stop(true)
			ln, err := localListener(0)
			if err != nil {
				t.Fatal(err)
			}
			doc := nativeFixture(ln.Addr().(*net.TCPAddr).Port, false)
			ln.Close()
			doc = strings.Replace(doc, `"mode":1`, `"mode":0`, 1)
			tag := "Work"
			rule := ""
			if kind == "subnet" {
				rule = `,"infin_subnet":[{"test":"interface:infin-impossible-1","target":"HK/A"}]`
			}
			if kind == "smart" {
				doc = strings.Replace(doc, `"plans":[]`, `"plans":[{"tag":"Work","type":"smart","outbounds":["测试 B","HK/A"],"interval":0,"tolerance":50}]`, 1)
			}
			if kind == "node" {
				tag = "测试 B"
			} else {
				doc = strings.Replace(doc, `"outbounds":[{`, `"outbounds":[{"tag":"Work","type":"selector","outbounds":["测试 B","HK/A"],"default":"测试 B"`+rule+`},{`, 1)
			}
			doc = strings.Replace(doc, `"final":"PROXY"`, `"final":"`+tag+`"`, 1)
			s.expect(t, 200, "POST", nativeApplyPath, `{"startStopped":true,`+doc[1:])
			p := s.core.current()
			pid := p.cmd.Process.Pid
			check := func(choice string) {
				t.Helper()
				m := s.expect(t, 200, "GET", nativeSummaryPath, "")
				got, _ := m["finalChoice"].(string)
				if m["picked"] != "HK/A" || m["finalTag"] != tag || m["finalKind"] != kind || got != choice || m["smart"] != false || m["stalePolicy"] == true {
					t.Fatalf("rule destination contaminated the manual path: %v", m)
				}
			}
			if kind == "subnet" || kind == "selector" {
				check("测试 B")
				if kind == "subnet" {
					s.expect(t, 200, "PUT", "/api/select", fmt.Sprintf(`{"group":"Work","name":"HK/A","seconds":60,"pid":%d}`, pid))
					check("HK/A")
				}
			} else {
				check("")
			}
			s.core.stop(false)
			off := s.expect(t, 200, "GET", nativeSummaryPath, "")
			if off["finalChoice"] != nil || off["finalRecent"] != nil || off["finalTag"] != tag {
				t.Fatal("stopped fallback guessed a live selection")
			}
		})
	}
}

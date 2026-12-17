//go:build windows && !infin_router

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const nestedNativeSmart = `{
	"mode":1,"system":false,"model":{"picked":"手动组","profiles":[]},
	"runtime":{"config":{"outbounds":[
		{"type":"selector","tag":"PROXY","outbounds":["A","B","C","手动组","精选","备用组","DIRECT","AUTO"],"default":"手动组"},
		{"type":"selector","tag":"手动组","outbounds":["精选","备用组","A"],"default":"精选"},
		{"type":"selector","tag":"精选","outbounds":["A","B"],"default":"A"},
		{"type":"selector","tag":"备用组","outbounds":["C"],"default":"C"},
		{"type":"urltest","tag":"AUTO","outbounds":["A","B"]},
		{"type":"direct","tag":"DIRECT"},
		{"type":"socks","tag":"A"},{"type":"trojan","tag":"B"},{"type":"http","tag":"C"}
	]},"plans":[
		{"tag":"精选","type":"smart","outbounds":["A","B"]},
		{"tag":"备用组","type":"smart","outbounds":["C"]}
	]}
}`

func TestNativeNamedSmartSelection(t *testing.T) {
	for _, tc := range []struct{ parent, child, group, picked string }{
		{"手动组", "精选", "精选", ""},
		{"手动组", "备用组", "备用组", ""},
		{"精选", "备用组", "精选", ""},
		{"手动组", "A", "", "A"},
		{"C", "精选", "", "C"},
		{"AUTO", "精选", "", "AUTO"},
	} {
		doc := strings.Replace(nestedNativeSmart, `"default":"精选"`, `"default":"`+tc.child+`"`, 1)
		doc = strings.Replace(doc, `"default":"手动组"`, `"default":"`+tc.parent+`"`, 1)
		rec, err := parseNative([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		got := rec.summary()
		if !reflect.DeepEqual(got["nodes"], []string{"A", "B", "C"}) || got["smartGroup"] != tc.group ||
			got["smart"] != (tc.group != "") || got["picked"] != tc.picked ||
			got["smartActive"] != false || got["recent"] != "" || got["last"] != "" {
			t.Fatal(tc, got)
		}
	}
	cycle := strings.Replace(nestedNativeSmart, `["精选","备用组","A"],"default":"精选"`, `["PROXY"],"default":"PROXY"`, 1)
	rec, err := parseNative([]byte(cycle))
	if err != nil || rec.Runtime.selection().valid || rec.strategy() != "" {
		t.Fatal("cyclic selector resolved to an active group")
	}
}

func TestNativeNamedSmartActions(t *testing.T) {
	s, path := newNativeTest(t)
	s.expect(t, 200, "POST", nativeStatePath, `{"record":`+nestedNativeSmart+`}`)
	rec, err := loadNative(path)
	if err != nil {
		t.Fatal(err)
	}
	// The mock only reports parent selections. A pin must not PUT a choice.
	var changed atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("Smart action rewrote a parent selector")
		}
		switch r.URL.Path {
		case "/proxies/PROXY":
			fmt.Fprint(w, `{"now":"手动组"}`)
		case "/proxies/手动组":
			if changed.Load() {
				fmt.Fprint(w, `{"now":"备用组"}`)
			} else {
				fmt.Fprint(w, `{"now":"精选"}`)
			}
		default:
			t.Error("unexpected proxy path", r.URL.Path)
		}
	}))
	defer mock.Close()
	selected := newEngine(GroupPlan{Type: "smart", Tag: "精选", Outbounds: []string{"A", "B"}})
	other := newEngine(GroupPlan{Type: "smart", Tag: "备用组", Outbounds: []string{"C"}})
	other.control("pin", "C", 0)
	s.core.running = &process{
		target: &target{address: strings.TrimPrefix(mock.URL, "http://"), pool: &pool{engines: []*engine{other, selected}}},
		cmd:    &exec.Cmd{Process: &os.Process{Pid: 217}}, done: make(chan struct{}),
	}
	s.native.applied = nativeBinding{digest: rec.binding.digest, done: s.core.running.done}
	expectNativeApplied(t, s, true)
	summary := func() map[string]any { return s.expect(t, 200, "GET", nativeSummaryPath, "") }
	if got := summary(); got["smartActive"] != true || got["recent"] != "" || got["picked"] != "" ||
		!reflect.DeepEqual(got["smartMembers"], []any{"A", "B"}) {
		t.Fatal("fake default or missing members", got)
	}
	selected.record("tcp", "web.test", "A", time.Millisecond, true)
	selected.record("udp", "game.test", "A", time.Millisecond, true)
	selected.record("udp", "game.test", "B", time.Millisecond, true)
	for _, body := range []string{
		`{"action":"select","group":"精选","node":"C"}`,
		`{"action":"select","group":"PROXY","node":"A"}`,
		`{"action":"select","group":"精选","node":"手动组"}`,
		`{"action":"reset","group":"备用组"}`,
		`{"action":"reset"}`,
	} {
		s.expect(t, 422, "POST", nativeActionPath, body)
	}
	if selected.pin != "" || other.pin != "C" {
		t.Fatal("stale action affected a group")
	}
	s.expect(t, 200, "POST", nativeActionPath, `{"action":"select","group":"精选","node":"B"}`)
	if got := summary(); got["picked"] != "B" || got["recent"] != "A" || got["last"] != "B" || got["recentSeconds"] != 300. {
		t.Fatal(got)
	}
	changed.Store(true)
	expectNativeApplied(t, s, false)
	if got := summary(); got["smartActive"] != false || got["stalePolicy"] != true || got["picked"] != "" || got["last"] != "" || got["recent"] != "" {
		t.Fatal("unexpected pin on a changed parent")
	}
	const reset = `{"action":"reset","group":"精选"}`
	s.expect(t, 422, "POST", nativeActionPath, reset)
	if selected.pin != "B" {
		t.Fatal("reset despite divergent live selector")
	}
	changed.Store(false)
	s.expect(t, 200, "POST", nativeActionPath, reset)
	expectNativeApplied(t, s, true)
	after, err := loadNative(path)
	if err != nil || after.binding.digest != rec.binding.digest || after.Model["picked"] != "手动组" ||
		selected.pin != "" || other.pin != "C" || summary()["recent"] != "A" {
		t.Fatal("selection changed profile, activity or another group", err)
	}
	s.core.running.target.pool.engines = []*engine{other}
	if got := summary(); got["smartActive"] != false || got["picked"] != "" || got["recent"] != "" {
		t.Fatal("stale state from previous group", got)
	}
}

func TestNativeManualParentRemainsManual(t *testing.T) {
	s, path := newNativeTest(t)
	doc := strings.ReplaceAll(nestedNativeSmart, `"default":"手动组"`, `"default":"A"`)
	s.expect(t, 200, "POST", nativeStatePath, `{"record":`+doc+`}`)
	s.expect(t, 422, "POST", nativeActionPath, `{"action":"select","group":"精选","node":"B"}`)
	s.expect(t, 200, "POST", nativeActionPath, `{"action":"select","group":"","node":"C"}`)
	rec, err := loadNative(path)
	if err != nil || rec.Model["picked"] != "C" || rec.selector()["default"] != "C" || rec.strategy() != "" {
		t.Fatal(err)
	}
}

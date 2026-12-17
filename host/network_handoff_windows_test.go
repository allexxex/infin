//go:build windows && !infin_router

package main

import (
	"context"
	"fmt"
	"net"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func syntheticWindowsHandoff(t *testing.T) {
	t.Helper()
	sent := 0
	winWatchers.Range(func(k, v any) bool {
		r := winRoutePrefix{Index: 831}
		r.Destination.Family = windows.AF_INET
		for _, kind := range []uintptr{2, 1, 2, 1} {
			syscall.SyscallN(winRouteCallback(), k.(uintptr), uintptr(unsafe.Pointer(&r)), kind)
		}
		runtime.KeepAlive(&r)
		sent++
		return true
	})
	if sent == 0 {
		t.Fatal("no active Windows event subscription")
	}
}

func TestWinNetworkStaleSamples(t *testing.T) {
	w := watchNetwork()
	defer w.close()
	before := observeNetwork().Key
	e := scoreFixture()
	e.order("tcp", "video")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &pool{ctx: ctx, engines: []*engine{e}}
	p.monitorNetwork()
	mock := subscriptionResolver{system: func(context.Context, string, string) ([]netip.Addr, error) {
		syntheticWindowsHandoff(t)
		return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
	}}
	start := time.Now()
	res, err := diagnosticLookup(t.Context(), dnsCheck{Kind: "subscription", Name: "cdn.example.org"}, mock, nil)
	if res != nil || err == nil || !strings.Contains(err.Error(), "网络已变化") {
		t.Fatalf("stale DNS result accepted: %v %v", res, err)
	}
	if !w.changed() || before != observeNetwork().Key {
		t.Fatal("expected temporary handoff with original snapshot")
	}
	for {
		e.mu.Lock()
		changed := !e.networkChanged.Before(start) && len(e.sites) == 0
		e.mu.Unlock()
		if changed {
			break
		}
		if time.Since(start) > 2*time.Second {
			t.Fatal("Smart cache remained")
		}
		time.Sleep(time.Millisecond * 10)
	}
	newer := watchNetwork()
	defer newer.close()
	if newer.changed() {
		t.Fatal("new measurement inherited obsolete event")
	}
	t.Logf("Win32 synthetic notifications invalidated DNS and Smart within %v without changing OS routes", time.Since(start))
}

func TestWinNetworkInterruptedTest(t *testing.T) {
	c := probeTestCore(t)
	s := newServer("127.0.0.1:22002", c)
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	key := observeNetwork().Key
	body := fmt.Sprintf(`{"kind":"delay","names":["A"],"network":%q,"id":"win-flash-abc","nodes":[{"type":"socks","tag":"A","server":"127.0.0.1","server_port":%d,"version":"5"}]}`, key, l.Addr().(*net.TCPAddr).Port)
	finish := make(chan *httptest.ResponseRecorder, 1)
	go func() { finish <- s.serve(s.request("POST", "/api/probe", body)) }()
	l.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second))
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	at := time.Now()
	syntheticWindowsHandoff(t)
	select {
	case response := <-finish:
		if response.Code != 409 {
			t.Fatalf("stale probe HTTP %d", response.Code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("probe not cancelled")
	}
	if c.current() != nil || key != observeNetwork().Key {
		t.Fatal("persistent proxy or route changed")
	}
	t.Logf("Win32 synthetic handoff cancelled in-flight local probe in %v", time.Since(at))
}

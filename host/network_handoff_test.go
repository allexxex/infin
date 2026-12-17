//go:build !infin_router

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"runtime"
	"testing"
	"time"
)

// A private fixture inside the no-NIC QEMU guest changes only the two
// simulated default routes. Ordinary unit tests never touch host routing.
func hasGuestPaths() bool {
	return runtime.GOOS == "linux" && os.Getenv("INFIN_TEST_DUALNET") == "isolated-qemu" && os.Getenv("INFIN_TEST_EXTENDED") == "/bin/sing-box"
}
func guestRoute(t *testing.T, n byte) {
	t.Helper()
	if !hasGuestPaths() {
		t.Fatal("guest network required")
	}
	conn, err := net.DialTimeout("unix", "/run/simulated-handoff", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, e := conn.Write([]byte{n}); e != nil {
		t.Fatal(e)
	}
	b, e := recv(conn, 1)
	if e != nil || b[0] != n {
		t.Fatal("guest default path", n, e)
	}
}
func TestHandoffDuringMeasure(t *testing.T) {
	if !hasGuestPaths() {
		t.Skip("private guest only")
	}
	c := probeTestCore(t)
	s := newServer("127.0.0.1:22002", c)
	ln, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	prior := observeNetwork()
	if len(prior.Interfaces) != 2 {
		t.Fatal("expected both active links")
	}
	body := fmt.Sprintf(`{"kind":"delay","names":["A"],"network":%q,"id":"measure-one","nodes":[{"type":"socks","tag":"A","server":"127.0.0.1","server_port":%d,"version":"5"}]}`, prior.Key, ln.Addr().(*net.TCPAddr).Port)
	finish := make(chan *httptest.ResponseRecorder, 1)
	go func() { finish <- s.serve(s.request("POST", "/api/probe", body)) }()
	ln.(*net.TCPListener).SetDeadline(time.Now().Add(8 * time.Second))
	conn, e := ln.Accept()
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	start := time.Now()
	guestRoute(t, 1)
	defer guestRoute(t, 0)
	after := observeNetwork()
	if after.Key == prior.Key || len(after.Interfaces) != 2 {
		t.Fatalf("same addresses, changed route not detected: %+v %+v", prior, after)
	}
	select {
	case response := <-finish:
		if response.Code != 409 {
			t.Fatalf("want stale, got %d %s", response.Code, response.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("test process not reaped")
	}
	s.expect(t, 409, "POST", "/api/probe", body)
	if c.current() != nil {
		t.Fatal("test started a persistent core")
	}
	t.Log("new route, unchanged interfaces, active test discarded", time.Since(start))
}

func TestAvoidFutureInbounds(t *testing.T) {
	var sockets []net.Listener
	for i := 0; i < 4; i++ {
		l, e := localListener(0)
		if e != nil {
			t.Fatal(e)
		}
		defer l.Close()
		sockets = append(sockets, l)
	}
	seq := 0
	ports := []any{}
	for i := range 3 {
		number := sockets[i].Addr().(*net.TCPAddr).Port
		ports = append(ports, map[string]any{"listen_port": []any{float64(number), number, json.Number(fmt.Sprint(number))}[i]})
	}
	cfg := map[string]any{"inbounds": ports}
	chosen, e := chooseListener(cfg, func(port int) (net.Listener, error) {
		seq++
		return sockets[seq-1], nil
	})
	if e != nil || chosen != sockets[3] || seq != 4 {
		t.Fatal("port collision", e, seq)
	}
	for _, l := range sockets[:3] {
		next, e := net.Listen("tcp4", l.Addr().String())
		if e != nil {
			t.Fatal("stale reservation", e)
		}
		next.Close()
	}
}

//go:build windows && !infin_router

package main

// All listening sockets in these tests are 127.0.0.1:0. No test enumerates
// the user's LAN, installs firewall rules, contacts a real peer or runs a core.
import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const studioTestBind = "192.168.41.8/24"
const studioTestPeer = "192.168.41.9"

type studioTestListener struct{ net.Listener }
type studioTestConn struct{ *net.TCPConn }

func (l studioTestListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &studioTestConn{c.(*net.TCPConn)}, nil
}
func (c *studioTestConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP(studioTestPeer), Port: 44222}
}

type studioTestShare struct {
	g         *studioShare
	c         *console
	proc      *process
	same      atomic.Bool
	mixed     *net.TCPListener
	lan       net.Listener
	requested string
	watches   networkWatchSet
}

func studioTestSocket(t *testing.T) *net.TCPListener {
	t.Helper()
	listener, err := listenStudioShare("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener.(*net.TCPListener)
}

func newStudioTestShare(t *testing.T) *studioTestShare {
	t.Helper()
	a := &studioTestShare{g: &studioShare{}, c: &console{}, mixed: studioTestSocket(t)}
	a.proc = &process{target: &target{port: 9999, mixedPort: a.mixed.Addr().(*net.TCPAddr).Port}, cmd: &exec.Cmd{Process: &os.Process{Pid: 4242}}, done: make(chan struct{})}
	a.c.running = a.proc
	a.same.Store(true)
	a.g.snapshot = func() ([]lanPort, string) {
		id := "privateA"
		if !a.same.Load() {
			id = "privateB"
		}
		return []lanPort{{"Wi-Fi", studioTestBind}, {"test", "192.168.41.12/24"}, {"invalid", "0.0.0.0/0"}, {"public", "192.0.2.8/24"}}, id
	}
	a.g.listen = func(address string) (net.Listener, error) {
		a.requested = address
		a.lan = studioTestSocket(t)
		return studioTestListener{a.lan}, nil
	}
	a.g.watch = func() *networkWatch { return a.watches.open(func(func()) func() { return nil }) }
	t.Cleanup(func() {
		a.g.mu.Lock()
		a.g.closeLocked(a.g.live)
		a.g.mu.Unlock()
	})
	return a
}

func (a *studioTestShare) act(t *testing.T, q studioShareRequest) result {
	t.Helper()
	r, e := a.g.handle(a.c, q)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func (a *studioTestShare) start(t *testing.T) string {
	t.Helper()
	r := a.act(t, studioShareRequest{Action: "start", ExpectedPID: 4242, Network: "privateA", Bind: studioTestBind, Confirm: true})
	if r["running"] != true || r["bind"] != studioTestBind || len(r["allowed"].([]result)) != 0 || !a.g.running(a.c) {
		t.Fatal(r)
	}
	if a.requested != "192.168.41.8:"+strconv.Itoa(a.proc.mixedPort) {
		t.Fatal(a.requested)
	}
	return r["session"].(string)
}

func (a *studioTestShare) client(t *testing.T) net.Conn {
	t.Helper()
	dial := net.Dialer{Timeout: time.Second}
	c, e := dial.Dial("tcp4", a.lan.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(3 * time.Second))
	return c
}

func studioTestClosed(t *testing.T, c net.Conn) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	b := make([]byte, 1)
	if n, err := c.Read(b); n != 0 || err == nil {
		t.Fatal("unexpected forwarded data")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("connection was not closed")
	}
}
func (a *studioTestShare) stream(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	c := a.client(t)
	a.mixed.SetDeadline(time.Now().Add(2 * time.Second))
	upstream, e := a.mixed.Accept()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { upstream.Close() })
	upstream.SetDeadline(time.Now().Add(3 * time.Second))
	for _, b := range [][]byte{[]byte("CONNECT service.invalid:443 HTTP/1.1\r\n\r\n"), {5, 1, 0}} {
		if _, e = c.Write(b); e != nil {
			t.Fatal(e)
		}
		buf := make([]byte, len(b))
		if _, e = io.ReadFull(upstream, buf); e != nil || !bytes.Equal(b, buf) {
			t.Fatal("forward to mixed", e)
		}
		if _, e = upstream.Write(b); e != nil {
			t.Fatal(e)
		}
		if _, e = io.ReadFull(c, buf); e != nil || !bytes.Equal(b, buf) {
			t.Fatal("forward from mixed", e)
		}
	}
	return c, upstream
}

func TestStudioShareBindingAndConsent(t *testing.T) {
	a := newStudioTestShare(t)
	status := a.act(t, studioShareRequest{Action: "status"})
	if status["running"] != false || status["port"] != a.proc.mixedPort || status["session"] != "" || len(status["interfaces"].([]lanPort)) != 2 {
		t.Fatal(status)
	}
	valid := studioShareRequest{Action: "start", ExpectedPID: 4242, Network: "privateA", Bind: studioTestBind, Confirm: true}
	for _, raw := range []string{"", "0.0.0.0/0", "127.0.0.1/8", "192.0.2.8/24", "192.168.41.0/24", "192.168.41.255/24", "192.168.41.8/15", "172.15.1.3/16", "10.0.0.2/7", "::1/128", "fe80::1/64", "::ffff:192.168.41.8/120", "192.168.41.8/31", "192.168.41.8/32"} {
		if _, ok := studioSharePrefix(raw); ok {
			t.Error("invalid listener accepted", raw)
		}
	}
	for _, raw := range []string{"10.1.1.1/8", "172.16.1.1/12", "192.168.0.1/16", "192.168.1.5/30"} {
		if _, ok := studioSharePrefix(raw); !ok {
			t.Error("valid listener rejected", raw)
		}
	}
	for _, adjust := range []func(*studioShareRequest){
		func(q *studioShareRequest) { q.Bind = "192.168.41.21/24" },
		func(q *studioShareRequest) { q.Bind = "192.168.41.8/23" },
		func(q *studioShareRequest) { q.ExpectedPID++ },
		func(q *studioShareRequest) { q.Confirm = false },
		func(q *studioShareRequest) { q.Network = "other" },
	} {
		bad := valid
		adjust(&bad)
		if _, e := a.g.handle(a.c, bad); e == nil || a.requested != "" {
			t.Fatal("unsafe bind", bad)
		}
	}
	a.proc.mixedPort = 0
	if _, e := a.g.handle(a.c, valid); e == nil || a.requested != "" {
		t.Fatal("non-mixed loopback port accepted")
	}
}

func TestStudioShareRejectsBeforeAllowAndDisconnectsOnRevoke(t *testing.T) {
	a := newStudioTestShare(t)
	session := a.start(t)
	for _, ip := range []string{"127.0.0.1", "192.168.41.0", "192.168.41.255", "192.168.41.8", "192.168.41.12", "192.168.42.9", "::ffff:192.168.41.9", "1.1.1.1", "192.168.41.0/24", "*"} {
		if _, err := a.g.handle(a.c, studioShareRequest{Action: "allow", IP: ip, Session: session}); err == nil {
			t.Error("unsafe IP accepted", ip)
		}
	}
	studioTestClosed(t, a.client(t))
	a.mixed.SetDeadline(time.Now().Add(40 * time.Millisecond))
	if c, e := a.mixed.Accept(); e == nil {
		c.Close()
		t.Fatal("unapproved device reached mixed")
	}
	req := studioShareRequest{Action: "status"}
	rows := a.act(t, req)["pending"].([]result)
	if len(rows) != 1 || rows[0]["ip"] != studioTestPeer || rows[0]["at"].(int64) <= 0 {
		t.Fatal(rows)
	}
	a.act(t, studioShareRequest{Action: "allow", IP: studioTestPeer, Session: session})
	c, u := a.stream(t)
	r := a.act(t, req)
	if len(r["pending"].([]result)) != 0 || r["allowed"].([]result)[0]["active"] != 1 {
		t.Fatal(r)
	}
	a.act(t, studioShareRequest{Action: "revoke", IP: studioTestPeer, Session: session})
	studioTestClosed(t, c)
	studioTestClosed(t, u)
	studioTestClosed(t, a.client(t))
	a.act(t, studioShareRequest{Action: "stop", Session: session})
	next := a.start(t)
	if next == session {
		t.Fatal("reused grant session")
	}
	if _, err := a.g.handle(a.c, studioShareRequest{Action: "allow", IP: studioTestPeer, Session: session}); err == nil {
		t.Fatal("accepted stale authorization")
	}
	studioTestClosed(t, a.client(t))
}

func TestStudioShareLifecycle(t *testing.T) {
	for _, reason := range []string{"stop", "core", "network", "handoff"} {
		t.Run(reason, func(t *testing.T) {
			a := newStudioTestShare(t)
			session := a.start(t)
			a.act(t, studioShareRequest{Action: "allow", IP: studioTestPeer, Session: session})
			c, u := a.stream(t)
			switch reason {
			case "stop":
				a.act(t, studioShareRequest{Action: "stop", Session: session})
			case "core":
				close(a.proc.done)
			case "network":
				a.same.Store(false)
			case "handoff":
				a.g.mu.Lock()
				a.g.live.watch.source.signal()
				a.g.mu.Unlock()
			}
			studioTestClosed(t, c)
			studioTestClosed(t, u)
			if a.g.running(a.c) {
				t.Fatal("listener survived", reason)
			}
			state := a.act(t, studioShareRequest{Action: "status"})
			if state["session"] != "" || len(state["pending"].([]result))+len(state["allowed"].([]result)) != 0 {
				t.Fatal(state)
			}
		})
	}
}

func TestStudioShareEndpointIsLocalAndAuthenticated(t *testing.T) {
	a := newStudioTestShare(t)
	s := &server{host: "127.0.0.1:18652", desktop: true, core: a.c, token: "offline-test", jobs: make(chan struct{}, 1)}
	s.native.share.snapshot = a.g.snapshot
	s.native.share.listen = a.g.listen
	s.native.share.watch = a.g.watch
	for _, tc := range []struct {
		token, body string
		status      int
	}{
		{"", "", 401}, {"offline-test", "", 200}, {"offline-test", `{"action":"start","port":22}`, 400},
		{"offline-test", `{"action":"allow","ip":"192.168.41.9"}`, 422},
	} {
		method := http.MethodGet
		if tc.body != "" {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, "/api/desktop/share", strings.NewReader(tc.body))
		req.Host = s.host
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tc.token)
		res := httptest.NewRecorder()
		s.ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Fatal(tc.status, res.Code, res.Body.String())
		}
	}
}

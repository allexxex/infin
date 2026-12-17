//go:build !infin_router

// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"infin.local/console/internal/meshwire"
)

func newMeshRelayTest(t *testing.T, port int, credentials *meshwire.Credentials) (string, int, func()) {
	t.Helper()
	ip := net.IPv4(127, 0, 0, 1)
	tcp, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: ip, Port: port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tcp.Close() })
	port = tcp.Addr().(*net.TCPAddr).Port
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: port})
	if err != nil {
		t.Fatal(err)
	}
	if credentials == nil {
		var seed [64]byte
		rand.Read(seed[:])
		credentials, err = meshwire.NewCredentials(seed[:])
		if err != nil {
			t.Fatal(err)
		}
	}
	code, err := credentials.Invitation(udp.LocalAddr().(*net.UDPAddr).AddrPort())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	exited := make(chan struct{})
	go func() { defer close(exited); _ = meshwire.Serve(ctx, credentials, tcp, udp) }()
	stop := func() {
		cancel()
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			t.Fatal("relay shutdown hung")
		}
	}
	t.Cleanup(stop)
	return code, port, stop
}
func meshWait(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("mesh state transition timed out")
}
func meshPeer(t *testing.T, node map[string]any, snapshot result) map[string]any {
	t.Helper()
	cp := readProtocolNode(t, node)
	peer := cp["peers"].([]any)[0].(map[string]any)
	ep := netip.MustParseAddrPort(snapshot["endpoint"].(string))
	if !ep.Addr().IsLoopback() {
		t.Fatal("non-loopback test endpoint")
	}
	peer["port"] = ep.Port()
	peer["public_key"] = snapshot["publicKey"]
	return readProtocolNode(t, cp)
}
func startMesh(t *testing.T, f *localGatewayTest, m *meshController, code string, ids ...string) result {
	t.Helper()
	rev := f.status(t)["revision"].(string)
	req := meshRequest{Confirm: true, Revision: rev, ExpectedPID: f.start.ExpectedPID, IDs: ids, Code: code}
	if err := m.start(req, f.g, f.c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.stop)
	meshWait(t, func() bool { return m.snapshot()["connected"] == true })
	out := m.snapshot()
	if out["publicKey"] == out["localPublicKey"] || out["localPublicKey"] != gatewayPublic(f.g.config.Key) {
		t.Fatal("listener key isolation")
	}
	return out
}
func TestMeshAuthorization(t *testing.T) {
	f := leaseFixture(t)
	m := &meshController{}
	code, _, stopRelay := newMeshRelayTest(t, 0, nil)
	defer stopRelay()
	f.run(t, f.start)
	out := startMesh(t, f, m, code, f.one.id(), f.two.id())
	clientA, clientB := meshPeer(t, f.first, out), meshPeer(t, f.second, out)
	serialized, _ := json.Marshal(out)
	if strings.Contains(string(serialized), code) || strings.Contains(string(serialized), f.g.config.Key) {
		t.Fatal("secret in response")
	}
	const dst = "192.0.2.7:443"
	f.probe(t, clientA, dst, "A", nil)
	f.probe(t, clientB, "192.0.2.7:8443", "B", nil)
	f.probe(t, clientA, "192.0.2.7:8443", "", nil)
	f.probe(t, clientB, "10.0.0.13:443", "", nil)
	if snap := m.snapshot(); snap["rx"].(uint64) == 0 || snap["tx"].(uint64) == 0 {
		t.Fatal("no visible transport activity")
	}
	edit := func(verb string) { f.run(t, gatewayRequest{Action: verb, Confirm: true, ID: f.one.id()}) }
	f.probe(t, clientA, dst, "A", func(a net.Conn) {
		f.probe(t, clientB, dst, "B", func(b net.Conn) {
			edit("pause")
			checkGatewayBlocked(t, a)
			if traceRead(t, b, 1) != "B" {
				t.Fatal("other client's session was closed")
			}
		})
	})
	f.probe(t, clientA, dst, "", nil)
	edit("resume")
	f.probe(t, clientA, dst, "A", nil)
	edit("revoke")
	f.probe(t, clientA, dst, "", nil)
	f.probe(t, clientB, dst, "B", nil)
	if len(m.snapshot()["ids"].([]string)) != 1 {
		t.Fatal("deleted peer retained")
	}
	f.g.stop()
	if m.running() || m.snapshot()["connected"] != false {
		t.Fatal("survived LAN shutdown")
	}
	t.Log("real WG A/B via TLS relay; port + private network denied, live pause, resume and revoke, B untouched, gateway stops remote")
}
func TestMeshHandoff(t *testing.T) {
	f := leaseFixture(t)
	f.run(t, f.start)
	var seed [64]byte
	rand.Read(seed[:])
	c, err := meshwire.NewCredentials(seed[:])
	if err != nil {
		t.Fatal(err)
	}
	code, port, stop := newMeshRelayTest(t, 0, c)
	m := &meshController{}
	out := startMesh(t, f, m, code, f.one.id())
	const dst = "192.0.2.7:443"
	a, b := meshPeer(t, f.first, out), meshPeer(t, f.second, out)
	f.probe(t, a, dst, "A", nil)
	f.probe(t, b, dst, "", nil)
	f.probe(t, f.second, dst, "B", nil)
	stop()
	meshWait(t, func() bool { return m.snapshot()["connected"] == false })
	newMeshRelayTest(t, port, c)
	meshWait(t, func() bool { return m.snapshot()["connected"] == true })
	f.probe(t, a, dst, "A", nil)
	f.moved.Store(true)
	meshWait(t, func() bool { return !m.running() })
	f.moved.Store(false)
	meshWait(t, func() bool { return f.status(t)["active"] == true })
	if m.running() {
		t.Fatal("silent cross-network activation")
	}
	t.Log("selected peer only; relay loss and reconnect; local handoff stops remote and requires manual re-enable")
}
func TestMeshDatagrams(t *testing.T) {
	f := leaseFixture(t, true)
	f.g.config.Peers[0].Transport = "udp"
	f.run(t, f.start)
	code, _, _ := newMeshRelayTest(t, 0, nil)
	m := &meshController{}
	out := startMesh(t, f, m, code, f.one.id())
	node := meshPeer(t, f.first, out)
	err := f.c.isolatedProbe(t.Context(), []any{node}, func(ctx context.Context, p *pool) {
		ctrl, b, e := p.dial(ctx, node["tag"].(string), 3, []byte{1, 0, 0, 0, 0, 0, 0})
		if e != nil {
			t.Fatal(e)
		}
		defer ctrl.Close()
		sock, e := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(b[len(b)-2:]))})
		if e != nil {
			t.Fatal(e)
		}
		defer sock.Close()
		exchange := func(addr string, size int, allow bool) {
			dst, _ := encodeDest(addr)
			packet := append(append([]byte{0, 0, 0}, dst...), bytes.Repeat([]byte{byte(size)}, size)...)
			buf := make([]byte, 2048)
			budget := 4 * time.Second
			if !allow {
				budget = 800 * time.Millisecond
			}
			sock.SetDeadline(time.Now().Add(budget))
			if _, e = sock.Write(packet); e != nil {
				t.Fatal(e)
			}
			n, e := sock.Read(buf)
			if allow && (e != nil || !bytes.Equal(buf[:n], packet)) {
				t.Fatalf("udp %d, got %d bytes err=%v", size, n, e)
			}
			if !allow && !errors.Is(e, os.ErrDeadlineExceeded) {
				t.Fatalf("UDP policy violation %v %d", e, n)
			}
		}
		exchange("203.0.113.17:443", 21, true)
		exchange("203.0.113.17:443", 1216, true)
		exchange("203.0.113.17:8443", 15, false)
		f.run(t, gatewayRequest{Action: "revoke", ID: f.one.id(), Confirm: true})
		if m.running() {
			t.Fatal("last remote grant disappeared")
		}
		exchange("203.0.113.17:443", 16, false)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("WireGuard over relay UDP 21/1216 bytes intact; wrong port and revoked peer silent")
}

func TestMeshAdminIsolation(t *testing.T) {
	s := newServer("127.0.0.1:39872", &console{})
	req := s.request(http.MethodGet, "/api/mesh", "")
	req.Header.Del("Authorization")
	if s.serve(req).Code != 401 {
		t.Fatal("missing auth")
	}
	if status := s.expect(t, 200, "GET", "/api/mesh", ""); status["enabled"] != false || status["connected"] != false {
		t.Fatal("enabled by default")
	}
	s.expect(t, 400, "POST", "/api/mesh", `{"action":"start","password":"example"}`)
	s.expect(t, 422, "POST", "/api/mesh", `{"action":"start","confirm":true,"ids":["fake"],"code":"test"}`)
	s.expect(t, 200, "POST", "/api/mesh", `{"action":"stop"}`)
}

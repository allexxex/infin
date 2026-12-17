//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type localGatewayTest struct {
	g             *lanGateway
	c             *console
	one, two      pairedDevice
	first, second map[string]any
	start         gatewayRequest
	moved         atomic.Bool
}

func leaseFixture(t *testing.T, udp ...bool) *localGatewayTest {
	t.Helper()
	c, _ := traceCore(t, len(udp) > 0 && udp[0])
	f := &localGatewayTest{c: c}
	const bind = "127.0.0.1/8"
	g := &lanGateway{discover: func() []lanPort { return []lanPort{{"loop", bind}} }, network: func() networkSample {
		name := "lab"
		if f.moved.Load() {
			name = "other-lab"
		}
		return networkSample{Key: name}
	}}
	f.g = g
	g.init(t.TempDir())
	t.Cleanup(g.stop)
	sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := sock.LocalAddr().(*net.UDPAddr).Port
	sock.Close()
	f.start = gatewayRequest{Action: "start", Port: port, Bind: bind, ExpectedPID: c.current().cmd.Process.Pid, Confirm: true, Resume: true}
	pair := func(node string, ports []int) map[string]any {
		t.Helper()
		key, pub := protocolKey(t)
		reply, e := g.handle(gatewayRequest{Action: "pair", Bind: bind, Port: port, Confirm: true, Public: pub, Label: node, Mode: "node", Node: node, Transport: "tcp", Ports: ports}, c)
		if e != nil {
			t.Fatal(e)
		}
		if reply["ownKey"] != true || strings.Contains(reply["profile"].(string), "PrivateKey") {
			t.Fatal("client-supplied key exposed")
		}
		return readProtocolNode(t, map[string]any{"tag": node, "type": "wireguard", "address": []string{reply["ip"].(string) + "/32"}, "private_key": key, "peers": []any{map[string]any{"address": "127.0.0.1", "port": port, "public_key": gatewayPublic(g.config.Key), "allowed_ips": []string{"0.0.0.0/0"}}}})
	}
	f.first = pair("A", []int{443})
	f.second = pair("B", []int{8443, 443})
	f.one, f.two = g.config.Peers[0], g.config.Peers[1]
	return f
}

func (f *localGatewayTest) run(t *testing.T, req gatewayRequest) result {
	t.Helper()
	out, e := f.g.handle(req, f.c)
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func (f *localGatewayTest) status(t *testing.T) result {
	t.Helper()
	return f.run(t, gatewayRequest{Action: "status"})
}
func (f *localGatewayTest) probe(t *testing.T, client map[string]any, address, expected string, fn func(net.Conn)) {
	t.Helper()
	budget := 4 * time.Second
	if expected == "" {
		budget = 850 * time.Millisecond
	}
	tried := false
	err := f.c.isolatedProbe(t.Context(), []any{client}, func(ctx context.Context, p *pool) {
		tried = true
		end, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		target, _ := encodeDest(address)
		conn, _, err := p.dial(end, client["tag"].(string), 1, target)
		if err != nil {
			if expected != "" {
				t.Fatal("expected a reachable paired device")
			}
			return
		}
		defer conn.Close()
		if expected != "" {
			conn.SetDeadline(time.Now().Add(20 * time.Second))
			if traceRead(t, conn, 1) != expected {
				t.Fatal("wrong egress")
			}
			if fn != nil {
				fn(conn)
			}
			return
		}
		checkGatewayBlocked(t, conn)
	})
	if err != nil || !tried {
		t.Fatal("client fixture failed")
	}
}
func checkGatewayBlocked(t *testing.T, conn net.Conn) {
	t.Helper()
	conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err := conn.Write([]byte{1}); err == nil {
		if _, err := recv(conn, 1); err == nil {
			t.Fatal("traffic passed a disabled or unauthorized grant")
		}
	}
}
func TestGatewayLiveIsolation(t *testing.T) {
	f := leaseFixture(t)
	status := f.run(t, f.start)
	parent := f.c.current()
	f.g.mu.Lock()
	helper := f.g.live.helper
	f.g.mu.Unlock()
	req := func(action string) gatewayRequest {
		return gatewayRequest{Action: action, ID: f.one.id(), Confirm: true}
	}
	if _, e := parent.call(t.Context(), http.MethodGet, "/infin/gateway", nil); e == nil {
		t.Fatal("controller available outside dedicated helper")
	}
	// The helper route has no independent listener, no authority to add peers,
	// change destinations or extend a lease, and no support for foreign keys.
	unauthorized := &target{address: helper.target.address, secret: "invalid-test-token"}
	if _, e := unauthorized.call(t.Context(), http.MethodGet, "/infin/gateway", nil); e == nil {
		t.Fatal("missing helper authentication")
	}
	for _, invalid := range []string{`{"slot":2,"action":"add"}`, `{"slot":2,"action":"pause","expires":9}`, `{"slot":200,"action":"resume"}`, `{"slot":2,"action":"pause"}{}`} {
		if _, e := helper.target.call(t.Context(), http.MethodPost, "/infin/gateway", []byte(invalid)); e == nil {
			t.Fatal("accepted invalid scope")
		}
	}
	if _, e := f.g.handle(gatewayRequest{Action: "pause", ID: f.one.id()}, f.c); e == nil {
		t.Fatal("missing consent")
	}
	if _, e := f.g.handle(req("renew"), f.c); e == nil {
		t.Fatal("unsolicited in-place renewal")
	}
	f.probe(t, f.second, "192.0.2.8:8443", "B", func(stable net.Conn) {
		still := func() {
			t.Helper()
			if traceRead(t, stable, 65536) != "B" {
				t.Fatal("other device interrupted")
			}
			f.g.mu.Lock()
			defer f.g.mu.Unlock()
			if f.g.live == nil || f.g.live.helper != helper || f.c.current() != parent {
				t.Fatal("interrupted a surviving component")
			}
		}
		still()
		f.probe(t, f.first, "192.0.2.5:8443", "", nil)
		f.probe(t, f.first, "192.0.2.5:443", "A", func(a net.Conn) {
			info := f.status(t)
			encoded, _ := json.Marshal(info)
			raw, e := helper.target.call(t.Context(), http.MethodGet, "/infin/gateway", nil)
			if e != nil {
				t.Fatal(e)
			}
			for _, s := range []string{f.one.Public, f.two.Public, f.g.config.Key, gatewayPublic(f.g.config.Key), "192.0.2.5", "192.0.2.8", "PrivateKey"} {
				if bytes.Contains(raw, []byte(s)) || bytes.Contains(encoded, []byte(s)) {
					t.Fatal("restricted data exposed")
				}
			}
			if bytes.Contains(raw, []byte("127.0.0.1")) || bytes.Contains(raw, []byte(f.one.IP)) {
				t.Fatal("address returned by helper")
			}
			for _, d := range info["peers"].([]result) {
				a, ok := d["activity"].(gatewayActivity)
				if !ok || !a.Enabled || a.Active != 1 || a.Established <= 0 || a.Session != "established" || a.Upload < 1 || a.Download < 1 {
					t.Fatalf("incomplete activity evidence: ok=%t enabled=%t active=%d session=%s received=%d sent=%d", ok, a.Enabled, a.Active, a.Session, a.Upload, a.Download)
				}
			}
			paused := f.run(t, req("pause"))
			if paused["enabledCount"] != 1 {
				t.Fatal("pause count")
			}
			checkGatewayBlocked(t, a)
			still()
		})
		stale := req("resume")
		stale.Revision = status["revision"].(string)
		if _, err := f.g.handle(stale, f.c); !errors.Is(err, errPeerChanged) {
			t.Fatal("stale editor resumed device")
		}
		f.probe(t, f.first, "192.0.2.5:443", "", nil)
		still()
		f.run(t, req("resume"))
		f.probe(t, f.first, "192.0.2.5:443", "A", func(c net.Conn) {
			f.run(t, req("revoke"))
			checkGatewayBlocked(t, c)
		})
		if helper.change("resume", f.one) == nil {
			t.Fatal("reactivated a revoked key")
		}
		f.probe(t, f.first, "192.0.2.5:443", "", nil)
		still()
	})
	f.run(t, gatewayRequest{Action: "revoke", ID: f.two.id(), Confirm: true})
	if f.status(t)["enabled"] != false {
		t.Fatal("listener remained enabled after last revocation")
	}
	t.Log("two independent keys, per-device ports, authenticated summaries, live single-key pause/resume/revoke; uninterrupted second stream")
}

func TestGatewayExpiryInHelper(t *testing.T) {
	f := leaseFixture(t)
	deadline := time.Now().Add(4800 * time.Millisecond)
	cfg := *f.g.config
	cfg.Peers[0].Expires = deadline.UnixMilli()
	if e := f.g.save(cfg); e != nil {
		t.Fatal(e)
	}
	f.run(t, f.start)
	f.probe(t, f.second, "192.0.2.8:443", "B", func(stable net.Conn) {
		f.probe(t, f.first, "192.0.2.5:443", "A", func(expiring net.Conn) {
			// Hold the host lock past expiry. The gateway itself must enforce
			// the grant without a poll, UI refresh or supervisor restart.
			f.g.mu.Lock()
			defer f.g.mu.Unlock()
			if !time.Now().Before(deadline) {
				t.Fatal("fixture startup exceeded deadline")
			}
			time.Sleep(time.Until(deadline.Add(180 * time.Millisecond)))
			checkGatewayBlocked(t, expiring)
			if traceRead(t, stable, 65536) != "B" {
				t.Fatal("expiry affected another device")
			}
		})
		f.probe(t, f.first, "192.0.2.5:443", "", nil)
		s := f.status(t)
		if s["enabledCount"] != 1 || s["peers"].([]result)[0]["expired"] != true {
			t.Fatal("missing expiry")
		}
	})
	f.g.stop()
	f.run(t, gatewayRequest{Action: "renew", ID: f.one.id(), Confirm: true, Minutes: 60})
	if f.g.config.Peers[0].Expires <= time.Now().UnixMilli() {
		t.Fatal("renewal failed")
	}
	f.run(t, f.start)
	f.probe(t, f.first, "192.0.2.5:443", "A", nil)
	t.Log("helper-enforced deadline with the host blocked, no effect on the other device, explicit renewal works")
}

func TestGatewayDatagramPolicy(t *testing.T) {
	f := leaseFixture(t, true)
	f.g.config.Peers[0].Transport = "udp"
	f.run(t, f.start)
	datagram := func(phase string, node map[string]any, address string, want bool) {
		t.Helper()
		tried := false
		err := f.c.isolatedProbe(t.Context(), []any{node}, func(ctx context.Context, p *pool) {
			tried = true
			ctrl, b, err := p.dial(ctx, node["tag"].(string), 3, []byte{1, 0, 0, 0, 0, 0, 0})
			if err != nil {
				t.Fatal("datagram setup")
			}
			defer ctrl.Close()
			sock, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(b[len(b)-2:]))})
			if err != nil {
				t.Fatal("datagram socket")
			}
			defer sock.Close()
			budget := 800 * time.Millisecond
			if want {
				budget = 4 * time.Second
			}
			sock.SetDeadline(time.Now().Add(budget))
			dest, _ := encodeDest(address)
			// Keep the original total timeout for both packets. A delayed
			// echo from another phase must never prove a resumed grant.
			prefix := append([]byte{0, 0, 0}, dest...)
			buf := make([]byte, 1024)
			for seq := byte(1); seq <= 2; seq++ {
				packet := append(append(prefix, phase...), seq)
				if _, err = sock.Write(packet); err != nil {
					t.Fatalf("gateway UDP %s write %d failed", phase, seq)
				}
				n, e := sock.Read(buf)
				if !want {
					if !errors.Is(e, os.ErrDeadlineExceeded) {
						t.Fatalf("gateway UDP %s expected silence, got %d bytes, read error %t", phase, n, e != nil)
					}
					return
				}
				if e != nil || !bytes.Equal(buf[:n], packet) {
					t.Fatalf("gateway UDP %s packet %d mismatch, timeout %t, received %d bytes", phase, seq, errors.Is(e, os.ErrDeadlineExceeded), n)
				}
			}
		})
		if err != nil || !tried {
			t.Fatalf("gateway UDP %s probe failed", phase)
		}
	}
	datagram("initial", f.first, "203.0.113.17:443", true)
	datagram("wrong-port", f.first, "203.0.113.17:8443", false)
	datagram("tcp-only", f.second, "203.0.113.17:443", false)
	f.probe(t, f.first, "192.0.2.10:443", "", nil)
	f.run(t, gatewayRequest{Action: "pause", ID: f.one.id(), Confirm: true})
	datagram("paused", f.first, "203.0.113.17:443", false)
	f.run(t, gatewayRequest{Action: "resume", ID: f.one.id(), Confirm: true})
	datagram("resumed", f.first, "203.0.113.17:443", true)
	t.Log("gateway UDP initial and resumed each echoed two distinct packets; wrong port, TCP-only and paused grants remained silent")
}

func TestGatewayRevocationSurvivesHandoff(t *testing.T) {
	f := leaseFixture(t)
	f.run(t, f.start)
	wait := func(active bool) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			r := f.status(t)
			if r["active"] == active && r["enabled"] == true {
				return
			}
			time.Sleep(60 * time.Millisecond)
		}
		t.Fatalf("did not enter active=%t", active)
	}
	f.moved.Store(true)
	wait(false)
	if f.status(t)["networkMatches"] != false {
		t.Fatal("foreign network reported trusted")
	}
	f.run(t, gatewayRequest{Action: "revoke", ID: f.one.id(), Confirm: true})
	f.moved.Store(false)
	wait(true)
	f.probe(t, f.first, "192.0.2.5:443", "", nil)
	f.probe(t, f.second, "192.0.2.8:443", "B", nil)
	f.g.stop()
	f.moved.Store(true)
	if _, e := f.g.handle(f.start, f.c); !errors.Is(e, errGatewayNetwork) {
		t.Fatal("authorization crossed network")
	}
	g := &lanGateway{path: f.g.path, discover: f.g.discover, network: f.g.network}
	if _, e := g.handle(f.start, f.c); !errors.Is(e, errGatewayNetwork) {
		g.stop()
		t.Fatal("authorization crossed network after reload")
	}
	if len(g.config.Peers) != 1 || g.config.Peers[0].id() != f.two.id() {
		t.Fatal("grant resurrected from disk")
	}
	t.Log("revocation during network suspension survives reconnection and app restart")
}

func TestGatewayGrantValidation(t *testing.T) {
	const bind = "10.15.0.2/24"
	g := &lanGateway{discover: func() []lanPort { return []lanPort{{"lab", bind}, {"alias", "10.15.0.9/24"}} }, network: func() networkSample { return networkSample{Key: "lab"} }}
	g.init(t.TempDir())
	c := &console{}
	base := gatewayRequest{Action: "pair", Bind: bind, Port: 30105, Confirm: true, Label: "lab", Mode: "service", Target: "10.15.0.70:8080", Transport: "tcp", Minutes: 15}
	bad := func(req gatewayRequest) {
		t.Helper()
		if _, e := g.handle(req, c); e == nil {
			t.Fatal("accepted invalid grant")
		}
	}
	for _, target := range []string{"10.15.0.0:80", "10.15.0.255:80", "10.15.0.2:443", "10.15.0.9:9090", "10.15.1.70:8080", "127.0.0.1:1234", "10.15.0.70:0", "[fd00::20]:443", "10.15.0.65"} {
		req := base
		req.Target = target
		bad(req)
	}
	for _, tt := range []func(*gatewayRequest){
		func(r *gatewayRequest) { r.Minutes = -2 }, func(r *gatewayRequest) { r.Minutes = 525601 },
		func(r *gatewayRequest) { r.Transport = "all" }, func(r *gatewayRequest) { r.DNS = "1.1.1.1" },
		func(r *gatewayRequest) { r.Ports = []int{23} }, func(r *gatewayRequest) { r.Label = "time\u202e" },
	} {
		invalid := base
		tt(&invalid)
		bad(invalid)
	}
	lowOrder := make([]byte, 32)
	lowOrder[0] = 1
	invalid := base
	invalid.Public = base64.StdEncoding.EncodeToString(lowOrder)
	bad(invalid)
	if _, e := os.Stat(g.path); !os.IsNotExist(e) {
		t.Fatal("rejected grant written to disk")
	}
	key, pub := protocolKey(t)
	base.Public = pub
	out, e := g.handle(base, c)
	if e != nil || out["ownKey"] != true || !strings.Contains(out["profile"].(string), "AllowedIPs = 10.15.0.70/32") || strings.Contains(out["profile"].(string), key) {
		t.Fatal("own-key service profile")
	}
	peer := g.config.Peers[0]
	if peer.Expires-peer.Created != 900000 {
		t.Fatal("wrong deadline")
	}
	data, err := gatewayPlan(*g.config, nil)
	if err != nil {
		t.Fatal(err)
	}
	service := arr(data["route"].(result)["rules"])[0].(result)
	if service["network"].([]string)[0] != "tcp" || service["port"].([]int)[0] != 8080 || service["ip_cidr"].([]string)[0] != "10.15.0.70/32" {
		t.Fatal("service grant not exact")
	}
	g.discover = func() []lanPort { return []lanPort{{"lab", bind}, {"new alias", "10.15.0.70/24"}} }
	if g.safeServices(*g.config) {
		t.Fatal("new local alias escaped authorization check")
	}
	saved, err := os.ReadFile(g.path)
	if err != nil || bytes.Contains(saved, []byte(pub)) || bytes.Contains(saved, []byte("10.15.0.70")) {
		t.Fatal("private grant not protected")
	}
	if _, e = g.handle(gatewayRequest{Action: "pause", ID: peer.id(), Confirm: true}, c); e != nil {
		t.Fatal(e)
	}
	g.config = nil
	r, e := g.handle(gatewayRequest{Action: "status"}, c)
	if e != nil || r["enabledCount"] != 0 || r["peers"].([]result)[0]["paused"] != true {
		t.Fatal("pause did not persist")
	}
	for _, p := range [][]int{{0}, {443, 443}, {55, -1}, {65536}, make([]int, 17)} {
		if (pairedDevice{Label: "X", Ports: p}).validLimits() {
			t.Fatal("bad ports")
		}
	}
}

func TestGatewayAdminOnly(t *testing.T) {
	c := &console{}
	srv := &server{host: "127.0.0.1:32119", token: randomToken(), core: c}
	srv.gateway.init(t.TempDir())
	srv.gateway.discover = func() []lanPort { return nil }
	call := func(path, origin, token, body string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Host = srv.host
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
		return w.Code
	}
	origin := "http://" + srv.host
	if call("/api/gateway", origin, "", "{}") != 401 || call("/api/gateway", "https://other.invalid", srv.token, "{}") != 403 ||
		call("/api/gateway?admin=1", origin, srv.token, "{}") != 400 || call("/api/gateway", origin, srv.token, `{"devicePassword":"x"}`) != 400 ||
		call("/api/gateway", origin, srv.token, `{"action":"status"}`) != 200 {
		t.Fatal("admin API validation")
	}
}

func TestGatewayNetworkReconfirmation(t *testing.T) {
	f := leaseFixture(t)
	original := f.status(t)
	if original["networkProof"] != "" {
		t.Fatal("offered trust before network changed")
	}
	f.moved.Store(true)
	current := f.status(t)
	if current["networkMatches"] != false || current["networkProof"] == "" {
		t.Fatal("missing explicit network prompt")
	}
	request := gatewayRequest{Action: "trust", Bind: f.start.Bind, Port: f.start.Port, Revision: current["revision"].(string), NetworkProof: current["networkProof"].(string)}
	bad := func(req gatewayRequest) {
		t.Helper()
		if _, err := f.g.handle(req, f.c); err == nil {
			t.Fatal("accepted stale or unconfirmed network")
		}
	}
	bad(request)
	request.Confirm = true
	invalid := request
	invalid.NetworkProof = "other"
	bad(invalid)
	invalid = request
	invalid.Revision = ""
	bad(invalid)
	invalid = request
	invalid.Port++
	bad(invalid)
	f.moved.Store(false)
	bad(request)
	f.moved.Store(true)
	f.run(t, gatewayRequest{Action: "pause", ID: f.one.id(), Confirm: true})
	bad(request)
	r := f.status(t)
	request.Revision = r["revision"].(string)
	bad(request)
	request.NetworkProof = r["networkProof"].(string)
	accepted := f.run(t, request)
	if accepted["networkMatches"] != true || accepted["enabled"] != false || accepted["networkProof"] != "" || accepted["enabledCount"] != 1 {
		t.Fatal("reconfirmation changed other permissions")
	}
	bad(request)
	f.run(t, f.start)
	f.probe(t, f.first, "192.0.2.5:443", "", nil)
	f.probe(t, f.second, "192.0.2.8:443", "B", nil)
	f.g.stop()
	f.g.config = nil
	f.moved.Store(false)
	if _, err := f.g.handle(f.start, f.c); !errors.Is(err, errGatewayNetwork) {
		t.Fatal("old network was still authorized")
	}
	t.Log("network proof is tied to exact network and grant revision; user confirmation alone never activates gateway")
}

func TestGatewayFailClosed(t *testing.T) {
	f := leaseFixture(t)
	f.run(t, f.start)
	req := gatewayRequest{Action: "pause", ID: f.one.id(), Confirm: true}
	f.g.mu.Lock()
	path := f.g.path
	f.g.path = t.TempDir() // existing directory: atomic file replacement must fail
	f.g.mu.Unlock()
	if _, e := f.g.handle(req, f.c); e == nil {
		t.Fatal("acknowledged a failed save")
	}
	if f.status(t)["enabled"] != false {
		t.Fatal("listener active after storage failure")
	}
	f.g.path = path
	f.run(t, f.start)
	f.g.mu.Lock()
	f.g.live.helper.stop()
	err := f.g.change(req, f.c.current())
	f.g.mu.Unlock()
	if !errors.Is(err, errGatewayGrant) || f.status(t)["enabled"] != false {
		t.Fatal("lost control channel left gateway live")
	}
	f.g.config = nil
	info := f.status(t)
	if info["enabledCount"] != 1 || info["peers"].([]result)[0]["paused"] != true {
		t.Fatal("saved pause lost on control loss")
	}
	f.run(t, f.start)
	f.probe(t, f.first, "192.0.2.5:443", "", nil)
	f.probe(t, f.second, "192.0.2.6:443", "B", nil)
	f.run(t, gatewayRequest{Action: "resume", ID: f.one.id(), Confirm: true})
	f.probe(t, f.first, "192.0.2.5:443", "A", nil)
	t.Log("persistence and helper failures fail closed; only explicit resume restores a paused key")
}

func TestGatewayConcurrentConfirm(t *testing.T) {
	f := leaseFixture(t)
	r := f.run(t, f.start)
	req := gatewayRequest{Action: "pause", ID: f.one.id(), Confirm: true, Revision: r["revision"].(string)}
	errs := make(chan error, 2)
	for range 2 {
		go func() { _, err := f.g.handle(req, f.c); errs <- err }()
	}
	var success, stale int
	for range 2 {
		if err := <-errs; err == nil {
			success++
		} else if errors.Is(err, errPeerChanged) {
			stale++
		}
	}
	if success != 1 || stale != 1 || f.status(t)["enabledCount"] != 1 {
		t.Fatal("duplicate action was not safely serialized")
	}
}

// Use the production service route, but replace the physical LAN bind and
// direct socket with a no-forwarding loopback SOCKS echo peer. No packet
// leaves the test process group, including the disallowed destinations.
func TestGatewayOneService(t *testing.T) {
	f := leaseFixture(t)
	cfg := *f.g.config
	cfg.Bind = "10.15.0.2/24"
	cfg.Peers = append([]pairedDevice(nil), cfg.Peers...)
	d := &cfg.Peers[0]
	d.Mode = "service"
	d.Node = ""
	d.Target = "10.15.0.70:8443"
	d.Ports = nil
	plan, err := gatewayPlan(cfg, f.c.current())
	if err != nil {
		t.Fatal(err)
	}
	endpoints := arr(plan["endpoints"])
	if len(endpoints) != 1 {
		t.Fatal("expected a single endpoint")
	}
	endpoints[0].(result)["infin_bind"] = "127.0.0.1/8"
	exits := arr(plan["outbounds"])
	stubCount := 0
	for i, raw := range exits {
		row := raw.(result)
		if row["tag"] == "allowed-service" && row["type"] == "direct" {
			exits[i] = result{"type": "socks", "tag": "allowed-service", "server": "127.0.0.1", "server_port": echoRouteFixture(t, 'S'), "version": "5"}
			stubCount++
		}
		exit := exits[i].(result)
		if exit["type"] != "socks" || exit["server"] != "127.0.0.1" {
			t.Fatal("non-fixture egress")
		}
	}
	if stubCount != 1 {
		t.Fatal("service egress was missing")
	}
	helper, e := launchGateway(t.Context(), f.c.core, plan)
	if e != nil {
		t.Fatal(e)
	}
	defer helper.stop()
	f.probe(t, f.first, d.Target, "S", nil)
	f.probe(t, f.first, "10.15.0.71:8443", "", nil)
	f.probe(t, f.first, "10.15.0.70:443", "", nil)
	f.probe(t, f.first, "192.0.2.5:8443", "", nil)
	f.probe(t, f.second, d.Target, "", nil)
	f.probe(t, f.second, "192.0.2.5:8443", "B", nil)
	t.Log("one service restricted to exact key, address, and port; other client denied on that service")
}

func TestGatewayMissingExitIsIsolated(t *testing.T) {
	f := leaseFixture(t)
	cfg := *f.g.config
	cfg.Peers[0].Node = "removed-from-subscription"
	if err := f.g.save(cfg); err != nil {
		t.Fatal(err)
	}
	status := f.run(t, f.start)
	if status["enabledCount"] != 1 || status["peers"].([]result)[0]["missingNode"] != true {
		t.Fatal("missing exit not flagged")
	}
	f.probe(t, f.first, "192.0.2.5:443", "", nil)
	f.probe(t, f.second, "192.0.2.8:443", "B", func(stable net.Conn) {
		r := f.run(t, gatewayRequest{Action: "revoke", ID: f.one.id(), Confirm: true})
		if r["active"] != true || traceRead(t, stable, 65536) != "B" {
			t.Fatal("removing an unavailable grant interrupted the working client")
		}
	})
	t.Log("missing fixed exit refused without fallback or disruption to other devices")
}

// Reproduce the old reader without starting a second application or
// writing to real configuration directories. Its key check is essential:
// unknown JSON fields would otherwise silently weaken the new grants.
func TestGatewayLegacyUpgrade(t *testing.T) {
	f := leaseFixture(t)
	old := f.g.config
	legacy := result{"Key": old.Key, "Network": old.Network, "Bind": old.Bind, "Port": old.Port, "Peers": []any{
		result{"label": f.one.Label, "public": f.one.Public, "ip": f.one.IP, "mode": "node", "node": "A", "created": f.one.Created},
		result{"label": f.two.Label, "public": f.two.Public, "ip": f.two.IP, "mode": "node", "node": "B", "created": f.two.Created},
	}}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(raw)
	dir := filepath.Dir(f.g.path)
	sealed, err := protectRules(dir, raw, true)
	if err != nil || os.WriteFile(f.g.path, sealed, 0600) != nil {
		t.Fatal("legacy test setup")
	}
	f.g.config = nil
	initial := f.status(t)
	if initial["upgradePending"] != true || initial["enabledCount"] != 2 {
		t.Fatal("legacy detection")
	}
	f.run(t, gatewayRequest{Action: "stop"})
	if _, err = f.g.handle(f.start, f.c); err == nil {
		t.Fatal("upgraded without warning acknowledgement")
	}
	req := gatewayRequest{Action: "pause", ID: f.one.id(), Confirm: true}
	if _, err = f.g.handle(req, f.c); err == nil {
		t.Fatal("unacknowledged mutation")
	}
	same, err := os.ReadFile(f.g.path)
	if err != nil || !bytes.Equal(same, sealed) {
		t.Fatal("reading or cancelled upgrade altered storage")
	}
	f.start.UpgradeConfirmed = true
	f.run(t, f.start)
	f.run(t, req)
	f.g.stop()
	current, err := os.ReadFile(f.g.path)
	if err != nil || bytes.Equal(current, sealed) {
		t.Fatal("missing upgrade")
	}
	decoded, err := protectRules(dir, current, false)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(decoded)
	var downgraded struct {
		Key   string
		Peers []pairedDevice
	}
	if json.Unmarshal(decoded, &downgraded) != nil || validWireKey(downgraded.Key) || len(downgraded.Peers) != 0 {
		t.Fatal("old reader could re-enable protected grants")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Name() != "gateway.bin" && file.Name() != ".rule-key" {
			t.Fatal("left a legacy copy")
		}
	}
	f.g.config = nil
	info := f.status(t)
	if info["upgradePending"] != false || info["enabledCount"] != 1 || f.g.config.Key != old.Key || f.g.config.Peers[0].Public != f.one.Public || !f.g.config.Peers[0].Paused {
		t.Fatal("lost pairing on restore")
	}
	f.start.UpgradeConfirmed = false
	f.run(t, f.start)
	f.probe(t, f.first, "192.0.2.5:443", "", nil)
	f.probe(t, f.second, "192.0.2.8:443", "B", nil)
	t.Log("read-only legacy inspection, explicit single-file migration, legacy reader refused, new reader restored grants")
}

func TestGatewayExpiryClockCheck(t *testing.T) {
	var reads atomic.Int32
	var stale atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/infin/gateway" {
			w.WriteHeader(404)
			return
		}
		reads.Add(1)
		reply(w, 200, []gatewayActivity{{Slot: 2, Enabled: stale.Load(), Session: "idle"}})
	}))
	defer server.Close()
	h := &gatewayHelper{target: &target{address: strings.TrimPrefix(server.URL, "http://"), secret: randomToken()}}
	cfg := &gatewayConfig{Peers: []pairedDevice{{IP: "10.247.84.2", Expires: 1200}}}
	if !h.checkExpiry(t.Context(), cfg, 1199) || reads.Load() != 0 {
		t.Fatal("unexpected idle polling")
	}
	stale.Store(true)
	if h.checkExpiry(t.Context(), cfg, 1500) {
		t.Fatal("ignored grant after forward jump")
	}
	stale.Store(false)
	if !h.checkExpiry(t.Context(), cfg, 1500) || !h.checkExpiry(t.Context(), cfg, 2500) || reads.Load() != 2 {
		t.Fatal("expiry confirmation was not bounded")
	}
}

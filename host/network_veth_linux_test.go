//go:build linux && !android && !infin_router && infin_guest_handoff

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	veth4 = "192.0.2.53"
	veth6 = "2001:db8:51::53"
)

// Run only in the diskless dualnet guest or the isolated OpenWrt test guest.
// Tests can request predefined operations on two synthetic network links via
// a private Unix socket. No test here can modify the runner's network.
func vethRequire(t *testing.T) {
	t.Helper()
	marker, _ := os.ReadFile("/infin-handoff-fixture")
	kind := os.Getenv("INFIN_TEST_VETH")
	if !hasGuestPaths() || kind != "v1" && kind != "openwrt-v1" || string(marker) != "infin.handoff=isolated-v1" {
		t.Skip("requires testdata/dualnet guest")
	}
	n := observeNetwork()
	want := []string{"dummy0", "dummy1"}
	if kind == "openwrt-v1" {
		product, _ := os.ReadFile("/sys/class/dmi/id/product_name")
		if strings.TrimSpace(string(product)) != "OpenWrtQA" {
			t.Fatal("unexpected OpenWrt guest")
		}
		// The router retains its factory LAN and DHCP service during tests.
		want = append(want, "br-lan")
	}
	if n.Key == "" || len(n.Interfaces) != len(want) {
		t.Fatalf("expected %d test links, got %d", len(want), len(n.Interfaces))
	}
	for _, name := range want {
		if !slices.Contains(n.Interfaces, name) {
			t.Fatalf("missing test link %s", name)
		}
	}
}

func vethDirect(t *testing.T, dns map[string]any) *console {
	t.Helper()
	type M = map[string]any
	c := findCore(os.Getenv("INFIN_TEST_EXTENDED"))
	if !c.enhanced {
		t.Fatal("missing enhanced core")
	}
	t.Cleanup(func() { c.stop(true) })
	ln, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cfg := M{
		"inbounds":  []any{M{"type": "mixed", "tag": "guest", "listen": "127.0.0.1", "listen_port": json.Number(fmt.Sprint(port))}},
		"outbounds": []any{M{"type": "direct", "tag": "DIRECT"}},
		"route":     M{"rules": []any{}, "final": "DIRECT"},
	}
	if dns != nil {
		cfg["dns"] = dns
		asMap(cfg["route"])["default_domain_resolver"] = dns["final"]
	}
	if err := c.apply(t.Context(), configRequest{Config: cfg}, true); err != nil {
		t.Fatal(err)
	}
	return c
}

func vethTCP(t *testing.T, p *process, host string, want byte) {
	t.Helper()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	c, err := traceClient(p, host)
	if err != nil {
		t.Fatal("proxy TCP", host, err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	body := bytes.Repeat([]byte{want, 0, 1, 2, 3, 4, 5, 6}, 1024)
	if _, err := c.Write(body); err != nil {
		t.Fatal(err)
	}
	b, err := recv(c, 1+len(body))
	if err != nil {
		t.Fatal("TCP echo", host, err)
	}
	if b[0] != want || !bytes.Equal(b[1:], body) {
		t.Fatalf("TCP %s expected %c with exact echo, saw %c", host, want, b[0])
	}
}

// Use a new UDP association each time. Established UDP mappings are
// deliberately not replayed or transferred between links.
func vethUDP(t *testing.T, p *process, host string, want byte) time.Duration {
	t.Helper()
	c, e := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", p.port), 3*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte{5, 1, 0})
	if b, e := recv(c, 2); e != nil || !bytes.Equal(b, []byte{5, 0}) {
		t.Fatal("SOCKS negotiation", e)
	}
	c.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	if b, e := recv(c, 3); e != nil || !bytes.Equal(b, []byte{5, 0, 0}) {
		t.Fatal("UDP association", e)
	}
	bound, _, e := readDest(c)
	if e != nil {
		t.Fatal(e)
	}
	u, e := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(bound[len(bound)-2:]))})
	if e != nil {
		t.Fatal(e)
	}
	defer u.Close()
	dst, e := encodeDest(net.JoinHostPort(host, "443"))
	if e != nil {
		t.Fatal(e)
	}
	prefix := append([]byte{0, 0, 0}, dst...)
	payload := []byte(fmt.Sprintf("trial-%d", time.Now().UnixNano()))
	frame := append(append([]byte{}, prefix...), payload...)
	timeout := 3 * time.Second
	if want == 0 {
		timeout = 550 * time.Millisecond
	}
	start := time.Now()
	u.SetDeadline(start.Add(timeout))
	if _, e = u.Write(frame); e != nil {
		t.Fatal(e)
	}
	var b [1500]byte
	n, e := u.Read(b[:])
	elapsed := time.Since(start)
	if want == 0 {
		var ne net.Error
		if !errors.As(e, &ne) || !ne.Timeout() {
			t.Fatalf("expected blackholed UDP on %s, n=%d err=%v", host, n, e)
		}
		return elapsed
	}
	if e != nil || !bytes.Equal(b[:n], append(append(prefix, want), payload...)) {
		t.Fatalf("UDP echo mismatch, host=%s path=%c length=%d err=%v", host, want, n, e)
	}
	return elapsed
}

func TestVethPaths(t *testing.T) {
	vethRequire(t)
	c := vethDirect(t, nil)
	p := c.current()
	baseline := observeNetwork()
	defer guestRoute(t, 0)
	defer guestRoute(t, 2)
	prev := baseline
	for _, step := range []struct {
		op     byte
		v4, v6 byte
	}{
		{255, 'A', 'A'}, {1, 'B', 'A'}, {3, 'B', 'B'}, {0, 'A', 'B'}, {2, 'A', 'A'},
		{5, 'B', 'A'}, {7, 'B', 'B'}, {6, 'A', 'B'}, {8, 'A', 'A'},
	} {
		if step.op != 255 {
			guestRoute(t, step.op)
			if step.op == 5 {
				defer guestRoute(t, 6)
			}
			if step.op == 7 {
				defer guestRoute(t, 8)
			}
			now := observeNetwork()
			if now.Key == prev.Key || !slices.Equal(now.Interfaces, prev.Interfaces) {
				t.Fatalf("route event %d not distinguished on stable links", step.op)
			}
			prev = now
		}
		if p != c.current() {
			t.Fatal("network change restarted the core")
		}
		vethTCP(t, p, veth4, step.v4)
		vethUDP(t, p, veth4, step.v4)
		vethTCP(t, p, veth6, step.v6)
		vethUDP(t, p, veth6, step.v6)
		t.Logf("route %d: actual TCP and UDP, IPv4=%c IPv6=%c", step.op, step.v4, step.v6)
	}
	if observeNetwork().Key != baseline.Key {
		t.Fatal("network key did not return to baseline")
	}
}

func TestVethNetem(t *testing.T) {
	vethRequire(t)
	c := vethDirect(t, nil)
	p := c.current()
	initial := observeNetwork()
	defer guestRoute(t, 0)
	defer guestRoute(t, 2)
	guestRoute(t, 9)
	defer guestRoute(t, 11)
	delayed := vethUDP(t, p, veth4, 'A')
	if delayed < 40*time.Millisecond {
		t.Fatalf("no 50 ms kernel delay: %s", delayed)
	}
	guestRoute(t, 10)
	vethUDP(t, p, veth4, 0)
	vethUDP(t, p, veth6, 0)
	if initial.Key != observeNetwork().Key {
		t.Fatal("changing packet loss changed the route generation")
	}
	start := time.Now()
	guestRoute(t, 1)
	guestRoute(t, 3)
	vethUDP(t, p, veth4, 'B')
	vethUDP(t, p, veth6, 'B')
	vethTCP(t, p, veth4, 'B')
	vethTCP(t, p, veth6, 'B')
	if c.current() != p {
		t.Fatal("core restarted during recovery")
	}
	t.Logf("netem delay %s, 100%% UDP loss on A; IPv4 and IPv6 TCP + UDP on B in %s", delayed, time.Since(start))
}

func vethDNSCore(t *testing.T) *console {
	t.Helper()
	type M = map[string]any
	dns := M{"servers": []any{
		M{"type": "udp", "tag": "one", "server": veth4, "server_port": float64(5051)},
		M{"type": "udp", "tag": "two", "server": veth4, "server_port": float64(5052)},
	}, "rules": []any{M{"infin_network": "gateway:192.168.43.1", "server": "one", "action": "route"}}, "final": "two"}
	return vethDirect(t, dns)
}
func TestVethDNSByGateway(t *testing.T) {
	vethRequire(t)
	c := vethDNSCore(t)
	p := c.current()
	prior := observeNetwork()
	defer guestRoute(t, 0)
	for _, step := range []struct {
		op   byte
		tag  string
		last byte
	}{
		{255, "one", 10}, {1, "two", 21}, {0, "one", 10}, {4, "two", 20}, {0, "one", 10},
	} {
		if step.op != 255 {
			guestRoute(t, step.op)
			now := observeNetwork()
			if now.Key == prior.Key || !slices.Equal(now.Interfaces, prior.Interfaces) {
				t.Fatal("new gateway did not change identity", step.op)
			}
			prior = now
		}
		for _, q := range []string{"A", "AAAA"} {
			start := time.Now()
			want := netip.AddrFrom4([4]byte{203, 0, 113, step.last})
			if q == "AAAA" {
				want = netip.AddrFrom16([16]byte{0x20, 1, 0xd, 0xb8, 0, 0x23, 15: step.last})
			}
			for {
				r, err := diagnosticLookup(t.Context(), dnsCheck{Name: "gateway.infin.invalid", Type: q, Kind: "business"}, subscriptionResolver{}, c)
				a, _ := r["answers"].([]netip.Addr)
				if err == nil && r["resolver"] == step.tag && len(a) == 1 && a[0] == want {
					break
				}
				if time.Since(start) > 7*time.Second {
					t.Fatalf("gateway event %d %s wanted %s/%s got %v/%v err=%v", step.op, q, step.tag, want, r["resolver"], a, err)
				}
				time.Sleep(120 * time.Millisecond)
			}
			if c.current() != p {
				t.Fatal("DNS change restarted the core")
			}
			t.Logf("gateway %d %s resolver=%s path answer=%s in %s", step.op, q, step.tag, want, time.Since(start))
		}
	}
}

// Simulate an in-flight resolver, with no external DNS request. A key-only
// comparison used to accept its stale result after a rapid round trip.
func TestVethShortRoundtrip(t *testing.T) {
	vethRequire(t)
	called := false
	epoch := observeNetwork().Key
	start := time.Now()
	defer guestRoute(t, 0)
	d := subscriptionResolver{system: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
		called = true
		guestRoute(t, 1)
		if observeNetwork().Key == epoch {
			t.Fatal("B not observed")
		}
		time.Sleep(110 * time.Millisecond)
		guestRoute(t, 0)
		time.Sleep(80 * time.Millisecond)
		return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
	}}
	r, err := diagnosticLookup(t.Context(), dnsCheck{Name: "origin.example.org", Kind: "subscription"}, d, &console{})
	if !called || observeNetwork().Key != epoch {
		t.Fatal("round trip fixture incomplete")
	}
	if err == nil || r != nil || !strings.Contains(err.Error(), "网络已变化") {
		t.Fatalf("stale resolver result accepted or unrelated failure: %v", err)
	}
	t.Log("stale resolver discarded after A-B-A in", time.Since(start))
}

func TestVethLiveProbe(t *testing.T) {
	vethRequire(t)
	c := probeTestCore(t)
	s := newServer("127.0.0.1:22002", c)
	ln, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	key := observeNetwork().Key
	body := fmt.Sprintf(`{"kind":"delay","names":["A"],"network":%q,"id":"veth-test","nodes":[{"type":"socks","tag":"A","server":"127.0.0.1","server_port":%d,"version":"5"}]}`, key, ln.Addr().(*net.TCPAddr).Port)
	finish := make(chan *httptest.ResponseRecorder, 1)
	go func() { finish <- s.serve(s.request("POST", "/api/probe", body)) }()
	ln.(*net.TCPListener).SetDeadline(time.Now().Add(8 * time.Second))
	first, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	defer guestRoute(t, 0)
	start := time.Now()
	guestRoute(t, 1)
	guestRoute(t, 0)
	if observeNetwork().Key != key {
		t.Fatal("route did not return to the start")
	}
	select {
	case r := <-finish:
		if r.Code != 409 || !strings.Contains(r.Body.String(), "网络已经改变") {
			t.Fatalf("rapid handoff missed, response code %d", r.Code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("probe remained active after round trip")
	}
	if c.current() != nil {
		t.Fatal("probe started a persistent core")
	}
	t.Log("isolated measurement cancelled and reaped after A-B-A in", time.Since(start))
}

func TestVethSmartHandoff(t *testing.T) {
	vethRequire(t)
	p := newPool()
	defer p.cancel()
	e := newEngine(GroupPlan{Tag: "handoff", Type: "smart", Outbounds: []string{"A", "B"}})
	p.engines = []*engine{e}
	p.monitorNetwork()
	e.record("tcp", "edge.infin.invalid", "A", 10*time.Millisecond, true)
	e.record("udp", "edge.infin.invalid", "A", time.Second, false)
	if err := e.control("pin", "B", 0); err != nil {
		t.Fatal(err)
	}
	old := observeNetwork().Key
	start := time.Now()
	defer guestRoute(t, 0)
	guestRoute(t, 1)
	guestRoute(t, 0)
	if observeNetwork().Key != old {
		t.Fatal("lost baseline identity")
	}
	for {
		e.mu.Lock()
		changed := e.networkChanged.After(start)
		e.mu.Unlock()
		if changed {
			break
		}
		if time.Since(start) > 2*time.Second {
			t.Fatal("Smart did not observe the short handoff")
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.observe("tcp", "edge.infin.invalid", "A", 50*time.Millisecond, true, time.Now(), start)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pin != "B" || len(e.samples) != 0 || len(e.sites) != 0 || len(e.recent) != 0 {
		t.Fatal("Smart retained an outdated observation or lost user selection")
	}
	t.Log("Smart samples cleared and manual pin preserved after A-B-A in", time.Since(start))
}

func TestVethNoticeScope(t *testing.T) {
	vethRequire(t)
	w := watchNetwork()
	defer w.close()
	if w.source.stop == nil {
		t.Fatal("no route subscription")
	}
	guestRoute(t, 0)
	guestRoute(t, 9)
	guestRoute(t, 11)
	c, err := net.DialTimeout("udp4", net.JoinHostPort(veth4, "443"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(time.Second))
	_, err = c.Write([]byte("check"))
	var b [32]byte
	n, readErr := c.Read(b[:])
	c.Close()
	if err != nil || readErr != nil || string(b[:n]) != "Acheck" {
		t.Fatal("probe fixture")
	}
	select {
	case <-w.wake:
		t.Fatal("an unchanged route, qdisc event or data packet caused a reset")
	case <-time.After(150 * time.Millisecond):
	}
	if w.changed() {
		t.Fatal("spurious network generation")
	}
	defer guestRoute(t, 0)
	guestRoute(t, 4)
	select {
	case <-w.wake:
	case <-time.After(2 * time.Second):
		t.Fatal("missed gateway change")
	}
	if !w.changed() {
		t.Fatal("wake without a generation")
	}
}

func TestVethGatewayStream(t *testing.T) {
	vethRequire(t)
	c := vethDNSCore(t)
	p := c.current()
	stream, err := traceClient(p, veth4)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if marker, e := recv(stream, 1); e != nil || string(marker) != "A" {
		t.Fatal("initial path", e)
	}
	defer guestRoute(t, 0)
	for _, op := range []byte{255, 4, 0, 4, 0} {
		if op != 255 {
			guestRoute(t, op)
		}
		tag, last := "one", byte(10)
		if op == 4 {
			tag, last = "two", 20
		}
		start := time.Now()
		for {
			r, e := diagnosticLookup(t.Context(), dnsCheck{Name: "gateway.infin.invalid", Type: "A", Kind: "business"}, subscriptionResolver{}, c)
			a, _ := r["answers"].([]netip.Addr)
			if e == nil && r["resolver"] == tag && len(a) == 1 && a[0] == netip.AddrFrom4([4]byte{203, 0, 113, last}) {
				break
			}
			if time.Since(start) > 3500*time.Millisecond {
				t.Fatalf("gateway event %d still stale after %s", op, time.Since(start))
			}
			time.Sleep(100 * time.Millisecond)
		}
		payload := bytes.Repeat([]byte{op, 's', 'a', 'm', 'e'}, 1024)
		stream.SetDeadline(time.Now().Add(6 * time.Second))
		if _, e := stream.Write(payload); e != nil {
			t.Fatal(e)
		}
		if data, e := recv(stream, len(payload)); e != nil || !bytes.Equal(payload, data) {
			t.Fatal("active TCP stream was interrupted by a gateway-only change", e)
		}
		if c.current() != p {
			t.Fatal("core restarted")
		}
		t.Log("live TCP preserved across gateway change", op, time.Since(start))
	}
}

func TestVethOfflineRecovery(t *testing.T) {
	vethRequire(t)
	c := vethDirect(t, nil)
	p := c.current()
	prior := observeNetwork()
	defer guestRoute(t, 0)
	defer guestRoute(t, 2)
	noRoute := func(network, host string) {
		t.Helper()
		conn, err := net.DialUDP(network, nil, &net.UDPAddr{IP: net.ParseIP(host), Port: 443})
		if conn != nil {
			conn.Close()
		}
		if !errors.Is(err, syscall.ENETUNREACH) && !errors.Is(err, syscall.EHOSTUNREACH) {
			t.Fatalf("expected unreachable %s, got %v", host, err)
		}
	}
	guestRoute(t, 12)
	noRoute("udp4", veth4)
	if observeNetwork().Key == prior.Key {
		t.Fatal("IPv4 default withdrawal was invisible")
	}
	// The upstream interface monitor batches changes for up to one second.
	time.Sleep(1200 * time.Millisecond)
	vethTCP(t, p, veth6, 'A')
	vethUDP(t, p, veth6, 'A')
	guestRoute(t, 13)
	noRoute("udp4", veth4)
	noRoute("udp6", veth6)
	down := observeNetwork()
	if !slices.Equal(prior.Interfaces, down.Interfaces) {
		t.Fatal("test unintentionally disabled an interface")
	}
	time.Sleep(1200 * time.Millisecond)
	if c.current() != p {
		t.Fatal("core exited while both default paths were down")
	}
	guestRoute(t, 1)
	guestRoute(t, 3)
	time.Sleep(1200 * time.Millisecond)
	if observeNetwork().Key == down.Key {
		t.Fatal("route restoration was invisible")
	}
	vethTCP(t, p, veth4, 'B')
	vethUDP(t, p, veth4, 'B')
	vethTCP(t, p, veth6, 'B')
	vethUDP(t, p, veth6, 'B')
	if c.current() != p {
		t.Fatal("restoration restarted the core")
	}
	t.Log("IPv6 remained usable after IPv4 withdrawal; both protocols resumed on B after complete outage")
}

func TestVethWatcherRelease(t *testing.T) {
	vethRequire(t)
	groups := func() int {
		t.Helper()
		raw, e := os.ReadFile("/proc/net/netlink")
		if e != nil {
			t.Fatal(e)
		}
		total := 0
		for _, row := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(row)
			if len(fields) >= 4 && fields[1] == "0" && strings.TrimLeft(fields[3], "0") != "" {
				total++
			}
		}
		return total
	}
	before := groups()
	for range 12 {
		a, b := watchNetwork(), watchNetwork()
		if count := groups(); count != before+1 || a.source != b.source {
			a.close()
			b.close()
			t.Fatalf("duplicate or missing subscriptions: baseline=%d active=%d", before, count)
		}
		a.close()
		if groups() != before+1 {
			b.close()
			t.Fatal("premature unsubscribe")
		}
		b.close()
		if groups() != before {
			t.Fatal("netlink subscription retained after the final client")
		}
	}
	t.Log("12 cycles: one shared netlink subscription and no residual multicast sockets")
}

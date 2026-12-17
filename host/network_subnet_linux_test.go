//go:build linux && !android && !infin_router && infin_guest_handoff

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"testing"
	"time"
)

// Exercise the actual selector in the enhanced child. SOCKS targets only
// echo their own markers. DIRECT terminates in the separate test namespace.
const (
	subnetInterfaceHost = "192.0.2.101"
	subnetTypeHost      = "192.0.2.102"
	subnetLegacyHost    = "192.0.2.103"
	subnetAddressHost   = "192.0.2.104"
)

type subnetExit int

const (
	subnetLoopback subnetExit = iota
	subnetLAN4
	subnetLAN6
)

func subnetConfig(t *testing.T, exits subnetExit) configRequest {
	t.Helper()
	type obj = map[string]any
	// Reserve the inbound while the mock exits acquire their own sockets.
	ln, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	defer ln.Close()
	selector := func(tag, otherwise string, rows ...obj) obj {
		return obj{"type": "selector", "tag": tag, "default": otherwise, "outbounds": []string{"A", "B", "DIRECT"}, "infin_subnet": rows}
	}
	entry := func(test, target string) obj { return obj{"test": test, "target": target} }
	use := func(ip, member string) obj {
		return obj{"ip_cidr": []string{ip + "/32"}, "action": "route", "outbound": member}
	}
	node := func(tag string, mark byte) obj {
		if exits != subnetLoopback {
			peer := map[string]string{"A": "192.168.44.1", "B": "192.168.43.1"}[tag]
			if exits == subnetLAN6 {
				peer = map[string]string{"A": "fd75:44::1", "B": "fd75:43::1"}[tag]
			}
			return obj{"type": "socks", "tag": tag, "version": "5", "server": peer, "server_port": 18080}
		}
		return obj{"type": "socks", "tag": tag, "version": "5", "server": "127.0.0.1", "server_port": echoRouteFixture(t, mark)}
	}
	raw := obj{
		"inbounds": []obj{{"type": "mixed", "tag": "guest", "listen": "127.0.0.1", "listen_port": port}},
		"outbounds": []obj{
			selector("Home", "A", entry("gateway:192.168.43.1", "B"), entry("cidr:192.168.43.0/24", "DIRECT")),
			selector("Link", "A", entry("interface:dummy1", "A"), entry("interface:dummy?", "B"), entry("interface:eth*", "B")),
			selector("Medium", "A", entry("type:ethernet", "B"), entry("ssid:*", "B"), entry("bssid:*", "B"), entry("type:other", "A")),
			selector("Compat", "A", entry("legacy:192.168.43.1", "B")),
			obj{"type": "selector", "tag": "Manual", "default": "A", "outbounds": []string{"A", "B"}},
			node("A", 'a'), node("B", 'b'), obj{"type": "direct", "tag": "DIRECT"},
		},
		"route": obj{"rules": []obj{
			use(subnetInterfaceHost, "Link"), use(subnetTypeHost, "Medium"), use(subnetLegacyHost, "Compat"),
			// Only .10 is assigned to the guest. A rule for another /32 on
			// the same LAN must never win, including after a gateway renewal.
			{"ip_cidr": []string{subnetAddressHost + "/32"}, "default_interface_address": []string{"192.168.43.200/32"}, "action": "route", "outbound": "A"},
			{"ip_cidr": []string{subnetAddressHost + "/32"}, "default_interface_address": []string{"192.168.43.10/32"}, "action": "route", "outbound": "B"},
			use(subnetAddressHost, "A"),
		}, "final": "Home"},
	}
	return configRequest{Config: readProtocolNode(t, raw)}
}

func subnetErrorPhase(e error) string {
	switch e.Error() {
	case "内核配置检查失败，请检查协议、规则、DNS 与内核版本":
		return "core-check"
	case "启动失败，请检查端口占用、内核是否支持 Clash API 及所需权限":
		return "start"
	default:
		return "host-check"
	}
}

func startSubnet(t *testing.T, exits subnetExit) (*console, *process) {
	t.Helper()
	vethRequire(t)
	c := findCore("/bin/sing-box")
	if !c.enhanced {
		t.Fatal("subnet missing enhanced core")
	}
	t.Cleanup(func() { c.stop(true) })
	if err := c.apply(t.Context(), subnetConfig(t, exits), true); err != nil {
		t.Fatalf("subnet valid profile refused at %s", subnetErrorPhase(err))
	}
	return c, c.current()
}

type subnetChoice struct {
	Name  string
	Rule  int
	Until int64
}

func readSubnet(t *testing.T, p *process, group string) subnetChoice {
	t.Helper()
	raw, e := p.call(t.Context(), http.MethodGet, "/proxies", nil)
	if e != nil {
		t.Fatalf("subnet %s status unavailable", group)
	}
	var data struct {
		Proxies map[string]struct {
			Now    string
			Policy json.RawMessage `json:"infin_subnet"`
		}
	}
	if json.Unmarshal(raw, &data) != nil || len(data.Proxies["Manual"].Policy) != 0 {
		t.Fatal("subnet invalid group status or manual selector misclassified")
	}
	if manual, present := data.Proxies["Manual"]; !present || manual.Now != "A" {
		t.Fatal("subnet ordinary selector unavailable or unexpectedly changed")
	}
	row, ok := data.Proxies[group]
	var current subnetChoice
	var fields map[string]json.RawMessage
	if !ok || len(row.Policy) == 0 || json.Unmarshal(row.Policy, &current) != nil || json.Unmarshal(row.Policy, &fields) != nil || len(fields) != 3 || fields["name"] == nil || fields["rule"] == nil || fields["until"] == nil || current.Name == "" || current.Name != row.Now {
		t.Fatalf("subnet %s missing or inconsistent selector state", group)
	}
	return current
}

func expectSubnet(t *testing.T, p *process, group, want string, rule int) subnetChoice {
	t.Helper()
	start := time.Now()
	for {
		got := readSubnet(t, p, group)
		if got.Name == want && got.Rule == rule && ((rule == -1 && got.Until > time.Now().UnixMilli()) || (rule >= 0 && got.Until == 0)) {
			t.Logf("subnet %s rule %d selected %s in %s", group, rule, want, time.Since(start))
			return got
		}
		if time.Since(start) > 4*time.Second {
			t.Fatalf("subnet %s expected %s rule %d, got %s rule %d", group, want, rule, got.Name, got.Rule)
		}
		time.Sleep(75 * time.Millisecond)
	}
}

func openSubnet(t *testing.T, p *process, host string) net.Conn {
	t.Helper()
	conn, e := traceClient(p, host)
	if e != nil {
		t.Fatal("subnet could not open connection")
	}
	conn.SetDeadline(time.Now().Add(18 * time.Second))
	return conn
}

func checkSubnetStream(t *testing.T, c net.Conn, want byte) {
	t.Helper()
	if _, e := c.Write([]byte{1}); e != nil {
		t.Fatalf("subnet stream %c stopped accepting writes", want)
	}
	b, e := recv(c, 1)
	if e != nil || b[0] != want {
		t.Fatalf("subnet stream %c lost or rerouted", want)
	}
}

func checkSubnetNode(t *testing.T, p *process, host string, want byte) {
	t.Helper()
	c := openSubnet(t, p, host)
	defer c.Close()
	checkSubnetStream(t, c, want)
}

func TestVethSubnetRoutes(t *testing.T) {
	c, p := startSubnet(t, subnetLoopback)
	defer guestRoute(t, 0)
	for _, step := range []struct {
		op         byte
		home       string
		rule       int
		link       string
		linkRule   int
		legacy     string
		legacyRule int
	}{
		{255, "B", 1, "B", 2, "B", 1},
		{4, "DIRECT", 2, "B", 2, "A", 0},
		{1, "A", 0, "A", 1, "A", 0},
		{0, "B", 1, "B", 2, "B", 1},
	} {
		if step.op != 255 {
			guestRoute(t, step.op)
		}
		expectSubnet(t, p, "Home", step.home, step.rule)
		expectSubnet(t, p, "Link", step.link, step.linkRule)
		expectSubnet(t, p, "Medium", "A", 4)
		expectSubnet(t, p, "Compat", step.legacy, step.legacyRule)
		if step.home == "DIRECT" {
			vethTCP(t, p, veth4, 'A')
			vethUDP(t, p, veth4, 'A')
		} else {
			checkSubnetNode(t, p, veth4, step.home[0]-'A'+'a')
		}
		checkSubnetNode(t, p, subnetInterfaceHost, step.link[0]-'A'+'a')
		checkSubnetNode(t, p, subnetTypeHost, 'a')
		checkSubnetNode(t, p, subnetLegacyHost, step.legacy[0]-'A'+'a')
		checkSubnetNode(t, p, subnetAddressHost, step.link[0]-'A'+'a')
		if c.current() != p {
			t.Fatal("subnet restarted the core")
		}
	}
}

func TestVethSubnetContinuity(t *testing.T) {
	c, p := startSubnet(t, subnetLoopback)
	defer guestRoute(t, 0)
	expectSubnet(t, p, "Home", "B", 1)
	first := openSubnet(t, p, veth4)
	defer first.Close()
	checkSubnetStream(t, first, 'b')
	guestRoute(t, 4)
	expectSubnet(t, p, "Home", "DIRECT", 2)
	vethTCP(t, p, veth4, 'A')
	checkSubnetStream(t, first, 'b')
	guestRoute(t, 1)
	expectSubnet(t, p, "Home", "A", 0)
	second := openSubnet(t, p, veth4)
	defer second.Close()
	checkSubnetStream(t, second, 'a')
	checkSubnetStream(t, first, 'b')
	guestRoute(t, 0)
	expectSubnet(t, p, "Home", "B", 1)
	checkSubnetNode(t, p, veth4, 'b')
	checkSubnetStream(t, first, 'b')
	checkSubnetStream(t, second, 'a')
	if c.current() != p {
		t.Fatal("subnet unexpected restart")
	}
	t.Log("subnet established streams stayed on B and A as new flows followed the active rule")
}

func TestVethSubnetOverride(t *testing.T) {
	_, p := startSubnet(t, subnetLoopback)
	defer guestRoute(t, 0)
	expectSubnet(t, p, "Home", "B", 1)
	selectFor := func(member string, seconds int, want bool) {
		t.Helper()
		request := []byte(fmt.Sprintf(`{"name":%q,"infin_seconds":%d}`, member, seconds))
		_, err := p.call(t.Context(), http.MethodPut, "/proxies/Home", request)
		if (err == nil) != want {
			t.Fatalf("subnet override acceptance mismatch for %d", seconds)
		}
	}
	// Neither a new flow nor cancellation of an override should move this one.
	original := openSubnet(t, p, veth4)
	defer original.Close()
	checkSubnetStream(t, original, 'b')
	start := time.Now()
	if _, err := p.call(t.Context(), http.MethodPut, "/proxies/Home", []byte(`{"name":"A"}`)); err != nil {
		t.Fatal("subnet standard temporary selection refused")
	}
	standard := expectSubnet(t, p, "Home", "A", -1)
	if standard.Until < start.Add(time.Hour).UnixMilli() || standard.Until > time.Now().Add(time.Hour).UnixMilli() {
		t.Fatal("subnet standard override deadline")
	}
	checkSubnetNode(t, p, veth4, 'a')
	checkSubnetStream(t, original, 'b')
	start = time.Now()
	selectFor("A", 60, true)
	v := expectSubnet(t, p, "Home", "A", -1)
	if v.Until < start.Add(time.Minute).UnixMilli() || v.Until > time.Now().Add(time.Minute).UnixMilli() {
		t.Fatal("subnet override reports incorrect deadline")
	}
	checkSubnetNode(t, p, veth4, 'a')
	checkSubnetStream(t, original, 'b')
	for _, input := range []struct {
		name    string
		seconds int
	}{{"not-a-member", 30}, {"", 1}, {"A", -1}, {"A", 86401}, {"A", 0}} {
		selectFor(input.name, input.seconds, false)
		if got := readSubnet(t, p, "Home"); got != v {
			t.Fatal("subnet invalid selection changed override")
		}
	}
	guestRoute(t, 4)
	time.Sleep(1250 * time.Millisecond)
	if got := readSubnet(t, p, "Home"); got != v {
		t.Fatal("subnet valid override was not retained")
	}
	checkSubnetNode(t, p, veth4, 'a')
	selectFor("", 0, true)
	expectSubnet(t, p, "Home", "DIRECT", 2)
	vethTCP(t, p, veth4, 'A')
	checkSubnetStream(t, original, 'b')
	selectFor("A", 2, true)
	short := expectSubnet(t, p, "Home", "A", -1)
	checkSubnetNode(t, p, veth4, 'a')
	expectSubnet(t, p, "Home", "DIRECT", 2)
	if time.Now().UnixMilli() < short.Until {
		t.Fatal("subnet short override ended prematurely")
	}
	vethTCP(t, p, veth4, 'A')
	checkSubnetStream(t, original, 'b')
}

func TestVethSubnetEthernet(t *testing.T) {
	_, p := startSubnet(t, subnetLoopback)
	expectSubnet(t, p, "Medium", "A", 4)
	defer guestRoute(t, 15)
	guestRoute(t, 14)
	expectSubnet(t, p, "Medium", "B", 1)
	expectSubnet(t, p, "Link", "B", 3)
	checkSubnetNode(t, p, subnetTypeHost, 'b')
	checkSubnetNode(t, p, subnetInterfaceHost, 'b')
	guestRoute(t, 0)
	expectSubnet(t, p, "Medium", "A", 4)
	expectSubnet(t, p, "Link", "B", 2)
	checkSubnetNode(t, p, subnetTypeHost, 'a')
}

func TestVethSubnetInvalid(t *testing.T) {
	c, p := startSubnet(t, subnetLoopback)
	expectSubnet(t, p, "Home", "B", 1)
	for _, entry := range []struct{ test, target string }{
		{"gateway:192.168.43.1", "A"},
		{"gateway:invalid", "A"},
		{"cidr:bad/24", "A"},
		{"interface:eth*", "Missing"},
		{"type:invalid", "B"},
	} {
		request := subnetConfig(t, subnetLoopback)
		home := asMap(arr(request.Config["outbounds"])[0])
		home["infin_subnet"] = append(arr(home["infin_subnet"]), map[string]any{"test": entry.test, "target": entry.target})
		if c.apply(t.Context(), request, false) == nil {
			t.Fatal("subnet invalid policy accepted")
		}
		if c.current() != p {
			t.Fatal("subnet invalid policy replaced the running profile")
		}
	}
	expectSubnet(t, p, "Home", "B", 1)
	checkSubnetNode(t, p, veth4, 'b')
}

func rawSubnetStream(t *testing.T, subnet int) net.Conn {
	t.Helper()
	peer := fmt.Sprintf("192.168.%d.1:18080", subnet)
	c, e := net.DialTimeout("tcp4", peer, 3*time.Second)
	if e != nil {
		t.Fatal("subnet peer unavailable")
	}
	c.SetDeadline(time.Now().Add(12 * time.Second))
	if _, e = c.Write([]byte{5, 1, 0}); e != nil {
		t.Fatal("subnet peer hello")
	}
	hello, e := recv(c, 2)
	if e != nil || hello[1] != 0 {
		t.Fatal("subnet peer negotiation")
	}
	dst, _ := encodeDest(veth4 + ":443")
	if _, e = c.Write(append([]byte{5, 1, 0}, dst...)); e != nil {
		t.Fatal("subnet peer connect")
	}
	accept, e := recv(c, 10)
	if e != nil || accept[1] != 0 {
		t.Fatal("subnet peer target")
	}
	return c
}

// Two long-running controls use the exact same SOCKS server, destination
// and bytes as the core. The connected /24 routes don't move. Only the
// default path is changed. This distinguishes link loss from a core reset.
func TestVethSubnetUnderlay(t *testing.T) {
	c, p := startSubnet(t, subnetLAN4)
	defer guestRoute(t, 0)
	expectSubnet(t, p, "Home", "B", 1)
	x := rawSubnetStream(t, 43)
	defer x.Close()
	y := rawSubnetStream(t, 44)
	defer y.Close()
	old := openSubnet(t, p, veth4)
	defer old.Close()
	checkSubnetStream(t, x, 'b')
	checkSubnetStream(t, y, 'a')
	checkSubnetStream(t, old, 'b')
	exchange := func(ln net.Conn, mark byte) string {
		ln.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := ln.Write([]byte{1}); err != nil {
			return "write-closed"
		}
		b, err := recv(ln, 1)
		if err != nil {
			if err == io.EOF {
				return "EOF"
			}
			return "read-failure"
		}
		if b[0] != mark {
			return "wrong-exit"
		}
		return "ok"
	}
	guestRoute(t, 1)
	expectSubnet(t, p, "Home", "A", 0)
	next := openSubnet(t, p, veth4)
	defer next.Close()
	checkSubnetStream(t, next, 'a')
	fresh := rawSubnetStream(t, 43)
	defer fresh.Close()
	checkSubnetStream(t, fresh, 'b')
	prev, other, proxied := exchange(x, 'b'), exchange(y, 'a'), exchange(old, 'b')
	t.Logf("subnet default 43 to 44: live 43=%s 44=%s fresh 43=ok new-via-A=ok existing-via-B=%s", prev, other, proxied)
	if prev != "ok" || other != "ok" || proxied != "ok" {
		t.Error("subnet underlay or retained stream failed on 43 to 44")
	}
	guestRoute(t, 0)
	expectSubnet(t, p, "Home", "B", 1)
	checkSubnetNode(t, p, veth4, 'b')
	again := rawSubnetStream(t, 44)
	defer again.Close()
	checkSubnetStream(t, again, 'a')
	prev, other, proxied = exchange(x, 'b'), exchange(y, 'a'), exchange(next, 'a')
	t.Logf("subnet default 44 to 43: live 43=%s 44=%s fresh 44=ok new-via-B=ok existing-via-A=%s", prev, other, proxied)
	if prev != "ok" || other != "ok" || proxied != "ok" {
		t.Error("subnet underlay or retained stream failed on 44 to 43")
	}
	if c.current() != p {
		t.Fatal("subnet physical profile was replaced")
	}
}

// A connection must not be retained just because the two socket
// addresses still have the same /24. The active route and source must
// remain usable. No writes are made to the old socket after the handoff.
func TestVethSubnetWithdrawn(t *testing.T) {
	c, p := startSubnet(t, subnetLAN4)
	for _, tc := range []struct {
		label string
		op    byte
	}{{"unreachable peer", 16}, {"lost source", 18}} {
		func() {
			expectSubnet(t, p, "Home", "B", 1)
			old := openSubnet(t, p, veth4)
			defer old.Close()
			checkSubnetStream(t, old, 'b')
			defer guestRoute(t, tc.op+1)
			guestRoute(t, tc.op)
			expectSubnet(t, p, "Home", "A", 0)
			checkSubnetNode(t, p, veth4, 'a')
			// Bind the original source. Both peers are in the same test namespace,
			// and an unbound socket may otherwise reach the listener via dummy1.
			dial := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("192.168.43.10")}, Timeout: 500 * time.Millisecond}
			if conn, e := dial.Dial("tcp4", "192.168.43.1:18080"); e == nil {
				conn.Close()
				t.Fatalf("subnet %s still has a direct path", tc.label)
			}
			if !subnetClosed(old) {
				t.Errorf("subnet %s retained an invalid route", tc.label)
			} else {
				t.Logf("subnet %s closed idle stream and reselected the reachable exit", tc.label)
			}
		}()
		expectSubnet(t, p, "Home", "B", 1)
		checkSubnetNode(t, p, veth4, 'b')
		if c.current() != p {
			t.Fatal("subnet core restarted on path loss")
		}
	}
}

func subnetClosed(conn net.Conn) bool {
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var b [1]byte
	n, e := conn.Read(b[:])
	return n == 0 && (errors.Is(e, io.EOF) || errors.Is(e, syscall.ECONNRESET))
}

// Both SOCKS exits are addressed by IPv6 ULA. Switch both IP families,
// verify the retained data paths and then stop the core explicitly.
func TestVethSubnetIPv6(t *testing.T) {
	c, p := startSubnet(t, subnetLAN6)
	defer guestRoute(t, 0)
	defer guestRoute(t, 2)
	expectSubnet(t, p, "Home", "B", 1)
	first := openSubnet(t, p, veth4)
	defer first.Close()
	checkSubnetStream(t, first, 'b')
	guestRoute(t, 3)
	guestRoute(t, 1)
	expectSubnet(t, p, "Home", "A", 0)
	second := openSubnet(t, p, veth4)
	defer second.Close()
	checkSubnetStream(t, second, 'a')
	checkSubnetStream(t, first, 'b')
	guestRoute(t, 2)
	guestRoute(t, 0)
	expectSubnet(t, p, "Home", "B", 1)
	checkSubnetNode(t, p, veth4, 'b')
	checkSubnetStream(t, first, 'b')
	checkSubnetStream(t, second, 'a')
	if c.current() != p {
		t.Fatal("subnet IPv6 unexpectedly restarted")
	}
	c.stop(true)
	if c.current() != nil || !subnetClosed(first) || !subnetClosed(second) {
		t.Fatal("subnet explicit stop did not close both IPv6 streams")
	}
	t.Log("subnet IPv6 exits retained across both path changes and closed on explicit stop")
}

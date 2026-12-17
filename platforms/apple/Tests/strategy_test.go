package tunnel

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAdaptive(t *testing.T) {
	for _, tc := range []struct{ kind, second string }{{"smart", "A"}, {"fallback", "A"}, {"load-balance", "B"}} {
		e := newEngine(groupPlan{Tag: "group", Type: tc.kind, Outbounds: []string{"A", "B"}, Tolerance: 50})
		if e.order("tcp", "example.org")[0] != "A" || e.order("tcp", "example.org")[0] != tc.second {
			t.Fatal(tc)
		}
		e.record("tcp", "example.org", "A", 0, false)
		if e.order("tcp", "example.org")[0] != "B" {
			t.Fatal("failed node included first")
		}
		e.record("udp", "example.org", "B", 0, false)
		if e.order("udp", "example.org")[0] != "A" {
			t.Fatal("UDP history")
		}
	}
	e := newEngine(groupPlan{Tag: "s", Type: "smart", Outbounds: []string{"A", "B"}, Tolerance: 50})
	e.record("tcp", "", "A", 120*time.Millisecond, true)
	if e.order("tcp", "p")[0] != "A" {
		t.Fatal("A")
	}
	e.record("tcp", "", "B", 100*time.Millisecond, true)
	if e.order("tcp", "p")[0] != "A" || e.order("tcp", "q")[0] != "B" {
		t.Fatal("affinity")
	}
	e.record("tcp", "p", "A", 3*time.Second, true)
	if e.order("tcp", "p")[0] != "A" {
		t.Fatal("single spike changed the site")
	}
	e.record("tcp", "p", "A", 3*time.Second, true)
	if e.order("tcp", "p")[0] != "B" {
		t.Fatal("slow exit")
	}
	if service("www.example.co.uk") != service("api.example.co.uk") || service("b.github.io") == service("a.github.io") {
		t.Fatal("suffix")
	}
	if service("chatgpt.com") != service("api.openai.com") {
		t.Fatal("family")
	}
}
func fixture(t *testing.T, name string, deny bool) int {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(10 * time.Second))
				h, err := recv(c, 2)
				if err != nil {
					return
				}
				if _, err := recv(c, int(h[1])); err != nil {
					return
				}
				c.Write([]byte{5, 0})
				hdr, err := recv(c, 3)
				if err != nil {
					return
				}
				_, _, err = readDest(c)
				if err != nil {
					return
				}
				if deny {
					c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				if hdr[1] == 3 {
					sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
					if err != nil {
						return
					}
					defer sock.Close()
					c.Write(binary.BigEndian.AppendUint16([]byte{5, 0, 0, 1, 127, 0, 0, 1}, uint16(sock.LocalAddr().(*net.UDPAddr).Port)))
					sock.SetReadDeadline(time.Now().Add(7 * time.Second))
					data := make([]byte, 4096)
					n, addr, err := sock.ReadFromUDP(data)
					if err == nil {
						sock.WriteToUDP(data[:n], addr)
					}
					io.Copy(io.Discard, c)
					return
				}
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				data := make([]byte, 512)
				n, err := c.Read(data)
				if err == nil && n > 0 {
					c.Write([]byte(name))
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func sample(mode string, ports []int, via bool) map[string]any {
	m := map[string]any{}
	encoded := `{
 "inbounds":[{"type":"tun","tag":"device","address":["172.19.0.1/30","fdfe:dcba:9876::1/126"],"mtu":1400,"auto_route":true,"stack":"gvisor"}],
 "log":{"disabled":true},
 "route":{"rules":[{"action":"sniff"},{"port":53,"action":"hijack-dns"},{"ip_is_private":true,"action":"route","outbound":"direct"}],"final":"PROXY","default_domain_resolver":"bootstrap"},
 "dns":{"servers":[{"type":"https","tag":"bootstrap","server":"1.1.1.1","tls":{"server_name":"cloudflare-dns.com"}}],"final":"bootstrap"}
 }`
	_ = json.Unmarshal([]byte(encoded), &m)
	final, group := "PROXY", "selector"
	if mode == "manual" {
		final, group = "edge-0", ""
		ports = ports[:1]
	}
	if mode == "urltest" {
		final, group = "best", "urltest"
	}
	asMap(m["route"])["final"] = final
	dns := asMap(m["dns"])
	if via {
		dns["servers"] = append(arr(dns["servers"]), map[string]any{"type": "https", "tag": "via-node", "server": "1.1.1.1", "tls": map[string]string{"server_name": "cloudflare-dns.com"}, "detour": final})
		dns["final"] = "via-node"
	}
	var members, outs []any
	for i, port := range ports {
		tag := fmt.Sprintf("edge-%d", i)
		members = append(members, tag)
		outs = append(outs, map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": port, "tag": tag, "version": "5"})
	}
	if group != "" {
		g := map[string]any{"type": group, "tag": final, "outbounds": members}
		if group == "urltest" {
			g["url"] = "https://www.gstatic.com/generate_204"
			g["interval"] = "5m"
			g["tolerance"] = 80
		}
		outs = append(outs, g)
	}
	m["outbounds"] = append(outs, map[string]any{"type": "direct", "tag": "direct"})
	return m
}
func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }
func TestPolicySafety(t *testing.T) {
	for i, alter := range []func(map[string]any){
		func(m map[string]any) { m["inbounds"] = append(arr(m["inbounds"]), map[string]any{"type": "socks"}) },
		func(m map[string]any) { asMap(arr(m["inbounds"])[0])["stack"] = "mixed" },
		func(m map[string]any) { asMap(m["route"])["final"] = "direct" },
		func(m map[string]any) {
			asMap(m["route"])["rules"] = []any{map[string]any{"action": "route", "outbound": "direct"}}
		},
		func(m map[string]any) { asMap(arr(m["outbounds"])[0])["type"] = "direct" },
		func(m map[string]any) { asMap(arr(m["outbounds"])[0])["detour"] = "direct" },
		func(m map[string]any) { asMap(arr(m["outbounds"])[2])["outbounds"] = []string{"edge-0", "direct"} },
		func(m map[string]any) { m["experimental"] = map[string]string{"api": "0.0.0.0"} },
	} {
		cfg := sample("smart", []int{1, 2}, true)
		alter(cfg)
		if _, p, err := prepare(jsonText(cfg), "smart", ""); err == nil || p != nil {
			t.Fatalf("accepted malformed input %d", i)
		}
	}
}
func TestProfiles(t *testing.T) {
	for _, mode := range []string{"smart", "fallback", "load-balance", "manual", "urltest"} {
		for _, via := range []bool{true, false} {
			cfg := sample(mode, []int{12345, 12346}, via)
			text, p, err := prepare(jsonText(cfg), mode, "")
			if err != nil {
				t.Fatal(mode, err)
			}
			if mode == "manual" || mode == "urltest" {
				if p != nil || text != jsonText(cfg) {
					t.Fatal(mode)
				}
			} else {
				if p == nil {
					t.Fatal(mode)
				}
				defer p.cancel()
				var m map[string]any
				_ = json.Unmarshal([]byte(text), &m)
				in := arr(m["inbounds"])
				if len(in) != 2 || asMap(in[1])["tag"] != "device" || asMap(in[0])["listen"] != "127.0.0.1" || len(arr(asMap(in[0])["users"])) != 2 {
					t.Fatal("private ingress")
				}
				rules := arr(asMap(m["route"])["rules"])
				if asMap(rules[2])["action"] != "reject" {
					t.Fatal("missing dispatch rejection")
				}
				exit := asMap(arr(m["outbounds"])[2])
				if exit["type"] != "socks" || exit["server"] != "127.0.0.1" || exit["username"] == "" {
					t.Fatal("loopback exit")
				}
				con, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%.0f", exit["server_port"]), time.Second)
				if err != nil {
					t.Fatal(err)
				}
				con.SetDeadline(time.Now().Add(time.Second))
				con.Write([]byte{5, 1, 0})
				msg, err := recv(con, 2)
				con.Close()
				if err != nil || !bytes.Equal(msg, []byte{5, 255}) {
					t.Fatal("accepted unauthenticated client")
				}
			}
			if core := os.Getenv("SING_BOX_TEST"); core != "" {
				cmd := exec.Command(core, "check", "-c", "stdin")
				cmd.Stdin = strings.NewReader(text)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatal(mode, via, err, string(out))
				}
			}
		}
	}
}

// A real sing-box process uses only local fixtures. Replace the TUN with
// a private test client entry before launch. No system VPN or external DNS.
func TestLoopback(t *testing.T) {
	core := os.Getenv("SING_BOX_TEST")
	if core == "" {
		t.Skip("SING_BOX_TEST not set")
	}
	for _, tc := range []struct {
		mode         string
		denyA, denyB bool
		second       string
	}{
		{"smart", false, false, "A"}, {"load-balance", false, false, "B"}, {"fallback", false, false, "A"}, {"fallback", true, false, "B"}, {"smart", true, true, "-"},
	} {
		t.Run(fmt.Sprintf("%s-denyA%v-denyB%v", tc.mode, tc.denyA, tc.denyB), func(t *testing.T) {
			ports := []int{fixture(t, "A", tc.denyA), fixture(t, "B", tc.denyB)}
			cfg := sample(tc.mode, ports, false)
			text, p, err := prepare(jsonText(cfg), tc.mode, "")
			if err != nil {
				t.Fatal(err)
			}
			defer p.cancel()
			var run map[string]any
			_ = json.Unmarshal([]byte(text), &run)
			addr := testDevice(t, run)
			route := asMap(run["route"])
			route["rules"] = arr(route["rules"])[:3]
			delete(route, "default_domain_resolver")
			delete(run, "dns")
			cmd := exec.Command(core, "run", "-c", "stdin")
			cmd.Stdin = strings.NewReader(jsonText(run))
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			start := time.Now()
			var conn net.Conn
			for i := 0; i < 80; i++ {
				conn, err = net.DialTimeout("tcp", addr, 100*time.Millisecond)
				if err == nil {
					conn.Close()
					break
				}
				time.Sleep(40 * time.Millisecond)
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("first device accept at %s, device %s, dispatch %s, fixtures %v", time.Since(start), addr, p.dispatch, ports)
			open := func(command byte, dst []byte) (net.Conn, []byte, error) {
				c, err := net.DialTimeout("tcp", addr, 2*time.Second)
				if err != nil {
					t.Fatal(err)
				}
				c.SetDeadline(time.Now().Add(7 * time.Second))
				if _, err = c.Write([]byte{5, 1, 0}); err != nil {
					return c, nil, fmt.Errorf("greeting: %w", err)
				}
				if reply, err := recv(c, 2); err != nil || !bytes.Equal(reply, []byte{5, 0}) {
					return c, nil, fmt.Errorf("method negotiation: %v", err)
				}
				if _, err = c.Write(append([]byte{5, command, 0}, dst...)); err != nil {
					return c, nil, fmt.Errorf("request: %w", err)
				}
				header, err := recv(c, 3)
				if err != nil {
					return c, nil, fmt.Errorf("status: %w", err)
				}
				if header[0] != 5 || header[1] != 0 {
					return c, nil, fmt.Errorf("connection status %d", header[1])
				}
				bound, _, err := readDest(c)
				return c, bound, err
			}
			call := func() string {
				dst, _ := encodeDest("203.0.113.17:443")
				c, _, err := open(1, dst)
				defer c.Close()
				if err != nil {
					t.Log("open:", err)
					return "-"
				}
				if _, err = c.Write([]byte("local-only")); err != nil {
					t.Log("write:", err)
					return "-"
				}
				v, err := recv(c, 1)
				if err != nil {
					t.Log("read fixture:", err)
					return "-"
				}
				return string(v)
			}
			one := call()
			initial := time.Since(start)
			two := call()
			t.Logf("one=%s at %s, two=%s at %s", one, initial, two, time.Since(start))
			if !tc.denyA && one != "A" || tc.denyA && !tc.denyB && one != "B" || two != tc.second || tc.denyB && one != "-" {
				t.Fatalf("%s %s", one, two)
			}
			if tc.denyA {
				return
			}
			c, b, err := open(3, []byte{1, 0, 0, 0, 0, 0, 0})
			defer c.Close()
			if err != nil {
				t.Fatal(err)
			}
			s, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(b[len(b)-2:]))})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			s.SetDeadline(time.Now().Add(5 * time.Second))
			dst, _ := encodeDest("203.0.113.17:443")
			s.Write(append(append([]byte{0, 0, 0}, dst...), "UDP-echo"...))
			data := make([]byte, 1024)
			n, err := s.Read(data)
			if err != nil || !bytes.HasSuffix(data[:n], []byte("UDP-echo")) {
				t.Fatal("UDP echo failed", err)
			}
		})
	}
}

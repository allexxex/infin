package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBrowserPreconnect(t *testing.T) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" {
		t.Skip("requires INFIN_TEST_CORE")
	}
	core := findCore(path)
	defer core.stop(true)
	httpEntry, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := httpEntry.Addr().(*net.TCPAddr).Port
	first, second := fixture(t, "A", false), fixture(t, "B", false)
	httpEntry.Close()
	mode, tags := "smart", `["A","B"]`
	data := fmt.Sprintf(`{"config":{"inbounds":[{"type":"mixed","tag":"test","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"selector","tag":"group","outbounds":%s},{"type":"socks","tag":"A","server":"127.0.0.1","server_port":%d,"version":"5"},{"type":"socks","tag":"B","server":"127.0.0.1","server_port":%d,"version":"5"}],"route":{"final":"group"}},"plans":[{"tag":"group","type":"%s","outbounds":%s,"interval":180,"tolerance":50}]}`, port, tags, first, second, mode, tags)
	var input configRequest
	d := json.NewDecoder(strings.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&input); err != nil {
		t.Fatal(err)
	}
	if err := core.apply(context.Background(), input, true); err != nil {
		t.Fatal(err)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	call := func() string {
		c, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(6 * time.Second))
		c.Write([]byte{5, 1, 0})
		recv(c, 2)
		dst, _ := encodeDest("test.example.org:443")
		c.Write(append([]byte{5, 1, 0}, dst...))
		if _, err := recv(c, 3); err != nil {
			return "-"
		}
		if _, _, err := readDest(c); err != nil {
			return "-"
		}
		return "connected-no-payload"
	}
	if call() != "connected-no-payload" {
		t.Fatal("connect failed")
	}
	e := core.current().pool.engines[0]

	time.Sleep(650 * time.Millisecond)
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, n := range []string{"A", "B"} {
		if s := e.metric("tcp", n); s.Bad != 0 || s.Good != 0 {
			t.Fatalf("empty preconnect on %s scored %+v", n, s)
		}
	}
}
func TestWeakUDP(t *testing.T) {
	for _, midstream := range []bool{false, true} {
		t.Run(fmt.Sprintf("after-response=%v", midstream), func(t *testing.T) {
			t.Parallel()

			l, err := localListener(0)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			p := newPool()
			defer p.cancel()
			p.dispatch = l.Addr().String()
			p.users["A"] = "A"
			p.users["B"] = "B"
			e := newEngine(GroupPlan{Tag: "smart", Type: "smart", Outbounds: []string{"A", "B"}})
			seen := make(chan string, 8)
			go func() {
				for {
					c, err := l.Accept()
					if err != nil {
						return
					}
					go func() {
						defer c.Close()
						if _, err := recv(c, 3); err != nil {
							return
						}
						c.Write([]byte{5, 2})
						recv(c, 1)
						user, _ := field(c)
						field(c)
						c.Write([]byte{1, 0})
						recv(c, 3)
						readDest(c)
						us, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
						if err != nil {
							return
						}
						defer us.Close()
						us.SetReadDeadline(time.Now().Add(time.Second * 10))
						c.Write(binary.BigEndian.AppendUint16([]byte{5, 0, 0, 1, 127, 0, 0, 1}, uint16(us.LocalAddr().(*net.UDPAddr).Port)))
						for i := 0; ; i++ {
							buf := make([]byte, 512)
							n, from, err := us.ReadFromUDP(buf)
							if err != nil {
								return
							}
							seen <- string(user)
							if string(user) == "B" || (midstream && i == 0) {
								us.WriteToUDP(buf[:n], from)
							}
						}
					}()
				}
			}()
			open := func() (*net.UDPConn, net.Conn) {
				up, down := net.Pipe()
				go p.packet(up, e)
				recv(down, 3)
				bound, _, err := readDest(down)
				if err != nil {
					t.Fatal(err)
				}
				c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(bound[len(bound)-2:]))})
				if err != nil {
					t.Fatal(err)
				}
				return c, down
			}
			send := func(c *net.UDPConn) string {
				dest, _ := encodeDest("example.com:443")
				b := bytes.Join([][]byte{[]byte{0, 0, 0}, dest, []byte("x")}, nil)
				if _, err := c.Write(b); err != nil {
					t.Fatal(err)
				}
				select {
				case v := <-seen:
					return v
				case <-time.After(time.Second):
					t.Fatal("no data observed")
					return "-"
				}
			}

			c, down := open()
			defer down.Close()
			defer c.Close()
			read := func() {
				c.SetReadDeadline(time.Now().Add(2 * time.Second))
				var b [500]byte
				if n, err := c.Read(b[:]); err != nil || n == 0 || b[n-1] != 'x' {
					t.Fatal("reply", n, err)
				}
			}
			if midstream {
				if n := send(c); n != "A" {
					t.Fatal(n)
				}
				read()
			}
			a := send(c)
			time.Sleep(3400 * time.Millisecond)
			if len(seen) != 0 {
				t.Fatal("a previously sent datagram was replayed")
			}
			b := send(c)
			read()
			c2, down2 := open()
			defer down2.Close()
			defer c2.Close()
			d := send(c2)
			t.Logf("silent %s, same socket %s, new socket %s", a, b, d)
			if a != "A" || b != "B" || d != "B" {
				t.Fatal(a, b, d)
			}
		})
	}
}
func newReviewNode(t *testing.T, id byte) *smartTestNode {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	node := &smartTestNode{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(8 * time.Second))
				a, err := recv(c, 2)
				if err != nil {
					return
				}
				if _, err := recv(c, int(a[1])); err != nil {
					return
				}
				c.Write([]byte{5, 0})
				if _, err = recv(c, 3); err != nil {
					return
				}
				if _, _, err = readDest(c); err != nil {
					return
				}

				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				if _, err = recv(c, 1); err != nil {
					return
				}
				node.payloads.Add(1)
				time.Sleep(time.Duration(node.delay.Load()))
				c.Write([]byte{id})
				time.Sleep(time.Duration(node.throttle.Load()))
				c.Write(bytes.Repeat([]byte{id}, transferWindow))
			}()
		}
	}()
	return node
}

func TestWeakLateTCP(t *testing.T) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" {
		t.Skip("INFIN_TEST_CORE required")
	}
	a, b := newReviewNode(t, 'A'), newReviewNode(t, 'B')
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	core := findCore(path)
	defer core.stop(true)
	data := fmt.Sprintf(`{"config":{"inbounds":[{"type":"mixed","tag":"test","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"selector","tag":"group","outbounds":["A","B"]},{"type":"socks","tag":"A","network":"tcp","server":"127.0.0.1","server_port":%d,"version":"5"},{"type":"socks","tag":"B","network":"tcp","server":"127.0.0.1","server_port":%d,"version":"5"}],"route":{"final":"group"}},"plans":[{"tag":"group","type":"smart","outbounds":["A","B"],"priority":"A:0.9;B:1.1","tolerance":30}]}`, port, a.port, b.port)
	var input configRequest
	d := json.NewDecoder(strings.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&input); err != nil {
		t.Fatal(err)
	}
	if err := core.apply(context.Background(), input, true); err != nil {
		t.Fatal(err)
	}
	engine := core.current().pool.engines[0]
	call := func(site string, expect byte) {
		t.Helper()
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second*2)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(time.Second * 6))
		c.Write([]byte{5, 1, 0})
		recv(c, 2)
		dst, _ := encodeDest(site + ":443")
		c.Write(append([]byte{5, 1, 0}, dst...))
		h, err := recv(c, 3)
		if err != nil || h[1] != 0 {
			t.Fatal("CONNECT", h, err, engine.snapshot())
		}
		if _, _, err = readDest(c); err != nil {
			t.Fatal(err)
		}
		c.Write([]byte("X"))
		reply, err := recv(c, transferWindow+1)
		if err != nil || !bytes.Equal(reply, bytes.Repeat([]byte{expect}, transferWindow+1)) {
			t.Fatalf("want %c, err=%v, state=%v", expect, err, engine.snapshot())
		}
	}
	a.delay.Store(int64(3600 * time.Millisecond))
	start := time.Now()
	call("late.example", 'A')

	t.Logf("late reply %v: payloads primary=%d backup=%d", time.Since(start), a.payloads.Load(), b.payloads.Load())
	if a.payloads.Load() != 1 || b.payloads.Load() != 0 {
		t.Fatal("application replay")
	}
}

func TestFirstUseConcurrent(t *testing.T) {
	p := newPool()
	defer p.cancel()
	e := newEngine(GroupPlan{Type: "smart", Tag: "s", Outbounds: []string{"HK/A", "B"}, EvaluateBeforeUse: true})
	var calls atomic.Int32
	var online atomic.Bool
	p.testCheck = func(ctx context.Context, n string) bool {
		calls.Add(1)
		time.Sleep(15 * time.Millisecond)
		return online.Load() && n == "B"
	}
	if p.beforeUse(e) || p.beforeUse(e) || calls.Load() != 2 || e.initialStatus() != "retry" {
		t.Fatal("failed round not shared")
	}
	e.gateMu.Lock()
	e.gateRetry = time.Time{}
	e.gateMu.Unlock()
	online.Store(true)
	ready := make(chan bool, 32)
	for range cap(ready) {
		go func() { ready <- p.beforeUse(e) }()
	}
	for range cap(ready) {
		if !<-ready {
			t.Fatal("failed gate")
		}
	}
	if calls.Load() != 4 || e.initialStatus() != "ready" || e.order("tcp", "www.example.com")[0] != "B" {
		t.Fatal("first-use", calls.Load(), e.snapshot())
	}
}

func TestSmartSlashAndCancel(t *testing.T) {
	p := newPool()
	defer p.cancel()
	p.users["HK/A"] = "local"
	e := newEngine(GroupPlan{Type: "smart", Tag: "s", Outbounds: []string{"HK/A", "B"}})
	p.engines = []*engine{e}
	p.testCheck = func(ctx context.Context, n string) bool { return ctx.Err() == nil && n == "HK/A" }
	s := newServer("127.0.0.1:39991", &console{running: &process{target: &target{pool: p}, done: make(chan struct{})}})
	if s.expect(t, 200, "POST", "/api/delay", `{"name":"HK/A"}`)["ok"] != true {
		t.Fatal("slash")
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := p.measureNode(ctx, "HK/A"); err == nil {
		t.Fatal("measurement not cancelled")
	}
	if m := e.metric("tcp", "HK/A"); m.Good != 1 || m.Bad != 0 {
		t.Fatal("wrong samples", m)
	}
	s.expect(t, 200, "POST", "/api/smart", `{"action":"pin","group":"s","node":"B","seconds":30}`)
	if e.order("tcp", "example.com")[0] != "B" {
		t.Fatal("pin not applied")
	}
	s.expect(t, 400, "POST", "/api/smart", `{"action":"pin","group":"s","node":"B","seconds":86401}`)
	s.expect(t, 200, "POST", "/api/smart", `{"action":"reset","group":"s"}`)
}

func TestASNAndMeterDNS(t *testing.T) {
	for ip, want := range map[string]string{"8.8.8.8": "AS15169", "::ffff:8.8.8.8": "AS15169", "2606:4700:4700::1111": "AS13335", "127.0.0.1": "", "10.0.0.1": "", "localhost": "", "fe80::1%eth0": ""} {
		if got := asnSite(ip); got != want {
			t.Errorf("%s expected %q got %q", ip, want, got)
		}
	}
	resolver := map[string]any{"type": "https", "tag": "secure", "server": "1.1.1.1"}
	cfg := map[string]any{"route": map[string]any{"default_domain_resolver": "secure"}, "dns": map[string]any{"servers": []any{resolver}}}
	node := map[string]any{"type": "socks", "network": "tcp", "server": "relay.example", "server_port": 443}
	if addr, _ := meterAddress(node, cfg); addr == "" {
		t.Fatal("simple DoH bootstrap unsupported")
	}
	for k, v := range map[string]any{"detour": "special", "tls": map[string]any{"insecure": true}, "path": "//invalid?", "headers": map[string]any{"accept": "a"}} {
		resolver[k] = v
		if addr, _ := meterAddress(node, cfg); addr != "" {
			t.Errorf("custom resolver %s should stay in core", k)
		}
		delete(resolver, k)
	}
}

func TestPublicSmartDNS(t *testing.T) {
	if os.Getenv("INFIN_TEST_PUBLIC_DOH") != "1" {
		t.Skip("offline by default")
	}
	s := map[string]any{"type": "https", "tag": "bootstrap", "server": "1.1.1.1", "tls": map[string]any{"server_name": "cloudflare-dns.com"}}
	cfg := map[string]any{"route": map[string]any{"default_domain_resolver": "bootstrap"}, "dns": map[string]any{"servers": []any{s}}}
	resolver := secureBootstrap(cfg)
	if resolver == nil {
		t.Fatal("missing named DoH bootstrap")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ips, err := resolver.resolver(ctx).LookupIPAddr(ctx, "example.org.")
	if err != nil || len(ips) == 0 {
		t.Fatalf("public DoH bootstrap: %v", err)
	}
}

func TestSmartAvoidOnlyAfterFailure(t *testing.T) {
	for _, healthy := range []bool{true, false} {
		e := newEngine(GroupPlan{Type: "smart", Tag: "group", Outbounds: []string{"A", "B", "C"}})
		if err := e.control("avoid", "C", 60); err != nil {
			t.Fatal(err)
		}
		e.handshake = map[string]time.Duration{"A": time.Millisecond}
		var tried atomic.Bool
		a, b := net.Pipe()
		got, ok := chooseConnection(context.Background(), e, "example.org", func(ctx context.Context, node string) (net.Conn, error) {
			switch node {
			case "A":
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(330 * time.Millisecond):
				}
				if healthy {
					return a, nil
				}
			case "C":
				tried.Store(true)
				return a, nil
			}
			return nil, net.ErrClosed
		})
		a.Close()
		b.Close()
		if !ok || healthy && (got.node != "A" || tried.Load()) || !healthy && got.node != "C" {
			t.Fatalf("healthy=%t, winner=%s, avoided dialed=%t", healthy, got.node, tried.Load())
		}
	}
}

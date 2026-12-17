package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHedgeAbandonsOnlyPendingDial(t *testing.T) {
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"a", "b"}})
	e.rememberDial("a", 160*time.Millisecond)
	if d := e.hedgeDelay("a"); d != 240*time.Millisecond {
		t.Fatal(d)
	}
	canceled := make(chan struct{})
	dial := func(ctx context.Context, n string) (net.Conn, error) {
		if n == "a" {
			<-ctx.Done()
			close(canceled)
			return nil, ctx.Err()
		}
		c, peer := net.Pipe()
		peer.Close()
		return c, nil
	}
	began := time.Now()
	r, ok := chooseConnection(context.Background(), e, "test", dial)
	if !ok || r.node != "b" || time.Since(began) < 230*time.Millisecond {
		t.Fatal("bad hedge")
	}
	defer r.conn.Close()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("leaked dial")
	}
	if e.order("tcp", "test")[0] != "b" || e.order("tcp", "other")[0] != "a" {
		t.Fatal("local demotion")
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, ok := chooseConnection(ctx, e, "test", dial); ok {
		t.Fatal("canceled parent accepted")
	}
}

func TestTransferSampleBoundary(t *testing.T) {
	for _, n := range []int{19, transferWindow - 1, transferWindow, transferWindow + 233} {
		data := bytes.Repeat([]byte("S"), n)
		var out bytes.Buffer
		count := 0
		forwardResponseBuffer(&out, bytes.NewReader(data[3:]), data[:3], nil, time.Now(), func(time.Duration) { count++ })
		if !bytes.Equal(out.Bytes(), data) || count > 1 || (count == 1) != (n >= transferWindow) {
			t.Fatal(n, count)
		}
	}
}

func TestMeterGuards(t *testing.T) {
	cfg := map[string]any{}
	n := map[string]any{"type": "vmess", "server": "203.0.113.1", "server_port": 443}
	if a, _ := meterAddress(n, cfg); a != "203.0.113.1:443" {
		t.Fatal(a)
	}
	for _, k := range []string{"detour", "domain_resolver", "bind_interface", "routing_mark", "connect_timeout", "tcp_fast_open"} {
		n[k] = "custom"
		if a, _ := meterAddress(n, cfg); a != "" {
			t.Fatal(k)
		}
		delete(n, k)
	}
	n["tls"] = map[string]any{"enabled": true, "fragment": true}
	if addr, _ := meterAddress(n, cfg); addr != "" {
		t.Fatal("TLS socket constraints")
	}
	delete(n, "tls")
	for _, k := range []string{"hysteria2", "tuic", "shadowsocks", "socks"} {
		n["type"] = k
		if a, _ := meterAddress(n, cfg); a != "" {
			t.Fatal(k)
		}
	}
	n["type"] = "trojan"
	n["server"] = "example.org"
	if a, _ := meterAddress(n, cfg); a != "" {
		t.Fatal("unverified resolver")
	}
	cfg["route"] = map[string]any{"default_domain_resolver": "sys"}
	cfg["dns"] = map[string]any{"servers": []any{map[string]any{"type": "local", "tag": "sys"}}}
	if a, _ := meterAddress(n, cfg); a != "example.org:443" {
		t.Fatal(a)
	}
	cfg["route"].(map[string]any)["auto_detect_interface"] = true
	if canMeter(cfg) {
		t.Fatal("routing policy")
	}
}

func TestNativeTCPInfo(t *testing.T) {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	peer, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	peer.SetDeadline(time.Now().Add(3 * time.Second))
	go c.Write(bytes.Repeat([]byte("Q"), 32768))
	if _, err := io.CopyN(io.Discard, peer, 32768); err != nil {
		t.Fatal(err)
	}
	sent, retrans := tcpCounters(c.(*net.TCPConn))
	t.Logf("TCP statistics sent=%d retransmitted=%d", sent, retrans)
	if sent == 0 {
		t.Fatal("kernel counter unavailable in this test environment")
	}
}

type smartTestNode struct {
	port     int
	delay    atomic.Int64
	throttle atomic.Int64
	payloads atomic.Int32
}

// A local SOCKS endpoint. It never connects to an external destination.
func newSmartTestNode(t *testing.T, id byte) *smartTestNode {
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
				time.Sleep(time.Duration(node.delay.Load()))
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				if _, err = recv(c, 1); err != nil {
					return
				}
				node.payloads.Add(1)
				c.Write([]byte{id})
				time.Sleep(time.Duration(node.throttle.Load()))
				c.Write(bytes.Repeat([]byte{id}, transferWindow))
			}()
		}
	}()
	return node
}

func TestRealSmartTransport(t *testing.T) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" {
		t.Skip("INFIN_TEST_CORE required")
	}
	a, b := newSmartTestNode(t, 'A'), newSmartTestNode(t, 'B')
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
	call("video.example", 'A')
	a.throttle.Store(int64(600 * time.Millisecond))
	call("video.example", 'A')
	call("video.example", 'A')
	if engine.snapshot()["slowSites"] != 1 {
		t.Fatal("slow transfers unrecognized", engine.snapshot())
	}
	b.throttle.Store(int64(610 * time.Millisecond))
	call("video.example", 'B')
	if engine.snapshot()["siteLimited"] != 1 {
		t.Fatal("site attribution", engine.snapshot())
	}
	a.throttle.Store(0)
	b.throttle.Store(0)
	a.delay.Store(int64(1600 * time.Millisecond))
	// Prime the preferred route independent of the load on a slow VM.
	engine.record("tcp", "", "A", time.Millisecond, true)
	engine.record("tcp", "", "B", 200*time.Millisecond, true)
	engine.rememberDial("A", time.Millisecond)
	start := time.Now()
	call("hedge.example", 'B')
	if time.Since(start) >= 1500*time.Millisecond {
		t.Fatal("backup did not overtake delayed handshake")
	}
	time.Sleep(1650 * time.Millisecond)
	if a.payloads.Load() != 3 || b.payloads.Load() != 2 {
		t.Fatal("application payload replay", a.payloads.Load(), b.payloads.Load())
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if !engine.metric("tcp", "A").LossAt.IsZero() {
		t.Fatal("loopback polluted TCP statistics")
	}
	t.Log("slow A -> B, both slow -> site limited, delayed A -> B, five requests exactly once")
}

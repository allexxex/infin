//go:build !infin_router

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestChainGuard(t *testing.T) {
	for _, target := range []string{"Front", "Exit", "DIRECT", "missing", ""} {
		x := []any{map[string]any{"tag": "Front", "type": "selector", "outbounds": []any{"Exit"}}, map[string]any{"tag": "Exit", "type": "http", "detour": target}, map[string]any{"type": "direct", "tag": "DIRECT"}}
		if validateChains(x) == nil {
			t.Fatal(target)
		}
	}
}

type chainFixture struct {
	port           int
	calls, payload atomic.Int32
}

func chainHop(t *testing.T, good bool) *chainFixture {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	hop := &chainFixture{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(8 * time.Second))
				h, err := recv(c, 2)
				if err != nil {
					return
				}
				recv(c, int(h[1]))
				c.Write([]byte{5, 0})
				if _, err := recv(c, 3); err != nil {
					return
				}
				if _, host, err := readDest(c); err != nil || host != "127.0.0.1" {
					return
				}
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				r := bufio.NewReader(c)
				req, err := http.ReadRequest(r)
				if err != nil || req.Method != "CONNECT" || !strings.HasSuffix(req.Host, ":443") {
					return
				}
				hop.calls.Add(1)
				if !good {
					c.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n"))
					return
				}
				c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
				if _, err := recv(r, 1); err == nil {
					hop.payload.Add(1)
					c.Write([]byte{'C'})
				}
			}()
		}
	}()
	return hop
}

func TestSmartChainLive(t *testing.T) {
	for _, final := range []string{"Exit", "Back"} {
		t.Run(final, func(t *testing.T) {
			core, cfg := traceCore(t, false)
			a, b, c := chainHop(t, false), chainHop(t, false), chainHop(t, true)
			input := cfg("Smart A")
			raw := fmt.Sprintf(`{"outbounds":[{"type":"selector","tag":"Front","outbounds":["A","B","C"]},{"type":"selector","tag":"Back","outbounds":["Exit"]},{"type":"socks","tag":"A","server":"127.0.0.1","server_port":%d,"version":"5"},{"type":"socks","tag":"B","server":"127.0.0.1","server_port":%d,"version":"5"},{"type":"socks","tag":"C","server":"127.0.0.1","server_port":%d,"version":"5"},{"type":"http","tag":"Exit","server":"127.0.0.1","server_port":1,"detour":"Front"}],"route":{"final":%q}}`, a.port, b.port, c.port, final)
			d := json.NewDecoder(strings.NewReader(raw))
			d.UseNumber()
			if err := d.Decode(&input.Config); err != nil {
				t.Fatal(err)
			}
			input.Plans = []GroupPlan{{Type: "smart", Tag: "Front", Outbounds: []string{"A", "B", "C"}}, {Type: "smart", Tag: "Back", Outbounds: []string{"Exit"}}}
			if err := core.apply(t.Context(), input, true); err != nil {
				t.Fatal(err)
			}
			defer func() {
				t.Logf("exit setup %d/%d/%d, payload %d/%d/%d", a.calls.Load(), b.calls.Load(), c.calls.Load(), a.payload.Load(), b.payload.Load(), c.payload.Load())
			}()
			conn, err := traceClient(core.current(), "stable.example.org")
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if traceRead(t, conn, 1) != "C" || a.calls.Load() != 1 || b.calls.Load() != 1 || c.calls.Load() != 1 || c.payload.Load() != 1 {
				t.Fatal("chain handshake retry")
			}
		})
	}
}

func TestChainTransportGuard(t *testing.T) {
	relay := map[string]any{"tag": "Relay", "type": "http"}
	exit := map[string]any{"type": "hysteria2", "tag": "Exit", "detour": "Relay"}
	if validateChains([]any{relay, exit}) == nil {
		t.Fatal("QUIC over TCP-only relay")
	}
	relay["type"] = "socks"
	if err := validateChains([]any{relay, exit}); err != nil {
		t.Fatal(err)
	}
}
func TestDatagramPressure(t *testing.T) {
	now := time.Now()
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	a, b := net.Pipe()
	defer b.Close()
	defer a.Close()
	f := &datagramFlow{data: socket, control: a, activity: now.Add(-time.Minute), waiting: time.NewTimer(time.Hour)}
	if f.reclaim(now) {
		t.Fatal("lost pending association")
	}
	f.waiting.Stop()
	f.waiting = nil
	f.activity = now.Add(-10 * time.Second)
	if f.reclaim(now) {
		t.Fatal("lost recent association")
	}
	if !f.reclaim(now.Add(21 * time.Second)) {
		t.Fatal("did not free idle slot")
	}
}
func TestTimeoutNotChargedTwice(t *testing.T) {
	for _, answer := range []bool{true, false} {
		now := time.Now()
		e := scoreFixture()
		e.order("tcp", "media")
		start := now.Add(-time.Second * 5)
		w := &firstResponseWatch{ctx: t.Context(), e: e, site: "media", node: "A", started: start, ready: start, first: start, firstSent: start, lastSent: start}
		w.quiet()
		w.finish(answer, now)
		m := e.metric("tcp", "A")
		if m.Good != 0 || m.Bad != 1 || m.Silences != 1 || m.Used != 1 {
			t.Fatalf("answered=%t, got %+v", answer, m)
		}
	}
}

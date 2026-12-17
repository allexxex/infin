//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPairedGateway(t *testing.T) {
	core, _ := traceCore(t, false)
	parent := core.current()
	sample := atomic.Int32{}
	discover := func() []lanPort { return []lanPort{{"Loopback", "127.0.0.1/8"}} }
	identity := func() networkSample { return networkSample{Key: fmt.Sprintf("net-%d", sample.Load())} }
	if hasGuestPaths() {
		identity = observeNetwork
	}
	root := t.TempDir()
	g := &lanGateway{discover: discover, network: identity}
	g.init(root)
	defer func() { g.stop() }()
	port := protocolPort(t)
	request := gatewayRequest{Bind: "127.0.0.1/8", Port: port, Action: "pair", Label: "one", Mode: "node", Node: "A"}
	if _, e := g.handle(request, core); e == nil {
		t.Fatal("missing consent")
	}
	request.Confirm = true
	other := request
	other.Bind = "0.0.0.0/0"
	if _, e := g.handle(other, core); e == nil {
		t.Fatal("wildcard")
	}
	other = request
	other.Node = "not a node"
	if _, e := g.handle(other, core); e == nil {
		t.Fatal("unknown policy")
	}
	pair := func(r gatewayRequest) map[string]any {
		t.Helper()
		reply, e := g.handle(r, core)
		if e != nil {
			t.Fatal(e)
		}
		content := reply["profile"].(string)
		key := strings.Split(strings.Split(content, "PrivateKey = ")[1], "\n")[0]
		if !validWireKey(key) {
			t.Fatal("missing one-time key")
		}
		saved, e := os.ReadFile(g.path)
		if e != nil || bytes.Contains(saved, []byte(key)) || bytes.Contains(saved, []byte(g.config.Key)) {
			t.Fatal("unprotected keys")
		}
		snapshot, _ := json.Marshal(g.config)
		if bytes.Contains(snapshot, []byte(key)) {
			t.Fatal("client key stored")
		}
		return readProtocolNode(t, map[string]any{"tag": "client", "type": "wireguard", "address": []string{reply["ip"].(string) + "/32"}, "private_key": key, "peers": []any{map[string]any{"address": "127.0.0.1", "port": port, "public_key": gatewayPublic(g.config.Key), "allowed_ips": []string{"0.0.0.0/0"}}}})
	}
	first := pair(request)
	request.Label = "two"
	request.Node = "B"
	second := pair(request)
	g = &lanGateway{discover: discover, network: identity}
	g.init(root)
	start := gatewayRequest{Action: "start", ExpectedPID: parent.cmd.Process.Pid, Confirm: true, Resume: true, Bind: request.Bind, Port: port}
	if _, e := g.handle(start, core); e != nil {
		t.Fatal(e)
	}
	if _, e := g.handle(request, core); e == nil {
		t.Fatal("live modification")
	}
	probe := func(node map[string]any, ip, want string) {
		t.Helper()
		budget := 6 * time.Second
		if want == "" {
			budget = 1800 * time.Millisecond
		}
		ctx, stop := context.WithTimeout(t.Context(), budget+time.Second)
		defer stop()
		got := ""
		tried := false
		e := core.isolatedProbe(ctx, []any{node}, func(sub context.Context, p *pool) {
			tried = true
			dst, _ := encodeDest(ip + ":443")
			req, done := context.WithTimeout(sub, budget)
			defer done()
			c, _, err := p.dial(req, "client", 1, dst)
			if err != nil {
				return
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(budget))
			_, _ = c.Write([]byte{1})
			b, _ := recv(c, 1)
			got = string(b)
		})
		if !tried || got != want {
			t.Fatalf("gateway want %q got %q: %v", want, got, e)
		}
	}
	probe(first, "192.0.2.5", "A")
	probe(second, "192.0.2.5", "B")
	probe(first, "10.10.10.10", "")
	blocked := readProtocolNode(t, first)
	blocked["private_key"], _ = protocolKey(t)
	probe(blocked, "192.0.2.5", "")
	wait := func(active bool) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			r, e := g.handle(gatewayRequest{Action: "status"}, core)
			if e == nil && r["active"] == active {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("wanted active=%t", active)
	}
	if hasGuestPaths() {
		guestRoute(t, 1)
		defer guestRoute(t, 0)
	} else {
		sample.Store(1)
	}
	wait(false)
	if hasGuestPaths() {
		guestRoute(t, 0)
	} else {
		sample.Store(0)
	}
	wait(true)
	probe(second, "192.0.2.5", "B")
	g.stop()
	revoke := g.config.Peers[0]
	if _, e := g.handle(gatewayRequest{Action: "revoke", IP: revoke.IP, Public: revoke.Public, Confirm: true}, core); e != nil {
		t.Fatal(e)
	}
	if _, e := g.handle(start, core); e != nil {
		t.Fatal(e)
	}
	probe(first, "192.0.2.5", "")
	probe(second, "192.0.2.5", "B")
	if core.current() != parent {
		t.Fatal("gateway restarted parent")
	}
	core.stop(false)
	wait(false)
	g.stop()
	listener, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if e != nil {
		t.Fatal("UDP port leaked")
	}
	listener.Close()
	if _, e = g.handle(gatewayRequest{Action: "forget", Confirm: true}, core); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(g.path); !os.IsNotExist(e) {
		t.Fatal("gateway file not cleared")
	}
	t.Log("two independently paired clients; unknown & revoked keys, private destinations denied; same network recovery; UDP port released")
}

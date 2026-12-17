//go:build !infin_router

package main

import (
	"bytes"
	"context"

	"crypto/rand"

	"encoding/binary"
	"encoding/json"

	"fmt"
	"io"
	"math"

	"net"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestQUICPenaltyBoundaries(t *testing.T) {
	e := scoreFixture()
	for _, network := range []string{"tcp", "udp"} {
		e.record(network, "", "A", 100*time.Millisecond, true)
		e.record(network, "", "B", 115*time.Millisecond, true)
	}
	now := time.Now()
	s := quicCounters{Name: "A", ID: 1, Sent: 40, Lost: 3, Received: 17, MinUs: 400, RTTUs: 600, JitterUs: 30, Active: true}
	if !e.observeQUIC(s, now) || e.quic["A"].penalty(now) != 0 {
		t.Fatal("insufficient sample counted")
	}
	if _, ok := e.quic["A"].report(now)["lossRatio"]; ok {
		t.Fatal("short session shows loss rate")
	}
	s.Sent = 300
	if !e.observeQUIC(s, now) {
		t.Fatal("did not collect")
	}
	for _, network := range []string{"tcp", "udp"} {
		if score := e.score(network, "A", now); math.Abs(score-150) > 1 {
			t.Fatal(network, score)
		}
		if !e.metric(network, "A").LossAt.IsZero() {
			t.Fatal("leaked into TCP")
		}
		if e.order(network, "qa.example.net")[0] != "B" {
			t.Fatal("loss didn't affect rank")
		}
	}
	s.Lost = 1 // late acknowledgements may take back an earlier loss
	if !e.observeQUIC(s, now.Add(time.Second)) || e.quic["A"].lost != 1 {
		t.Fatal("loss reversal")
	}
	if e.observeQUIC(s, now.Add(time.Minute)) || e.quic["A"].valid(now.Add(quicHorizon)) {
		t.Fatal("idle stats refreshed")
	}
	s.ID = 2
	s.Sent = 90
	s.Received = 78
	s.Lost = 0
	if !e.observeQUIC(s, now.Add(quicHorizon)) || e.quic["A"].sent != 90 || e.quic["A"].lost != 0 {
		t.Fatal("reconnect")
	}
	s.ID = 1
	if e.observeQUIC(s, now.Add(quicHorizon)) {
		t.Fatal("stale reply")
	}
	s.ID = 2
	s.Lost = 999
	if e.observeQUIC(s, now.Add(quicHorizon)) {
		t.Fatal("impossible ratio")
	}
	e.invalidateNetwork()
	s.Lost = 5
	if len(e.quic) != 0 || e.observeQUIC(s, e.networkChanged.Add(-time.Nanosecond)) {
		t.Fatal("previous generation accepted")
	}
	n := e.networkChanged
	if !e.observeQUIC(s, n) || e.quic["A"].valid(n) {
		t.Fatal("carried old sample")
	}
	s.Sent += 70
	s.Lost++
	if !e.observeQUIC(s, n.Add(time.Second)) || e.quic["A"].sent != 70 || e.quic["A"].lost != 1 {
		t.Fatal("bad new-network delta")
	}
	for i := 1; i <= 500; i++ {
		s.Sent += 100
		s.Lost++
		e.observeQUIC(s, n.Add(time.Duration(i)*quicInterval))
	}
	if n := len(e.quic["A"].marks); n > 32 || n == 0 {
		t.Fatal("unbounded", n)
	}
}

// A fixed, loopback-only link between two instances launched by this test.
// Omit a small fraction of test datagrams after TLS setup to exercise real
// ACK processing. Each test has its own peer, packet counters, and relay.
func impairedQUICLink(t *testing.T, port int) (int, *atomic.Int64, *atomic.Bool) {
	server := net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
	sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: server.IP})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sock.Close() })
	if err := sock.SetReadBuffer(4 << 20); err != nil {
		t.Fatal(err)
	}
	if err := sock.SetWriteBuffer(4 << 20); err != nil {
		t.Fatal(err)
	}
	var lost atomic.Int64
	var impair atomic.Bool
	go func() {
		var origin *net.UDPAddr
		buffer := make([]byte, 65535)
		i := 0
		for {
			n, peer, err := sock.ReadFromUDP(buffer)
			if err != nil {
				return
			}
			if !peer.IP.IsLoopback() {
				continue
			}
			if peer.Port == port {
				if origin != nil {
					sock.WriteToUDP(buffer[:n], origin)
				}
				continue
			}
			if origin == nil {
				origin = peer
			}
			if origin.Port != peer.Port {
				continue
			}
			if impair.Load() && n > 600 {
				i++
				if i%31 == 0 {
					lost.Add(1)
					continue
				}
			}
			sock.WriteToUDP(buffer[:n], &server)
		}
	}()
	return sock.LocalAddr().(*net.UDPAddr).Port, &lost, &impair
}

func TestQUICLocalTelemetry(t *testing.T) {
	core := os.Getenv("INFIN_TEST_EXTENDED")
	stock := os.Getenv("INFIN_TEST_CORE")
	if core == "" || stock == "" {
		t.Skip("set both core fixtures for real QUIC sessions")
	}
	for _, kind := range []string{"hysteria2", "tuic"} {
		t.Run(kind, func(t *testing.T) { testQUICLocalTelemetry(t, kind, stock, core) })
	}
}
func testQUICLocalTelemetry(t *testing.T, kind, stock, core string) {
	ctx, stop := context.WithTimeout(t.Context(), 40*time.Second)
	defer stop()
	echo := testProtocolEcho(t)
	ready := protocolPort(t)
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	servicePort := u.LocalAddr().(*net.UDPAddr).Port
	u.Close()
	port, lost, impair := impairedQUICLink(t, servicePort)
	pemCert, key, _, _ := localProxyIdentity(t)
	secret := randomToken()
	user := map[string]any{"name": "test", "password": secret}
	node := map[string]any{
		"tag": "fixture", "type": kind, "server": "127.0.0.1", "server_port": port, "password": secret,
		"tls": map[string]any{"enabled": true, "server_name": "loopback.invalid", "certificate": pemCert, "alpn": []string{"h3"}},
	}
	if kind == "tuic" {
		id := "9a95ce57-e097-4c18-9e55-11e04affbe07"
		node["uuid"] = id
		user["uuid"] = id
	}
	peer := map[string]any{"type": kind, "tag": "relay", "listen": "127.0.0.1", "listen_port": servicePort,
		"users": []any{user}, "tls": map[string]any{"enabled": true, "alpn": []string{"h3"}, "certificate": pemCert, "key": key}}
	fixture := map[string]any{
		"log":       map[string]any{"level": "error"},
		"inbounds":  []any{peer, map[string]any{"type": "socks", "tag": "ready", "listen": "127.0.0.1", "listen_port": ready}},
		"outbounds": []any{map[string]any{"type": "direct", "tag": "echo"}},
		"route":     map[string]any{"rules": []any{map[string]any{"ip_cidr": []string{"127.0.0.1/32"}, "port": echo, "action": "route", "outbound": "echo"}, map[string]any{"action": "reject"}}, "final": "echo"},
	}
	encoded, _ := json.Marshal(fixture)
	cmd := exec.CommandContext(ctx, stock, "run", "-c", "stdin")
	setupChild(cmd)
	cmd.Stdin = bytes.NewReader(encoded)
	var logs bytes.Buffer
	cmd.Stdout = &logs
	cmd.Stderr = &logs
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		cmd.Wait()
		if t.Failed() {
			t.Log(logs.String())
		}
	}()
	for until := time.Now().Add(5 * time.Second); ; {
		client, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(ready), 300*time.Millisecond)
		if err == nil {
			client.Close()
			break
		}
		if time.Now().After(until) {
			t.Fatal("local peer unavailable")
		}
		time.Sleep(25 * time.Millisecond)
	}
	config := readProtocolNode(t, map[string]any{
		"inbounds":  []any{map[string]any{"type": "mixed", "tag": "mixed", "listen": "127.0.0.1", "listen_port": protocolPort(t)}},
		"outbounds": []any{map[string]any{"type": "selector", "tag": "smart-test", "outbounds": []string{"fixture"}}, node},
		"route":     map[string]any{"final": "smart-test"},
	})
	c := findCore(core)
	defer func() {
		if t.Failed() {
			t.Log(c.logLines())
		}
	}()
	defer c.stop(true)
	request := configRequest{Config: config, Plans: []GroupPlan{{Tag: "smart-test", Type: "smart", Outbounds: []string{"fixture"}}}}
	if err = c.apply(ctx, request, true); err != nil {
		t.Fatal(err)
	}
	p := c.current()
	if p == nil || len(p.pool.quicUsers) != 1 {
		t.Fatal("QUIC collector not attached")
	}
	initial, err := p.readQUIC(ctx)
	if err != nil || len(initial) > 0 {
		t.Fatal("inactive session fabricated stats", err, initial)
	}
	dst, _ := encodeDest(fmt.Sprintf("127.0.0.1:%d", echo))
	conn, _, err := p.pool.dial(ctx, "fixture", 1, dst)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(22 * time.Second))
	round := func(payload []byte) {
		go func() { _, _ = io.Copy(conn, bytes.NewReader(payload)) }()
		reply := make([]byte, len(payload))
		if _, err := io.ReadFull(conn, reply); err != nil || !bytes.Equal(payload, reply) {
			t.Fatal("stream echo", err)
		}
	}
	round([]byte("warmup"))
	packet := make([]byte, 600*1024)
	rand.Read(packet)
	impair.Store(true)
	for start := 0; start < len(packet); start += 24 * 1024 {
		round(packet[start : start+24*1024])
	}
	impair.Store(false)
	if lost.Load() == 0 {
		t.Fatal("fixture did not omit a packet")
	}
	// Preserve UDP-over-QUIC too, including the controller's SOCKS envelope.
	ctrl, b, err := p.pool.dial(ctx, "fixture", 3, []byte{1, 0, 0, 0, 0, 0, 0})
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close()
	sock, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(b[len(b)-2:]))})
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	sock.SetDeadline(time.Now().Add(5 * time.Second))
	sock.Write(append(append([]byte{0, 0, 0}, dst...), "quic-udp-echo"...))
	buf := make([]byte, 1024)
	if n, err := sock.Read(buf); err != nil || !bytes.HasSuffix(buf[:n], []byte("quic-udp-echo")) {
		t.Fatal("datagram echo", err)
	}
	var got []quicCounters
	for until := time.Now().Add(19 * time.Second); ; {
		got, err = p.readQUIC(ctx)
		if err != nil || len(got) != 1 {
			t.Fatal("stats", err, got)
		}
		q := got[0]
		if q.Name != "fixture" || q.ID == 0 || q.Sent < 64 || q.Received == 0 || !q.Active {
			t.Fatal(q)
		}
		e := p.pool.engines[0]
		e.mu.Lock()
		quality := e.quic["fixture"]
		observed := quality.penalty(time.Now()) > 0
		e.mu.Unlock()
		if q.Lost > 0 && q.RTTUs > 0 && observed {
			t.Logf("TCP 600 KiB exact echo + UDP, omitted %d datagrams, counted %d/%d packets lost, RTT %d us", lost.Load(), q.Lost, q.Sent, q.RTTUs)
			break
		}
		if time.Now().After(until) {
			t.Fatal("no loss evidence in Smart", q, lost.Load(), e.snapshot())
		}
		time.Sleep(120 * time.Millisecond)
	}
}

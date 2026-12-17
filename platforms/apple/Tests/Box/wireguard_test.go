package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sbjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
)

// Keep policy preprocessing, the real outbound manager and DNS detours,
// replacing only the platform-owned TUN and the public bootstrap resolver.
func appleWireBox(t *testing.T, node map[string]any, mode string) *box.Box {
	t.Helper()
	data := sample(mode, []int{9911}, false)
	arr(data["outbounds"])[0] = node
	raw := jsonText(data)
	output, pool, err := prepare(raw, mode, "")
	if err != nil {
		t.Fatal("endpoint preparation")
	}
	if pool != nil {
		t.Cleanup(pool.cancel)
	}
	instance := startLoopbackBox(t, output)
	measurements := bindMeasures(fixtureSession, raw, instance.Outbound(), pool)
	if measurements == nil || len(measurements.edges) != 1 || measurements.edges[0].tcpOnly {
		t.Fatal("live endpoint binding")
	}
	t.Cleanup(measurements.close)
	if _, err := measurements.edges[0].dial(t.Context(), "tcp", "127.0.0.1:80"); err != badPlan {
		t.Fatal("arbitrary measurement target accepted")
	}
	return instance
}

func startLoopbackBox(t *testing.T, output string) *box.Box {
	t.Helper()
	var config map[string]any
	if json.Unmarshal([]byte(output), &config) != nil {
		t.Fatal("configured node")
	}
	var local []any
	for _, in := range arr(config["inbounds"]) {
		if asMap(in)["type"] == "tun" {
			continue
		}
		if asMap(in)["listen"] != "127.0.0.1" {
			t.Fatal("non-loopback test listener")
		}
		local = append(local, in)
	}
	config["inbounds"] = local
	arr(asMap(config["dns"])["servers"])[0] = map[string]any{"type": "hosts", "tag": "bootstrap"}
	ctx := include.Context(t.Context())
	opts, err := sbjson.UnmarshalExtendedContext[option.Options](ctx, []byte(jsonText(config)))
	if err != nil {
		t.Fatal("core rejected endpoint options")
	}
	instance, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		t.Fatal("create embedded client", err)
	}
	if err = instance.Start(); err != nil {
		t.Fatal("start embedded client", err)
	}
	t.Cleanup(func() { instance.Close() })
	return instance
}

func TestEmbeddedWireRuntime(t *testing.T) {
	n := appleWireFixture(t, "edge-0")
	client := appleWireBox(t, n, "manual")
	if client.Outbound().Default().Tag() != "edge-0" {
		t.Fatal("wrong selected node")
	}
	req, ok := parseMeasure(jsonText(measureRequest{Action: "delay", Node: n}))
	if !ok {
		t.Fatal("probe normalization")
	}
	dial, stop, err := openMeasurementBox(t.Context(), req.Node)
	if err != nil {
		t.Fatal("offline measurement startup")
	}
	defer stop()
	if _, err = dial(t.Context(), "udp", "10.90.1.1:123"); err != badPlan {
		t.Fatal("measurement restriction")
	}
}

func appleWireEcho(t *testing.T) int {
	t.Helper()
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	port := l.Addr().(*net.TCPAddr).Port
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { u.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { defer c.Close(); c.SetDeadline(time.Now().Add(8 * time.Second)); io.Copy(c, c) }(c)
		}
	}()
	go func() {
		b := make([]byte, 2048)
		for {
			n, peer, err := u.ReadFrom(b)
			if err != nil {
				return
			}
			u.WriteTo(b[:n], peer)
		}
	}()
	return port
}

// The optional peer is the enhanced core, bound to IPv4 loopback only.
// Test keys live in memory and are passed over an anonymous stdin pipe.
// Neither process creates an OS interface or changes system DNS or routes.
func TestEmbeddedWireLoopback(t *testing.T) {
	core := os.Getenv("SING_BOX_EXTENDED_TEST")
	if core == "" {
		t.Skip("SING_BOX_EXTENDED_TEST required for the encrypted loopback peer")
	}
	echo := appleWireEcho(t)
	l, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := l.LocalAddr().(*net.UDPAddr).Port
	l.Close()
	clientSK, clientPK := appleWirePair(t)
	serverSK, serverPK := appleWirePair(t)
	peer := map[string]any{
		"log":       map[string]any{"disabled": true},
		"dns":       map[string]any{"servers": []any{map[string]any{"tag": "local", "type": "hosts", "predefined": map[string]string{"apple-wire.invalid": "10.90.1.1"}}}, "final": "local"},
		"outbounds": []any{map[string]any{"tag": "reply", "type": "direct"}},
		"endpoints": []any{map[string]any{
			"type": "wireguard", "tag": "peer", "address": []string{"10.90.1.1/32"}, "private_key": serverSK,
			"infin_bind": "127.0.0.1/32", "listen_port": port,
			"peers": []any{map[string]any{"public_key": clientPK, "allowed_ips": []string{"10.90.1.2/32"}}},
		}},
		"route": map[string]any{"final": "reply", "rules": []any{
			map[string]any{"port": 53, "action": "hijack-dns"},
			map[string]any{"port": echo, "action": "route", "outbound": "reply"},
			map[string]any{"action": "reject"},
		}},
	}
	ctx, stop := context.WithTimeout(t.Context(), 24*time.Second)
	t.Cleanup(stop)
	cmd := exec.CommandContext(ctx, core, "run", "-c", "stdin")
	cmd.Stdin = bytes.NewBufferString(jsonText(peer))
	if err := cmd.Start(); err != nil {
		t.Fatal("WG peer did not start")
	}
	t.Cleanup(func() { stop(); cmd.Wait() })
	for deadline := time.Now().Add(4 * time.Second); ; {
		sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		if err != nil {
			break
		}
		sock.Close()
		if time.Now().After(deadline) {
			t.Fatal("loopback-only peer did not bind")
		}
		time.Sleep(50 * time.Millisecond)
	}
	client := map[string]any{
		"type": "wireguard", "tag": "edge-0", "address": []string{"10.90.1.2/32"}, "private_key": clientSK,
		"infin_dns": "10.90.1.1",
		"peers":     []any{map[string]any{"address": "127.0.0.1", "port": port, "public_key": serverPK, "allowed_ips": []string{"10.90.1.1/32"}}},
	}
	b := appleWireBox(t, client, "smart")
	for _, row := range []struct{ tag, network, host string }{
		{"edge-0", "tcp", "10.90.1.1"}, {"edge-0", "udp", "10.90.1.1"}, {"edge-0", "tcp", "apple-wire.invalid"},
		{"PROXY", "tcp", "10.90.1.1"}, {"PROXY", "udp", "10.90.1.1"},
	} {
		out, ok := b.Outbound().Outbound(row.tag)
		if !ok {
			t.Fatal("missing selected edge")
		}
		sub, cancel := context.WithTimeout(ctx, 6*time.Second)
		c, err := out.DialContext(sub, row.network, M.ParseSocksaddr(net.JoinHostPort(row.host, strconv.Itoa(echo))))
		if err != nil {
			cancel()
			t.Fatalf("%s %s %s dial failed", row.tag, row.network, row.host)
		}
		c.SetDeadline(time.Now().Add(4 * time.Second))
		payload := []byte("infin-fixture-" + row.network)
		_, err = c.Write(payload)
		// A SOCKS datagram also carries a destination header.
		reply := make([]byte, 2048)
		var size int
		if err == nil {
			size, err = io.ReadAtLeast(c, reply, len(payload))
		}
		c.Close()
		cancel()
		if err != nil || !bytes.Equal(reply[:size], payload) {
			t.Fatalf("%s %s %s echo failed (size %d, %v)", row.tag, row.network, row.host, size, err)
		}
		t.Log(row.tag, row.network, row.host, "echo passed")
	}
}

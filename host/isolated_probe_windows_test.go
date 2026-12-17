//go:build windows && !infin_router

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// Local Hysteria2 and VMess WS/TLS inbounds terminate at an offline fixture
// instead of an internet route. All keys and tokens live only during this test.
func codecProbeRelays(t *testing.T, c *console, fixture int) []any {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(11), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), DNSNames: []string{"node.invalid"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, e := x509.CreateCertificate(rand.Reader, cert, cert, key.Public(), key)
	if e != nil {
		t.Fatal(e)
	}
	priv, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		t.Fatal(e)
	}
	serverTLS := result{"enabled": true, "certificate": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), "key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv}))}
	clientTLS := result{"enabled": true, "insecure": true, "server_name": "node.invalid"}
	ws := result{"type": "ws", "path": "/probe"}
	const id = "88888888-2222-4444-bbbb-1234567890ab"
	tcp, e := localListener(0)
	if e != nil {
		t.Fatal(e)
	}
	port := tcp.Addr().(*net.TCPAddr).Port
	addr := tcp.Addr().String()
	udp, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		tcp.Close()
		t.Fatal(e)
	}
	hy := udp.LocalAddr().(*net.UDPAddr).Port
	alternate, e := net.ListenPacket("udp4", "127.0.0.1:0")
	udp.Close()
	tcp.Close()
	if e != nil {
		t.Fatal(e)
	}
	hy2 := alternate.LocalAddr().(*net.UDPAddr).Port
	alternate.Close()
	password := randomToken()
	config := result{"inbounds": []any{
		result{"type": "vmess", "tag": "v", "listen": "127.0.0.1", "listen_port": port, "users": []any{result{"uuid": id}}, "transport": ws, "tls": serverTLS},
		result{"type": "hysteria2", "tag": "h", "listen": "127.0.0.1", "listen_port": hy, "users": []any{result{"password": password}}, "tls": serverTLS},
		result{"type": "hysteria2", "tag": "hop", "listen": "127.0.0.1", "listen_port": hy2, "users": []any{result{"password": password}}, "tls": serverTLS},
	}, "outbounds": []any{probeFixtureNode("fixture", fixture)}}
	data, e := json.Marshal(config)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	cmd := exec.CommandContext(ctx, c.core, "run", "-c", "stdin")
	setupChild(cmd)
	cmd.Stdin = bytes.NewReader(data)
	if e = cmd.Start(); e != nil {
		cancel()
		t.Fatal(e)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for i := 0; i < 130; i++ {
		select {
		case <-done:
			t.Fatal("fixture stopped")
		default:
		}
		test, err := net.DialTimeout("tcp4", addr, time.Millisecond*100)
		if err == nil {
			test.Close()
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	// Both server_port and server_ports are produced by the mixed subscription decoder.
	hop := strconv.Itoa(hy)
	second := strconv.Itoa(hy2)
	return []any{
		result{"type": "hysteria2", "tag": "测速 / 🇭🇰📊", "server": "127.0.0.1", "server_port": hy, "server_ports": []string{hop + ":" + hop, second + ":" + second}, "tls": clientTLS, "password": password},
		result{"type": "vmess", "tag": "WS", "server": "127.0.0.1", "server_port": port, "uuid": id, "transport": ws, "tls": clientTLS, "security": "auto", "alter_id": 0},
		result{"type": "vmess", "tag": "CDN·WS", "server": "127.0.0.1", "server_port": port, "uuid": id, "transport": result{"type": "ws", "path": "/probe", "headers": result{"Host": "node.invalid"}}, "tls": clientTLS, "security": "auto", "alter_id": 0},
	}
}

func TestIsolatedProbeWindows(t *testing.T) {
	s, path := newNativeTest(t)
	s.core = probeTestCore(t)
	port, roots, hits := probeFixture(t)
	nodes := codecProbeRelays(t, s.core, port)
	names := []string{"CDN·WS", "测速 / 🇭🇰📊", "WS"}
	out := append([]any{result{"tag": "PROXY", "type": "selector", "outbounds": names}}, nodes...)
	out = append(out, probeFixtureNode("disabled", 1))
	cfg := result{"outbounds": out, "inbounds": []any{result{"type": "tun"}, result{"type": "mixed", "listen": "0.0.0.0", "set_system_proxy": true}}, "route": result{"final": "PROXY"}}
	doc := result{"record": result{"runtime": result{"config": cfg, "plans": []any{}, "probe": true}, "model": result{"profiles": []any{result{"enabled": true, "nodes": nodes}}}, "mode": 0, "system": true}}
	blob, e := json.Marshal(doc)
	if e != nil {
		t.Fatal(e)
	}
	s.expect(t, 200, "POST", nativeStatePath, string(blob))
	snapshot, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	s.desktop = false
	s.expect(t, 400, "POST", probePath, `{"kind":"delay","names":["WS"]}`)
	s.desktop = true
	s.expect(t, 400, "POST", probePath, `{"kind":"delay","names":["disabled"]}`)
	for _, name := range []string{"PROXY", "disabled", "DIRECT", "unknown"} {
		if _, err := s.probeInputs(probeRequest{Kind: "delay", Names: []string{name}}); err == nil {
			t.Fatalf("accepted: %q", name)
		}
	}
	inputs, e := s.probeInputs(probeRequest{Kind: "delay", Names: names})
	if e != nil {
		t.Fatal(e)
	}
	e = s.core.isolatedProbe(context.Background(), inputs, func(ctx context.Context, p *pool) {
		if len(p.users) != 3 || len(p.engines) != 0 || s.core.current() != nil {
			t.Fatal("probe state")
		}
		p.testCheck = func(ctx context.Context, tag string) bool { return p.probe204(ctx, tag, roots) }
		results := p.probeBatch(ctx, "delay", names)
		for i, row := range results {
			if row["name"] != names[i] || row["delay"] == nil || row["error"] != nil {
				t.Fatalf("codec %d: %v", i, row)
			}
		}
		metrics, err := p.bandwidthTLS(ctx, names[1], roots)
		if err != nil || metrics["bytes"] != int64(4194304) {
			t.Fatalf("hy2 bandwidth: %v %v", metrics, err)
		}
		t.Log("DPAPI, Hysteria2 multiport and VMess WS/TLS", results, metrics["bytes"])
	})
	if e != nil {
		t.Fatal(e)
	}
	if hits.Load() != 4 {
		t.Fatalf("unexpected request count %d", hits.Load())
	}
	if b, e := os.ReadFile(path); e != nil || !bytes.Equal(b, snapshot) || s.core.current() != nil || len(s.core.logLines()) != 0 {
		t.Fatal("probe changed the user profile or main process")
	}
}

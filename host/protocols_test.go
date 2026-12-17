//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

func testProtocolEcho(t *testing.T) int {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: l.Addr().(*net.TCPAddr).Port})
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
			go func() { defer c.Close(); c.SetDeadline(time.Now().Add(30 * time.Second)); _, _ = io.Copy(c, c) }()
		}
	}()
	go func() {
		b := make([]byte, 2048)
		for {
			n, a, err := u.ReadFrom(b)
			if err != nil {
				return
			}
			u.WriteTo(b[:n], a)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}
func protocolPort(t *testing.T) int {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
func protocolKey(t *testing.T) (string, string) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
}
func readProtocolNode(t *testing.T, n map[string]any) map[string]any {
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var res map[string]any
	if err := d.Decode(&res); err != nil {
		t.Fatal(err)
	}
	return res
}
func TestProtocolGuard(t *testing.T) {
	sk, _ := protocolKey(t)
	_, pk := protocolKey(t)
	n := readProtocolNode(t, map[string]any{"type": "wireguard", "tag": "WG", "address": []string{"10.90.1.2/32"}, "private_key": sk, "peers": []any{map[string]any{"address": "127.0.0.1", "port": 7100, "public_key": pk, "allowed_ips": []string{"10.90.1.1/32"}}}})
	if !probeNode(n) {
		t.Fatal("app tunnel")
	}
	for k, v := range map[string]any{"system": true, "listen_port": json.Number("9100"), "name": "system0", "private_key_path": "fixture", "detour": "X"} {
		n[k] = v
		if probeNode(n) {
			t.Fatal("unsafe endpoint", k)
		}
		delete(n, k)
	}
}
func TestProtocolLoopback(t *testing.T) {
	peer, ssh, corePath := os.Getenv("INFIN_TEST_PEER"), os.Getenv("INFIN_TEST_SSH"), os.Getenv("INFIN_TEST_EXTENDED")
	if peer == "" || ssh == "" || corePath == "" {
		t.Skip("requires loopback-only fixture builds")
	}
	c := findCore(corePath)
	defer c.stop(true)
	echo := testProtocolEcho(t)
	snell4, snell6, anyTLS := protocolPort(t), protocolPort(t), protocolPort(t)
	wg, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	wgPort := wg.LocalAddr().(*net.UDPAddr).Port
	wg.Close()
	sk, pub := protocolKey(t)
	sk2, pub2 := protocolKey(t)
	secret := randomToken()[:24]
	certificate, _ := localTestCertificate(t)
	cert := certificate.Certificates[0]
	pkcs, _ := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	key := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs}))
	pemCert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}))
	server := map[string]any{
		"log": map[string]any{"disabled": true},
		"inbounds": []any{
			map[string]any{"type": "snell", "version": 5, "tag": "sn5", "listen": "127.0.0.1", "listen_port": snell4, "psk": secret},
			map[string]any{"type": "snell", "version": 6, "tag": "sn6", "listen": "127.0.0.1", "listen_port": snell6, "psk": secret},
			map[string]any{"type": "anytls", "tag": "any", "listen": "127.0.0.1", "listen_port": anyTLS, "users": []any{map[string]any{"name": "client", "password": secret}}, "tls": map[string]any{"enabled": true, "certificate": pemCert, "key": key}},
		},
		"outbounds": []any{map[string]any{"type": "direct", "tag": "echo"}},
		"endpoints": []any{map[string]any{"type": "wireguard", "tag": "wg", "address": []string{"10.90.1.1/32"}, "private_key": sk, "listen_port": wgPort, "infin_bind": "127.0.0.1/32", "peers": []any{map[string]any{"public_key": pub2, "allowed_ips": []string{"10.90.1.2/32"}}}}},
		"route":     map[string]any{"rules": []any{map[string]any{"port": echo, "action": "route", "outbound": "echo"}, map[string]any{"action": "reject"}}, "final": "echo"},
	}
	// Use the enhanced gateway's exact address binding. The third-party
	// Snell test peer doesn't support this extension. Keep it separate.
	wgOnly := map[string]any{"log": server["log"], "outbounds": server["outbounds"], "endpoints": server["endpoints"], "route": server["route"]}
	delete(server, "endpoints")
	wgBytes, _ := json.Marshal(wgOnly)
	b, _ := json.Marshal(server)
	ctx, cancel := context.WithTimeout(t.Context(), 62*time.Second)
	defer cancel()
	gateway := exec.CommandContext(ctx, corePath, "run", "-c", "stdin")
	gateway.Stdin = bytes.NewReader(wgBytes)
	setupChild(gateway)
	if err := gateway.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); gateway.Wait() }()
	cmd := exec.CommandContext(ctx, peer, "run", "-c", "stdin")
	cmd.Stdin = bytes.NewReader(b)
	setupChild(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	for deadline := time.Now().Add(4 * time.Second); ; {
		s, e := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(snell4), time.Second)
		if e == nil {
			s.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture not ready")
		}
		time.Sleep(25 * time.Millisecond)
	}
	sh := exec.CommandContext(ctx, ssh)
	out, _ := sh.StdoutPipe()
	in, _ := sh.StdinPipe()
	setupChild(sh)
	if err := sh.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); sh.Wait() }()
	var sshNode map[string]any
	d := json.NewDecoder(out)
	d.UseNumber()
	if err := d.Decode(&sshNode); err != nil {
		t.Fatal(err)
	}
	nodes := []map[string]any{
		{"tag": "Snell4", "type": "snell", "version": 4, "server": "127.0.0.1", "server_port": snell4, "psk": secret},
		{"tag": "Snell6", "type": "snell", "version": 6, "server": "127.0.0.1", "server_port": snell6, "psk": secret},
		{"tag": "AnyTLS", "type": "anytls", "server": "127.0.0.1", "server_port": anyTLS, "password": secret, "tls": map[string]any{"enabled": true, "insecure": true, "server_name": "localhost"}},
		{"tag": "WG", "type": "wireguard", "address": []string{"10.90.1.2/32"}, "private_key": sk2, "peers": []any{map[string]any{"address": "127.0.0.1", "port": wgPort, "public_key": pub, "allowed_ips": []string{"10.90.1.1/32"}}}},
		sshNode,
	}
	for _, node := range nodes {
		tag := node["tag"].(string)
		t.Run(tag, func(t *testing.T) {
			n := readProtocolNode(t, node)
			if !probeNode(n) {
				t.Fatal("node not accepted")
			}
			host := "127.0.0.1"
			if tag == "WG" {
				host = "10.90.1.1"
			}
			dst, _ := encodeDest(fmt.Sprintf("%s:%d", host, echo))
			err := c.isolatedProbe(ctx, []any{n}, func(sub context.Context, p *pool) {
				client, _, err := p.dial(sub, tag, 1, dst)
				if err != nil {
					t.Fatal("TCP setup", err)
				}
				defer client.Close()
				client.SetDeadline(time.Now().Add(6 * time.Second))
				if _, err := client.Write([]byte("echo")); err != nil {
					t.Fatal(err)
				}
				if data, err := recv(client, 4); err != nil || string(data) != "echo" {
					t.Fatal("TCP reply", err)
				}
				if tag == "SSH" {
					if !p.noUDP[tag] {
						t.Fatal("SSH must not report UDP")
					}
					t.Log("host key verified, TCP echo, UDP disabled")
					return
				}
				ctrl, b, err := p.dial(sub, tag, 3, []byte{1, 0, 0, 0, 0, 0, 0})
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
				sock.Write(append(append([]byte{0, 0, 0}, dst...), "udp-echo"...))
				buf := make([]byte, 2048)
				if nr, err := sock.Read(buf); err != nil || !bytes.HasSuffix(buf[:nr], []byte("udp-echo")) {
					t.Fatal("UDP response", err)
				}
				t.Log("TCP and UDP echo")
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

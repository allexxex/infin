//go:build !infin_router

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func localProxyIdentity(t *testing.T) (cert, key, leafHash, spki string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(81), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"loopback.invalid"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	pkcs, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	key = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs}))
	cert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	pub, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	raw, digest := sha256.Sum256(der), sha256.Sum256(pub)
	return cert, key, hex.EncodeToString(raw[:]), base64.StdEncoding.EncodeToString(digest[:])
}

// Exercise the same isolated, local SOCKS dispatch path used by node tests.
// The test peer only forwards to our loopback echo port and rejects the rest.
func TestStandardPeers(t *testing.T) {
	core, peer := os.Getenv("INFIN_TEST_EXTENDED"), os.Getenv("INFIN_TEST_CORE")
	if core == "" || peer == "" {
		t.Skip("set INFIN_TEST_EXTENDED and INFIN_TEST_CORE")
	}
	type M = map[string]any
	c := findCore(core)
	defer c.stop(true)
	echo := testProtocolEcho(t)
	dst, _ := encodeDest(fmt.Sprintf("127.0.0.1:%d", echo))
	cert, key, pin, spki := localProxyIdentity(t)
	const uuid = "d540f9da-c395-47ea-bbb4-3724eeaa4827"
	secret := randomToken()
	var nodes, servers []any
	ports := map[int]bool{}
	reserve := func() int {
		for {
			p := protocolPort(t)
			if !ports[p] {
				ports[p] = true
				return p
			}
		}
	}
	ready := reserve()
	servers = append(servers, M{"type": "socks", "tag": "ready", "listen": "127.0.0.1", "listen_port": ready})
	add := func(tag, kind string, secure bool, transport M) M {
		port := reserve()
		server := M{"type": kind, "tag": "peer-" + tag, "listen": "127.0.0.1", "listen_port": port}
		client := M{"type": kind, "tag": tag, "server": "127.0.0.1", "server_port": port}
		if secure {
			server["tls"] = M{"enabled": true, "certificate": cert, "key": key}
			client["tls"] = M{"enabled": true, "server_name": "loopback.invalid", "infin_cert_sha256": pin}
		}
		if transport != nil {
			server["transport"] = transport
			client["transport"] = transport
		}
		switch kind {
		case "socks", "http":
			server["users"] = []any{M{"username": "sample", "password": secret}}
			client["username"] = "sample"
			client["password"] = secret
			if kind == "socks" {
				client["version"] = "5"
			}
		case "vmess", "vless":
			server["users"] = []any{M{"name": "sample", "uuid": uuid}}
			client["uuid"] = uuid
			if kind == "vmess" {
				client["security"] = "auto"
				client["alter_id"] = 0
			}
		case "trojan", "hysteria2":
			server["users"] = []any{M{"name": "sample", "password": secret}}
			client["password"] = secret
		case "shadowsocks":
			method := "aes-256-gcm"
			pass := secret
			if tag == "SS2022" {
				method = "2022-blake3-aes-128-gcm"
				pass = base64.StdEncoding.EncodeToString([]byte(secret[:16]))
			}
			client["method"] = method
			server["method"] = method
			client["password"] = pass
			server["password"] = pass
		}
		servers = append(servers, server)
		nodes = append(nodes, client)
		return client
	}
	add("SOCKS5", "socks", false, nil)
	add("HTTP", "http", false, nil)
	https := add("HTTPS", "http", true, nil)
	add("SS", "shadowsocks", false, nil)
	add("SS2022", "shadowsocks", false, nil)
	add("VLESS", "vless", true, nil)
	vmess := add("VMess-WS", "vmess", true, M{"type": "ws", "path": "/test"})
	add("VLESS-WS", "vless", true, M{"type": "ws", "path": "/test2"})
	add("VMess-gRPC", "vmess", true, M{"type": "grpc", "service_name": "echo"})
	add("Trojan-WS", "trojan", true, M{"type": "ws", "path": "/ws"})
	add("Trojan", "trojan", true, nil)
	hy := add("HY2", "hysteria2", true, nil)
	allowed := M{"ip_cidr": []string{"127.0.0.1/32"}, "port": echo, "action": "route", "outbound": "echo"}
	fixture := M{"log": M{"disabled": true}, "inbounds": servers, "outbounds": []any{M{"type": "direct", "tag": "echo"}}, "route": M{"rules": []any{allowed, M{"action": "reject"}}, "final": "echo"}}
	bytesIn, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 105*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, peer, "run", "-c", "stdin")
	cmd.Stdin = bytes.NewReader(bytesIn)
	setupChild(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stop(); cmd.Wait() }()
	for until := time.Now().Add(8 * time.Second); ; {
		s, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(ready), 300*time.Millisecond)
		if err == nil {
			s.Close()
			break
		}
		if time.Now().After(until) {
			t.Fatal("loopback server did not start")
		}
		time.Sleep(25 * time.Millisecond)
	}
	check := func(t *testing.T, n M, valid bool) { t.Helper(); verifyPeerEcho(t, ctx, c, dst, n, valid) }
	for _, entry := range nodes {
		n := asMap(entry)
		t.Run(n["tag"].(string), func(t *testing.T) { check(t, n, true) })
	}
	for _, entry := range []struct {
		name     string
		node     M
		valid    bool
		settings M
	}{
		{"HTTPS-wrong", https, false, M{"infin_cert_sha256": strings.Repeat("f", 64)}},
		{"HTTPS-untrusted", https, false, M{"infin_verify_name": "loopback.invalid"}},
		{"WS-wrong", vmess, false, M{"infin_cert_sha256": strings.Repeat("f", 64)}},
		{"HY2-wrong", hy, false, M{"infin_cert_sha256": strings.Repeat("f", 64)}},
		{"WS-public-key", vmess, true, M{"certificate_public_key_sha256": []string{spki}}},
		{"WS-key-wrong", vmess, false, M{"certificate_public_key_sha256": []string{base64.StdEncoding.EncodeToString(make([]byte, 32))}}},
		{"WS-UTLS", vmess, true, M{"infin_cert_sha256": pin, "utls": M{"enabled": true, "fingerprint": "chrome"}}},
		{"WS-UTLS-wrong", vmess, false, M{"infin_cert_sha256": strings.Repeat("f", 64), "utls": M{"enabled": true, "fingerprint": "chrome"}}},
	} {
		t.Run(entry.name, func(t *testing.T) {
			client := readProtocolNode(t, entry.node)
			o := asMap(client["tls"])
			delete(o, "infin_cert_sha256")
			for k, v := range entry.settings {
				o[k] = v
			}
			check(t, client, entry.valid)
		})
	}
}

// A one-shot proxy stand-in proves that a name override does not change the
// wire SNI. It never dials a destination and accepts exactly one test token.
func TestProxyCertificateName(t *testing.T) {
	type M = map[string]any
	c, doc := traceCore(t, false)
	cert, key, _, _ := localProxyIdentity(t)
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		title, name string
		ok, utls    bool
	}{
		{"trusted-name", "loopback.invalid", true, false},
		{"wrong-name", "other.invalid", false, false},
		{"default-name", "", false, false},
		{"utls-trusted", "loopback.invalid", true, true},
		{"utls-wrong", "other.invalid", false, true},
	} {
		t.Run(test.title, func(t *testing.T) {
			listener, err := localListener(0)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			wire := make(chan string, 1)
			done := make(chan bool, 1)
			go func() {
				allowed := false
				defer func() { done <- allowed }()
				raw, err := listener.Accept()
				if err != nil {
					return
				}
				defer raw.Close()
				raw.SetDeadline(time.Now().Add(6 * time.Second))
				srv := tls.Server(raw, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}, GetConfigForClient: func(hi *tls.ClientHelloInfo) (*tls.Config, error) { wire <- hi.ServerName; return nil, nil }})
				if err := srv.Handshake(); err != nil {
					return
				}
				defer srv.Close()
				b := bufio.NewReader(io.LimitReader(srv, 8192))
				line, err := b.ReadString('\n')
				if err != nil || !strings.HasPrefix(line, "CONNECT demo.invalid:443 HTTP/") {
					return
				}
				allowed = true
				for {
					line, err := b.ReadString('\n')
					if err != nil {
						return
					}
					if line == "\r\n" {
						break
					}
				}
				if _, err := io.WriteString(srv, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
					return
				}
				v, err := b.ReadByte()
				if err == nil && v == 1 {
					srv.Write([]byte("M"))
				}
			}()
			input := doc("Smart A")
			options := M{"enabled": true, "server_name": "wire.invalid", "certificate": cert}
			if test.name != "" {
				options["infin_verify_name"] = test.name
			}
			if test.utls {
				options["utls"] = M{"enabled": true, "fingerprint": "chrome"}
			}
			input.Config["outbounds"] = []any{M{"tag": "demo", "type": "http", "server": "127.0.0.1", "server_port": listener.Addr().(*net.TCPAddr).Port, "tls": options}}
			input.Config["route"] = M{"final": "demo"}
			input.Plans = nil
			if err := c.apply(t.Context(), input, true); err != nil {
				t.Fatal(err)
			}
			defer c.stop(false)
			conn, err := traceClient(c.current(), "demo.invalid")
			if err == nil {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(7 * time.Second))
				conn.Write([]byte{1})
				b, e := recv(conn, 1)
				if (e == nil && string(b) == "M") != test.ok {
					t.Fatalf("tunnel accepted=%t, want %t (%v)", e == nil, test.ok, e)
				}
			} else if test.ok {
				t.Fatal(err)
			}
			select {
			case got := <-wire:
				if got != "wire.invalid" {
					t.Fatalf("SNI = %q", got)
				}
			case <-time.After(7 * time.Second):
				t.Fatal("no TLS hello")
			}
			select {
			case permitted := <-done:
				if permitted != test.ok {
					t.Fatalf("sent CONNECT = %t", permitted)
				}
			case <-time.After(7 * time.Second):
				t.Fatal("proxy blocked")
			}
		})
	}
}

func verifyPeerEcho(t *testing.T, ctx context.Context, c *console, dst []byte, n map[string]any, valid bool) {
	t.Helper()
	n = readProtocolNode(t, n)
	tag := n["tag"].(string)
	if !probeNode(n) {
		t.Fatal("probe validation rejected fixture")
	}
	attempted := false
	err := c.isolatedProbe(ctx, []any{n}, func(sub context.Context, p *pool) {
		attempted = true
		conn, _, err := p.dial(sub, tag, 1, dst)
		if err != nil {
			if !valid {
				return
			}
			t.Fatal("TCP setup", err)
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(6 * time.Second))
		payload := []byte("local-tcp-" + tag)
		if _, err = conn.Write(payload); err != nil {
			if !valid {
				return
			}
			t.Fatal("TCP send", err)
		}
		reply, err := recv(conn, len(payload))
		if !valid {
			if err == nil || len(reply) != 0 {
				t.Fatal("wrong fingerprint allowed a reply")
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatal("mismatch merely timed out")
			}
			return
		}
		if err != nil || !bytes.Equal(reply, payload) {
			t.Fatal("TCP echo", err)
		}
		if n["type"] == "http" && !canRelayHTTP(n) || n["network"] == "tcp" {
			if !p.noUDP[tag] {
				t.Fatal("unexpected UDP support")
			}
			return
		}
		if p.noUDP[tag] {
			t.Fatal("unexpected TCP-only peer")
		}
		ctrl, b, err := p.dial(sub, tag, 3, []byte{1, 0, 0, 0, 0, 0, 0})
		if err != nil {
			t.Fatal("UDP setup", err)
		}
		defer ctrl.Close()
		sock, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(b[len(b)-2:]))})
		if err != nil {
			t.Fatal(err)
		}
		defer sock.Close()
		sock.SetDeadline(time.Now().Add(6 * time.Second))
		frame := append(append([]byte{0, 0, 0}, dst...), "local-udp-"+tag...)
		if _, err := sock.Write(frame); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 2048)
		size, err := sock.Read(buf)
		if err != nil || !bytes.HasSuffix(buf[:size], []byte("local-udp-"+tag)) {
			t.Fatal("UDP echo", err)
		}
	})
	if err != nil || !attempted {
		t.Fatal("isolated client not ready", err)
	}
	if c.current() != nil {
		t.Fatal("started main service")
	}
}

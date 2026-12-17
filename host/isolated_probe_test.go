//go:build !infin_router

package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const probePath = "/api/probe"

func TestIsolatedProbeBoundary(t *testing.T) {
	s := newServer("127.0.0.1:22001", &console{})
	base := `{"kind":"delay","names":["HK/A"],"nodes":[{"type":"socks","tag":"HK/A","server":"127.0.0.1","server_port":1,"version":"5"}]}`
	r := s.request("POST", probePath, base)
	r.Header.Del("Authorization")
	if s.serve(r).Code != 401 {
		t.Fatal("missing authentication")
	}
	s.expect(t, 409, "POST", probePath, base)
	// Secure SOCKS5 is supported by the enhanced core. With no core present,
	// reaching 409 proves this request passed the independent input validator.
	secure := strings.Replace(base, "\"socks\"", "\"socks\",\"tls\":{\"enabled\":true,\"infin_verify_name\":\"loopback.invalid\"}", 1)
	s.expect(t, 409, "POST", probePath, secure)
	for _, invalid := range []string{strings.Replace(secure, "\"version\":\"5\"", "\"version\":\"4a\"", 1), strings.Replace(secure, "\"enabled\":true", "\"enabled\":false", 1), strings.Replace(secure, "\"version\":\"5\"", "\"version\":\"5\",\"network\":\"udp\"", 1)} {
		s.expect(t, 400, "POST", probePath, invalid)
	}
	s.expect(t, 400, "POST", probePath, `{"kind":"delay","names":["HK/A"]}`)
	s.expect(t, 400, "POST", probePath, `{"kind":"delay","names":["HK/A"],"nodes":null}`)
	for _, item := range [][2]string{
		{`"delay"`, `"arbitrary"`}, {`"delay"`, `"bandwidth","url":"https://not-used.invalid/"`},
		{`["HK/A"]`, `[]`}, {`["HK/A"]`, `["bad"]`}, {`["HK/A"]`, `["HK/A","HK/A"]`},
		{`"socks"`, `"direct"`}, {`"socks"`, `"selector"`}, {`"socks"`, `"urltest"`},
		{`"socks"`, `"tun"`}, {`"socks"`, `"socks","route":{}`},
		{`"socks"`, `"socks","tls":{"certificate_path":"secret"}`},
		{`"socks"`, `"http","tls":{"enabled":false,"infin_verify_name":"loopback.invalid"}`},
		{`"socks"`, `"http","tls":{"enabled":true,"insecure":true,"infin_verify_name":"loopback.invalid"}`},
		{`"socks"`, `"http","tls":{"enabled":true,"certificate_public_key_sha256":"abcd"}`},
		{`"socks"`, `"socks","domain_resolver":"x"`}, {`"socks"`, `"socks","detour":"x"`},
		{`"socks"`, `"socks","set_system_proxy":true`}, {`"socks"`, `"socks","bind_interface":"foo"`},
		{`"socks"`, `"socks","transport":{"type":"ws","path":"/a","command":"x"}`},
		{`"socks"`, `"socks","tls":{"utls":{"enabled":true,"other":true}}`},
		{`"socks"`, `"socks","plugin":"file"`}, {`"server_port":1`, `"server_port":0`},
	} {
		got := s.serve(s.request("POST", probePath, strings.Replace(base, item[0], item[1], 1)))
		if got.Code != 400 {
			t.Fatalf("%s returned %d", item[1], got.Code)
		}
	}
	for _, tc := range []struct {
		kind  string
		count int
	}{{"delay", 4}, {"delay", 5}, {"bandwidth", 1}, {"bandwidth", 2}} {
		var nodes []any
		req := probeRequest{Kind: tc.kind}
		for i := 0; i < tc.count; i++ {
			tag := fmt.Sprintf("Name/%d", i)
			nodes = append(nodes, result{"type": "socks", "tag": tag, "server": "127.0.0.1", "server_port": 1})
			req.Names = append(req.Names, tag)
		}
		req.Nodes, _ = json.Marshal(nodes)
		_, err := s.probeInputs(req)
		if (err == nil) != (tc.count == 1 || tc.count == 4) {
			t.Fatalf("limits %v: %v", tc, err)
		}
	}
	s.probeMu.Lock()
	s.expect(t, 429, "POST", probePath, base)
	s.probeMu.Unlock()
	for _, invalid := range []any{nil, []any{}, []any{"0:123"}, []any{"65536"}, []any{"1:100", "90:110"}, []any{"2:1"}, make([]any, 129)} {
		if probePorts(invalid) {
			t.Fatalf("invalid port list %v", invalid)
		}
	}
	if !probePorts([]any{"443", "20000:30000", "65535:65535"}) {
		t.Fatal("hopping ports rejected")
	}
}

func probeTestCore(t *testing.T) *console {
	t.Helper()
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" {
		t.Skip("requires INFIN_TEST_CORE")
	}
	c := findCore(path)
	if c.version == "" {
		t.Fatal("missing test core")
	}
	t.Cleanup(func() { c.stop(true) })
	return c
}

func probeFixtureNode(tag string, port int) map[string]any {
	return map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": port, "version": "5", "tag": tag}
}

// Local SOCKS server with a TLS endpoint for each fixture. No system trust,
// public DNS or internet is used. Reject destinations other than test hosts.
func probeFixture(t *testing.T) (int, *x509.CertPool, *atomic.Int32) {
	return probeFixtureTLS(t, nil)
}

func probeFixtureTLS(t *testing.T, serve204 func(net.Conn, *bufio.Reader)) (int, *x509.CertPool, *atomic.Int32) {
	return probeFixtureTLSHost(t, "www.gstatic.com", serve204)
}

func probeFixtureTLSHost(t *testing.T, target string, serve204 func(net.Conn, *bufio.Reader)) (int, *x509.CertPool, *atomic.Int32) {
	t.Helper()
	config, roots := localTestCertificate(t)
	ln, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				c.SetDeadline(time.Now().Add(6 * time.Second))
				hi, err := recv(c, 2)
				if err != nil || hi[0] != 5 {
					return
				}
				if _, err := recv(c, int(hi[1])); err != nil {
					return
				}
				if serve204 == nil {
					c.Write([]byte{5, 0})
				} else {
					// Test the private authenticated ingress directly, without a
					// separate sing-box executable or any external network.
					c.Write([]byte{5, 2})
					if _, err := recv(c, 1); err != nil {
						return
					}
					if _, err := field(c); err != nil {
						return
					}
					if _, err := field(c); err != nil {
						return
					}
					c.Write([]byte{1, 0})
				}
				req, err := recv(c, 3)
				if err != nil || req[1] != 1 {
					return
				}
				addr, host, err := readDest(c)
				if err != nil || binary.BigEndian.Uint16(addr[len(addr)-2:]) != 443 || (host != target && host != "speed.cloudflare.com") {
					return
				}
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 1, 187})
				secure := tls.Server(c, config)
				defer secure.Close()
				reader := bufio.NewReader(secure)
				r, err := http.ReadRequest(reader)
				if err != nil || r.Host != host {
					return
				}
				defer r.Body.Close()
				if host == target && r.Method == "HEAD" && r.URL.RequestURI() == "/generate_204" && len(r.Header.Values("Authorization")) == 0 && len(r.Header.Values("Cookie")) == 0 && len(r.Header.Values("Proxy-Authorization")) == 0 {
					count.Add(1)
					if serve204 != nil {
						serve204(secure, reader)
						return
					}
					io.WriteString(secure, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
				} else if host == "speed.cloudflare.com" && r.Method == "GET" && r.URL.RequestURI() == "/__down?bytes=4194304" {
					count.Add(1)
					io.WriteString(secure, "HTTP/1.1 200 OK\r\nContent-Length: 4194304\r\nConnection: close\r\n\r\n")
					block := make([]byte, 65536)
					for i := 0; i < 64; i++ {
						if _, err := secure.Write(block); err != nil {
							return
						}
					}
				}
			}()
		}
	}()
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	return ln.Addr().(*net.TCPAddr).Port, roots, &count
}

func TestIsolatedProbeRealCore(t *testing.T) {
	c := probeTestCore(t)
	port, roots, count := probeFixture(t)
	names := []string{"HK/A", "节点 B", "C", "D"}
	nodes := []any{}
	for _, tag := range names {
		nodes = append(nodes, probeFixtureNode(tag, port))
	}
	empty := t.TempDir()
	t.Setenv("TEMP", empty)
	t.Setenv("TMP", empty)
	t.Setenv("TMPDIR", empty)
	var dispatch string
	err := c.isolatedProbe(context.Background(), nodes, func(ctx context.Context, p *pool) {
		dispatch = p.dispatch
		if c.current() != nil || len(c.logLines()) != 0 || len(p.engines) != 0 || !strings.HasPrefix(p.dispatch, "127.0.0.1:") {
			t.Fatal("temporary instance escaped")
		}
		p.testCheck = func(ctx context.Context, tag string) bool { return p.probe204(ctx, tag, roots) }
		rows := p.probeBatch(ctx, "delay", names)
		for i, row := range rows {
			if v, ok := row["delay"].(int); !ok || v <= 0 || row["name"] != names[i] {
				t.Fatalf("latency %+v", row)
			}
		}
		meters, err := p.bandwidthTLS(ctx, names[0], roots)
		if err != nil || meters["bytes"] != int64(4194304) || meters["bps"].(int64) <= 0 {
			t.Fatalf("bandwidth %+v %v", meters, err)
		}
		t.Log("isolated successful measurements", len(rows), "delays;", meters["bytes"], "bytes")
	})
	if err != nil {
		t.Fatal(err)
	}
	if count.Load() != 5 || c.current() != nil || len(c.logLines()) != 0 {
		t.Fatal("incorrect measurements or core state")
	}
	if conn, err := net.DialTimeout("tcp4", dispatch, time.Second); err == nil {
		conn.Close()
		t.Fatal("temporary ingress still active")
	}
	if files, err := os.ReadDir(empty); err != nil || len(files) != 0 {
		t.Fatal("test left temp files")
	}
}

func TestIsolatedProbeFailureAndCancel(t *testing.T) {
	c := probeTestCore(t)
	ln, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	nodes := []any{probeFixtureNode("A", port)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	err = c.isolatedProbe(ctx, nodes, func(ctx context.Context, p *pool) {
		go func() {
			conn, err := ln.Accept()
			if err == nil {
				defer conn.Close()
				cancel()
			}
		}()
		rows := p.probeBatch(ctx, "delay", []string{"A"})
		if rows[0]["error"] == nil {
			t.Fatal("cancel yielded a fake success")
		}
	})
	if !errors.Is(err, context.Canceled) || time.Since(start) > 4*time.Second {
		t.Fatalf("cancel: %v", err)
	}
	ln.Close()
	s := newServer("127.0.0.1:22002", c)
	for _, kind := range []string{"delay", "bandwidth"} {
		req := fmt.Sprintf(`{"kind":"%s","names":["HK/A"],"nodes":[{"type":"socks","tag":"HK/A","server":"127.0.0.1","server_port":%d,"version":"5","password":"confidential","username":"private"}]}`, kind, port)
		w := s.serve(s.request("POST", probePath, req))
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, `"error"`) || strings.Contains(body, "confidential") || strings.Contains(body, "private") || strings.Contains(body, "127.0.0.1") || c.current() != nil {
			t.Fatalf("unexpected response (%d)", w.Code)
		}
	}
}

func localTestCertificate(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(7), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), DNSNames: []string{"www.gstatic.com", "speed.cloudflare.com", "cp.cloudflare.com"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	config := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	return config, roots
}

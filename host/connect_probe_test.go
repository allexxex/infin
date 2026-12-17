//go:build !infin_router

package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeHTTPTransport(t *testing.T) {
	type M = map[string]any
	base := M{"type": "http", "tag": "sample", "server": "127.0.0.1", "server_port": 443, "infin_connect": "h2", "infin_streams": 2, "infin_udp": true, "headers": M{"X-Example": "local"}, "tls": M{"enabled": true, "alpn": []string{"h2"}}}
	check := func(diff M, expected bool) {
		t.Helper()
		obj := readProtocolNode(t, base)
		for k, v := range diff {
			if v == nil {
				delete(obj, k)
			} else {
				obj[k] = v
			}
		}
		if probeNode(readProtocolNode(t, obj)) != expected {
			t.Error("unexpected HTTP capability validation", diff)
		}
	}
	check(nil, true)
	check(M{"infin_connect": "masque", "tls": M{"enabled": true}}, true)
	check(M{"infin_connect": "trust-h3", "tls": M{"enabled": true}, "infin_udp": nil, "username": "u", "password": "p"}, true)
	check(M{"infin_connect": nil, "infin_streams": nil, "infin_udp": nil}, true)
	for _, v := range []M{
		{"type": "ssh"}, {"type": "tuic"}, {"infin_connect": nil}, {"infin_connect": "h3"}, {"infin_udp": "true"}, {"infin_streams": 0}, {"infin_streams": 1025}, {"tls": nil}, {"tls": M{"enabled": false}},
		{"infin_connect": "masque"}, {"infin_connect": "trust-h2", "username": "u", "password": "p"}, {"infin_connect": "trust-h2", "infin_udp": nil},
		{"infin_connect": "masque", "tls": M{"enabled": true, "utls": M{"enabled": true}}}, {"username": "a:b"}, {"password": "alone"},
		{"headers": M{"X-Test": "a", "x-test": "b"}}, {"headers": M{"Proxy-Authorization": "x"}}, {"headers": M{"a": "\r\n"}}, {"headers": M{"connEction": "keep-alive"}}, {"headers": M{"X-Test": "<random-string(1-9)>"}}, {"headers": M{"x-header": 2}},
		{"headers": M{"y": strings.Repeat("a", 2049)}}, {"headers": M{"x-name": " x"}}, {"headers": M{"X a": "invalid"}},
	} {
		check(v, false)
	}
	for _, row := range []struct {
		mode           string
		quic, datagram bool
	}{
		{"h2", false, true}, {"masque", true, true}, {"trust-h3", true, false}, {"trust-h2", false, false}, {"", false, false},
	} {
		n := readProtocolNode(t, base)
		n["infin_connect"] = row.mode
		address, _ := meterAddress(n, nil)
		if canRelayHTTP(n) != row.datagram || httpUsesQUIC(n) != row.quic || (address == "") != row.quic {
			t.Errorf("wrong carrier handling %q", row.mode)
		}
	}
}

// The stock Go HTTP/2 server enables Extended CONNECT at process start.
// Keep it local to this fixture. The application under test doesn't need it.
func TestHTTP2StoppedProbe(t *testing.T) {
	path := os.Getenv("INFIN_TEST_EXTENDED")
	if path == "" {
		t.Skip("set INFIN_TEST_EXTENDED")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	if !strings.Contains(os.Getenv("GODEBUG"), "http2xconnect=1") {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHTTP2StoppedProbe$", "-test.timeout=44s")
		cmd.Env = append(os.Environ(), "GODEBUG="+os.Getenv("GODEBUG")+",http2xconnect=1")
		setupChild(cmd)
		if result, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("H2 peer check failed: %v\n%s", err, result)
		}
		return
	}
	c := findCore(path)
	defer c.stop(true)
	type M = map[string]any
	const target = "192.0.2.1:5353"
	dst, _ := encodeDest(target)
	var tcp, udp, invalid atomic.Int32
	proxy := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || r.Method != "CONNECT" || r.Header.Get("Proxy-Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("qa:fixture")) || r.Header.Get("X-Quality") != "unit" {
			invalid.Add(1)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		if r.Header.Get("Capsule-Protocol") == "?1" {
			if r.Header.Get(":protocol") != "connect-udp" || r.URL.Path != "/.well-known/masque/udp/192.0.2.1/5353/" {
				invalid.Add(1)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			udp.Add(1)
			w.Header().Set("Capsule-Protocol", "?1")
		} else if r.Host == target {
			tcp.Add(1)
		} else {
			invalid.Add(1)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		// Echo complete RFC 9297 capsules without ever resolving or dialing the
		// requested target, even if an invalid test node reaches this fixture.
		buf := make([]byte, 1024)
		for {
			n, err := r.Body.Read(buf)
			if n > 0 {
				if _, e := w.Write(buf[:n]); e != nil {
					return
				}
				w.(http.Flusher).Flush()
			}
			if err != nil {
				if err != io.EOF && r.Context().Err() == nil {
					t.Logf("ended stream: %T", err)
				}
				return
			}
		}
	}))
	proxy.EnableHTTP2 = true
	proxy.StartTLS()
	defer proxy.Close()
	leaf := sha256.Sum256(proxy.Certificate().Raw)
	node := M{"type": "http", "tag": "capsule", "server": "127.0.0.1", "server_port": proxy.Listener.Addr().(*net.TCPAddr).Port,
		"tls":           M{"enabled": true, "server_name": "example.com", "infin_cert_sha256": fmt.Sprintf("%x", leaf)},
		"infin_connect": "h2", "infin_udp": true, "infin_streams": 3, "username": "qa", "password": "fixture", "headers": M{"X-Quality": "unit"}}
	verifyPeerEcho(t, ctx, c, dst, node, true)
	node["infin_udp"] = false
	verifyPeerEcho(t, ctx, c, dst, node, true)
	asMap(node["tls"])["infin_cert_sha256"] = strings.Repeat("0", 64)
	verifyPeerEcho(t, ctx, c, dst, node, false)
	if invalid.Load() != 0 || tcp.Load() != 2 || udp.Load() != 1 {
		t.Fatalf("requests TCP=%d UDP=%d unexpected=%d", tcp.Load(), udp.Load(), invalid.Load())
	}
}

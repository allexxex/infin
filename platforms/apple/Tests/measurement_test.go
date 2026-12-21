package tunnel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func measureExample(action string) measureRequest {
	r := measureRequest{Action: action, Node: map[string]any{"type": "socks", "version": "5", "server": "127.0.0.1", "server_port": 12345, "tag": "private-name", "password": "hidden-pass"}}
	if action == "upload" || action == "download" {
		r.MiB = 1
		r.Streams = 2
	}
	return r
}
func measureResult(t *testing.T, raw string) map[string]any {
	t.Helper()
	var r map[string]any
	if json.Unmarshal([]byte(raw), &r) != nil || strings.Contains(raw, "private-name") || strings.Contains(raw, "hidden-pass") || strings.Contains(raw, "127.0.0.1") {
		t.Fatal("invalid or sensitive result")
	}
	return r
}
func TestMeasurementSession(t *testing.T) {
	if _, ok := parseMeasure(jsonText(measureExample("delay"))); !ok {
		t.Fatal("valid node")
	}
	for _, mutate := range []func(*measureRequest){
		func(r *measureRequest) { r.Node["type"] = "direct" },
		func(r *measureRequest) { r.Node["tls"] = map[string]any{"key_path": "file"} },
		func(r *measureRequest) { r.Node["detour"] = "x" },
		func(r *measureRequest) { r.Node["server"] = "https://user:pw@host/path" },
		func(r *measureRequest) { r.Action = "dns" },
		func(r *measureRequest) { r.Action = "download"; r.MiB = 65; r.Streams = 1 },
		func(r *measureRequest) { r.Action = "upload"; r.Streams = 9; r.MiB = 1 },
		func(r *measureRequest) { r.CompareDirect = true },
		func(r *measureRequest) { r.Action = "udp"; r.CompareDirect = true; r.Node = nil },
	} {
		r := measureExample("delay")
		mutate(&r)
		if _, ok := parseMeasure(jsonText(r)); ok {
			t.Fatal("bad configuration accepted")
		}
	}
	id := BeginMeasure()
	if id <= 0 || BeginMeasure() != 0 {
		t.Fatal("overlapping sessions")
	}
	defer EndMeasure(id)
	wait := make(chan struct{})
	out := make(chan string, 1)
	input := jsonText(measureExample("delay"))
	never := func(context.Context, map[string]any) (probeDial, func(), error) { panic("unexpected call") }
	go func() {
		out <- doMeasure(id, input, func(ctx context.Context, _ map[string]any) (probeDial, func(), error) {
			close(wait)
			<-ctx.Done()
			return nil, nil, ctx.Err()
		}, nil)
	}()
	select {
	case <-wait:
	case <-time.After(3 * time.Second):
		t.Fatal("not started")
	}
	if measureResult(t, doMeasure(id, input, never, nil))["status"] != "busy" {
		t.Fatal("missing exclusion")
	}
	EndMeasure(id)
	select {
	case s := <-out:
		if measureResult(t, s)["status"] != "canceled" {
			t.Fatal(s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel timeout")
	}
	next := BeginMeasure()
	if next <= 0 || next == id {
		t.Fatal("stale session")
	}
	defer EndMeasure(next)
	EndMeasure(id)
	if measureResult(t, doMeasure(id, input, never, nil))["status"] != "canceled" {
		t.Fatal("stale request")
	}
	unsup := measureExample("udp")
	unsup.Node["type"] = "ssh"
	unsup.Node["host_key"] = []string{"test"}
	if measureResult(t, doMeasure(next, jsonText(unsup), never, nil))["status"] != "unsupported" {
		t.Fatal("udp over ssh")
	}
	fail := func(ctx context.Context, m map[string]any) (probeDial, func(), error) {
		return nil, nil, errors.New("hidden-pass")
	}
	budget := measureExample("download")
	budget.MiB = 64
	for i := 0; i < 4; i++ {
		if measureResult(t, doMeasure(next, jsonText(budget), fail, nil))["status"] != "setup" {
			t.Fatal("setup failed")
		}
	}
	if measureResult(t, doMeasure(next, jsonText(budget), never, nil))["status"] != "limit" {
		t.Fatal("no budget limit")
	}
	chg := func(context.Context, map[string]any) (probeDial, func(), error) {
		mobileNetwork.Add(1)
		return nil, nil, net.ErrClosed
	}
	if measureResult(t, doMeasure(next, input, chg, nil))["status"] != "networkChanged" {
		t.Fatal("handoff not rejected")
	}
}

type measureFixture struct {
	server               *tls.Config
	roots                *x509.CertPool
	up, down, heads, udp atomic.Int64
}

func newMeasureFixture(t *testing.T) *measureFixture {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"www.gstatic.com", "speed.cloudflare.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	crt, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(crt)
	return &measureFixture{roots: roots, server: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}}
}
func (f *measureFixture) serveHTTPS(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(9 * time.Second))
	conn := tls.Server(c, f.server)
	defer conn.Close()
	b := bufio.NewReader(conn)
	for {
		req, err := http.ReadRequest(b)
		if err != nil {
			return
		}
		if req.Method == "HEAD" && req.Host == "www.gstatic.com" && req.URL.Path == "/generate_204" {
			req.Body.Close()
			f.heads.Add(1)
			fmt.Fprint(conn, "HTTP/1.1 204 No Content\r\n\r\n")
			continue
		}
		if req.Host != "speed.cloudflare.com" {
			return
		}
		// An in-memory transfer can finish within a single Windows clock
		// tick, leaving no measurable interval. Simulate one short RTT in
		// the fixture so production still rejects zero-duration samples.
		time.Sleep(20 * time.Millisecond)
		if req.Method == "GET" && req.URL.Path == "/__down" && req.URL.Query().Get("bytes") == "524288" {
			fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Length: 524288\r\nConnection: close\r\n\r\n")
			n, _ := conn.Write(make([]byte, 524288))
			f.down.Add(int64(n))
		} else if req.Method == "POST" && req.URL.Path == "/__up" && req.ContentLength == 524288 {
			n, _ := io.Copy(io.Discard, req.Body)
			f.up.Add(n)
			fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
		}
		req.Body.Close()
		return
	}
}
func (f *measureFixture) response(b []byte) []byte {
	var req dnsmessage.Message
	if req.Unpack(b) != nil || len(req.Questions) != 1 || req.Questions[0].Name.String() != "example.com." {
		return nil
	}
	req.Header.Response = true
	req.Header.RecursionAvailable = true
	req.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: req.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 5}, Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}}}}
	wire, _ := req.Pack()
	f.udp.Add(1)
	return wire
}
func checkMeasurements(t *testing.T, f *measureFixture, port int, open measureOpen) {
	t.Helper()
	id := BeginMeasure()
	defer EndMeasure(id)
	for _, action := range []string{"delay", "udp", "download", "upload"} {
		r := measureExample(action)
		r.Node["server_port"] = port
		delete(r.Node, "password")
		s := doMeasure(id, jsonText(r), open, f.roots)
		ans := measureResult(t, s)
		if ans["status"] != "ok" {
			t.Fatalf("%s: %s", action, s)
		}
		switch action {
		case "delay":
			st := asMap(ans["stages"])
			if ans["delay"] == nil || ans["warmDelay"] == nil || st["reuse"] != "ok" || st["direct"] == true {
				t.Fatal(s)
			}
		case "udp":
			if ans["delay"] == nil {
				t.Fatal(s)
			}
		default:
			if ans["bytes"] != float64(1<<20) || ans["streams"] != float64(2) {
				t.Fatal(s)
			}
		}
	}
	if f.heads.Load() != 2 || f.udp.Load() != 1 || f.up.Load() != 1<<20 || f.down.Load() != 1<<20 {
		t.Fatal("wrong request count")
	}
}
func TestMeasureOffline(t *testing.T) {
	f := newMeasureFixture(t)
	checkMeasurements(t, f, 12345, func(ctx context.Context, node map[string]any) (probeDial, func(), error) {
		if node["tag"] != "measure" {
			t.Fatal("unredacted tag")
		}
		return func(ctx context.Context, network, address string) (net.Conn, error) {
			a, b := net.Pipe()
			if network == "udp" && address == "1.1.1.1:53" {
				go func() { defer b.Close(); buf := make([]byte, 1024); n, _ := b.Read(buf); b.Write(f.response(buf[:n])) }()
			} else if network == "tcp" && (address == "www.gstatic.com:443" || address == "speed.cloudflare.com:443") {
				go f.serveHTTPS(b)
			} else {
				a.Close()
				b.Close()
				return nil, net.ErrClosed
			}
			return a, nil
		}, func() {}, nil
	})
}

// The real in-process box test uses an isolated proxy fixture. It never
// forwards a connection to an external host.
func (f *measureFixture) serveFixture(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(12 * time.Second))
	h, err := recv(c, 2)
	if err != nil || h[0] != 5 {
		return
	}
	methods, err := recv(c, int(h[1]))
	if err != nil || !bytes.Contains(methods, []byte{0}) {
		return
	}
	c.Write([]byte{5, 0})
	h, err = recv(c, 3)
	if err != nil {
		return
	}
	_, host, err := readDest(c)
	if err != nil {
		return
	}
	if h[1] == 1 && (host == "www.gstatic.com" || host == "speed.cloudflare.com") {
		c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
		f.serveHTTPS(c)
		return
	}
	if h[1] != 3 {
		return
	}
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return
	}
	defer u.Close()
	u.SetDeadline(time.Now().Add(6 * time.Second))
	c.Write(binary.BigEndian.AppendUint16([]byte{5, 0, 0, 1, 127, 0, 0, 1}, uint16(u.LocalAddr().(*net.UDPAddr).Port)))
	buf := make([]byte, 4096)
	n, from, err := u.ReadFromUDP(buf)
	if err != nil || n < 11 || !bytes.Equal(buf[:10], []byte{0, 0, 0, 1, 1, 1, 1, 1, 0, 53}) {
		return
	}
	_, _ = u.WriteToUDP(append(buf[:10:10], f.response(buf[10:n])...), from)
	_, _ = io.Copy(io.Discard, c)
}

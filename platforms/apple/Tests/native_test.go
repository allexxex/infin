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
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSmartMetadata(t *testing.T) {
	cfg := jsonText(sample("smart", []int{1, 2}, true))
	settings := `{"names":["Backup","Premium East"],"priority":"^Premium:0.6;.*:1.2","probe":true}`
	body, p, err := prepare(cfg, "smart", settings)
	if err != nil {
		t.Fatal(err)
	}
	defer p.cancel()
	if strings.Contains(body, "Premium") || strings.Contains(body, "Backup") {
		t.Fatal("Original display names leaked into core config")
	}
	e := p.engines[0]
	if e.plan.Interval != 300 || e.priority["edge-0"] != 1.2 || e.priority["edge-1"] != 0.6 ||
		e.order("tcp", "example.org")[0] != "edge-1" {
		t.Fatal("Name mappings, priority or probe interval did not arrive at extension")
	}
	for _, bad := range []string{
		`{"names":["one"]}`,
		`{"names":["one","two"],"priority":"foo:-1"}`,
		`{"names":["one","two"],"priority":"[:1"}`,
		`{"names":["one","two"],"probe":"yes"}`,
		`{"names":["one","two"],"endpoint":"https://example.org"}`,
		settings + "{}",
	} {
		if _, p, err := prepare(cfg, "smart", bad); err == nil || p != nil {
			t.Fatal("Invalid metadata accepted")
		}
	}
	if _, p, err := prepare(cfg, "fallback", settings); err == nil || p != nil {
		t.Fatal("Smart preferences must not affect fallback")
	}
}

// Offline test for the probe shared with OpenWrt. A local fixture verifies
// the private dispatch credentials, CONNECT target, TLS SNI and HTTP path.
func TestNativeProbe(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{"www.gstatic.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	trust := x509.NewCertPool()
	trust.AddCert(cert)
	for _, status := range []int{204, 302, 200} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			p := newPool()
			defer p.cancel()
			l, err := localListener(0)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			p.dispatch = l.Addr().String()
			p.users["chosen"], p.pass = "abc", "xyz"
			done := make(chan error, 1)
			go func() {
				conn, err := l.Accept()
				if err != nil {
					done <- err
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(4 * time.Second))
				dst, _ := encodeDest("www.gstatic.com:443")
				for _, step := range []struct{ want, send []byte }{
					{[]byte{5, 1, 2}, []byte{5, 2}},
					{[]byte("\x01\x03abc\x03xyz"), []byte{1, 0}},
					{append([]byte{5, 1, 0}, dst...), []byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 1}},
				} {
					got := make([]byte, len(step.want))
					if _, err := io.ReadFull(conn, got); err != nil || !bytes.Equal(got, step.want) {
						done <- fmt.Errorf("Unexpected dispatcher request: %v", err)
						return
					}
					conn.Write(step.send)
				}
				s := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
				r, err := http.ReadRequest(bufio.NewReader(s))
				if err != nil {
					done <- err
					return
				}
				if r.Method != "HEAD" || r.Host != "www.gstatic.com" || r.URL.Path != "/generate_204" || s.ConnectionState().ServerName != r.Host {
					done <- fmt.Errorf("Unexpected HTTPS target")
					return
				}
				_, err = fmt.Fprintf(s, "HTTP/1.1 %d %s\r\nContent-Length: 0\r\nLocation: https://redirect.invalid/\r\nConnection: close\r\n\r\n", status, http.StatusText(status))
				done <- err
			}()
			ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
			defer cancel()
			ok := p.probe204(ctx, "chosen", trust)
			l.Close()
			if err := <-done; err != nil || ok != (status == 204) {
				t.Fatalf("status=%d probe=%v error=%v", status, ok, err)
			}
		})
	}
}

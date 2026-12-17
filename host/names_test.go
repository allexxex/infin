//go:build !infin_router

package main

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// In-memory ClientHello with a controlled SNI. Nothing ever connects to
// the public Internet and neither an intercepting CA nor a TLS server is needed.
func localClientHello(t *testing.T, name string) []byte {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	a.SetDeadline(time.Now().Add(3 * time.Second))
	b.SetDeadline(time.Now().Add(3 * time.Second))
	go func() { _ = tls.Client(a, &tls.Config{ServerName: name}).Handshake() }()
	header, err := recv(b, 5)
	if err != nil {
		t.Fatal(err)
	}
	body, err := recv(b, int(binary.BigEndian.Uint16(header[3:])))
	if err != nil || !bytes.Contains(body, []byte(name)) {
		t.Fatal("ClientHello", err)
	}
	return append(header, body...)
}

func nameTestPeer(t *testing.T, label string) (int, <-chan string) {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	log := make(chan string, 32)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(4 * time.Second))
				hello, err := recv(c, 2)
				if err != nil {
					return
				}
				if _, err = recv(c, int(hello[1])); err != nil {
					return
				}
				c.Write([]byte{5, 0})
				if _, err = recv(c, 3); err != nil {
					return
				}
				_, host, err := readDest(c)
				if err != nil {
					return
				}
				log <- host
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				if _, err = recv(c, 1); err == nil {
					c.Write([]byte(label))
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, log
}

func testNameLookupFailure(t *testing.T) (int, *atomic.Int32) {
	peer, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Close() })
	count := new(atomic.Int32)
	go func() {
		buf := make([]byte, 8192)
		for {
			n, client, err := peer.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var msg dnsmessage.Message
			if msg.Unpack(buf[:n]) != nil || len(msg.Questions) != 1 {
				continue
			}
			msg.Response = true
			msg.RecursionAvailable = true
			msg.Authoritative = true
			msg.Additionals = nil
			msg.RCode = dnsmessage.RCodeNameError
			count.Add(1)
			reply, err := msg.Pack()
			if err == nil {
				peer.WriteToUDP(reply, client)
			}
		}
	}()
	return peer.LocalAddr().(*net.UDPAddr).Port, count
}

func TestNameSourceRoutes(t *testing.T) {
	c, doc := traceCore(t, false)
	dnsPort, queries := testNameLookupFailure(t)
	ap, a := nameTestPeer(t, "A")
	bp, b := nameTestPeer(t, "B")
	apply := func(rules string) {
		t.Helper()
		d := doc("Smart A")
		for _, out := range arr(d.Config["outbounds"]) {
			m := asMap(out)
			if m["tag"] == "A" {
				m["server_port"] = float64(ap)
			}
			if m["tag"] == "B" {
				m["server_port"] = float64(bp)
			}
		}
		for key, raw := range map[string]string{
			"route": `{"rules":` + rules + `,"final":"Smart B","default_domain_resolver":"local-qa"}`,
			"dns":   fmt.Sprintf(`{"servers":[{"type":"udp","server":"127.0.0.1","server_port":%d,"tag":"local-qa"}],"final":"local-qa","strategy":"ipv4_only"}`, dnsPort),
		} {
			var part map[string]any
			if err := json.Unmarshal([]byte(raw), &part); err != nil {
				t.Fatal(err)
			}
			d.Config[key] = part
		}
		if err := c.apply(t.Context(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	host := "inside.test"
	http := []byte("GET / HTTP/1.1\r\nHost: " + host + "\r\nConnection: close\r\n\r\n")
	hello := localClientHello(t, host)
	check := func(dst string, payload []byte, want string) {
		t.Helper()
		sock, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", c.current().port), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer sock.Close()
		sock.SetDeadline(time.Now().Add(4 * time.Second))
		sock.Write([]byte{5, 1, 0})
		if _, err = recv(sock, 2); err != nil {
			t.Fatal(err)
		}
		target, err := encodeDest(dst + ":443")
		if err != nil {
			t.Fatal(err)
		}
		sock.Write(append(append([]byte{5, 1, 0}, target...), payload...))
		hdr, err := recv(sock, 3)
		var actual string
		if err == nil && hdr[1] == 0 {
			if _, _, err = readDest(sock); err != nil {
				t.Fatal(err)
			}
			tag, _ := recv(sock, 1)
			actual = string(tag)
		}
		if actual != want {
			t.Fatalf("destination=%q, first byte=%d: routed via %q, wanted %q", dst, payload[0], actual, want)
		}
		if want != "" {
			select {
			case got := <-map[string]<-chan string{"A": a, "B": b}[want]:
				if got != dst {
					t.Fatal("destination overwritten", got, dst)
				}
			case <-time.After(time.Second):
				t.Fatal("no destination")
			}
		}
		if len(a)+len(b) != 0 {
			t.Fatal("unexpected extra outbound")
		}
	}
	apply(`[{"domain":["early.test"],"action":"reject"},{"action":"sniff"},{"domain":["inside.test"],"infin_domain":"request","action":"route","outbound":"Smart A"},{"domain_suffix":["request.test"],"infin_domain":"either","action":"route","outbound":"Smart A"},{"domain_keyword":["inside"],"infin_domain":"either","action":"route","outbound":"Smart B"}]`)
	for _, payload := range [][]byte{http, hello} {
		check("early.test", payload, "")
		check("example.request.test", payload, "A")
		check("other.test", payload, "B")
		check("inside.test", payload, "A")
	}
	apply(`[{"action":"sniff"},{"domain_regex":["^inside[.]test$"],"infin_domain":"either","action":"route","outbound":"Smart A"}]`)
	check("192.0.2.17", http, "A")
	check("other.test", hello, "A")
	check("other.test", []byte(strings.ReplaceAll(string(http), "inside.test", "third.test")), "B")
	if queries.Load() != 0 {
		t.Fatal("domain rule triggered DNS")
	}
	apply(`[{"action":"resolve","infin_dns_failed":true},{"network":["tcp"],"action":"route","outbound":"Smart A"}]`)
	check("missing.test", http, "B")
	check("192.0.2.55", http, "A")
	if queries.Load() == 0 {
		t.Fatal("missing negative response")
	}
	apply(`[{"action":"resolve"},{"network":["tcp"],"action":"route","outbound":"Smart A"}]`)
	check("no-fallback.test", http, "")
}

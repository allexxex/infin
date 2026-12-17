package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAdaptive(t *testing.T) {
	for _, tc := range []struct{ kind, second string }{{"smart", "A"}, {"fallback", "A"}, {"load-balance", "B"}} {
		e := newEngine(GroupPlan{Tag: "group", Type: tc.kind, Outbounds: []string{"A", "B"}, Tolerance: 50})
		if e.order("tcp", "example.org")[0] != "A" || e.order("tcp", "example.org")[0] != tc.second {
			t.Fatal(tc)
		}
		e.record("tcp", "example.org", "A", 0, false)
		if e.order("tcp", "example.org")[0] != "B" {
			t.Fatal("failed node included first")
		}
		e.record("udp", "example.org", "B", 0, false)
		if e.order("udp", "example.org")[0] != "A" {
			t.Fatal("UDP history")
		}
	}
	e := newEngine(GroupPlan{Tag: "s", Type: "smart", Outbounds: []string{"A", "B"}, Tolerance: 50})
	e.record("tcp", "", "A", 120*time.Millisecond, true)
	if e.order("tcp", "p")[0] != "A" {
		t.Fatal("A")
	}
	e.record("tcp", "", "B", 100*time.Millisecond, true)
	if e.order("tcp", "p")[0] != "A" || e.order("tcp", "q")[0] != "B" {
		t.Fatal("affinity")
	}
	e.record("tcp", "p", "A", 3*time.Second, true)
	if e.order("tcp", "p")[0] != "A" {
		t.Fatal("single slow response must not switch")
	}
	e.record("tcp", "p", "A", 3*time.Second, true)
	if e.order("tcp", "p")[0] != "B" {
		t.Fatal("slow exit")
	}
	if service("www.example.co.uk") != service("api.example.co.uk") || service("b.github.io") == service("a.github.io") {
		t.Fatal("suffix")
	}
	if service("chatgpt.com") != service("api.openai.com") {
		t.Fatal("family")
	}
}
func fixture(t *testing.T, name string, deny bool) int {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(10 * time.Second))
				h, err := recv(c, 2)
				if err != nil {
					return
				}
				if _, err := recv(c, int(h[1])); err != nil {
					return
				}
				c.Write([]byte{5, 0})
				hdr, err := recv(c, 3)
				if err != nil {
					return
				}
				_, _, err = readDest(c)
				if err != nil {
					return
				}
				if deny {
					c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				if hdr[1] == 3 {
					sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
					if err != nil {
						return
					}
					defer sock.Close()
					c.Write(binary.BigEndian.AppendUint16([]byte{5, 0, 0, 1, 127, 0, 0, 1}, uint16(sock.LocalAddr().(*net.UDPAddr).Port)))
					// UDP ASSOCIATE must keep echoing until the control stream
					// closes. A one-shot echo drops the next valid datagram on a
					// reused association even when the gateway passed it through.
					done := make(chan struct{})
					go func() {
						defer close(done)
						io.Copy(io.Discard, c)
						sock.Close()
					}()
					sock.SetDeadline(time.Now().Add(7 * time.Second))
					data := make([]byte, 4096)
					for {
						n, addr, err := sock.ReadFromUDP(data)
						if err != nil {
							break
						}
						if _, err = sock.WriteToUDP(data[:n], addr); err != nil {
							break
						}
					}
					c.Close()
					<-done
					return
				}
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				data := make([]byte, 512)
				n, err := c.Read(data)
				if err == nil && n > 0 {
					c.Write([]byte(name))
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}
func TestRealSmartBridge(t *testing.T) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" {
		t.Skip("requires INFIN_TEST_CORE")
	}
	core := findCore(path)
	defer core.stop(true)
	httpEntry, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := httpEntry.Addr().(*net.TCPAddr).Port
	first, second, dead := fixture(t, "A", false), fixture(t, "B", false), fixture(t, "C", true)
	httpEntry.Close()
	for _, mode := range []string{"smart", "load-balance", "fallback"} {
		tags := "[\"A\",\"B\"]"
		if mode == "fallback" {
			tags = "[\"C\",\"B\"]"
		}
		data := fmt.Sprintf(`{"config":{"inbounds":[{"type":"mixed","tag":"test","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"selector","tag":"group","outbounds":%s},{"type":"socks","tag":"A","server":"127.0.0.1","server_port":%d,"version":"5"},{"type":"socks","tag":"B","server":"127.0.0.1","server_port":%d,"version":"5"},{"type":"socks","tag":"C","server":"127.0.0.1","server_port":%d,"version":"5"}],"route":{"final":"group"}},"plans":[{"tag":"group","type":"%s","outbounds":%s,"interval":180,"tolerance":50}]}`, port, tags, first, second, dead, mode, tags)
		var input configRequest
		d := json.NewDecoder(strings.NewReader(data))
		d.UseNumber()
		if err := d.Decode(&input); err != nil {
			t.Fatal(err)
		}
		if err := core.apply(context.Background(), input, true); err != nil {
			t.Fatal(err)
		}
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		call := func() string {
			c, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(6 * time.Second))
			c.Write([]byte{5, 1, 0})
			recv(c, 2)
			dst, _ := encodeDest("test.example.org:443")
			c.Write(append([]byte{5, 1, 0}, dst...))
			if _, err := recv(c, 3); err != nil {
				return "-"
			}
			if _, _, err := readDest(c); err != nil {
				return "-"
			}
			c.Write([]byte("infin-test"))
			v, err := recv(c, 1)
			if err != nil {
				return "-"
			}
			return string(v)
		}
		a, b := call(), call()
		e := core.current().pool.engines[0]
		t.Log(mode, a, b, e.snapshot())
		if mode == "smart" && (a != "A" || b != "A") || mode == "load-balance" && (a != "A" || b != "B") || mode == "fallback" && b != "B" {
			t.Fatal("unexpected exit")
		}
		if mode == "smart" {
			c, err := net.Dial("tcp", addr)
			if err != nil {
				t.Fatal(err)
			}
			c.SetDeadline(time.Now().Add(7 * time.Second))
			defer c.Close()
			c.Write([]byte{5, 1, 0})
			recv(c, 2)
			c.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
			recv(c, 3)
			bound, _, err := readDest(c)
			if err != nil {
				t.Fatal(err)
			}
			s, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(bound[len(bound)-2:]))})
			if err != nil {
				t.Fatal(err)
			}
			s.SetDeadline(time.Now().Add(5 * time.Second))
			defer s.Close()
			dst, _ := encodeDest("203.0.113.17:443")
			s.Write(append(append([]byte{0, 0, 0}, dst...), "echo-test"...))
			msg := make([]byte, 1000)
			n, err := s.Read(msg)
			if err != nil || !bytes.HasSuffix(msg[:n], []byte("echo-test")) {
				t.Fatal("udp continuity", err, e.snapshot())
			}
			t.Log("UDP through Smart + real core, echo OK")
			s.Close()
			c.Close()
		}
		core.stop(false)
	}
}

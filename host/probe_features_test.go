//go:build !infin_router

package main

import (
	"context"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func newStageServer(t *testing.T, handler http.Handler) *httptest.Server {
	s := httptest.NewUnstartedServer(handler)
	s.TLS, _ = localTestCertificate(t)
	s.StartTLS()
	return s
}
func TestMeasuredStagesIndependent(t *testing.T) {
	for _, keep := range []bool{false, true} {
		s := newStageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !keep {
				w.Header().Set("Connection", "close")
			}
			time.Sleep(35 * time.Millisecond)
			w.WriteHeader(204)
		}))
		root := x509.NewCertPool()
		root.AddCert(s.Certificate())
		p := newPool()
		defer p.cancel()
		defer s.Close()
		dial := func(c context.Context, network, addr string) (net.Conn, error) {
			if addr != "www.gstatic.com:443" {
				return nil, badPlan
			}
			time.Sleep(25 * time.Millisecond)
			return (&net.Dialer{}).DialContext(c, "tcp", s.Listener.Addr().String())
		}
		_, d, ok := p.checkResponse(context.Background(), "", root, true, dial)
		if !ok || d.timing == nil || d.timing.Wait < 30 || d.timing.Connect < 20 || d.timing.DNS != nil || (d.warm > 0) != keep || d.timing.Reuse != map[bool]string{true: "ok", false: "closed"}[keep] {
			t.Fatalf("wrong phase metrics %#v stage %+v", d, d.timing)
		}
	}
}

func TestTransferBudgetLimits(t *testing.T) {
	for _, spec := range []transferSpec{{Streams: -1}, {Seconds: 24}, {Bytes: 64<<20 + 1}, {Bytes: -1}, {Bytes: 1024}, {Seconds: -1}, {Streams: 9}} {
		if _, err := spec.normalize(); err == nil {
			t.Fatal("unsafe budget", spec)
		}
	}
	for _, body := range []string{
		`{"kind":"upload","names":["A","B"]}`, `{"kind":"upload","names":["A"],"bytes":67108865}`,
		`{"kind":"delay","names":["DIRECT"],"direct":true,"pid":1}`, `{"kind":"udp","names":["DIRECT"],"direct":true}`,
		`{"kind":"delay","names":["x"],"direct":true}`, `{"kind":"bandwidth","names":["DIRECT"],"direct":true,"nodes":[]}`,
		`{"kind":"delay","names":["A"],"id":"!?"}`,
	} {
		var req probeRequest
		if json.Unmarshal([]byte(body), &req) != nil || req.validate() == nil {
			t.Fatal("invalid request accepted", body)
		}
	}
}
func TestTransferCompleteOnly(t *testing.T) {
	for _, mode := range []string{"up", "down", "early", "short", "limit", "cancel", "redirect", "stall"} {
		t.Run(mode, func(t *testing.T) {
			var payload atomic.Int64
			var streams atomic.Int32
			s := newStageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "early":
					// Deliberately acknowledge the POST without reading its body.
					w.Header().Set("Connection", "close")
					w.WriteHeader(200)
					w.(http.Flusher).Flush()
					return
				case "short":
					w.Write(make([]byte, 257))
					return
				case "limit":
					w.WriteHeader(429)
					return
				case "redirect":
					w.Header().Set("Location", "https://127.0.0.1:1")
					w.WriteHeader(307)
					return
				case "stall", "cancel":
					<-r.Context().Done()
					return
				}
				streams.Add(1)
				if r.Method == "POST" && r.URL.Path == "/__up" {
					n, err := io.Copy(io.Discard, r.Body)
					if err != nil || n != r.ContentLength {
						w.WriteHeader(400)
						return
					}
					payload.Add(n)
					w.WriteHeader(204)
					return
				}
				if r.Method == "GET" && r.URL.Path == "/__down" {
					n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
					payload.Add(int64(n))
					w.Write(make([]byte, n))
					return
				}
				w.WriteHeader(400)
			}))
			defer s.Close()
			root := x509.NewCertPool()
			root.AddCert(s.Certificate())
			p := newPool()
			defer p.cancel()
			spec := transferSpec{Bytes: 512<<10 + 11, Streams: 3, Seconds: 1}
			if mode == "early" {
				spec.Bytes, spec.Streams = 32<<20, 1
			}
			ctx, done := context.WithCancel(context.Background())
			defer done()
			if mode == "cancel" {
				time.AfterFunc(50*time.Millisecond, done)
			}
			dial := func(c context.Context, network, addr string) (net.Conn, error) {
				if addr != "speed.cloudflare.com:443" {
					return nil, badPlan
				}
				return (&net.Dialer{}).DialContext(c, "tcp", s.Listener.Addr().String())
			}
			m, err := p.transfer(ctx, "", mode == "up" || mode == "early", spec, root, dial)
			if mode == "up" || mode == "down" {
				if err != nil || streams.Load() != 3 || payload.Load() != spec.Bytes || m["bytes"] != spec.Bytes || m["bps"].(int64) < 1 {
					t.Fatal("budget not shared", m, err, streams.Load(), payload.Load())
				}
			} else if err == nil || m != nil || mode == "limit" && err != errThrottled {
				t.Fatal("reported partial data", m, err)
			}
		})
	}
}

func TestProbeUDPSeparate(t *testing.T) {
	p := newPool()
	defer p.cancel()
	p.noUDP["http"] = true
	p.users["http"] = "user"
	if status, _ := p.probeUDP(context.Background(), "http"); status != "unsupported" {
		t.Fatal(status)
	}
	for _, replies := range []bool{true, false} {
		ln, err := localListener(0)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer sock.Close()
		p.dispatch = ln.Addr().String()
		p.users["node"] = "user"
		done := make(chan error, 1)
		go func() {
			done <- func() error {
				c, e := ln.Accept()
				if e != nil {
					return e
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(3 * time.Second))
				recv(c, 3)
				c.Write([]byte{5, 2})
				recv(c, 1)
				field(c)
				field(c)
				c.Write([]byte{1, 0})
				h, e := recv(c, 3)
				if e != nil || h[1] != 3 {
					return badPlan
				}
				readDest(c)
				c.Write(binary.BigEndian.AppendUint16([]byte{5, 0, 0, 1, 127, 0, 0, 1}, uint16(sock.LocalAddr().(*net.UDPAddr).Port)))
				b := make([]byte, 2048)
				sock.SetDeadline(time.Now().Add(3 * time.Second))
				n, from, e := sock.ReadFromUDP(b)
				if e != nil || n <= 10 {
					return fmt.Errorf("request: %v", e)
				}
				var msg dnsmessage.Message
				if e = msg.Unpack(b[10:n]); e != nil {
					return e
				}
				if msg.Questions[0].Name.String() != "example.com." {
					return badPlan
				}
				sock.WriteToUDP(b[:n], from) // echo is not an answer
				msg.Response = true
				msg.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: msg.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}, Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}}}}
				msg.ID++
				wire, _ := msg.Pack()
				sock.WriteToUDP(append(b[:10], wire...), from)
				if replies {
					msg.ID--
					wire, _ = msg.Pack()
					sock.WriteToUDP(append(b[:10], wire...), from)
				}
				io.Copy(io.Discard, c)
				return nil
			}()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		status, ms := p.probeUDP(ctx, "node")
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if replies && (status != "ok" || ms < 1) || !replies && (status != "timeout" || ms != 0) {
			t.Fatalf("answers %v status %s %d", replies, status, ms)
		}
	}
}

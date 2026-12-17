//go:build !infin_router

package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestManualProbeWarmTLS(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		warm, second, automatic bool
	}{
		{"reuse", true, true, false},
		{"close", false, false, false},
		{"dropped", false, false, false},
		{"second-error", false, true, false},
		{"automatic", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var follow atomic.Int32
			finished := make(chan struct{}, 4)
			port, roots, first := probeFixtureTLS(t, func(c net.Conn, r *bufio.Reader) {
				defer func() { finished <- struct{}{} }()
				if tc.name == "close" {
					io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
					return
				}
				io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: keep-alive\r\n\r\n")
				if tc.name == "dropped" {
					return
				}
				req, err := http.ReadRequest(r)
				if err != nil {
					return
				}
				defer req.Body.Close()
				if req.Host != "www.gstatic.com" || req.Method != "HEAD" || req.URL.RequestURI() != "/generate_204" {
					return
				}
				follow.Add(1)
				time.Sleep(45 * time.Millisecond)
				if tc.name == "second-error" {
					io.WriteString(c, "HTTP/1.1 503 Unavailable\r\nConnection: close\r\n\r\n")
					return
				}
				io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
			})
			p := newPool()
			defer p.cancel()
			p.dispatch = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			p.users["test"] = "test"
			e := newEngine(GroupPlan{Type: "smart", Tag: "S", Outbounds: []string{"test"}})
			p.engines = []*engine{e}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if tc.automatic {
				if !p.probe204(ctx, "test", roots) {
					t.Fatal("automatic single check failed")
				}
			} else {
				d, err := p.measureNodeTLS(ctx, "test", roots)
				if err != nil {
					t.Fatal(err)
				}
				row := result{}
				d.writeTo(row)
				_, hasWarm := row["warmDelay"]
				if hasWarm != tc.warm || row["delay"].(int) < 1 || tc.warm && d.warm < 40 {
					t.Fatalf("delay values: %#v", row)
				}
				if metric := e.metric("tcp", "test"); metric.Good != 1 || metric.Bad != 0 {
					t.Fatalf("non-primary samples recorded: %+v", metric)
				}
				t.Log(row)
			}
			select {
			case <-finished:
			case <-ctx.Done():
				t.Fatal("TLS fixture did not finish")
			}
			if first.Load() != 1 || (follow.Load() == 1) != tc.second {
				t.Fatalf("connections=%d follow-up=%d", first.Load(), follow.Load())
			}
		})
	}
}

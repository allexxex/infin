//go:build !infin_router

package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestFirstDelayBeforeReuse(t *testing.T) {
	for _, mode := range []string{"ok", "warm-timeout", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			second := make(chan struct{})
			release := make(chan struct{})
			port, roots, count := probeFixtureTLS(t, func(c net.Conn, r *bufio.Reader) {
				io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: keep-alive\r\n\r\n")
				req, err := http.ReadRequest(r)
				if err != nil || req.Method != "HEAD" {
					return
				}
				req.Body.Close()
				close(second)
				<-release
				io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n")
			})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			p := newPool()
			defer p.cancel()
			p.dispatch = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			p.users["N"] = "test"
			plan := GroupPlan{Type: "smart", Tag: "S", Outbounds: []string{"N"}}
			if mode == "warm-timeout" {
				plan.SmartProbe = &smartProbeConfig{smartProbeOptions: smartProbeOptions{TimeoutMS: 750}}
			}
			e := newEngine(plan)
			p.engines = []*engine{e}

			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			progress := make(chan nodeDelay, 2)
			done := make(chan struct{})
			var final nodeDelay
			var err error
			go func() {
				defer close(done)
				final, err = p.measureGroupNodeProgress(ctx, "N", roots, plan, func(first nodeDelay) { progress <- first })
			}()
			select {
			case <-second:
			case <-done:
				t.Fatalf("probe finished before warming: %v", err)
			case <-ctx.Done():
				t.Fatal("did not receive the second request")
			}
			var first nodeDelay
			select {
			case first = <-progress:
			default:
				t.Fatal("first result still blocked on the second HEAD")
			}
			if first.first <= 0 || first.warm != 0 || first.timing == nil || first.timing.Reuse != "pending" {
				t.Fatalf("bad initial delay: %+v", first)
			}
			if mode == "ok" {
				unblock()
			} else if mode == "cancel" {
				cancel()
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("probe did not stop")
			}
			if count.Load() != 1 || len(progress) != 0 || first.timing.Reuse != "pending" {
				t.Fatal("first result reissued or changed")
			}
			m := e.metric("tcp", "N")
			if mode == "cancel" {
				if !errors.Is(err, context.Canceled) || m.Good+m.Bad != 0 {
					t.Fatalf("cancelled sample reached Smart: %v, %+v", err, m)
				}
				return
			}
			want := "ok"
			if mode == "warm-timeout" {
				want = "timeout"
			}
			if err != nil || final.first != first.first || final.timing == nil || final.timing.Reuse != want || (final.warm > 0) != (mode == "ok") {
				t.Fatalf("lost first result after %s: %+v / %+v / %v", mode, final, final.timing, err)
			}
			if m.Good != 1 || m.Bad != 0 {
				t.Fatalf("expected one Smart sample, got %+v", m)
			}
		})
	}
}

func TestFirstDelayMustPass204(t *testing.T) {
	for _, want := range []string{"status", "timeout"} {
		t.Run(want, func(t *testing.T) {
			release := make(chan struct{})
			port, roots, _ := probeFixtureTLS(t, func(c net.Conn, _ *bufio.Reader) {
				if want == "timeout" {
					<-release
					return
				}
				io.WriteString(c, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n")
			})
			defer close(release)
			p := newPool()
			defer p.cancel()
			p.dispatch = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			p.users["N"] = "test"
			plan := GroupPlan{Type: "smart", SmartProbe: &smartProbeConfig{smartProbeOptions: smartProbeOptions{TimeoutMS: 750}}}
			d, err := p.measureGroupNodeProgress(t.Context(), "N", roots, plan, func(nodeDelay) { t.Fatal("unexpected first result") })
			if !errors.Is(err, errProbe) || d.failure != want || d.first != 0 {
				t.Fatalf("expected %s, got %+v / %v", want, d, err)
			}
		})
	}
}

func TestFirstDelayDefaultTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPool()
		defer p.cancel()
		p.users["N"] = "test"
		p.testCheck = func(ctx context.Context, _ string) bool { <-ctx.Done(); return false }
		start := time.Now()
		d, err := p.measureGroupNodeProgress(t.Context(), "N", nil, GroupPlan{}, func(nodeDelay) { t.Fatal("unexpected first result") })
		if !errors.Is(err, errProbe) || d.failure != "timeout" || time.Since(start) != 6*time.Second {
			t.Fatalf("unexpected timeout %+v / %v / %v", d, err, time.Since(start))
		}
	})
}

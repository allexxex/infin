// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
//go:build !infin_router

package tunnel

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type transferSpec struct {
	// Total application bytes for a single direction, not bytes per worker.
	Bytes   int64 `json:"bytes,omitempty"`
	Streams int   `json:"streams,omitempty"`
	Seconds int   `json:"seconds,omitempty"`
}

func (o transferSpec) normalize() (transferSpec, error) {
	if o.Bytes == 0 {
		o.Bytes = 4 << 20
	}
	if o.Streams == 0 {
		o.Streams = 1
	}
	if o.Seconds == 0 {
		o.Seconds = 23
	}
	if o.Bytes < 64<<10 || o.Bytes > 64<<20 || o.Streams < 1 || o.Streams > 8 || o.Seconds < 1 || o.Seconds > 23 {
		return o, errors.New("每项测速支持 64 KiB 到 64 MiB、1 到 8 个并发和 1 到 23 秒时限")
	}
	return o, nil
}

var errTransfer = errors.New("测速传输未完成")
var errThrottled = errors.New("测速站限流，请稍后重试")

// Publish speed only after the response passes the same checks as the UI.
// A result from an isolated preview must not affect the running pool.
func (p *pool) recordProbeSpeed(node string, metrics result, started time.Time) {
	speed, ok := metrics["bps"].(int64)
	if !ok || speed <= 0 {
		return
	}
	for _, e := range p.engines {
		if e.plan.Type == "smart" && slices.Contains(e.plan.Outbounds, node) {
			e.recordSpeedSince(node, speed, started)
		}
	}
}

// Track bytes handed to the transport separately from its write completion.
// A successful server can respond after reading the last byte while the
// caller's write goroutine has not yet run its WroteRequest trace.
type uploadBody struct {
	reader   io.Reader
	consumed atomic.Int64
}

func (r *uploadBody) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.consumed.Add(int64(n))
	return n, err
}

// The payload is fresh, generated test data. Never read any user files. A
// successful upload needs a complete request AND a 2xx response, not just a
// write to a local socket buffer. Redirects and automatic retries are disabled.
func (p *pool) transfer(ctx context.Context, node string, up bool, spec transferSpec, roots *x509.CertPool, direct probeDial) (result, error) {
	spec, err := spec.normalize()
	if err != nil {
		return nil, err
	}
	if direct == nil && p.users[node] == "" {
		return nil, badPlan
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(spec.Seconds)*time.Second)
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	tr := &http.Transport{
		TLSClientConfig:    &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DisableCompression: true, DisableKeepAlives: true, TLSHandshakeTimeout: 7 * time.Second, MaxResponseHeaderBytes: 64 << 10,
		DialContext: func(c context.Context, network, address string) (net.Conn, error) {
			if address != "speed.cloudflare.com:443" {
				return nil, badPlan
			}
			if direct != nil {
				return direct(c, network, address)
			}
			d, _ := encodeDest(address)
			conn, _, err := p.dial(c, node, 1, d)
			return conn, err
		},
	}
	defer tr.CloseIdleConnections()
	var wg sync.WaitGroup
	var first atomic.Int64
	var total atomic.Int64
	var throttled atomic.Bool
	start := time.Now()
	for i := 0; i < spec.Streams; i++ {
		share := spec.Bytes / int64(spec.Streams)
		if int64(i) < spec.Bytes%int64(spec.Streams) {
			share++
		}
		wg.Add(1)
		go func(bytes int64) {
			defer wg.Done()
			var request *http.Request
			var body *uploadBody
			var written chan error
			if up {
				body = &uploadBody{reader: io.LimitReader(rand.Reader, bytes)}
				written = make(chan error, 1)
				request, _ = http.NewRequestWithContext(ctx, http.MethodPost, "https://speed.cloudflare.com/__up", body)
				request.ContentLength = bytes
				request.Header.Set("Content-Type", "application/octet-stream")
				request = request.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) { written <- i.Err }}))
			} else {
				request, _ = http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://speed.cloudflare.com/__down?bytes=%d", bytes), nil)
			}
			request.Header.Set("Cache-Control", "no-store")
			response, err := tr.RoundTrip(request)
			if err != nil {
				cancel()
				return
			}
			defer response.Body.Close()
			first.CompareAndSwap(0, max(1, time.Since(start).Milliseconds()))
			if response.StatusCode == 429 {
				throttled.Store(true)
			}
			if up {
				// Reject an early 2xx while the request body is still outstanding.
				if response.StatusCode/100 != 2 || body.consumed.Load() != bytes {
					cancel()
					return
				}
				select {
				case err := <-written:
					if err != nil {
						cancel()
						return
					}
				case <-ctx.Done():
					return
				}
				if _, err := io.Copy(io.Discard, io.LimitReader(response.Body, 16384)); err != nil {
					cancel()
					return
				}
			} else {
				if response.StatusCode != 200 || response.ContentLength >= 0 && response.ContentLength != bytes || response.Header.Get("Content-Encoding") != "" {
					cancel()
					return
				}
				n, err := io.Copy(io.Discard, io.LimitReader(response.Body, bytes+1))
				if err != nil || n != bytes {
					cancel()
					return
				}
			}
			total.Add(bytes)
		}(share)
	}
	wg.Wait()
	elapsed := time.Since(start)
	if throttled.Load() {
		return nil, errThrottled
	}
	if ctx.Err() != nil || total.Load() != spec.Bytes || elapsed <= 0 {
		return nil, errTransfer
	}
	return result{"ok": true, "bytes": spec.Bytes, "streams": spec.Streams, "first": first.Load(), "ms": max(1, elapsed.Milliseconds()), "bps": int64(float64(spec.Bytes) / elapsed.Seconds())}, nil
}

func (p *pool) bandwidth(ctx context.Context, name string) (result, error) {
	return p.bandwidthTLS(ctx, name, nil)
}

// As with probe204, production uses system trust. Loopback tests can supply
// a private test CA without changing the machine's trust store.
func (p *pool) bandwidthTLS(ctx context.Context, name string, roots *x509.CertPool) (result, error) {
	return p.transfer(ctx, name, false, transferSpec{}, roots, nil)
}
func streamRate(r io.Reader, start time.Time) (result, error) {
	first := time.Since(start).Milliseconds()
	size, err := io.Copy(io.Discard, io.LimitReader(r, 4194304))
	elapsed := time.Since(start)
	if err != nil || size != 4194304 || elapsed <= 0 {
		return nil, errors.New("下载未完成")
	}
	return result{"ok": true, "bytes": size, "first": first, "ms": elapsed.Milliseconds(), "bps": int64(float64(size) / elapsed.Seconds())}, nil
}

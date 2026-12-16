// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"sync"
	"time"
)

// The router and Apple extension have no management API. Never send a
// probe through the device's default route or follow a redirect. Do not use
// the group's public listener here, as it would select a different member.
func (p *pool) probe204(ctx context.Context, node string, roots *x509.CertPool) bool {
	const address = "www.gstatic.com:443"
	dst, err := encodeDest(address)
	if err != nil {
		return false
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, target string) (net.Conn, error) {
			if target != address {
				return nil, badPlan
			}
			conn, _, err := p.dial(ctx, node, 1, dst)
			return conn, err
		},
		TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 8192,
	}
	defer transport.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://www.gstatic.com/generate_204", nil)
	if err != nil {
		return false
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusNoContent
}

func (p *pool) startNativeProbes() {
	// Skip the initial startup window, then share the concurrency cap across
	// all dynamic groups. Checking a profile never calls this method.
	sem := make(chan struct{}, 3)
	for _, e := range p.engines {
		if e.plan.Interval < 30 {
			continue
		}
		go func(e *engine) {
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			for {
				select {
				case <-p.ctx.Done():
					return
				case <-timer.C:
				}
				var wg sync.WaitGroup
				for _, node := range e.probeNodes() {
					select {
					case <-p.ctx.Done():
						return
					case sem <- struct{}{}:
					}
					wg.Add(1)
					go func(node string) {
						defer wg.Done()
						defer func() { <-sem }()
						ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
						defer cancel()
						start := time.Now()
						ok := p.probe204(ctx, node, nil)
						if p.ctx.Err() == nil {
							e.record("tcp", "", node, time.Since(start), ok)
						}
					}(node)
				}
				wg.Wait()
				timer.Reset(time.Duration(e.plan.Interval) * time.Second)
			}
		}(e)
	}
}

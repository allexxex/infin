// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"slices"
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

// The user explicitly requests manual checks. Test through the fixed private
// ingress, not a URL constructed from a node name. Names may contain slashes.
func (p *pool) measureNode(ctx context.Context, node string) (int, error) {
	if p.users[node] == "" {
		return 0, badPlan
	}
	active, stop := context.WithTimeout(ctx, 6*time.Second)
	defer stop()
	cancel := context.AfterFunc(p.ctx, stop)
	defer cancel()
	start := time.Now()
	ok := p.runCheck(active, node)
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if p.ctx.Err() != nil {
		return 0, p.ctx.Err()
	}
	for _, e := range p.engines {
		if e.plan.Type == "smart" && slices.Contains(e.plan.Outbounds, node) {
			e.record("tcp", "", node, elapsed, ok)
		}
	}
	if !ok {
		return 0, errProbe
	}
	return max(1, int(elapsed.Milliseconds())), nil
}

var errProbe = errors.New("节点延迟测试未通过")

func (p *pool) smartControl(ctx context.Context, group, action, node string, seconds int) error {
	if len(group) == 0 || seconds < 0 || seconds > 86400 {
		return badPlan
	}
	for _, e := range p.engines {
		if e.plan.Type != "smart" || e.plan.Tag != group {
			continue
		}
		if action == "test" {
			if !slices.Contains(e.plan.Outbounds, node) {
				return badPlan
			}
			_, err := p.measureNode(ctx, node)
			return err
		}
		return e.control(action, node, seconds)
	}
	return badPlan
}

// Periodic and first-use checks share a per-pool cap. They never use the
// policy group as their own upstream. In particular, first-use cannot recurse.
func (p *pool) probeRound(ctx context.Context, e *engine, names []string) int {
	var wg sync.WaitGroup
	var mu sync.Mutex
	count := 0
	for _, node := range names {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			wg.Wait()
			return count
		case p.probeSlots <- struct{}{}:
		}
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			defer func() { <-p.probeSlots }()
			if ctx.Err() != nil {
				return
			}
			child, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			start := time.Now()
			ok := p.runCheck(child, n)
			elapsed := time.Since(start)
			if ctx.Err() == nil {
				e.record("tcp", "", n, elapsed, ok)
				if ok {
					mu.Lock()
					count++
					mu.Unlock()
				}
			}
		}(node)
	}
	wg.Wait()
	return count
}

// All first requests share one round. With no usable sample, fail this round
// closed and let a later use try again instead of choosing an untested path.
func (p *pool) beforeUse(e *engine) bool {
	if !e.plan.EvaluateBeforeUse || e.plan.Type != "smart" {
		return true
	}
	e.firstCheck.Do(func() { e.firstReady = make(chan struct{}) })
	e.gateMu.Lock()
	if e.gatePass {
		e.gateMu.Unlock()
		return true
	}
	if e.gateRunning == false && time.Now().Before(e.gateRetry) {
		e.gateMu.Unlock()
		return false
	}
	if !e.gateRunning {
		e.gateRunning = true
		ch := e.firstReady
		go func() {
			ctx, cancel := context.WithTimeout(p.ctx, 8*time.Second)
			defer cancel()
			count := p.probeRound(ctx, e, e.probeNodes())
			e.gateMu.Lock()
			e.gatePass = count > 0
			e.gateRunning = false
			if count == 0 {
				e.gateRetry = time.Now().Add(3 * time.Second)
				e.firstReady = make(chan struct{})
			}
			close(ch)
			e.gateMu.Unlock()
		}()
	}
	ready := e.firstReady
	e.gateMu.Unlock()
	select {
	case <-p.ctx.Done():
		return false
	case <-ready:
	}
	e.gateMu.Lock()
	defer e.gateMu.Unlock()
	return e.gatePass
}

func (p *pool) startNativeProbes() { p.periodicProbes(p.ctx, 3*time.Second) }
func (p *pool) periodicProbes(parent context.Context, startDelay time.Duration) {
	for _, e := range p.engines {
		if e.plan.Interval < 30 {
			continue
		}
		go func(e *engine) {
			gap := time.Duration(e.plan.Interval) * time.Second
			first := startDelay
			if e.plan.EvaluateBeforeUse {
				first = gap
			}
			timer := time.NewTimer(first)
			defer timer.Stop()
			for {
				select {
				case <-parent.Done():
					return
				case <-timer.C:
					if e.plan.EvaluateBeforeUse {
						e.gateMu.Lock()
						ready := e.gatePass
						e.gateMu.Unlock()
						if !ready {
							p.beforeUse(e)
						} else {
							p.probeRound(parent, e, e.probeNodes())
						}
					} else {
						p.probeRound(parent, e, e.probeNodes())
					}
					timer.Reset(gap)
				}
			}
		}(e)
	}
}

type firstGate struct {
	gateMu                sync.Mutex
	gatePass, gateRunning bool
	gateRetry             time.Time
}

func (e *engine) initialStatus() string {
	if !e.plan.EvaluateBeforeUse {
		return "disabled"
	}
	e.gateMu.Lock()
	defer e.gateMu.Unlock()
	if e.gatePass {
		return "ready"
	}
	if e.gateRunning {
		return "checking"
	}
	if time.Now().Before(e.gateRetry) {
		return "retry"
	}
	return "waiting"
}
func (p *pool) runCheck(ctx context.Context, n string) bool {
	if p.testCheck != nil {
		return p.testCheck(ctx, n)
	}
	return p.probe204(ctx, n, nil)
}

// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// A proxy may resolve the test domain remotely. Track only timings the client
// really observed. In particular never resolve an end site locally just to fill
// a DNS column. Relay duration covers the SOCKS tunnel and its remote setup.
type probeDial func(context.Context, string, string) (net.Conn, error)
type probeStages struct {
	DNS     *int64 `json:"dnsMs,omitempty"`
	Connect int64  `json:"connectMs"`
	TLS     int64  `json:"tlsMs"`
	Wait    int64  `json:"waitMs"`
	Reuse   string `json:"reuse"`
	Direct  bool   `json:"direct,omitempty"`
}
type nodeDelay struct {
	first, warm int
	timing      *probeStages
}

func (d nodeDelay) writeTo(row map[string]any) {
	row["delay"] = d.first
	if d.warm > 0 {
		row["warmDelay"] = d.warm
	}
	if d.timing != nil {
		row["stages"] = d.timing
	}
}
func (p *pool) probe204(ctx context.Context, node string, roots *x509.CertPool) bool {
	_, _, ok := p.checkResponse(ctx, node, roots, false, nil)
	return ok
}

// The second HEAD is allowed on exactly the first connection. No transparent
// redial or redirect counts as reuse. Direct is an explicit, separate action.
func (p *pool) checkResponse(ctx context.Context, node string, roots *x509.CertPool, manual bool, direct probeDial) (time.Duration, nodeDelay, bool) {
	start := time.Now()
	const address = "www.gstatic.com:443"
	dst, err := encodeDest(address)
	if err != nil {
		return 0, nodeDelay{}, false
	}
	var dialed atomic.Bool
	var tlsStart, tlsDone, tunnel, firstByte, written, dnsStart, dnsDone atomic.Int64
	elapsed := func() int64 { return time.Since(start).Nanoseconds() }
	trace := &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) { dnsStart.Store(elapsed()) },
		DNSDone: func(i httptrace.DNSDoneInfo) {
			if i.Err == nil {
				dnsDone.Store(elapsed())
			}
		},
		TLSHandshakeStart: func() { tlsStart.Store(elapsed()) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				tlsDone.Store(elapsed())
			}
		},
		WroteRequest: func(i httptrace.WroteRequestInfo) {
			if i.Err == nil {
				written.Store(elapsed())
			}
		},
		GotFirstResponseByte: func() { firstByte.Store(elapsed()) },
	}
	tr := &http.Transport{
		DialContext: func(c context.Context, network, target string) (net.Conn, error) {
			if target != address || dialed.Swap(true) {
				return nil, badPlan
			}
			var conn net.Conn
			var e error
			if direct != nil {
				conn, e = direct(c, network, target)
			} else {
				conn, _, e = p.dial(c, node, 1, dst)
			}
			tunnel.Store(elapsed())
			return conn, e
		},
		TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DisableKeepAlives: !manual, DisableCompression: true, MaxResponseHeaderBytes: 8192,
	}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://www.gstatic.com/generate_204", nil)
	if err != nil {
		return 0, nodeDelay{}, false
	}
	initial := req
	if manual {
		initial = req.WithContext(httptrace.WithClientTrace(ctx, trace))
	}
	resp, err := tr.RoundTrip(initial)
	first := time.Since(start)
	if err != nil {
		return first, nodeDelay{}, false
	}
	resp.Body.Close()
	ok := resp.StatusCode == http.StatusNoContent
	if !manual || !ok {
		return first, nodeDelay{}, ok
	}
	ms := func(d int64) int64 { return max(0, (d+500000)/1000000) }
	st := &probeStages{Connect: ms(tunnel.Load()), TLS: ms(tlsDone.Load() - tlsStart.Load()), Wait: ms(firstByte.Load() - written.Load()), Direct: direct != nil, Reuse: "closed"}
	if ds, de := dnsStart.Load(), dnsDone.Load(); direct != nil && ds > 0 && de >= ds {
		dns := ms(de - ds)
		st.DNS = &dns
		st.Connect = ms(tunnel.Load() - (de - ds))
	}
	d := nodeDelay{first: max(1, int(first.Milliseconds())), timing: st}
	if resp.Close || ctx.Err() != nil {
		return first, d, true
	}
	var reused atomic.Bool
	next := req.Clone(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { reused.Store(info.Reused) }}))
	warmStart := time.Now()
	resp, err = tr.RoundTrip(next)
	warm := time.Since(warmStart)
	switch {
	case err != nil:
		st.Reuse = "lost"
		if ctx.Err() != nil {
			st.Reuse = "timeout"
		}
	default:
		resp.Body.Close()
		if !reused.Load() {
			st.Reuse = "lost"
		} else if resp.StatusCode != http.StatusNoContent {
			st.Reuse = "status"
		} else {
			d.warm = max(1, int(warm.Milliseconds()))
			st.Reuse = "ok"
		}
	}
	return first, d, true
}

// The user explicitly requests manual checks. Test through the fixed private
// ingress, not a URL constructed from a node name. Names may contain slashes.
func (p *pool) measureNode(ctx context.Context, node string) (nodeDelay, error) {
	return p.measureNodeTLS(ctx, node, nil)
}

func (p *pool) measureNodeTLS(ctx context.Context, node string, roots *x509.CertPool) (nodeDelay, error) {
	if p.users[node] == "" {
		return nodeDelay{}, badPlan
	}
	active, stop := context.WithTimeout(ctx, 6*time.Second)
	defer stop()
	cancel := context.AfterFunc(p.ctx, stop)
	defer cancel()
	started := time.Now()
	var elapsed time.Duration
	var d nodeDelay
	var ok bool
	if p.testCheck != nil {
		start := time.Now()
		ok = p.runCheck(active, node)
		elapsed = time.Since(start)
	} else {
		elapsed, d, ok = p.checkResponse(active, node, roots, true, nil)
		if d.warm > 0 {
			elapsed = time.Duration(d.warm) * time.Millisecond
		}
	}
	if ctx.Err() != nil {
		return nodeDelay{}, ctx.Err()
	}
	if p.ctx.Err() != nil {
		return nodeDelay{}, p.ctx.Err()
	}
	for _, e := range p.engines {
		if slices.Contains(e.plan.Outbounds, node) {
			e.addTest(node, elapsed, ok, started)
			e.observe("tcp", "", node, elapsed, ok, time.Now(), started)
		}
	}
	if !ok {
		return nodeDelay{}, errProbe
	}
	if d.first == 0 {
		d.first = max(1, int(elapsed.Milliseconds()))
	}
	return d, nil
}

var errProbe = errors.New("节点延迟测试未通过")

func (p *pool) smartControl(ctx context.Context, group, action, node string, seconds int) error {
	if len(group) == 0 || seconds < 0 || seconds > 86400 {
		return badPlan
	}
	for _, e := range p.engines {
		if e.plan.Tag != group {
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
	// A queued round belongs to one network. Stop both its active probes
	// and anyone waiting for an available slot after an interface change.
	if e.plan.Type == "smart" {
		e.mu.Lock()
		if e.probeNetwork == nil {
			e.probeNetwork, e.stopProbes = context.WithCancel(context.Background())
		}
		current := e.probeNetwork
		e.mu.Unlock()
		child, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(current, cancel)
		defer stop()
		defer cancel()
		ctx = child
	}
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
			started := time.Now()
			elapsed, ok := p.automaticTest(ctx, n)
			if ctx.Err() == nil {
				e.addTest(n, elapsed, ok, started)
				e.observe("tcp", "", n, elapsed, ok, time.Now(), started)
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
	if e.plan.Type != "smart" && (e.plan.OnDemand || e.plan.EvaluateBeforeUse || e.plan.Type == "urltest") {
		return p.testOnUse(e)
	}
	if !e.plan.EvaluateBeforeUse || e.plan.Type != "smart" {
		return true
	}
	e.gateMu.Lock()
	if e.firstReady == nil {
		e.firstReady = make(chan struct{})
	}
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
		rev := e.generation
		go func() {
			ctx, cancel := context.WithTimeout(p.ctx, 8*time.Second)
			defer cancel()
			count := p.probeRound(ctx, e, e.probeNodes())
			e.gateMu.Lock()
			stale := rev != e.generation
			if stale {
				count = 0
			}
			e.gatePass = count > 0
			e.gateRunning = false
			if count == 0 {
				if !stale {
					e.gateRetry = time.Now().Add(3 * time.Second)
				}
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

// Preserve the explicit global/per-group opt-in. For scheduled Smart
// groups, interval is ignored even if it is zero in an imported plan.
func (g groupPlan) probePeriod(global bool) time.Duration {
	if g.Type == "smart" && g.Scheduled {
		return 5 * time.Minute
	}
	if !global || g.OnDemand || g.Type == "urltest" || g.Interval < 30 {
		return 0
	}
	// Keep legacy global-only schedules at the interval the user enabled.
	return time.Duration(g.Interval) * time.Second
}

func (p *pool) periodicProbes(parent context.Context, startDelay time.Duration) {
	for _, e := range p.engines {
		gap := e.plan.probePeriod(startDelay >= 0)
		if gap == 0 {
			continue
		}
		go func(e *engine) {
			first := max(time.Duration(0), startDelay)
			if e.plan.EvaluateBeforeUse && !e.plan.Scheduled {
				first = gap
			}
			warming := e.plan.Scheduled
			changed := false
			var nextWake time.Time
			timer := time.NewTimer(first)
			defer timer.Stop()
			for {
				select {
				case <-parent.Done():
					return
				case <-e.probeWake:
					// Coalesce a burst of address and route changes. Background
					// recoveries run at most once every 15 seconds during churn.
					warming, changed = true, true
					timer.Reset(max(2*time.Second, time.Until(nextWake)))
				case <-timer.C:
					if changed {
						nextWake = time.Now().Add(15 * time.Second)
						changed = false
					}
					if e.plan.EvaluateBeforeUse {
						e.gateMu.Lock()
						ready := e.gatePass
						e.gateMu.Unlock()
						if warming || !ready {
							p.beforeUse(e)
						} else {
							p.probeRound(parent, e, e.probeNodes())
						}
					} else {
						p.probeRound(parent, e, e.probeNodes())
					}
					warming = false
					timer.Reset(gap)
				}
			}
		}(e)
	}
}

type firstGate struct {
	// Protected by engine.mu, unlike the readiness fields under gateMu.
	probeNetwork          context.Context
	stopProbes            context.CancelFunc
	probeWake             chan struct{}
	gateMu                sync.Mutex
	gatePass, gateRunning bool
	gateRetry             time.Time
	generation            uint64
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

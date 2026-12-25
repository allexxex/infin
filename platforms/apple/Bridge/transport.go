// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"io"
	"net"
	"time"
)

// Use only completed SOCKS CONNECT handshakes for the hedge timer. Application
// response samples include time spent waiting for the remote service.
func (e *engine) hedgeDelay(node string) time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	d := e.handshake[node]
	if d <= 0 || !e.freshDial(node, time.Now()) {
		return 400 * time.Millisecond
	}
	return min(2500*time.Millisecond, max(120*time.Millisecond, d+d/2))
}

// Relearn setup time after an idle hour. An old fast path must not
// cause a wave of unnecessary parallel attempts after a long sleep.
func (e *engine) freshDial(node string, now time.Time) bool {
	at := e.readMetric("tcp", node).DialAt
	return at.IsZero() || now.Sub(at) < time.Hour
}

func (e *engine) rememberDial(node string, d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rememberDialLocked(node, d, time.Now())
}

func (e *engine) rememberDialLocked(node string, d time.Duration, now time.Time) {
	if e.handshake == nil {
		e.handshake = make(map[string]time.Duration)
	}
	if old := e.handshake[node]; old > 0 && e.freshDial(node, now) {
		d = (old*3 + d) / 4
	}
	e.handshake[node] = max(d, time.Microsecond)
	e.metric("tcp", node).DialAt = now
}

// Publish a single coherent takeover. The handshake is over, but no
// application bytes have been sent yet. Do not synthesize a response sample.
func (e *engine) completedDial(site string, started time.Time, revision uint64, winner attempt, rank int, pending map[string]int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if revision != e.health.revision {
		return
	}
	e.rememberDialLocked(winner.node, now.Sub(winner.start), now)
	if rank == 0 || site == "" {
		return
	}
	a := e.sites["tcp:"+site]
	if a == nil || !a.Until.After(now) {
		return
	}
	for slow, i := range pending {
		if i < rank {
			// A newer parallel request may already have confirmed the path.
			if s := a.Samples[slow]; s != nil && !s.replied.Before(started) {
				continue
			}
			a.supersede(slow, now)
		}
	}
	if e.pin == "" && a.Member == "" {
		a.Member = winner.node
		why := a.Reason
		if why == "" {
			why = "备用线路接管"
		}
		e.decisionFor(a, "tcp", site, winner.node, why, 0, now)
		a.Reason = ""
	}
}

type attempt struct {
	proof exitProof
	node  string
	start time.Time
	conn  net.Conn
	err   error
}
type connectFunc func(context.Context, string) (net.Conn, error)

// Avoided routes must wait for all ordinary attempts to fail first.
func canHedgeNext(next, regular, total int) bool {
	return next < total && next != regular
}

// Only transport setup may race. Each result has exactly one owner: the
// receiver on this unbuffered channel, or the canceled dial goroutine.
func chooseConnection(parent context.Context, e *engine, site string, dial connectFunc) (attempt, bool) {
	return chooseConnectionFlow(parent, e, site, nil, exitBoth, func(ctx context.Context, n string, proof exitProof) (net.Conn, exitProof, error) {
		if !e.exit.valid(n, proof) {
			return nil, proof, errNoExit
		}
		conn, err := dial(ctx, n)
		return conn, proof, err
	})
}
func chooseConnectionFlow(parent context.Context, e *engine, site string, flow *flowRecord, want exitFamilies, dial func(context.Context, string, exitProof) (net.Conn, exitProof, error)) (attempt, bool) {
	defer flow.finish()
	started := time.Now()
	e.mu.Lock()
	var proof map[string]exitProof
	if e.exit != nil {
		proof = make(map[string]exitProof)
	}
	nodes, regular := e.orderProof("tcp", site, started, want, proof)
	revision := e.health.revision
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	results := make(chan attempt)
	// Give a third route a chance even if the first two are both silent.
	// Bound concurrency and never speculate across the manual avoid fence.
	const maxSetups = 3
	active := make(map[string]int, maxSetups)
	next := 0
	var timer *time.Timer
	var early <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
			timer = nil
		}
		early = nil
	}
	defer stopTimer()
	launch := func() {
		stopTimer()
		n := nodes[next]
		flow.step(n, "dial", len(active) > 0)
		active[n] = next
		next++
		if e.plan.Type == "smart" && len(active) < maxSetups && canHedgeNext(next, regular, len(nodes)) {
			timer = time.NewTimer(e.hedgeDelay(n))
			early = timer.C
		}
		go func() {
			r := attempt{node: n, start: time.Now()}
			r.conn, r.proof, r.err = dial(ctx, n, proof[n])
			select {
			case results <- r:
			case <-ctx.Done():
				if r.conn != nil {
					r.conn.Close()
				}
			}
		}()
	}
	if len(nodes) == 0 || ctx.Err() != nil {
		return attempt{}, false
	}
	launch()
	for {
		select {
		case <-ctx.Done():
			if parent.Err() == nil {
				for n := range active {
					flow.step(n, "timeout", false)
					e.observe("tcp", site, n, 0, false, time.Now(), started)
				}
			}
			return attempt{}, false
		case <-early:
			launch()
		case r := <-results:
			rank := active[r.node]
			delete(active, r.node)
			if r.err == nil && r.conn != nil && e.exit != nil {
				guarded := e.exit.attach(r.node, r.proof, r.conn)
				if guarded == nil {
					r.err = errNoExit
				} else {
					r.conn = guarded
				}
			}
			if r.err == nil && r.conn != nil {
				if ctx.Err() != nil {
					r.conn.Close()
					return attempt{}, false
				}
				if e.plan.Type == "smart" {
					e.completedDial(site, started, revision, r, rank, active)
				}
				flow.step(r.node, "winner", false)
				return r, true
			}
			if r.conn != nil {
				r.conn.Close()
			}
			if parent.Err() != nil {
				return attempt{}, false
			}
			flow.step(r.node, "failed", false)
			e.observe("tcp", site, r.node, 0, false, time.Now(), r.start)
			// An avoided candidate is eligible only when all unmarked
			// candidates have finished, even if a parallel dial fails first.
			if next < len(nodes) && (next != regular || len(active) == 0) {
				launch()
			} else if len(active) == 0 {
				return attempt{}, false
			}
		}
	}
}

const transferWindow = 1 << 20

// The receiver may intentionally read slowly (for example a paused
// video). Record time blocked delivering to the local core separately,
// and skip samples dominated by backpressure. No payload is retained.
type responseSink struct {
	dst     io.Writer
	blocked time.Duration
}

func (s *responseSink) Write(data []byte) (int, error) {
	before := time.Now()
	n, err := s.dst.Write(data)
	s.blocked += time.Since(before)
	return n, err
}
func (s responseSink) usable(elapsed time.Duration) bool {
	return s.blocked < 50*time.Millisecond || s.blocked < elapsed/4
}

// Only the first full MiB needs observation. Reuse the first-read scratch
// buffer while measuring, then leave the tail on the native copy path.
func forwardResponseBuffer(dst io.Writer, src io.Reader, first, scratch []byte, t0 time.Time, onSample func(time.Duration)) {
	if onSample == nil {
		if n, err := dst.Write(first); err == nil && n == len(first) {
			io.Copy(dst, src)
		}
		return
	}
	sink := responseSink{dst: dst}
	if n, err := sink.Write(first); err != nil || n != len(first) {
		return
	}
	if left := transferWindow - len(first); left > 0 {
		if n, err := io.CopyBuffer(&sink, io.LimitReader(src, int64(left)), scratch); err != nil || n < int64(left) {
			return
		}
	}
	if elapsed := time.Since(t0); sink.usable(elapsed) {
		onSample(elapsed)
	}
	io.Copy(dst, src)
}

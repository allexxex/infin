// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"io"
	"net"
	"time"
)

// Use only completed SOCKS CONNECT handshakes for the hedge timer. First-byte
// latency includes time spent waiting for the client to send its request.
func (e *engine) hedgeDelay(node string) time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	d := e.handshake[node]
	if d <= 0 {
		return 800 * time.Millisecond
	}
	return min(2500*time.Millisecond, max(120*time.Millisecond, d+d/2))
}

func (e *engine) rememberDial(node string, d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.handshake == nil {
		e.handshake = make(map[string]time.Duration)
	}
	if old := e.handshake[node]; old > 0 {
		d = (old*3 + d) / 4
	}
	e.handshake[node] = d
}

type attempt struct {
	node  string
	start time.Time
	conn  net.Conn
	err   error
}
type connectFunc func(context.Context, string) (net.Conn, error)

// Only transport setup may race. Each result has exactly one owner: the
// receiver on this unbuffered channel, or the canceled dial goroutine.
func chooseConnection(parent context.Context, e *engine, site string, dial connectFunc) (attempt, bool) {
	nodes, regular := e.orderedCandidates("tcp", site)
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	results := make(chan attempt)
	active := make(map[string]int, 2)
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
		active[n] = next
		next++
		if e.plan.Type == "smart" && len(active) == 1 && next < len(nodes) && next != regular {
			timer = time.NewTimer(e.hedgeDelay(n))
			early = timer.C
		}
		go func() {
			r := attempt{node: n, start: time.Now()}
			r.conn, r.err = dial(ctx, n)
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
					e.record("tcp", site, n, 0, false)
				}
			}
			return attempt{}, false
		case <-early:
			launch()
		case r := <-results:
			rank := active[r.node]
			delete(active, r.node)
			if r.err == nil && r.conn != nil {
				if ctx.Err() != nil {
					r.conn.Close()
					return attempt{}, false
				}
				if e.plan.Type == "smart" {
					e.rememberDial(r.node, time.Since(r.start))
					for slow, i := range active {
						if i < rank {
							e.lostRace(site, slow)
						}
					}
				}
				return r, true
			}
			if r.conn != nil {
				r.conn.Close()
			}
			if parent.Err() != nil {
				return attempt{}, false
			}
			e.record("tcp", site, r.node, 0, false)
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

// Time from the first response byte to the first full MiB. Small replies
// never become speed samples. The tail can use the platform fast copy path.
func forwardResponse(dst io.Writer, src io.Reader, first []byte, t0 time.Time, onSample func(time.Duration)) {
	if n, err := dst.Write(first); err != nil || n != len(first) {
		return
	}
	if onSample != nil {
		if _, err := io.CopyN(dst, src, int64(transferWindow-len(first))); err != nil {
			return
		}
		onSample(time.Since(t0))
	}
	io.Copy(dst, src)
}

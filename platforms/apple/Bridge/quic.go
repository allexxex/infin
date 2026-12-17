// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"math"
	"time"
)

// Transport counters refer to the outer session shared by streams and
// datagrams. They don't describe the loss of an individual site's packets.
type quicCounters struct {
	Name     string `json:"name"`
	ID       uint64 `json:"id"`
	Sent     uint64 `json:"sent"`
	Lost     uint64 `json:"lost"`
	Received uint64 `json:"received"`
	MinUs    int64  `json:"minUs"`
	RTTUs    int64  `json:"rttUs"`
	JitterUs int64  `json:"jitterUs"`
	Active   bool   `json:"active"`
}
type quicPoint struct {
	at         time.Time
	sent, lost uint64
}
type quicWindow struct {
	latest         quicCounters
	marks          []quicPoint
	observed, seen time.Time
	sent, lost     uint64
}

const (
	quicInterval   = 4 * time.Second
	quicHorizon    = 2 * time.Minute
	quicMinPackets = 64
)

func (p *pool) registerQUIC(name string, e *engine) {
	if e.plan.Type != "smart" {
		return
	}
	if p.quicUsers == nil {
		p.quicUsers = map[string][]*engine{}
	}
	p.quicUsers[name] = append(p.quicUsers[name], e)
}

func (p *pool) monitorQUIC(ctx context.Context, read func(context.Context) ([]quicCounters, error)) {
	if len(p.quicUsers) == 0 || read == nil {
		return
	}
	go func() {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			t := time.Now()
			child, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			rows, err := read(child)
			cancel()
			if ctx.Err() != nil {
				return
			}
			wait := 12 * time.Second
			if err != nil {
				wait = 45 * time.Second
			} else {
				for _, sample := range rows {
					if tag := p.quicAliases[sample.Name]; tag != "" {
						sample.Name = tag
					}
					for _, e := range p.quicUsers[sample.Name] {
						if e.observeQUIC(sample, t) && sample.Active {
							wait = quicInterval
						}
					}
				}
			}
			timer.Reset(wait)
		}
	}()
}

// Keep a rolling, bounded window. quic-go can retract a loss decision when
// a delayed ACK arrives. Never subtract unsigned counters before comparing.
func (e *engine) observeQUIC(sample quicCounters, now time.Time) bool {
	if sample.ID == 0 || sample.Sent == 0 || sample.Lost > sample.Sent || sample.RTTUs < 0 || sample.MinUs < 0 || sample.JitterUs < 0 {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.priority[sample.Name]; !ok || now.Before(e.networkChanged) {
		return false
	}
	if e.quic == nil {
		e.quic = make(map[string]*quicWindow)
	}
	w := e.quic[sample.Name]
	if w != nil && (sample.ID < w.latest.ID || now.Before(w.seen)) {
		return false
	}
	if w == nil || sample.ID != w.latest.ID {
		rebase := w == nil && !e.networkChanged.IsZero()
		w = &quicWindow{latest: quicCounters{ID: sample.ID}}
		e.quic[sample.Name] = w
		if rebase {
			// The first observation after changing networks may still describe
			// an old session. Only count traffic after this boundary.
			w.latest = sample
			w.seen = now
			return true
		}
	}
	last := w.latest
	if sample.Sent < last.Sent || sample.Received < last.Received {
		return false
	}
	w.latest = sample
	if sample.Sent == last.Sent && sample.Received == last.Received && sample.Lost == last.Lost {
		return false
	}
	if sample.Sent == last.Sent && sample.Received == last.Received && w.observed.IsZero() {
		return false
	}
	cut := now.Add(-quicHorizon)
	for len(w.marks) > 0 && w.marks[0].at.Before(cut) {
		w.marks = w.marks[1:]
	}
	if len(w.marks) >= 32 {
		w.marks = w.marks[len(w.marks)-31:]
	}
	if len(w.marks) == 0 || sample.Sent > last.Sent {
		w.marks = append(w.marks, quicPoint{now, last.Sent, last.Lost})
	}
	base := w.marks[0]
	w.sent = sample.Sent - base.sent
	w.lost = 0
	if sample.Lost > base.lost {
		w.lost = min(w.sent, sample.Lost-base.lost)
	}
	w.seen = now
	// Revisions without new sends may adjust the penalty but must not
	// extend the lifetime of a stale sample.
	if sample.Sent > last.Sent {
		w.observed = now
	}
	return true
}

func (w *quicWindow) valid(now time.Time) bool {
	return w != nil && !w.observed.IsZero() && !now.Before(w.observed) && now.Sub(w.observed) < quicHorizon
}
func (w *quicWindow) penalty(now time.Time) float64 {
	if !w.valid(now) || w.sent < quicMinPackets || w.lost == 0 {
		return 0
	}
	// This is a separate transport-quality signal, never a synthetic
	// UDP transaction failure or a TCP retransmission measurement.
	return min(1500., 5000*float64(w.lost)/float64(w.sent)) * math.Exp(-now.Sub(w.observed).Seconds()/60)
}
func (w *quicWindow) report(now time.Time) result {
	row := result{"at": millis(w.observed), "sent": w.sent, "lost": w.lost, "active": w.latest.Active}
	if w.sent >= quicMinPackets {
		row["lossRatio"] = float64(w.lost) / float64(w.sent)
		row["penaltyMs"] = w.penalty(now)
	}
	if w.latest.RTTUs > 0 && w.latest.MinUs > 0 {
		row["rttMs"] = float64(w.latest.RTTUs) / 1e3
		row["minMs"] = float64(w.latest.MinUs) / 1e3
		row["deviationMs"] = float64(w.latest.JitterUs) / 1e3
	}
	return row
}

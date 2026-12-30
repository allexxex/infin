package main

import (
	"context"
	"hash/fnv"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"
)

type availability struct {
	started time.Time
	at      time.Time
	ms      int
	pass    bool
}
type groupHealth struct {
	// Accessed only under engine.mu. Availability comes from a complete test
	// round. A single failed website is not a group-wide availability check.
	latest      map[string]availability
	tested      time.Time
	selected    string
	events      []result
	roundDone   chan struct{}
	revision    uint64
	failedRound bool
}

func (g GroupPlan) validTestParams() bool {
	if !g.normalizeExit() {
		return false
	}
	if g.SmartProbe != nil && (g.Type != "smart" || !g.SmartProbe.valid(g.Outbounds)) {
		return false
	}
	if g.TimeoutMS < 0 || g.TimeoutMS > 600000 {
		return false
	}
	if g.Strategy != "" && (g.Type != "load-balance" || g.Strategy != "random" && g.Strategy != "persistent" && g.Strategy != "round-robin") {
		return false
	}
	if g.Type == "smart" && (g.OnDemand || g.TimeoutMS > 0) {
		return false
	}
	if g.Scheduled && g.Type != "smart" {
		return false
	}
	return true
}
func (e *engine) siteKey(host string) string {
	if e.plan.Type == "load-balance" && e.plan.Strategy == "persistent" {
		return strings.TrimSuffix(strings.ToLower(host), ".")
	}
	return service(host)
}
func (e *engine) acceptSample(v availability) bool {
	return v.pass && (e.plan.TimeoutMS == 0 || v.ms < e.plan.TimeoutMS)
}
func (e *engine) hasPassing() bool {
	for _, n := range e.plan.Outbounds {
		if e.acceptSample(e.health.latest[n]) {
			return true
		}
	}
	return false
}
func (e *engine) addTest(name string, d time.Duration, ok bool, started time.Time) {
	if e.plan.Type == "smart" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if started.Before(e.networkChanged) || started.Before(e.health.latest[name].started) {
		return
	}
	if e.health.latest == nil {
		e.health.latest = map[string]availability{}
	}
	e.health.latest[name] = availability{started, time.Now(), max(1, int(d.Milliseconds())), ok}
	e.health.failedRound = !e.hasPassing()
}
func (e *engine) selectBest(candidate []string, now time.Time) string {
	selected := candidate[0]
	if e.plan.Type == "urltest" {
		best := e.health.latest[selected]
		for _, n := range candidate[1:] {
			if v := e.health.latest[n]; e.acceptSample(v) && (!e.acceptSample(best) || v.ms < best.ms) {
				selected = n
				best = v
			}
		}
		prev := e.health.selected
		for _, n := range candidate {
			if n != prev {
				continue
			}
			prior := e.health.latest[prev]
			if e.acceptSample(prior) && prior.ms <= best.ms+e.plan.Tolerance {
				selected = prev
			}
			break
		}
	}
	if prev := e.health.selected; selected != prev {
		if prev != "" && !e.plan.NoAlert {
			events := e.health.events
			if len(events) >= 12 {
				events = append([]result{}, events[len(events)-11:]...)
			}
			e.health.events = append(events, result{"at": now.UnixMilli(), "from": prev, "to": selected})
		}
		e.health.selected = selected
	}
	return selected
}

// Choose an available head. Keep unavailable paths as last-resort fallbacks
// for setup errors only, and never replay the client's payload. Legacy infin
// profiles keep round robin unless they explicitly choose another strategy.
func (e *engine) availableOrder(out []string, netw, host string, now time.Time) ([]string, int) {
	e.expireControls(now)
	if e.pin != "" {
		return []string{e.pin}, 1
	}
	category := func(n string) int {
		if _, skip := e.avoid[n]; skip {
			return 3
		}
		if e.readMetric(netw, n).Blocked.After(now) {
			return 2
		}
		if len(e.health.latest) != 0 && !e.acceptSample(e.health.latest[n]) {
			return 1
		}
		return 0
	}
	sort.SliceStable(out, func(i, j int) bool { return category(out[i]) < category(out[j]) })
	size := 1
	for size < len(out) && category(out[size]) == category(out[0]) {
		size++
	}
	regular := len(out) - len(e.avoid)
	if e.plan.Type == "load-balance" {
		start := 0
		switch e.plan.Strategy {
		case "random":
			start = rand.IntN(size)
		case "persistent":
			h := fnv.New64a()
			h.Write([]byte(strings.TrimSuffix(strings.ToLower(host), ".")))
			start = int(h.Sum64() % uint64(size))
		default:
			start = e.next % size
			e.next = (start + 1) % size
		}
		head := append([]string{}, out[:start]...)
		copy(out[:size], out[start:size])
		copy(out[size-start:size], head)
		e.health.selected = out[0]
	} else {
		promoteRoute(out, e.selectBest(out[:size], now))
	}
	return out, regular
}
func (p *pool) automaticTest(ctx context.Context, n string, plan GroupPlan) (time.Duration, bool) {
	target := plan.probeTarget(n)
	child, cancel := context.WithTimeout(ctx, target.timeout(5*time.Second))
	defer cancel()
	if p.testCheck != nil {
		start := time.Now()
		ok := p.runCheck(child, n)
		return time.Since(start), ok
	}
	first, d, ok := p.checkProbeTarget(child, n, nil, true, nil, target.URL)
	if d.warm > 0 {
		return time.Duration(d.warm) * time.Millisecond, ok
	}
	return first, ok
}

// Wait only on first use when requested. Subsequent stale entries start one
// background refresh, continuing to serve the last complete round.
func (p *pool) testOnUse(e *engine) bool {
	e.mu.Lock()
	g := &e.health
	if e.pin != "" && activeControl(e.pinEnd, time.Now()) {
		e.mu.Unlock()
		return true
	}
	interval := time.Duration(e.plan.Interval) * time.Second
	if interval <= 0 {
		interval = 600 * time.Second
	}
	if g.failedRound && interval > 3*time.Second {
		interval = 3 * time.Second
	}
	wait := e.plan.EvaluateBeforeUse && (g.tested.IsZero() || g.failedRound)
	if time.Since(g.tested) < interval {
		e.mu.Unlock()
		return !wait
	}
	if g.roundDone == nil {
		g.roundDone = make(chan struct{})
		go p.automaticRound(e, g.roundDone, g.revision)
	}
	done := g.roundDone
	e.mu.Unlock()
	if !wait {
		return true
	}
	select {
	case <-p.ctx.Done():
		return false
	case <-time.After(8 * time.Second):
		return false
	case <-done:
		e.mu.Lock()
		defer e.mu.Unlock()
		return !e.health.tested.IsZero() && !e.health.failedRound
	}
}
func (p *pool) automaticRound(e *engine, done chan struct{}, revision uint64) {
	defer close(done)
	names := e.probeNodes()
	rows := make([]availability, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		p.prepareChain(p.ctx, n)
		select {
		case p.probeSlots <- struct{}{}:
		case <-p.ctx.Done():
			wg.Wait()
			return
		}
		wg.Add(1)
		go func() {
			defer func() { <-p.probeSlots; wg.Done() }()
			started := time.Now()
			elapsed, ok := p.automaticTest(p.ctx, n, e.plan)
			rows[i] = availability{started, time.Now(), max(1, int(elapsed.Milliseconds())), ok}
		}()
	}
	wg.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	g := &e.health
	if g.revision != revision || g.roundDone != done || p.ctx.Err() != nil {
		return
	}
	previous := g.latest
	g.latest = make(map[string]availability, len(names))
	for i, n := range names {
		// Prefer the already completed measurement when clock ticks tie.
		if prior := previous[n]; !prior.started.Before(rows[i].started) {
			g.latest[n] = prior
			continue
		}
		g.latest[n] = rows[i]
		if e.acceptSample(rows[i]) {
			s := e.metric("tcp", n)
			s.Blocked = time.Time{}
			s.Streak = 0
		}
	}
	g.tested = time.Now()
	g.failedRound = !e.hasPassing()
	g.roundDone = nil
}
func (p *pool) monitorNetwork() {
	if len(p.engines) == 0 {
		return
	}
	watch := watchNetwork()
	initial := observeNetwork().Key
	p.exits.start()
	go func() {
		defer watch.close()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		revision := watch.start
		for {
			select {
			case <-p.ctx.Done():
				return
			case <-watch.wake:
			case <-ticker.C:
			}
			current := watch.source.revision.Load()
			next := observeNetwork().Key
			if next != initial || current != revision {
				initial, revision = next, current
				p.exits.invalidate()
				if p.linkSample != nil {
					p.linkSample("", time.Now(), "reset")
				}
				for _, e := range p.engines {
					e.invalidateNetwork()
				}
			}
		}
	}()
}

// Do not carry decisions from the previous network over to the new one.
// Keep user-set overrides. An in-flight test is discarded by its generation.
func (e *engine) invalidateNetwork() {
	e.mu.Lock()
	e.health = groupHealth{revision: e.health.revision + 1}
	e.networkChanged = time.Now()
	clear(e.samples)
	clear(e.quic)
	clear(e.sites)
	clear(e.networks)
	clear(e.transfers)
	clear(e.handshake)
	clear(e.recent)
	e.exploreIn["tcp"] = 3
	e.exploreIn["udp"] = 3
	e.next = 0
	e.probeCount = 0
	cancel := e.stopProbes
	e.probeNetwork, e.stopProbes = nil, nil
	e.mu.Unlock()
	e.gateMu.Lock()
	e.generation++
	e.gatePass = false
	e.gateRetry = time.Time{}
	if !e.gateRunning && e.firstReady != nil {
		e.firstReady = make(chan struct{})
	}
	e.gateMu.Unlock()
	if cancel != nil {
		cancel()
	}
	// Only a Smart group explicitly scheduled for background tests has
	// this channel. All other plans retain their existing privacy settings.
	select {
	case e.probeWake <- struct{}{}:
	default:
	}
}

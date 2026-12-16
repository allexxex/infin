package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

// GroupPlan stays outside the exported sing-box JSON. The standalone selector
// remains a valid manual fallback when clients do not run the local sidecar.
type GroupPlan struct {
	Tag       string
	Type      string
	Outbounds []string
	Interval  int
	Tolerance int
	Priority  string
}

type priorityRule struct {
	name   *regexp.Regexp
	factor float64
}

var priorityNumber = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?|\.[0-9]+)$`)
var badPriority = errors.New("Smart 优先级须为 正则:正数，分号分隔，最多 32 条、4096 字节")

// The last colon separates the factor; patterns can include colons or (?i:...).
// Resolve matches at configuration time, never on the connection path.
func parsePriority(raw string) ([]priorityRule, error) {
	if len(raw) > 4096 || strings.Count(raw, ";") >= 32 {
		return nil, badPriority
	}
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var rules []priorityRule
	for _, field := range strings.Split(raw, ";") {
		i := strings.LastIndexByte(field, ':')
		if i < 1 {
			return nil, badPriority
		}
		pattern, number := strings.TrimSpace(field[:i]), strings.TrimSpace(field[i+1:])
		if pattern == "" || !priorityNumber.MatchString(number) {
			return nil, badPriority
		}
		factor, err := strconv.ParseFloat(number, 64)
		if err != nil || !(factor > 0) || math.IsInf(factor, 0) {
			return nil, badPriority
		}
		name, err := regexp.Compile(pattern)
		if err != nil {
			return nil, badPriority
		}
		rules = append(rules, priorityRule{name, factor})
	}
	return rules, nil
}
func validatePriority(raw string) error {
	_, err := parsePriority(raw)
	return err
}
func priorityFor(rules []priorityRule, node string) float64 {
	for _, rule := range rules {
		if rule.name.MatchString(node) {
			return rule.factor
		}
	}
	return 1
}

type measure struct {
	Ms                float64
	Good, Bad, Streak int
	Last, Blocked     time.Time
	LossRatio         float64
	LossAt            time.Time
	FirstMiB          time.Duration
	Used, LastProbe   uint64
}
type affinity struct {
	Member    string
	Until     time.Time
	Failed    map[string]time.Time
	Late      string
	LateUntil time.Time
}
type engine struct {
	plan       GroupPlan
	mu         sync.Mutex
	samples    map[string]*measure
	sites      map[string]*affinity
	next       int
	priority   map[string]float64
	handshake  map[string]time.Duration
	transfers  map[string]*transferHistory
	round      uint64
	probeCount int
}

func newEngine(p GroupPlan) *engine {
	e := &engine{
		plan: p, samples: map[string]*measure{}, sites: map[string]*affinity{},
		priority: map[string]float64{}, handshake: map[string]time.Duration{},
		transfers: map[string]*transferHistory{},
	}
	rules, _ := parsePriority(p.Priority) // Already validated by pool.configure.
	for _, name := range p.Outbounds {
		e.priority[name] = priorityFor(rules, name)
	}
	return e
}
func service(host string) string {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if net.ParseIP(h) != nil {
		return h
	}
	if base, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
		h = base
	}
	switch h {
	case "youtube.com", "google.com", "googleapis.com", "gstatic.com", "googlevideo.com", "recaptcha.net", "ytimg.com":
		return "@google"
	case "live.com", "microsoft.com", "microsoftonline.com", "office.com", "outlook.com", "sharepoint.com":
		return "@ms"
	case "chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com":
		return "@openai"
	}
	return h
}
func (e *engine) metric(netw, name string) *measure {
	k := netw + "\x00" + name
	if e.samples[k] == nil {
		e.samples[k] = &measure{}
	}
	return e.samples[k]
}
func (m *measure) recency(now time.Time) float64 {
	if m.Last.IsZero() {
		return 0
	}
	return math.Exp(-now.Sub(m.Last).Seconds() / 240)
}
func (m *measure) delayScore(now time.Time) float64 {
	weight := m.recency(now)
	baseline := 350.
	if m.Ms > 0 {
		baseline += (m.Ms - 350) * weight
	}
	return baseline + weight*math.Min(2400, 650*float64(m.Streak))
}
func (e *engine) score(netw, node string, now time.Time) float64 {
	m := e.metric(netw, node)
	ms := m.delayScore(now)
	if netw == "udp" && m.Last.IsZero() {
		// An untested UDP path can borrow latency, not TCP retransmissions.
		ms = e.metric("tcp", node).delayScore(now)
	}
	if netw == "tcp" && !m.LossAt.IsZero() {
		// One percent observed retransmission adds 50 ms. Stale observations
		// fade even when no fresh traffic is routed to this exit.
		ms += 5000 * m.LossRatio * math.Exp(-now.Sub(m.LossAt).Seconds()/240)
	}
	return math.Min(math.MaxFloat64/2, ms*e.priority[node])
}
func (e *engine) recordLoss(node string, ratio float64) {
	if e.plan.Type != "smart" || math.IsNaN(ratio) || ratio < 0 || ratio > 1 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	m := e.metric("tcp", node)
	m.LossRatio, m.LossAt = ratio, time.Now()
}

// A late handshake is not a failed request. Prefer the winner briefly for
// this destination only, without disabling the old route for other sites.
func (e *engine) lostRace(site, node string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a := e.sites["tcp:"+site]; a != nil && site != "" {
		a.Late, a.LateUntil = node, time.Now().Add(30*time.Second)
		if a.Member == node {
			a.Member = ""
		}
	}
}

func (e *engine) record(netw, site, node string, elapsed time.Duration, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	s := e.metric(netw, node)
	k := netw + ":" + site
	var a *affinity
	if site != "" {
		a = e.sites[k]
		s.Used++
	}
	if !ok {
		s.Bad++
		s.Streak++
		exp := min(s.Streak, 5)
		s.Blocked = now.Add(time.Duration(4<<exp) * time.Second)
		if a != nil {
			a.Failed[node] = now.Add(2 * time.Minute)
			if a.Member == node {
				a.Member = ""
			}
		}
	} else {
		ms := max(1., float64(elapsed.Microseconds())/1000)
		w := 0.80 * s.recency(now)
		if s.Good == 0 {
			w = 0
		}
		s.Ms = s.Ms*w + ms*(1-w)
		s.Good++
		s.Streak = 0
		s.Blocked = time.Time{}
		if site != "" && a != nil {
			delete(a.Failed, node)
			if a.Member == "" || a.Member == node {
				a.Member = node
				a.Until = now.Add(time.Hour)
			}
		}
	}
	s.Last = now
}

// Retain hourly minima over the past day, independent of the one-hour
// affinity. Check individual timestamps too, so a stale fast result never
// penalizes a site after the window expires. No payload or URL is retained.
type transferBest struct {
	at      int64
	elapsed time.Duration
}
type transferHistory struct {
	best                                   [25]transferBest
	last                                   time.Time
	suspect, avoid                         string
	suspectUntil, avoidUntil, limitedUntil time.Time
	reference                              time.Duration
}

func (h *transferHistory) observe(now time.Time, elapsed time.Duration) time.Duration {
	h.last = now
	sec := now.Unix()
	b := &h.best[sec/3600%int64(len(h.best))]
	if b.elapsed == 0 || b.at/3600 != sec/3600 || elapsed <= b.elapsed {
		*b = transferBest{sec, elapsed}
	}
	best := elapsed
	for _, sample := range h.best {
		if sample.at > sec-86400 && sample.elapsed > 0 && sample.elapsed < best {
			best = sample.elapsed
		}
	}
	return best
}

func (e *engine) recordTransfer(site, node string, elapsed time.Duration) {
	if e.plan.Type != "smart" || site == "" || elapsed <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	e.metric("tcp", node).FirstMiB = elapsed
	h := e.transfers[site]
	if h == nil {
		if len(e.transfers) >= 4096 {
			// Evict expired data first. Bound memory even under a stream of
			// unique hosts, including on phones and routers.
			for name, v := range e.transfers {
				if now.Sub(v.last) >= 24*time.Hour {
					delete(e.transfers, name)
				}
			}
			if len(e.transfers) >= 4096 {
				for name := range e.transfers {
					delete(e.transfers, name)
					break
				}
			}
		}
		h = &transferHistory{}
		e.transfers[site] = h
	}
	best := h.observe(now, elapsed)
	slow := elapsed/3 >= best && elapsed-best >= 200*time.Millisecond
	if h.limitedUntil.After(now) {
		if !slow {
			h.limitedUntil = time.Time{}
		}
		return
	}
	if h.avoidUntil.After(now) {
		if node == h.avoid {
			// An older stream can finish after we start trying the backup.
			if !slow {
				h.avoid = ""
				h.avoidUntil = time.Time{}
			}
			return
		}
		if slow && h.reference > 0 && elapsed >= h.reference-h.reference/3 {
			// A second exit is similarly slow. Release the original one and
			// stop chasing exits until the site recovers or the pause ends.
			h.avoid, h.avoidUntil = "", time.Time{}
			h.limitedUntil = now.Add(10 * time.Minute)
			if a := e.sites["tcp:"+site]; a != nil {
				a.Member = ""
			}
		} else {
			// The independent comparison found a better path. Late responses
			// on other flows cannot retroactively undo that comparison.
			h.reference = 0
		}
		return
	}
	if !slow {
		h.suspect = ""
		return
	}
	if h.suspect == node && h.suspectUntil.After(now) {
		h.suspect = ""
		h.avoid, h.avoidUntil = node, now.Add(10*time.Minute)
		h.reference = elapsed
	} else {
		h.suspect, h.suspectUntil = node, now.Add(10*time.Minute)
	}
}

// Only new flows can change exits. Never replay payloads after a successful
// CONNECT, and never replace a failed member with an implicit direct route.
func (e *engine) order(netw, site string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	out := append([]string(nil), e.plan.Outbounds...)
	if e.plan.Type == "load-balance" {
		start := e.next % len(out)
		e.next = (start + 1) % len(out)
		out = append(out[start:], out[:start]...)
	}
	k := netw + ":" + site
	a := e.sites[k]
	smart := e.plan.Type == "smart"
	if smart && (a == nil || !a.Until.After(now)) {
		if len(e.sites) >= 4096 {
			for key, v := range e.sites {
				if !v.Until.After(now) {
					delete(e.sites, key)
				}
			}
			if len(e.sites) >= 4096 {
				for key := range e.sites {
					delete(e.sites, key)
					break
				}
			}
		}
		a = &affinity{Until: now.Add(time.Hour), Failed: map[string]time.Time{}}
		e.sites[k] = a
	}
	// Resolve each candidate once. Fast sorting must not repeatedly compute
	// exponentials for every comparison in large groups.
	type rank struct {
		level int
		score float64
	}
	ranks := make(map[string]rank, len(out))
	h := e.transfers[site]
	for _, tag := range out {
		var r rank
		if e.metric(netw, tag).Blocked.After(now) || (smart && a.Failed[tag].After(now)) {
			r.level = 2
		} else if smart && netw == "tcp" && ((a.Late == tag && a.LateUntil.After(now)) ||
			(h != nil && h.avoid == tag && h.avoidUntil.After(now))) {
			// A usable slow path still outranks a broken path.
			r.level = 1
		}
		if smart {
			r.score = e.score(netw, tag, now)
		}
		ranks[tag] = r
	}
	sort.SliceStable(out, func(i, j int) bool {
		x, y := ranks[out[i]], ranks[out[j]]
		if x.level != y.level {
			return x.level < y.level
		}
		return x.score < y.score
	})
	if smart {
		if prior, exists := ranks[a.Member]; exists && prior.level == 0 && prior.score <= ranks[out[0]].score*1.2+float64(e.plan.Tolerance) {
			for i, v := range out {
				if v == a.Member {
					copy(out[1:i+1], out[:i])
					out[0] = v
					break
				}
			}
		}
		a.Member = out[0]
	}
	return out
}

// Automatic probes sample a bounded mix. Real traffic contributes to recent
// use; probes themselves never make a route popular. The oldest half cycles
// even if every new connection uses the same exits. Manual tests bypass this.
func (e *engine) probeNodes() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := append([]string(nil), e.plan.Outbounds...)
	if e.plan.Type == "smart" && len(out) > 12 {
		type activity struct{ used, last uint64 }
		stats := make(map[string]activity, len(out))
		for _, name := range out {
			tcp, udp := e.metric("tcp", name), e.metric("udp", name)
			stats[name] = activity{tcp.Used + udp.Used, tcp.LastProbe}
			tcp.Used /= 2
			udp.Used /= 2
		}
		sort.SliceStable(out, func(i, j int) bool { return stats[out[i]].used > stats[out[j]].used })
		hot := 0
		for hot < 6 && stats[out[hot]].used > 0 {
			hot++
		}
		cold := out[hot:]
		sort.SliceStable(cold, func(i, j int) bool { return stats[cold[i]].last < stats[cold[j]].last })
		out = out[:12]
		e.round++
		for _, name := range out {
			e.metric("tcp", name).LastProbe = e.round
		}
	}
	e.probeCount = len(out)
	return out
}

func (e *engine) snapshot() result {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	members := []result{}
	for _, n := range e.plan.Outbounds {
		row := result{"name": n, "priority": e.priority[n]}
		for _, proto := range []string{"tcp", "udp"} {
			m := e.metric(proto, n)
			values := result{"ms": int(math.Round(m.Ms)), "good": m.Good, "failed": m.Bad, "paused": m.Blocked.After(now)}
			if e.plan.Type == "smart" {
				values["score"] = math.Round(e.score(proto, n, now))
				if proto == "tcp" {
					values["firstMiBMs"] = m.FirstMiB.Milliseconds()
					if !m.LossAt.IsZero() {
						values["lossRatio"] = m.LossRatio
					}
				}
			}
			row[proto] = values
		}
		members = append(members, row)
	}
	sites := 0
	for _, a := range e.sites {
		if a.Until.After(now) && a.Member != "" {
			sites++
		}
	}
	slow, limited := 0, 0
	for _, h := range e.transfers {
		if h.avoidUntil.After(now) {
			slow++
		}
		if h.limitedUntil.After(now) {
			limited++
		}
	}
	return result{"tag": e.plan.Tag, "type": e.plan.Type, "sites": sites, "members": members, "probeCount": e.probeCount, "slowSites": slow, "siteLimited": limited}
}
func (t *target) monitor(ctx context.Context) {
	sem := make(chan struct{}, 3)
	for _, e := range t.pool.engines {
		if e.plan.Interval < 30 {
			continue
		}
		go func(e *engine) {
			for {
				var wg sync.WaitGroup
				for _, n := range e.probeNodes() {
					select {
					case sem <- struct{}{}:
					case <-ctx.Done():
						return
					}
					wg.Add(1)
					go func(n string) {
						defer wg.Done()
						defer func() { <-sem }()
						if !validTag(n) {
							return
						}
						start := time.Now()
						v, err := t.call(ctx, http.MethodGet, "/proxies/"+url.PathEscape(n)+"/delay?timeout=5000&url="+url.QueryEscape("https://www.gstatic.com/generate_204"), nil)
						var d struct{ Delay *int }
						ok := err == nil && json.Unmarshal(v, &d) == nil && d.Delay != nil && *d.Delay >= 0
						dt := time.Since(start)
						if ok {
							dt = time.Duration(*d.Delay) * time.Millisecond
						}
						if ctx.Err() == nil {
							e.record("tcp", "", n, dt, ok)
						}
					}(n)
				}
				wg.Wait()
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Duration(e.plan.Interval) * time.Second):
				}
			}
		}(e)
	}
}

var badPlan = errors.New("动态策略须引用同名手动选择组，成员只能是已启用的独立代理节点")

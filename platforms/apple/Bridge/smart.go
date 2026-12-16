// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"errors"
	"math"
	"math/rand/v2"
	"net"

	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

// groupPlan stays outside the exported sing-box JSON. The standalone selector
// remains a valid manual fallback when clients do not run the local sidecar.
type groupPlan struct {
	Tag               string
	Type              string
	Outbounds         []string
	Interval          int
	Tolerance         int
	Priority          string
	EvaluateBeforeUse bool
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
	Ms                         float64
	Good, Bad, Streak          int
	Last, Blocked              time.Time
	LossRatio                  float64
	LossAt                     time.Time
	FirstMiB                   time.Duration
	Used, LastProbe            uint64
	Speed                      int64
	SpeedAt                    time.Time
	LastFault, FirstHigh       string
	FaultAt, HighAt, HealthyAt time.Time
	High                       int
	MultiHigh                  bool
}

// Keep latency samples per destination. A node can be excellent for one
// service and slow for another. Allocate only for routes actually measured.
type siteSample struct {
	ms                       float64
	last, slowAt, avoidUntil time.Time
	slow                     int
	candidate                float64
}

type affinity struct {
	Member         string
	Until          time.Time
	Failed         map[string]time.Time
	Late           string
	LateUntil      time.Time
	Samples        map[string]*siteSample
	Chosen, Reason string
}

type networkAffinity struct {
	member string
	until  time.Time
	failed map[string]time.Time
	// Corroborate failures of the same node across different IPs.
	lastIP, lastNode string
	lastFault        time.Time
}

type decision struct {
	at                              int64
	site, network, from, to, reason string
	ms                              int64
}

type engine struct {
	plan       groupPlan
	mu         sync.Mutex
	samples    map[string]*measure
	sites      map[string]*affinity
	networks   map[string]*networkAffinity
	next       int
	priority   map[string]float64
	handshake  map[string]time.Duration
	transfers  map[string]*transferHistory
	round      uint64
	probeCount int
	firstGate
	firstCheck sync.Once
	firstReady chan struct{}
	pin        string
	pinEnd     time.Time
	avoid      map[string]time.Time
	decisions  []decision
	exploreIn  map[string]int
}

func newEngine(p groupPlan) *engine {
	e := &engine{
		plan: p, samples: map[string]*measure{}, sites: map[string]*affinity{}, networks: map[string]*networkAffinity{},
		priority: map[string]float64{}, handshake: map[string]time.Duration{}, transfers: map[string]*transferHistory{},
		avoid: map[string]time.Time{}, exploreIn: map[string]int{"tcp": 3, "udp": 3},
	}
	rules, _ := parsePriority(p.Priority)
	for _, name := range p.Outbounds {
		e.priority[name] = priorityFor(rules, name)
	}
	return e
}

// The supported country suffixes are derived from
// https://www.google.com/supported_domains . Do not group arbitrary
// google.<suffix> domains or websites on shared hosting services.
var googleDomains = func() map[string]bool {
	m := map[string]bool{}
	for prefix, suffixes := range map[string]string{
		"google.":     "com.ad.ae.al.am.as.at.az.ba.be.bf.bg.bi.bj.bs.bt.by.ca.cd.cf.cg.ch.ci.cl.cm.cn.cv.cz.de.dj.dk.dm.dz.ee.es.fi.fm.fr.ga.ge.gg.gl.gm.gr.gy.hn.hr.ht.hu.ie.im.iq.is.it.je.jo.ki.kg.kz.la.li.lk.lt.lu.lv.md.me.mg.mk.ml.mn.mu.mv.mw.ne.nl.no.nr.nu.pl.pn.ps.pt.ro.ru.rw.sc.se.sh.si.sk.sn.so.sm.sr.st.td.tg.tl.tm.tn.to.tt.vu.ws.rs.cat",
		"google.co.":  "ao.bw.ck.cr.id.il.in.jp.ke.kr.ls.ma.mz.nz.th.tz.ug.uk.uz.ve.vi.za.zm.zw",
		"google.com.": "af.ag.ar.au.bd.bh.bn.bo.br.bz.co.cu.cy.do.ec.eg.et.fj.gh.gi.gt.hk.jm.kh.kw.lb.ly.mm.mt.mx.my.na.ng.ni.np.om.pa.pe.pg.ph.pk.pr.py.qa.sa.sb.sg.sl.sv.tj.tr.tw.ua.uy.vc.vn",
	} {
		for _, suffix := range strings.Split(suffixes, ".") {
			m[prefix+suffix] = true
		}
	}
	return m
}()

func service(host string) string {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if net.ParseIP(h) != nil {
		return h
	}
	if base, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
		h = base
	}
	if googleDomains[h] {
		return "@google"
	}
	switch h {
	case "youtube.com", "youtu.be", "youtube-nocookie.com", "googleapis.com", "gstatic.com", "googlevideo.com", "recaptcha.net", "ytimg.com":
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
	return e.siteScore(netw, node, now, nil)
}

func (e *engine) siteScore(netw, node string, now time.Time, local *siteSample) float64 {
	m := e.metric(netw, node)
	ms := m.delayScore(now)
	if netw == "udp" && m.Last.IsZero() {
		// Never inherit TCP retransmissions or failures on a UDP flow.
		t := e.metric("tcp", node)
		if t.Ms > 0 && t.Streak == 0 {
			ms = t.delayScore(now)
		}
	}
	if local != nil && local.ms > 0 {
		// Recent site measurements outweigh generic probe results. Preserve
		// any active node-wide failure penalty until a success clears it.
		w := .8 * math.Exp(-now.Sub(local.last).Seconds()/1200)
		ms = ms*(1-w) + local.ms*w
	}
	if netw == "tcp" {
		if m.Speed > 0 {
			// A 4-MiB manual test is only a hint. Cap its influence at 8%
			// in either direction and let it fade. Do not synthesize a site.
			bias := math.Log2((1<<20)/float64(m.Speed)) / 3
			ms *= 1 + .08*min(1., max(-1., bias))*math.Exp(-now.Sub(m.SpeedAt).Seconds()/600)
		}
		if !m.LossAt.IsZero() {
			ms += 5000 * m.LossRatio * math.Exp(-now.Sub(m.LossAt).Seconds()/240)
		}
	}
	return math.Min(math.MaxFloat64/2, ms*e.priority[node])
}
func (e *engine) recordSpeed(node string, bps int64) {
	if e.plan.Type != "smart" || bps <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.priority[node]; !ok {
		return
	}
	m := e.metric("tcp", node)
	m.Speed, m.SpeedAt = bps, time.Now()
}

func (e *engine) expireControls(now time.Time) {
	if !e.pinEnd.IsZero() && !now.Before(e.pinEnd) {
		e.pin = ""
		e.pinEnd = time.Time{}
	}
	for n, t := range e.avoid {
		if !t.IsZero() && !now.Before(t) {
			delete(e.avoid, n)
		}
	}
}

// Session-only controls never rewrite the strategy group. A pin is strict,
// whereas an avoided node remains a last-resort option if all others fail.
func (e *engine) control(action, node string, seconds int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	invalid := errors.New("Smart 临时操作无效，请检查组、节点和有效时间")
	if e.plan.Type != "smart" || seconds < 0 || seconds > 86400 {
		return invalid
	}
	if action == "reset" {
		if node != "" || seconds != 0 {
			return invalid
		}
		e.pin = ""
		e.pinEnd = time.Time{}
		clear(e.avoid)
		return nil
	}
	if _, ok := e.priority[node]; !ok || node == "" {
		return invalid
	}
	var until time.Time
	if seconds > 0 {
		until = time.Now().Add(time.Duration(seconds) * time.Second)
	}
	switch action {
	case "pin":
		e.pin, e.pinEnd = node, until
		delete(e.avoid, node)
	case "avoid":
		if e.pin == node {
			e.pin = ""
			e.pinEnd = time.Time{}
		}
		e.avoid[node] = until
	case "unavoid":
		delete(e.avoid, node)
	default:
		return invalid
	}
	return nil
}

func (e *engine) decisionFor(a *affinity, netw, site, node, reason string, ms int64, now time.Time) {
	if site == "" || a == nil {
		return
	}
	if a.Chosen == node {
		if ms > 0 {
			for i := len(e.decisions) - 1; i >= 0; i-- {
				d := &e.decisions[i]
				if d.site == site && d.network == netw {
					if d.to == node {
						d.ms = ms
					}
					break
				}
			}
		}
		return
	}
	if len(e.decisions) >= 80 {
		copy(e.decisions, e.decisions[1:])
		e.decisions = e.decisions[:79]
	}
	e.decisions = append(e.decisions, decision{now.UnixMilli(), site, netw, a.Chosen, node, reason, ms})
	a.Chosen = node
}

func (e *engine) networkFor(netw, site string, now time.Time) *networkAffinity {
	if net.ParseIP(site) == nil {
		return nil
	}
	id := asnSite(site)
	if id == "" {
		return nil
	}
	key := netw + ":" + id
	v := e.networks[key]
	if v == nil || !v.until.After(now) {
		if len(e.networks) >= 1024 {
			for key, item := range e.networks {
				if !item.until.After(now) {
					delete(e.networks, key)
				}
			}
			if len(e.networks) >= 1024 {
				for key := range e.networks {
					delete(e.networks, key)
					break
				}
			}
		}
		v = &networkAffinity{until: now.Add(time.Hour)}
		e.networks[key] = v
	}
	return v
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
		a.Reason = "建立连接慢"
		a.Late, a.LateUntil = node, time.Now().Add(30*time.Second)
		if a.Member == node {
			a.Member = ""
		}
	}
}

func (a *affinity) suspend(node, reason string, until time.Time) {
	if len(a.Failed) >= 32 {
		for k := range a.Failed {
			if k != node {
				delete(a.Failed, k)
				break
			}
		}
	}
	a.Failed[node] = until
	if a.Member == node {
		a.Member = ""
		a.Reason = reason
	}
}

// A single late reply cannot move a site, much less other sites.
// Require two unusually slow replies on the same path in a short window.
func (a *affinity) learn(node string, ms, baseline, tolerance float64, now time.Time) bool {
	if a.Samples == nil {
		a.Samples = map[string]*siteSample{}
	}
	s := a.Samples[node]
	if s == nil {
		if len(a.Samples) >= 16 {
			for n := range a.Samples {
				if n != a.Member {
					delete(a.Samples, n)
					break
				}
			}
		}
		s = &siteSample{}
		a.Samples[node] = s
	}
	if s.ms > 0 && now.Sub(s.last) < time.Hour {
		baseline = s.ms
	}
	if baseline <= 0 {
		baseline = 350
	}
	if ms >= 3000 || ms > 1.3*baseline+max(25., tolerance) {
		if s.slow == 0 || now.Sub(s.slowAt) > 2*time.Minute {
			s.slow = 1
			s.slowAt = now
			s.candidate = ms
			return false
		}
		s.slow++
		s.slowAt = now
		s.ms = (ms + s.candidate) / 2
		s.last = now
		s.avoidUntil = now.Add(2 * time.Minute)
		return false
	}
	if s.ms > 0 {
		ms = .65*s.ms + .35*ms
	}
	s.ms, s.last = ms, now
	s.slow = 0
	s.avoidUntil = time.Time{}
	return true
}

func (e *engine) record(netw, site, node string, elapsed time.Duration, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	s := e.metric(netw, node)
	smart := e.plan.Type == "smart"
	var a *affinity
	var as *networkAffinity
	if site != "" {
		s.Used++
		if smart {
			a = e.sites[netw+":"+site]
			as = e.networkFor(netw, site, now)
		}
	}
	if !ok {
		s.Bad++
		if a != nil {
			a.suspend(node, "连接失败", now.Add(2*time.Minute))
		}
		if smart && site != "" {
			if as != nil {
				// An IP-specific outage must not evict an entire network.
				if as.lastNode == node && as.lastIP != site && now.Sub(as.lastFault) < 2*time.Minute {
					if as.failed == nil {
						as.failed = map[string]time.Time{}
					}
					as.failed[node] = now.Add(2 * time.Minute)
					if as.member == node {
						as.member = ""
					}
				}
				as.lastNode, as.lastIP, as.lastFault = node, site, now
				return
			}
			// Escalate to a group-wide cooldown only on independent evidence.
			shared := s.LastFault != "" && s.LastFault != site && now.Sub(s.FaultAt) < 2*time.Minute
			s.LastFault, s.FaultAt = site, now
			if !shared {
				return
			}
		}
		s.Streak++
		s.Blocked = now.Add(time.Duration(4<<min(s.Streak, 5)) * time.Second)
		s.Last = now
		return
	}

	ms := max(1., float64(elapsed.Microseconds())/1000)
	s.Good++
	s.Streak = 0
	s.LastFault = ""
	s.Blocked = time.Time{}
	if smart && ms >= 3000 {
		if now.Sub(s.HighAt) > 2*time.Minute {
			s.High = 0
		}
		if s.High == 0 {
			s.FirstHigh, s.MultiHigh = site, false
		}
		s.High++
		s.HighAt = now
		s.MultiHigh = s.MultiHigh || s.FirstHigh != site
		if s.High >= 3 && (site == "" || s.MultiHigh || now.Sub(s.HealthyAt) >= 2*time.Minute) {
			s.Blocked = now.Add(60 * time.Second)
		}
	} else {
		s.High = 0
		s.HealthyAt = now
	}
	learn := true
	if a != nil {
		delete(a.Failed, node)
		learn = a.learn(node, ms, s.Ms, float64(e.plan.Tolerance), now)
		if a.Member == "" || a.Member == node || a.Chosen == node {
			if e.pin == "" {
				a.Member = node
			}
			a.Until = now.Add(time.Hour)
			reason := a.Reason
			if reason == "" {
				reason = "备用线路接管"
			}
			e.decisionFor(a, netw, site, node, reason, int64(math.Round(ms)), now)
			a.Reason = ""
		}
	}
	if as != nil {
		if as.lastNode == node {
			as.lastNode = ""
		}
		delete(as.failed, node)
		if as.member == "" && e.pin == "" {
			as.member = node
		}
		as.until = now.Add(time.Hour)
	}
	if !learn {
		return
	}
	w := .80 * s.recency(now)
	if s.Ms == 0 {
		w = 0
	}
	if smart && site != "" && s.Ms > 0 {
		// Real site samples move the shared baseline gently. Large changes
		// are kept in the site's own model. Direct probes remain independent.
		ms = min(ms, s.Ms*1.2)
	}
	s.Ms = s.Ms*w + ms*(1-w)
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

// Only new flows can change exits. Never replay application data.
func (e *engine) order(netw, site string) []string {
	nodes, _ := e.orderedCandidates(netw, site)
	return nodes
}

// Return a consistent snapshot of the order and the boundary before
// temporarily avoided nodes. A slow usable handshake must finish first.
func (e *engine) orderedCandidates(netw, site string) ([]string, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	out := append([]string(nil), e.plan.Outbounds...)
	if len(out) == 0 {
		return out, len(out)
	}
	if e.plan.Type != "smart" {
		if e.plan.Type == "load-balance" {
			start := e.next % len(out)
			e.next = (start + 1) % len(out)
			out = append(out[start:], out[:start]...)
		}
		sort.SliceStable(out, func(i, j int) bool {
			return !e.metric(netw, out[i]).Blocked.After(now) && e.metric(netw, out[j]).Blocked.After(now)
		})
		return out, len(out)
	}
	e.expireControls(now)
	k := netw + ":" + site
	a := e.sites[k]
	if a == nil || !a.Until.After(now) {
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
	if e.pin != "" {
		e.decisionFor(a, netw, site, e.pin, "临时固定", 0, now)
		return []string{e.pin}, 1
	}
	as := e.networkFor(netw, site, now)
	type rank struct {
		known bool
		level int
		score float64
		why   string
	}
	ranks := make(map[string]rank, len(out))
	regular := len(out)
	h := e.transfers[site]
	for _, tag := range out {
		m := e.metric(netw, tag)
		local := a.Samples[tag]
		r := rank{score: e.siteScore(netw, tag, now, local), known: m.Good > 0}
		if netw == "udp" && m.Good == 0 {
			r.known = e.metric("tcp", tag).Good > 0
		}
		// A measured route receives a modest preference outside first-use
		// evaluation. Do not let stale success hide severe retransmissions.
		if !r.known && !e.plan.EvaluateBeforeUse {
			r.score *= 1.1
		}
		_, avoid := e.avoid[tag]
		switch {
		case avoid:
			regular--
			r.level, r.why = 3, "临时避开"
		case m.Blocked.After(now) && m.High >= 3:
			r.level, r.why = 2, "持续高延迟"
		case m.Blocked.After(now) || a.Failed[tag].After(now):
			r.level, r.why = 2, "连接失败"
		case as != nil && as.failed[tag].After(now):
			r.level, r.why = 2, "同网络多个地址失败"
		case netw == "tcp" && a.Late == tag && a.LateUntil.After(now):
			r.level, r.why = 1, "建立连接慢"
		case netw == "tcp" && h != nil && h.avoid == tag && h.avoidUntil.After(now):
			r.level, r.why = 1, "下载持续变慢"
		case local != nil && local.avoidUntil.After(now):
			r.level, r.why = 1, "站点连续慢响应"
		}
		ranks[tag] = r
	}
	sort.SliceStable(out, func(i, j int) bool {
		x, y := ranks[out[i]], ranks[out[j]]
		if x.level != y.level {
			return x.level < y.level
		}
		if e.plan.EvaluateBeforeUse && x.known != y.known {
			return x.known
		}
		return x.score < y.score
	})
	best := ranks[out[0]]
	prior := a.Member
	if as != nil && as.member != "" && ranks[as.member].level == 0 {
		prior = as.member
	}
	reason := "首次择优"
	selected := out[0]
	if prev, ok := ranks[prior]; ok && prev.level == 0 && (!e.plan.EvaluateBeforeUse || !best.known || prev.known) && prev.score <= best.score*1.2+float64(e.plan.Tolerance) {
		selected = prior
		if as != nil && as.member == selected {
			reason = "同自治系统复用"
		}
	} else if a.Chosen == "" && prior == "" && best.level == 0 {
		// A bounded, jittered opportunity to try a close alternative. Draw
		// once per new site, never once per simultaneous connection.
		end := 1
		limit := min(best.score*1.15+5, best.score*1.2+float64(e.plan.Tolerance))
		for end < len(out) {
			next := ranks[out[end]]
			if next.level != 0 || next.score > limit || (e.plan.EvaluateBeforeUse && best.known && !next.known) {
				break
			}
			end++
		}
		if end > 1 {
			if e.exploreIn[netw] <= 0 {
				selected = out[1+rand.IntN(end-1)]
				reason = "尝试近优线路"
				e.exploreIn[netw] = 1 + rand.IntN(4)
			} else {
				e.exploreIn[netw]--
			}
		}
	}
	if a.Chosen != "" && a.Chosen != selected {
		switch {
		case a.Reason != "":
			reason = a.Reason
		case ranks[a.Chosen].why != "":
			reason = ranks[a.Chosen].why
		case netw == "tcp" && h != nil && h.limitedUntil.After(now):
			reason = "多线均慢，恢复择优"
		case as != nil && as.member == selected:
			reason = "同自治系统复用"
		default:
			reason = "其他线路评分更优"
		}
	}
	if selected != out[0] {
		for i, n := range out {
			if n == selected {
				copy(out[1:i+1], out[:i])
				out[0] = selected
				break
			}
		}
	}
	if as != nil && (as.member == "" || ranks[as.member].level == 0 || as.failed[as.member].After(now)) {
		as.member = selected
	}
	a.Member = selected
	a.Reason = ""
	e.decisionFor(a, netw, site, selected, reason, 0, now)
	return out, regular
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

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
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
					if m.Speed > 0 {
						values["bps"] = m.Speed
					}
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
	e.expireControls(now)
	avoided := []string{}
	deadlines := map[string]int64{}
	for _, n := range e.plan.Outbounds {
		if t, ok := e.avoid[n]; ok {
			avoided = append(avoided, n)
			deadlines[n] = millis(t)
		}
	}
	decisions := make([]result, 0, len(e.decisions))
	for i := len(e.decisions) - 1; i >= 0; i-- {
		d := e.decisions[i]
		decisions = append(decisions, result{"at": d.at, "site": d.site, "network": d.network, "from": d.from, "to": d.to, "reason": d.reason, "ms": d.ms})
	}
	return result{"initialCheck": e.initialStatus(), "pinned": e.pin, "pinnedUntil": millis(e.pinEnd), "avoided": avoided, "avoidUntil": deadlines, "decisions": decisions, "tag": e.plan.Tag, "type": e.plan.Type, "sites": sites, "members": members, "probeCount": e.probeCount, "slowSites": slow, "siteLimited": limited}
}

var badPlan = errors.New("动态策略须引用同名手动选择组，成员只能是已启用的独立代理节点")

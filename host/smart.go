package main

import (
	"errors"
	"math"
	"math/rand/v2"
	"net"

	"regexp"
	"slices"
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
	ExitSources                  []string      `json:"exitSources,omitempty"` // original Smart member for each compiled chain path
	IncludeExitCountries         exitCountries `json:"includeExitCountries,omitempty"`
	ExcludeExitCountries         exitCountries `json:"excludeExitCountries,omitempty"`
	Tag                          string
	Type                         string
	Outbounds                    []string
	Interval                     int
	Tolerance                    int
	Priority                     string
	EvaluateBeforeUse            bool
	Strategy                     string
	TimeoutMS                    int
	SmartProbe                   *smartProbeConfig `json:"smartProbe,omitempty"`
	OnDemand, Scheduled, NoAlert bool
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
	ProbeStart                 time.Time
	DialAt                     time.Time
	Ms                         float64
	Silences                   uint64
	Good, Bad, Streak          int
	Last, FailedAt, Blocked    time.Time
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
	baseline                 float64
	superseded               time.Time
	replied, quietUntil      time.Time
	ms                       float64
	last, slowAt, avoidUntil time.Time
	slow                     int
	candidate                float64
}

type affinity struct {
	// Confirm a broad per-site first-response bottleneck independently
	// of body throughput, transport failures and other destinations.
	Settled        string
	SettledUntil   time.Time
	AllFailedUntil time.Time
	Member         string
	Until          time.Time
	Failed         map[string]time.Time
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

const recentSeconds = 300

// Lazily allocated per active member. Aggregate successes in one-second
// buckets without retaining destinations, individual packets or connections.
type recentSuccess struct {
	buckets [recentSeconds]uint32
	second  int64
	count   int
	order   uint64
}

func (r *recentSuccess) advance(second int64) {
	if second < r.second || second-r.second >= recentSeconds {
		clear(r.buckets[:])
		r.count = 0
	} else {
		for t := r.second + 1; t <= second; t++ {
			i := t % recentSeconds
			r.count -= int(r.buckets[i])
			r.buckets[i] = 0
		}
	}
	r.second = second
}

type engine struct {
	exit           *exitGuard
	quic           map[string]*quicWindow
	plan           GroupPlan
	udpNodes       []string // immutable; nil means no transport restrictions
	health         groupHealth
	networkChanged time.Time
	telemetry      map[string]string
	mu             sync.Mutex
	samples        map[string]*measure
	sites          map[string]*affinity
	networks       map[string]*networkAffinity
	next           int
	priority       map[string]float64
	handshake      map[string]time.Duration
	transfers      map[string]*transferHistory
	round          uint64
	probeCount     int
	firstGate
	firstReady chan struct{}
	pin        string
	pinEnd     time.Time
	avoid      map[string]time.Time
	decisions  []decision
	exploreIn  map[string]int
	recent     map[string]*recentSuccess
	successSeq uint64
}

func newEngine(p GroupPlan) *engine {
	e := &engine{
		plan: p, telemetry: map[string]string{}, samples: map[string]*measure{}, sites: map[string]*affinity{}, networks: map[string]*networkAffinity{},
		priority: map[string]float64{}, handshake: map[string]time.Duration{}, transfers: map[string]*transferHistory{},
		avoid: map[string]time.Time{}, exploreIn: map[string]int{"tcp": 3, "udp": 3},
	}
	if p.Type == "smart" && p.Scheduled {
		e.probeWake = make(chan struct{}, 1)
	}
	rules, _ := parsePriority(p.Priority)
	for i, name := range p.Outbounds {
		label := name
		if i < len(p.ExitSources) {
			label = p.ExitSources[i]
		}
		e.priority[name] = priorityFor(rules, label)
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
	// The private part of the public suffix list includes googleapis.com.
	// Keep API service names with Google explicitly, while leaving the PSL
	// in effect for independently hosted apps like web.app and appspot.com.
	if googleDomains[h] || strings.HasSuffix(h, ".googleapis.com") {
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

// Ranking must not register a measurement for an untried route.
func (e *engine) readMetric(netw, name string) *measure {
	if m := e.samples[netw+"\x00"+name]; m != nil {
		return m
	}
	return &measure{}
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
	if m.Streak == 0 {
		return baseline
	}
	return baseline + math.Exp(-now.Sub(m.FailedAt).Seconds()/240)*math.Min(2400, 650*float64(m.Streak))
}

func (e *engine) score(netw, node string, now time.Time) float64 {
	return e.siteRank(netw, node, now, nil, e.readMetric(netw, node)).score
}

type smartRank struct {
	known, protocolKnown, tcpHint bool
	level                         int
	score, siteMs, lossMs, quicMs float64
	why                           string
}

func (e *engine) siteRank(netw, node string, now time.Time, local *siteSample, m *measure) smartRank {
	fresh := m.Good > 0 && now.Sub(m.Last) < time.Hour
	r := smartRank{known: fresh, protocolKnown: fresh}
	ms := m.delayScore(now)
	if netw == "udp" && (m.Last.IsZero() || !r.known) {
		// Never inherit TCP retransmissions or failures on a UDP flow.
		t := e.readMetric("tcp", node)
		hint := t.Good > 0 && now.Sub(t.Last) < time.Hour && t.Streak == 0
		r.known = r.known || hint
		if now.Sub(m.FailedAt) >= time.Hour && t.Ms > 0 && hint {
			r.tcpHint = true
			ms = t.delayScore(now)
		}
	}
	if local != nil && local.ms > 0 && now.Sub(local.last) < time.Hour {
		// Recent site measurements outweigh generic probe results. Preserve
		// any active node-wide failure penalty until a success clears it.
		w := .8 * math.Exp(-now.Sub(local.last).Seconds()/1200)
		ms = ms*(1-w) + local.ms*w
		r.siteMs = local.ms
	}
	if netw == "tcp" {
		if m.Speed > 0 {
			// A 4-MiB manual test is only a hint. Cap its influence at 8%
			// in either direction and let it fade. Do not synthesize a site.
			bias := math.Log2((1<<20)/float64(m.Speed)) / 3
			ms *= 1 + .08*min(1., max(-1., bias))*math.Exp(-now.Sub(m.SpeedAt).Seconds()/600)
		}
		if !m.LossAt.IsZero() {
			r.lossMs = 5000 * m.LossRatio * math.Exp(-now.Sub(m.LossAt).Seconds()/240)
			ms += r.lossMs
		}
	}
	r.quicMs = e.quic[node].penalty(now)
	ms += r.quicMs
	r.score = math.Min(math.MaxFloat64/2, ms*e.priority[node])
	return r
}
func (e *engine) recordSpeed(node string, bps int64) {
	e.recordSpeedSince(node, bps, time.Time{})
}
func (e *engine) recordSpeedSince(node string, bps int64, started time.Time) {
	if e.plan.Type != "smart" || bps <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.priority[node]; !ok || (!started.IsZero() && started.Before(e.networkChanged)) {
		return
	}
	m := e.metric("tcp", node)
	m.Speed, m.SpeedAt = bps, time.Now()
}

func activeControl(until, now time.Time) bool {
	return until.IsZero() || until.After(now)
}

func (e *engine) expireControls(now time.Time) {
	if !activeControl(e.pinEnd, now) || e.exit != nil && e.pin != "" && len(e.exit.eligible([]string{e.pin}, "tcp", exitBoth, nil)) == 0 {
		e.pin = ""
		e.pinEnd = time.Time{}
	}
	for n, t := range e.avoid {
		if !activeControl(t, now) {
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
	if seconds < 0 || seconds > 86400 {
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
		if e.exit != nil && len(e.exit.eligible([]string{node}, "tcp", exitBoth, nil)) == 0 {
			return errNoExit
		}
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

func (e *engine) networkFor(netw, site string, now time.Time, create bool) *networkAffinity {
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
		if !create {
			return nil
		}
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
	e.recordLossSince(node, ratio, time.Now())
}
func (e *engine) recordLossSince(node string, ratio float64, started time.Time) {
	if e.plan.Type != "smart" || math.IsNaN(ratio) || ratio < 0 || ratio > 1 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if started.Before(e.networkChanged) {
		return
	}
	m := e.metric("tcp", node)
	m.LossRatio, m.LossAt = ratio, time.Now()
}

// A late handshake is not a failed request. Prefer the winner briefly for
// this destination only, without disabling the old route for other sites.
func (e *engine) lostRace(site, node string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a := e.sites["tcp:"+site]; a != nil && site != "" {
		a.supersede(node, time.Now())
	}
}

func (a *affinity) supersede(node string, now time.Time) {
	// Keep one site-wide deadline for fast expiry and a timestamp per
	// loser, since two independent handshakes may miss the same takeover.
	a.LateUntil = now.Add(30 * time.Second)
	s := a.sample(node)
	s.superseded = now
	s.ms, s.slow, s.candidate, s.baseline = 0, 0, 0, 0
	s.avoidUntil = time.Time{}
	a.release(node)
	s.last = time.Time{}
	if a.Member == node {
		a.Member = ""
		a.Reason = "建立连接慢"
	}
}

func (a *affinity) suspend(node, reason string, until time.Time) {
	// observe validates membership. Keep every member for the all-failed check.
	a.Failed[node] = until
	a.release(node)
	if a.Member == node {
		a.Member = ""
		a.Reason = reason
	}
}

// Count a 3s first-response timeout exactly once. A concurrent healthy
// request for the same destination suppresses a stale timeout.
func (e *engine) noteQuietTCP(site, node string, started, sent, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.plan.Type != "smart" || site == "" || sent.IsZero() || started.Before(e.networkChanged) || now.Sub(sent) < smartResponseWait {
		return false
	}
	if _, ok := e.priority[node]; !ok {
		return false
	}
	a := e.sites["tcp:"+site]
	if a == nil || !a.Until.After(now) {
		return false
	}
	s := a.sample(node)
	if !s.replied.Before(sent) || started.Before(s.superseded) {
		return false
	}
	s.quietUntil = now.Add(30 * time.Second)
	e.metric("tcp", node).Silences++
	e.observeLocked("tcp", site, node, 0, false, now, started)
	return true
}

func (a *affinity) sample(node string) *siteSample {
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
	return s
}

// A single late reply cannot move a site, much less other sites.
// Require two unusually slow replies on the same path in a short window.
func (a *affinity) learn(node string, ms, baseline, tolerance float64, now time.Time) bool {
	s := a.sample(node)
	s.replied = now
	s.quietUntil = time.Time{}
	if s.ms > 0 && now.Sub(s.last) >= time.Hour {
		s.ms, s.slow = 0, 0
	}
	if s.slow > 0 && now.Sub(s.slowAt) < 2*time.Minute {
		// Do not promote two slow responses to a new normal: the third
		// equally slow reply is not evidence of a recovery.
		baseline = s.baseline
	} else if s.ms > 0 {
		baseline = s.ms
	}
	if baseline <= 0 {
		baseline = 350
	}
	if ms >= 3000 || ms > 1.3*baseline+max(25., tolerance) {
		if s.slow == 0 || now.Sub(s.slowAt) > 2*time.Minute {
			s.slow = 1
			s.slowAt = now
			s.candidate, s.baseline = ms, baseline
			return false
		}
		s.slow++
		s.slowAt = now
		s.ms = (ms + s.candidate) / 2
		s.candidate = s.ms
		s.last = now
		s.avoidUntil = now.Add(2 * time.Minute)
		return false
	}
	// A faster path may recover while other trials are still in flight.
	if old := a.Samples[a.Settled]; old != nil && ms*1.2+max(25., tolerance) < old.ms {
		a.release(a.Settled)
	}
	if s.slow >= 2 {
		// A genuine return to baseline is more useful than a blend
		// with the outage. Let this site choose normally again.
		a.release(node)
	} else if s.ms > 0 {
		ms = .65*s.ms + .35*ms
	}
	s.ms, s.last = ms, now
	s.slow = 0
	s.avoidUntil = time.Time{}
	return true
}

func (a *affinity) release(node string) {
	if a.Settled == node {
		a.Settled = ""
		a.SettledUntil = time.Time{}
	}
}

// An origin may be equally slow through many working exits. Compare at
// most three independently slow routes before settling on the best one
// for a bounded interval. Never send extra traffic to make this decision.
// A timeout, manual override, silence or takeover still takes precedence.
func (e *engine) settleLatency(a *affinity, network string, now time.Time) {
	if a.SettledUntil.After(now) {
		return
	}
	quorum := min(3, len(e.members(network)))
	if quorum < 2 {
		return
	}
	count := 0
	best := ""
	var score float64
	for name, s := range a.Samples {
		if s.slow < 2 || !s.avoidUntil.After(now) || a.Failed[name].After(now) || s.quietUntil.After(now) {
			continue
		}
		if until, avoid := e.avoid[name]; avoid && activeControl(until, now) {
			continue
		}
		m := e.readMetric(network, name)
		if m.Blocked.After(now) {
			continue
		}
		count++
		r := e.siteRank(network, name, now, s, m)
		// Use actual site measurements, not the speed of a test URL.
		value := (s.ms + r.lossMs + r.quicMs) * e.priority[name]
		if best == "" || value < score || value == score && name < best {
			best, score = name, value
		}
	}
	if count >= quorum {
		a.Settled, a.SettledUntil = best, now.Add(10*time.Minute)
	}
}

// Caller holds e.mu. This sequence also resolves ties between successes in
// the same clock tick. Neither ranking nor probe sampling consults this data.
func (e *engine) noteSuccess(node string, now time.Time) {
	if _, ok := e.priority[node]; !ok || node == "" {
		return
	}
	if e.recent == nil {
		e.recent = make(map[string]*recentSuccess)
	}
	second := now.Unix()
	r := e.recent[node]
	if r == nil {
		r = &recentSuccess{second: second}
		e.recent[node] = r
	}
	r.advance(second)
	r.buckets[second%recentSeconds]++
	r.count++
	e.successSeq++
	r.order = e.successSeq
}

func (e *engine) record(netw, site, node string, elapsed time.Duration, ok bool) {
	e.observe(netw, site, node, elapsed, ok, time.Now(), time.Time{})
}
func (e *engine) observe(netw, site, node string, elapsed time.Duration, ok bool, now, started time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.observeLocked(netw, site, node, elapsed, ok, now, started)
}

func (e *engine) observeLocked(netw, site, node string, elapsed time.Duration, ok bool, now, started time.Time) {
	if _, known := e.priority[node]; !known {
		return
	}
	if !started.IsZero() && started.Before(e.networkChanged) {
		return
	}
	s := e.metric(netw, node)
	// A manual retry may finish before an older scheduled test times out.
	// Only compare probes with probes. Business traffic is separate evidence.
	if site == "" && !started.IsZero() {
		if started.Before(s.ProbeStart) {
			return
		}
		s.ProbeStart = started
	}
	smart := e.plan.Type == "smart"
	var a *affinity
	var as *networkAffinity
	if site != "" {
		if smart {
			a = e.sites[netw+":"+site]
			if a != nil && !started.IsZero() {
				if path := a.Samples[node]; path != nil && started.Before(path.superseded) {
					return
				}
			}
			as = e.networkFor(netw, site, now, true)
		}
		s.Used++
	}
	if !ok {
		s.Bad++
		if a != nil {
			if !a.AllFailedUntil.After(now) {
				if !a.AllFailedUntil.IsZero() {
					clear(a.Failed)
					a.AllFailedUntil = time.Time{}
				}
				a.suspend(node, "连接失败", now.Add(2*time.Minute))
				// If every candidate failed at just this destination, repeated
				// expiry of individual penalties churns the preferred route.
				// Keep all candidates available for setup failover. A genuine
				// response immediately ends this bounded comparison window.
				members := e.members(netw)
				if len(members) > 1 && len(a.Failed) >= len(members) {
					failed := true
					for _, n := range members {
						if !a.Failed[n].After(now) {
							failed = false
							break
						}
					}
					if failed {
						a.AllFailedUntil = now.Add(10 * time.Minute)
					}
				}
			}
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
		s.FailedAt = now
		return
	}

	// Probes and manual tests have no site. The relay reports one first
	// response per TCP connection, UDP at most once per flow per second.
	if smart && site != "" && (netw == "tcp" || netw == "udp") {
		e.noteSuccess(node, now)
	}
	ms := max(1., float64(elapsed.Microseconds())/1000)
	s.Good++
	s.Streak = 0
	s.FailedAt = time.Time{}
	s.LastFault = ""
	s.Blocked = time.Time{}
	if smart && ms >= 3000 && !(a != nil && a.SettledUntil.After(now)) {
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
		if !a.AllFailedUntil.IsZero() {
			clear(a.Failed)
			a.AllFailedUntil = time.Time{}
		}
		delete(a.Failed, node)
		baseline := s.Ms
		if now.Sub(s.Last) >= time.Hour {
			baseline = 0
		}
		learn = a.learn(node, ms, baseline, float64(e.plan.Tolerance), now)
		if !learn && a.Samples[node].slow >= 2 && e.pin == "" {
			e.settleLatency(a, netw, now)
		}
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
	if smart && site != "" && s.Ms > 0 && now.Sub(s.Last) < time.Hour {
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
	e.recordTransferFrom(site, node, elapsed, time.Time{})
}
func (e *engine) recordTransferFrom(site, node string, elapsed time.Duration, opened time.Time) {
	if e.plan.Type != "smart" || site == "" || elapsed <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if (!opened.IsZero() && opened.Before(e.networkChanged)) || now.Add(-elapsed).Before(e.networkChanged) {
		return
	}
	if a := e.sites["tcp:"+site]; a != nil && !opened.IsZero() {
		if path := a.Samples[node]; path != nil && opened.Before(path.superseded) {
			return
		}
	}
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

func (e *engine) members(network string) []string {
	if e.exit != nil {
		return e.exit.eligible(e.plan.Outbounds, network, exitBoth, nil)
	}
	if network == "udp" && e.udpNodes != nil {
		return e.udpNodes
	}
	return e.plan.Outbounds
}

// Only new flows can change exits. Never replay application data.
func (e *engine) order(netw, site string) []string {
	nodes, _ := e.orderedCandidates(netw, site)
	return nodes
}

// Return a consistent snapshot of the order and the boundary before
// temporarily avoided nodes. A slow usable handshake must finish first.
func (e *engine) orderedCandidates(netw, site string) ([]string, int) {
	return e.orderAt(netw, site, time.Now())
}
func (e *engine) orderAt(netw, site string, now time.Time) ([]string, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.orderLocked(netw, site, now)
}

func (e *engine) orderLocked(netw, site string, now time.Time) ([]string, int) {
	want := exitBoth
	if e.exit != nil {
		want = exitFamilyFor(site)
	}
	return e.orderProof(netw, site, now, want, nil)
}
func (e *engine) orderProof(netw, site string, now time.Time, want exitFamilies, proof map[string]exitProof) ([]string, int) {
	var out []string
	if e.exit != nil {
		out = e.exit.eligible(e.plan.Outbounds, netw, want, proof)
	} else {
		out = append(out, e.members(netw)...)
	}
	if len(out) == 0 {
		return out, len(out)
	}
	if e.plan.Type != "smart" {
		return e.availableOrder(out, netw, site, now)
	}
	e.expireControls(now)
	if e.pin != "" && !slices.Contains(out, e.pin) {
		// A valid pin on the other family is still strict. Do not unpin it.
		return nil, 0
	}
	a := e.siteFor(netw, site, now, true)
	if e.pin != "" {
		e.decisionFor(a, netw, site, e.pin, "临时固定", 0, now)
		return []string{e.pin}, 1
	}
	as := e.networkFor(netw, site, now, true)
	ranking := e.smartRanks(netw, site, now, a, as, out)
	selected, reason, end := ranking.choose(out, e.plan)
	// Only a real new flow consumes an opportunity or draws a random route.
	if end > 1 {
		if e.exploreIn[netw] <= 0 {
			selected = out[1+rand.IntN(end-1)]
			reason = "尝试近优线路"
			e.exploreIn[netw] = 1 + rand.IntN(4)
		} else {
			e.exploreIn[netw]--
		}
	}
	promoteRoute(out, selected)
	if as != nil && (as.member == "" || ranking.ranks[as.member].level == 0 || as.failed[as.member].After(now)) {
		as.member = selected
	}
	a.Member = selected
	a.Reason = ""
	e.decisionFor(a, netw, site, selected, reason, 0, now)
	return out, ranking.regular
}

func (e *engine) siteFor(netw, site string, now time.Time, create bool) *affinity {
	k := netw + ":" + site
	a := e.sites[k]
	if a == nil || !a.Until.After(now) {
		if !create {
			return &affinity{}
		}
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
	return a
}

// Copy only the values used by this decision. Read-only callers can release
// e.mu before sorting, without retaining mutable measurements or affinities.
type smartRanking struct {
	settled                               string
	ranks                                 map[string]smartRank
	regular                               int
	member, networkMember, chosen, reason string
	limited                               bool
}

func (e *engine) smartRanks(netw, site string, now time.Time, a *affinity, as *networkAffinity, out []string) smartRanking {
	h := e.transfers[site]
	ranking := smartRanking{
		ranks: make(map[string]smartRank, len(out)), regular: len(out),
		member: a.Member, chosen: a.Chosen, reason: a.Reason,
		limited: netw == "tcp" && h != nil && h.limitedUntil.After(now),
	}
	if a.SettledUntil.After(now) {
		ranking.settled = a.Settled
		ranking.limited = true
	}
	if as != nil {
		ranking.networkMember = as.member
	}
	for _, tag := range out {
		m := e.readMetric(netw, tag)
		local := a.Samples[tag]
		r := e.siteRank(netw, tag, now, local, m)
		// A measured route receives a modest preference outside first-use
		// evaluation. Do not let stale success hide severe retransmissions.
		if !r.known && !e.plan.EvaluateBeforeUse {
			r.score *= 1.1
		}
		until, avoid := e.avoid[tag]
		switch {
		case avoid && activeControl(until, now):
			ranking.regular--
			r.level, r.why = 3, "临时避开"
		case m.Blocked.After(now) && m.High >= 3:
			r.level, r.why = 2, "持续高延迟"
		case a.AllFailedUntil.After(now) && !m.Blocked.After(now):
			r.level, r.why = 2, "该目标所有线路均无响应"
		case netw == "tcp" && local != nil && local.quietUntil.After(now):
			r.level, r.why = 2, "请求发出后 3 秒未应答"
		case m.Blocked.After(now) || a.Failed[tag].After(now):
			r.level, r.why = 2, "连接失败"
		case as != nil && as.failed[tag].After(now):
			r.level, r.why = 2, "同网络多个地址失败"
		case netw == "tcp" && a.LateUntil.After(now) && local != nil && now.Sub(local.superseded) < 30*time.Second:
			r.level, r.why = 1, "建立连接慢"
		case netw == "tcp" && h != nil && h.avoid == tag && h.avoidUntil.After(now):
			r.level, r.why = 1, "下载持续变慢"
		case ranking.settled == "" && local != nil && local.avoidUntil.After(now):
			r.level, r.why = 1, "站点连续慢响应"
		}
		ranking.ranks[tag] = r
	}
	return ranking
}

// Sort a private copy and return the deterministic choice and the exclusive
// upper bound of close alternatives. Only orderedCandidates can explore.
func (r smartRanking) choose(out []string, plan GroupPlan) (selected, reason string, end int) {
	ranks := r.ranks
	sort.SliceStable(out, func(i, j int) bool {
		x, y := ranks[out[i]], ranks[out[j]]
		if x.level != y.level {
			return x.level < y.level
		}
		if plan.EvaluateBeforeUse && x.known != y.known {
			return x.known
		}
		return x.score < y.score
	})
	if path, ok := ranks[r.settled]; ok && path.level == 0 && path.lossMs < 100 && path.quicMs < 100 {
		return r.settled, "多条线路首响均慢，沿用本次较快线路", 0
	}
	best := ranks[out[0]]
	prior := r.member
	if r.networkMember != "" && ranks[r.networkMember].level == 0 {
		prior = r.networkMember
	}
	reason = "首次择优"
	selected = out[0]
	if prev, ok := ranks[prior]; ok && prev.level == 0 && (!plan.EvaluateBeforeUse || !best.known || prev.known) && prev.score <= best.score*1.2+float64(plan.Tolerance) {
		selected = prior
		if r.networkMember == selected {
			reason = "同自治系统复用"
		}
	} else if r.chosen == "" && prior == "" && best.level == 0 {
		end = 1
		limit := min(best.score*1.15+5, best.score*1.2+float64(plan.Tolerance))
		for end < len(out) {
			next := ranks[out[end]]
			if next.level != 0 || next.score > limit || (plan.EvaluateBeforeUse && best.known && !next.known) {
				break
			}
			end++
		}
	}
	if r.chosen != "" && r.chosen != selected {
		switch {
		case r.reason != "":
			reason = r.reason
		case ranks[r.chosen].why != "":
			reason = ranks[r.chosen].why
		case r.limited:
			reason = "多线均慢，恢复择优"
		case r.networkMember == selected:
			reason = "同自治系统复用"
		default:
			reason = "其他线路评分更优"
		}
	}
	return selected, reason, end
}

func promoteRoute(out []string, selected string) {
	if selected != out[0] {
		for i, n := range out {
			if n == selected {
				copy(out[1:i+1], out[:i])
				out[0] = selected
				break
			}
		}
	}
}

// Automatic probes sample a bounded mix. Real traffic contributes to recent
// use; probes themselves never make a route popular. The oldest half cycles
// even if every new connection uses the same exits. Manual tests bypass this.
func (e *engine) probeNodes() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := append([]string(nil), e.members("tcp")...)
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

// Caller holds e.mu. Native status polls need only these two names.
func (e *engine) recentUsage(now time.Time) (recent, last string) {
	var most int
	var recentOrder, lastOrder uint64
	for name, r := range e.recent {
		r.advance(now.Unix())
		if r.count == 0 {
			delete(e.recent, name)
			continue
		}
		if r.count > most || (r.count == most && r.order > recentOrder) {
			recent, most, recentOrder = name, r.count, r.order
		}
		if r.order > lastOrder {
			last, lastOrder = name, r.order
		}
	}
	return recent, last
}

func (e *engine) snapshot() result {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	members := []result{}
	recent, last := e.recentUsage(now)
	for _, n := range e.plan.Outbounds {
		row := result{"name": n, "priority": e.priority[n]}
		if e.exit != nil {
			row["exit"] = e.exit.report(n)
		}
		if v, ok := e.health.latest[n]; ok {
			row["testedAt"] = millis(v.at)
			row["available"] = e.acceptSample(v)
			if v.pass {
				row["testMs"] = v.ms
			}
		}
		if e.plan.Type == "smart" {
			if q := e.quic[n]; q.valid(now) {
				row["quic"] = q.report(now)
			}
			row["recentCount"] = 0
			if r := e.recent[n]; r != nil {
				row["recentCount"] = r.count
			}
		}
		for _, proto := range []string{"tcp", "udp"} {
			m := e.metric(proto, n)
			values := result{"ms": int(math.Round(m.Ms)), "good": m.Good, "failed": m.Bad, "paused": m.Blocked.After(now)}
			if e.plan.Type == "smart" {
				values["score"] = math.Round(e.score(proto, n, now))
				if proto == "tcp" {
					if m.Speed > 0 {
						values["bps"] = m.Speed
					}
					if m.Silences > 0 {
						values["silences"] = m.Silences
					}
					values["firstMiBMs"] = m.FirstMiB.Milliseconds()
					if !m.LossAt.IsZero() && now.Sub(m.LossAt) < 15*time.Minute {
						values["lossRatio"] = m.LossRatio
						values["lossAt"] = millis(m.LossAt)
					} else {
						why := e.telemetry[n]
						if why == "" {
							why = "等待 TCP 计数器样本"
						}
						if !m.LossAt.IsZero() {
							why = "计数器样本已过期"
						}
						if row["quic"] == nil {
							values["lossUnavailable"] = why
						}
					}
				}
			}
			row[proto] = values
		}
		members = append(members, row)
	}
	sites := 0
	constrained := map[string]struct{}{}
	for key, a := range e.sites {
		if a.SettledUntil.After(now) {
			_, site, _ := strings.Cut(key, ":")
			constrained[site] = struct{}{}
		}
		if a.Until.After(now) && a.Member != "" {
			sites++
		}
	}
	slow := 0
	for site, h := range e.transfers {
		if h.avoidUntil.After(now) {
			slow++
		}
		if h.limitedUntil.After(now) {
			constrained[site] = struct{}{}
		}
	}
	limited := len(constrained)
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
	out := result{"initialCheck": e.initialStatus(), "pinned": e.pin, "pinnedUntil": millis(e.pinEnd), "avoided": avoided, "avoidUntil": deadlines, "decisions": decisions, "tag": e.plan.Tag, "type": e.plan.Type, "sites": sites, "members": members, "probeCount": e.probeCount, "slowSites": slow, "siteLimited": limited}
	if e.exit != nil {
		count := 0
		for _, m := range members {
			if m["exit"].(result)["eligible"] == true {
				count++
			} else if m["name"] == last {
				last = ""
			}
		}
		out["eligibleExits"] = count
		if count == 0 {
			out["exitStatus"] = errNoExit.Error()
		}
	}

	if e.plan.Type == "smart" {
		out["recent"], out["last"] = recent, last
		out["recentSeconds"], out["recentBasis"] = recentSeconds, "success_samples"
	} else {
		out["strategy"] = e.plan.Strategy
		out["selected"] = e.health.selected
		out["changes"] = append([]result{}, e.health.events...)
		out["checking"] = e.health.roundDone != nil
		out["testedAt"] = millis(e.health.tested)
		if e.plan.EvaluateBeforeUse {
			if e.health.roundDone != nil {
				out["initialCheck"] = "checking"
			} else if e.health.failedRound {
				out["initialCheck"] = "retry"
			} else if !e.health.tested.IsZero() {
				out["initialCheck"] = "ready"
			}
		}

	}
	return out
}

var badPlan = errors.New("动态策略须引用同名手动选择组，成员只能是已启用的独立代理节点")

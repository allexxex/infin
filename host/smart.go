package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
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
}
type measure struct {
	Ms                float64
	Good, Bad, Streak int
	Last, Blocked     time.Time
}
type affinity struct {
	Member string
	Until  time.Time
	Failed map[string]time.Time
}
type engine struct {
	plan    GroupPlan
	mu      sync.Mutex
	samples map[string]*measure
	sites   map[string]*affinity
	next    int
}

func newEngine(p GroupPlan) *engine {
	return &engine{plan: p, samples: map[string]*measure{}, sites: map[string]*affinity{}}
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
func (m *measure) loss(now time.Time) float64 {
	if m.Last.IsZero() {
		return 0
	}
	return math.Exp(-now.Sub(m.Last).Seconds() / 240)
}
func (m *measure) score(now time.Time) float64 {
	weight := m.loss(now)
	baseline := 350.
	if m.Ms > 0 {
		baseline += (m.Ms - 350) * weight
	}
	return baseline + weight*math.Min(2400, 650*float64(m.Streak))
}
func (e *engine) record(netw, site, node string, elapsed time.Duration, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	s := e.metric(netw, node)
	k := netw + ":" + site
	a := e.sites[k]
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
		w := 0.80 * s.loss(now)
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
	impaired := func(tag string) bool {
		return e.metric(netw, tag).Blocked.After(now) || (smart && a.Failed[tag].After(now))
	}
	score := func(tag string) float64 {
		m := e.metric(netw, tag)
		if netw == "udp" && m.Last.IsZero() {
			return e.metric("tcp", tag).score(now)
		}
		return m.score(now)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if impaired(out[i]) != impaired(out[j]) {
			return !impaired(out[i])
		}
		return smart && score(out[i]) < score(out[j])
	})
	if smart {
		if a.Member != "" && !impaired(a.Member) && score(a.Member) <= score(out[0])*1.2+float64(e.plan.Tolerance) {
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
func (e *engine) snapshot() result {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	members := []result{}
	for _, n := range e.plan.Outbounds {
		row := result{"name": n}
		for _, proto := range []string{"tcp", "udp"} {
			m := e.metric(proto, n)
			row[proto] = result{"ms": int(math.Round(m.Ms)), "good": m.Good, "failed": m.Bad, "paused": m.Blocked.After(now)}
		}
		members = append(members, row)
	}
	sites := 0
	for _, a := range e.sites {
		if a.Until.After(now) && a.Member != "" {
			sites++
		}
	}
	return result{"tag": e.plan.Tag, "type": e.plan.Type, "sites": sites, "members": members}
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
				for _, n := range e.plan.Outbounds {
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

//go:build windows && !infin_router

package main

import (
	"hash/maphash"
	"sync"
	"time"
)

// Aggregate completed policy decisions, not losing parallel dials or test
// traffic. A keyed digest distinguishes sites without retaining their names.
type linkHealth struct {
	mu                                   sync.Mutex
	seed                                 maphash.Seed
	since, resetAt, healthyAt, lastFault time.Time
	first                                uint64
	multiple                             bool
	bad, good                            int
	reason                               string
}

func init() {
	attachLinkMonitor = func(t *target) {
		h := &linkHealth{seed: maphash.MakeSeed()}
		t.pool.linkSample = func(site string, start time.Time, kind string) { h.observe(site, start, kind, time.Now()) }
		t.linkState = func() (string, int64) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.state(time.Now()), h.resetAt.UnixMilli()
		}
	}
}

func (h *linkHealth) observe(site string, start time.Time, kind string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if kind == "reset" {
		h.resetAt = now
		h.clear()
		return
	}
	if site == "" || start.Before(h.resetAt) {
		return
	}
	if kind == "ok" {
		if !h.lastFault.IsZero() && start.Before(h.lastFault) {
			return
		}
		h.bad = 0
		if h.reason != "" {
			if h.healthyAt.IsZero() || now.Sub(h.healthyAt) > 15*time.Second {
				h.good = 0
				h.healthyAt = now
			}
			h.good++
			if h.good >= 2 {
				h.clear()
			}
		}
		return
	}
	h.good = 0
	h.healthyAt = time.Time{}
	h.lastFault = now
	key := maphash.String(h.seed, site)
	if h.bad == 0 || now.Sub(h.since) > 15*time.Second {
		h.bad = 0
		h.since = now
		h.first = key
		h.multiple = false
	}
	h.multiple = h.multiple || key != h.first
	h.bad++
	if h.bad >= 3 && h.multiple {
		h.reason = kind
	}
}

func (h *linkHealth) clear() {
	h.bad, h.good = 0, 0
	h.lastFault, h.healthyAt = time.Time{}, time.Time{}
	h.reason = ""
}

// Caller holds h.mu when sampling live traffic.
func (h *linkHealth) state(now time.Time) string {
	if h.reason != "" && now.Sub(h.lastFault) > time.Minute {
		return "unknown"
	}
	if h.reason == "" {
		return "ok"
	}
	return h.reason
}

// Only the private desktop service may read this fixed vocabulary. No URLs,
// account names, DNS requests, peer addresses, or traffic leave the machine.
func (c *console) linkStatus() result {
	c.mu.Lock()
	defer c.mu.Unlock()
	status := "stopped"
	var epoch int64
	var pid int
	if c.crashed {
		status = "crash"
	}
	if p := c.running; p != nil && p.target != nil && p.linkState != nil {
		status, epoch = p.linkState()
		if p.cmd != nil && p.cmd.Process != nil {
			pid = p.cmd.Process.Pid
		}
	}
	return result{"ok": true, "link": status, "generation": epoch, "pid": pid}
}

//go:build !infin_router

package main

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGroupAvailabilityOrder(t *testing.T) {
	names := []string{"A", "B", "C"}
	for _, kind := range []string{"urltest", "fallback", "load-balance"} {
		e := newEngine(GroupPlan{Type: kind, Outbounds: names, Tolerance: 100, TimeoutMS: 300, OnDemand: true})
		if n := e.order("tcp", "a")[0]; n != "A" {
			t.Fatal(n)
		}
		sample := func(name string, ms int, ok bool) {
			e.addTest(name, time.Duration(ms)*time.Millisecond, ok, time.Now())
		}
		sample("A", 260, true)
		sample("B", 200, true)
		sample("C", 100, false)
		expect := func(want string) {
			t.Helper()
			if n := e.order("tcp", "a")[0]; n != want {
				t.Fatal(kind, "want", want, "got", n)
			}
		}
		if kind == "load-balance" {
			expect("B")
		} else {
			expect("A")
		}
		sample("B", 100, true)
		if kind == "urltest" {
			expect("B")
		} else {
			expect("A")
		}
		sample("A", 300, true)
		expect("B")
		sample("B", 390, false)
		if kind != "load-balance" {
			expect("A")
		}
		if err := e.control("pin", "C", 0); err != nil {
			t.Fatal(err)
		}
		expect("C")
		if err := e.control("avoid", "C", 0); err != nil {
			t.Fatal(err)
		}
		if e.order("tcp", "example")[0] == "C" {
			t.Fatal("ignored avoidance")
		}
	}
}
func TestBalanceByHostAndRandom(t *testing.T) {
	for _, strategy := range []string{"persistent", "random", "round-robin"} {
		e := newEngine(GroupPlan{Type: "load-balance", Strategy: strategy, Outbounds: []string{"A", "B", "C"}})
		counts := map[string]int{}
		for i := 0; i < 3000; i++ {
			host := e.siteKey(fmt.Sprintf("h%d.example.org", i))
			n := e.order("tcp", host)[0]
			counts[n]++
			if strategy == "persistent" && e.order("udp", host+".")[0] != n {
				t.Fatal("host remapped")
			}
		}
		for _, node := range e.plan.Outbounds {
			if counts[node] < 820 || counts[node] > 1180 {
				t.Fatal(strategy, counts)
			}
		}
		t.Log(strategy, counts)
	}
}
func TestOnDemandRefreshSingleFlight(t *testing.T) {
	p := newPool()
	defer p.cancel()
	e := newEngine(GroupPlan{Type: "fallback", Outbounds: []string{"A", "B"}, Interval: 30, OnDemand: true, EvaluateBeforeUse: true})
	p.engines = []*engine{e}
	var calls atomic.Int32
	p.testCheck = func(_ context.Context, n string) bool {
		calls.Add(1)
		time.Sleep(25 * time.Millisecond)
		return n == "B"
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !p.beforeUse(e) || e.order("tcp", "")[0] != "B" {
				t.Error("picked unavailable node")
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 2 || !p.beforeUse(e) || calls.Load() != 2 {
		t.Fatal("duplicate probe round")
	}
	old := time.Now()
	e.invalidateNetwork()
	e.observe("tcp", "s", "old-exit", time.Second, true, time.Now(), old.Add(-time.Second))
	if len(e.samples) > 0 {
		t.Fatal("old network contaminated measurements")
	}
	if !p.beforeUse(e) || calls.Load() != 4 {
		t.Fatal("failed to refresh")
	}
}
func TestUnavailableCountersAreNotZero(t *testing.T) {
	p := newPool()
	defer p.cancel()
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"A", "B"}})
	p.engines = []*engine{e}
	m := map[string]any{"outbounds": []any{map[string]any{"type": "hysteria2"}, map[string]any{"type": "vmess", "server": "a.test"}}}
	if err := p.configureTelemetry(m, map[string]int{"A": 0, "B": 1}, "private"); err != nil {
		t.Fatal(err)
	}
	for _, raw := range e.snapshot()["members"].([]result) {
		v := raw["tcp"].(result)
		if v["lossRatio"] != nil || v["lossUnavailable"] == nil {
			t.Fatal("missing counters reported as zero", v)
		}
	}
	e.recordLoss("B", 0)
	if e.snapshot()["members"].([]result)[1]["tcp"].(result)["lossRatio"] != float64(0) {
		t.Fatal("true zero lost")
	}
}
func TestLongNetworkScenarios(t *testing.T) {
	// 4 hours of timestamped events, including a 91 minute sleep. Calls the real
	// ordering/scoring path with a virtual clock; real sockets in TestWeakUDP.
	for _, kind := range []string{"one-way-udp", "sleep-recover", "all-slow", "site-down"} {
		t.Run(kind, func(t *testing.T) {
			e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"A", "B"}, Tolerance: 60})
			t0 := time.Date(2026, 10, 1, 1, 0, 0, 0, time.UTC)
			fault := kind == "site-down" || kind == "one-way-udp"
			proto := "tcp"
			if kind == "one-way-udp" {
				proto = "udp"
			}
			e.observe(proto, "", "A", 60*time.Millisecond, true, t0, t0)
			e.observe(proto, "", "B", 130*time.Millisecond, true, t0, t0)
			var switches, unrelated, attempted int
			last := ""
			recovered := -1
			for tick := 0; tick < 1440; tick++ {
				now := t0.Add(time.Duration(tick) * 10 * time.Second)
				if kind == "sleep-recover" && tick >= 120 && tick < 666 {
					continue
				}
				if tick >= 666 && tick%6 == 0 {
					e.observe(proto, "", "A", 60*time.Millisecond, true, now, now)
					e.observe(proto, "", "B", 130*time.Millisecond, true, now, now)
				}
				list, _ := e.orderAt(proto, "a.test", now)
				node := list[0]
				if last != "" && last != node {
					switches++
				}
				last = node
				duration := 60 * time.Millisecond
				if node == "B" {
					duration = 130 * time.Millisecond
				}
				inProblem := tick >= 60 && tick < 666
				if kind == "all-slow" && inProblem {
					duration += 900 * time.Millisecond
				}
				ok := !(inProblem && (fault && (kind == "site-down" || node == "A") || kind == "sleep-recover" && node == "A"))
				attempted++
				e.observe(proto, "a.test", node, duration, ok, now, now)
				if tick >= 666 && ok && recovered < 0 {
					recovered = (tick - 666) * 10
				}
				// A separate healthy domain always has a strong local preference for A.
				if tick%6 == 0 {
					choices, _ := e.orderAt(proto, "healthy.test", now)
					if choices[0] != "A" {
						unrelated++
					}
					e.observe(proto, "healthy.test", "A", 60*time.Millisecond, true, now, now)
				}
			}
			t.Logf("virtual duration=4h, events=%d, path changes=%d, unrelated switches=%d, first healthy request after recovery=%ds", attempted, switches, unrelated, recovered)
			if recovered != 0 || unrelated > 1 || kind == "site-down" && switches > 30 {
				t.Fatalf("unstable %s", kind)
			}
		})
	}
}

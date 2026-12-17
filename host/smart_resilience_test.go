package main

import (
	"context"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestSmartThreePaths(t *testing.T) {
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"A", "B", "C", "reserve"}})
	if err := e.control("avoid", "reserve", 0); err != nil {
		t.Fatal(err)
	}
	e.rememberDial("A", time.Millisecond)
	e.rememberDial("B", time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	var calls atomic.Int32
	done := make(chan string, 4)
	start := time.Now()
	got, ok := chooseConnection(ctx, e, "play.example", func(c context.Context, n string) (net.Conn, error) {
		calls.Add(1)
		if n == "A" || n == "B" {
			<-c.Done()
			done <- n
			return nil, c.Err()
		}
		a, b := net.Pipe()
		b.Close()
		return a, nil
	})
	if !ok || got.node != "C" {
		t.Fatal("third healthy route never took over", ok, got.node, calls.Load())
	}
	got.conn.Close()
	for range 2 {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("leaked superseded handshake")
		}
	}
	if calls.Load() != 3 || time.Since(start) < 210*time.Millisecond {
		t.Fatal("hedge count, timing or avoid boundary", calls.Load(), time.Since(start))
	}
	t.Log("two pending handshakes canceled, C took over after", time.Since(start))
	if order := e.order("tcp", "play.example"); order[0] != "C" || order[3] != "reserve" {
		t.Fatal("backup lost affinity", order)
	}
	if order := e.order("tcp", "other.example"); order[0] != "A" {
		t.Fatal("unrelated site affected", order)
	}
	_, rows := previewForTest(t, e, "tcp", "play.example")
	for _, row := range rows[1:3] {
		if row["reason"] != "建立连接慢" {
			t.Fatal("both pending handshakes should yield", rows)
		}
	}
	for _, n := range []string{"A", "B"} {
		if e.metric("tcp", n).Bad != 0 {
			t.Fatal("slow request marked failed")
		}
	}
}

func TestSmartTransportEligibility(t *testing.T) {
	p := newPool()
	defer p.cancel()
	c := map[string]any{"outbounds": []any{
		map[string]any{"tag": "S", "type": "selector", "outbounds": []any{"A", "B", "C"}},
		map[string]any{"tag": "A", "type": "socks", "version": "5", "network": "tcp", "server": "127.0.0.1", "server_port": 1},
		map[string]any{"tag": "B", "type": "http", "server": "127.0.0.1", "server_port": 2},
		map[string]any{"tag": "C", "type": "socks", "version": "5", "server": "127.0.0.1", "server_port": 3},
	}}
	if err := p.configure(c, []GroupPlan{{Type: "smart", Tag: "S", Outbounds: []string{"A", "B", "C"}}}); err != nil {
		t.Fatal(err)
	}
	e := p.engines[0]
	if got := e.order("udp", "video.example"); !slices.Equal(got, []string{"C"}) {
		t.Fatal("UDP selected TCP-only path", got)
	}
	preview, rows := previewForTest(t, e, "udp", "video.example")
	if len(rows) != 1 || preview["chosen"] != "C" || preview["rescue"].(result)["mode"] != "single" {
		t.Fatal(preview)
	}
	if got := e.order("tcp", "video.example"); !slices.Equal(got, []string{"A", "B", "C"}) {
		t.Fatal("TCP list changed", got)
	}
	if err := e.control("pin", "A", 0); err != nil {
		t.Fatal(err)
	}
	if got := e.order("udp", "video.example"); len(got) != 0 {
		t.Fatal("pin must prevent both protocol misuse and implicit fallback", got)
	}
	if _, err := e.explain("udp", "video.example"); err == nil {
		t.Fatal("incompatible pin not explained")
	}
	if err := e.control("reset", "", 0); err != nil {
		t.Fatal(err)
	}
	e.invalidateNetwork()
	if got := e.order("udp", "video.example"); !slices.Equal(got, []string{"C"}) {
		t.Fatal(got)
	}
}

func TestSmartSiteBottleneck(t *testing.T) {
	for _, network := range []string{"tcp", "udp"} {
		t.Run(network, func(t *testing.T) {
			t0 := time.Now()
			e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"A", "B", "C", "D", "E"}, Tolerance: 10})
			for i, n := range e.plan.Outbounds {
				e.observe(network, "", n, time.Duration(40+20*i)*time.Millisecond, true, t0, t0)
			}
			changes := 0
			prev := ""
			used := map[string]bool{}
			for i := range 300 {
				now := t0.Add(time.Duration(i) * time.Second)
				list, _ := e.orderAt(network, "server.test", now)
				selected := list[0]
				if prev != "" && prev != selected {
					changes++
				}
				prev = selected
				used[prev] = true
				// The origin is slow on every sampled route. There is no
				// reason to try hundreds more exits or pollute global scores.
				elapsed := time.Duration(920+int(prev[0]-'A')*30) * time.Millisecond
				e.observe(network, "server.test", prev, elapsed, true, now, now)
			}
			t.Log("5m origin plateau:", changes, "changes", len(used), "routes", prev)
			if len(used) != 3 || changes > 3 || prev != "A" {
				t.Fatal("did not settle on fastest compared path", changes, used, prev)
			}
			if e.score(network, "A", t0.Add(300*time.Second)) >= 300 {
				t.Fatal("site delay escaped into group")
			}
			e.observe(network, "server.test", "A", 0, false, t0.Add(301*time.Second), t0.Add(301*time.Second))
			if list, _ := e.orderAt(network, "server.test", t0.Add(302*time.Second)); list[0] == "A" {
				t.Fatal("failed plateau exit not replaced")
			}
		})
	}
}

func TestSmartStaleSetupGeneration(t *testing.T) {
	e := scoreFixture()
	got, ok := chooseConnection(context.Background(), e, "old", func(ctx context.Context, node string) (net.Conn, error) {
		e.invalidateNetwork()
		time.Sleep(5 * time.Millisecond)
		a, b := net.Pipe()
		b.Close()
		return a, nil
	})
	if !ok {
		t.Fatal("otherwise valid connection lost")
	}
	got.conn.Close()
	if e.hedgeDelay("A") != 800*time.Millisecond {
		t.Fatal("superseded network changed timer")
	}
}

func TestSmartImmediateSchedule(t *testing.T) {
	p := newPool()
	defer p.cancel()
	warmed := newEngine(GroupPlan{Type: "smart", Tag: "Warm", Outbounds: []string{"A", "B"}, EvaluateBeforeUse: true, Scheduled: true})
	unscheduled := newEngine(GroupPlan{Type: "smart", Tag: "Manual", Outbounds: []string{"Never"}, Interval: 300})
	p.engines = []*engine{warmed, unscheduled}
	var calls, forbidden atomic.Int32
	p.testCheck = func(ctx context.Context, node string) bool {
		if node == "Never" {
			forbidden.Add(1)
		}
		calls.Add(1)
		return node == "B"
	}
	p.periodicProbes(p.ctx, -1)
	ready := func(want int32, within time.Duration) {
		t.Helper()
		deadline := time.Now().Add(within)
		for time.Now().Before(deadline) && warmed.initialStatus() != "ready" {
			time.Sleep(5 * time.Millisecond)
		}
		if warmed.initialStatus() != "ready" || calls.Load() != want || forbidden.Load() != 0 {
			t.Fatal("missing or unauthorized warmup", calls.Load(), forbidden.Load(), warmed.initialStatus())
		}
		if !p.beforeUse(warmed) || warmed.order("tcp", "preview.test")[0] != "B" {
			t.Fatal("pre-warmed gate unavailable")
		}
	}
	ready(2, 2*time.Second)
	for range 18 {
		warmed.invalidateNetwork()
		unscheduled.invalidateNetwork()
	}
	ready(4, 6*time.Second)
	time.Sleep(100 * time.Millisecond)
	ready(4, 500*time.Millisecond)
}

func TestSmartProbeInterrupted(t *testing.T) {
	p := newPool()
	defer p.cancel()
	e := newEngine(GroupPlan{Type: "smart", Outbounds: []string{"A", "B", "C", "D"}, EvaluateBeforeUse: true})
	finish := make(chan bool, 1)
	gate := make(chan struct{}, 4)
	var healthy atomic.Bool
	p.testCheck = func(ctx context.Context, node string) bool {
		if healthy.Load() {
			return true
		}
		gate <- struct{}{}
		<-ctx.Done()
		return false
	}
	go func() { finish <- p.beforeUse(e) }()
	for range 3 {
		select {
		case <-gate:
		case <-time.After(time.Second):
			t.Fatal("probe setup timeout")
		}
	}
	e.invalidateNetwork()
	select {
	case accepted := <-finish:
		if accepted {
			t.Fatal("accepted stale generation")
		}
	case <-time.After(time.Second):
		t.Fatal("old probe still blocking")
	}
	healthy.Store(true)
	if !p.beforeUse(e) {
		t.Fatal("new network unnecessarily blocked")
	}
	for _, n := range e.plan.Outbounds {
		if s := e.metric("tcp", n); s.Good != 1 || s.Bad != 0 {
			t.Fatal("bad sample from canceled generation", n, s)
		}
	}
}

func TestSmartCadence(t *testing.T) {
	for _, seconds := range []int{0, 1, 29, 45, 600, 86400} {
		g := GroupPlan{Type: "smart", Interval: seconds, Scheduled: true}
		if g.probePeriod(false) != 5*time.Minute || g.probePeriod(true) != 5*time.Minute {
			t.Fatal("Smart interval overrode fixed cadence", seconds)
		}
		g.Scheduled = false
		if g.probePeriod(false) != 0 {
			t.Fatal("autonomous tests without permission")
		}
		if seconds < 30 && g.probePeriod(true) != 0 {
			t.Fatal("legacy disabled period reenabled")
		}
		if seconds >= 30 && g.probePeriod(true) != time.Duration(seconds)*time.Second {
			t.Fatal("legacy period changed")
		}
	}
}
func TestSmartUploadTiming(t *testing.T) {
	e := scoreFixture()
	e.order("tcp", "upload.test")
	now := time.Now()
	for range 3 {
		w := &firstResponseWatch{ctx: t.Context(), e: e, site: "upload.test", node: "A", started: now.Add(-12*time.Second - 30*time.Millisecond), ready: now.Add(-12 * time.Second), first: now.Add(-8 * time.Second), firstSent: now.Add(-8 * time.Second), lastSent: now.Add(-70 * time.Millisecond)}
		w.finish(true, now)
	}
	if m := e.metric("tcp", "A"); m.Good != 3 || m.High != 0 || m.Ms < 99.9 || m.Ms > 100.1 {
		t.Fatal("upload counted as a slow server", m)
	}
}
func TestSmartExpiredEvidence(t *testing.T) {
	e := scoreFixture()
	old := time.Now().Add(-61 * time.Minute)
	for _, network := range []string{"tcp", "udp"} {
		e.observe(network, "", "A", 10*time.Millisecond, true, old, old)
		p, rows := previewForTest(t, e, network, "active.test")
		if rows[0]["known"] != false || rows[0]["protocolKnown"] != false || rows[0]["tcpHint"] != false {
			t.Fatal("old sample presented as current", p)
		}
	}
	e.order("tcp", "active.test")
	e.record("tcp", "active.test", "A", 115*time.Millisecond, true)
	if m := e.metric("tcp", "A"); m.Ms < 114 || m.Ms > 116 {
		t.Fatal("new response capped by stale history", m)
	}
	e.rememberDial("A", time.Millisecond)
	e.metric("tcp", "A").DialAt = old
	if e.hedgeDelay("A") != 800*time.Millisecond {
		t.Fatal("stale setup history retained")
	}
}
func TestSmartComparisonWindow(t *testing.T) {
	e := scoreFixture()
	for _, n := range []string{"A", "B"} {
		e.record("tcp", "", n, 100*time.Millisecond, true)
	}
	for _, n := range []string{"A", "B"} {
		if got := e.order("tcp", "busy.test")[0]; got != n {
			t.Fatal(got)
		}
		for range 2 {
			e.record("tcp", "busy.test", n, time.Second, true)
		}
	}
	p, _ := previewForTest(t, e, "tcp", "busy.test")
	if p["limited"] != true || e.snapshot()["siteLimited"] != 1 {
		t.Fatal("shared origin not visible", p)
	}
	e.record("tcp", "busy.test", "B", 90*time.Millisecond, true)
	p, _ = previewForTest(t, e, "tcp", "busy.test")
	if p["limited"] != false || p["chosen"] != "B" || e.snapshot()["siteLimited"] != 0 {
		t.Fatal("better route ignored", p)
	}
}

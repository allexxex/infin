//go:build !infin_router

package main

import (
	"bytes"
	"net"
	"sync"
	"testing"
	"time"
)

func TestQuietTCPScoped(t *testing.T) {
	now := time.Now()
	early := now.Add(-5 * time.Second)
	e := scoreFixture()
	e.order("tcp", "one")
	if e.noteQuietTCP("one", "A", early, now.Add(-2*time.Second), now) {
		t.Fatal("reported before 3s")
	}
	if !e.noteQuietTCP("one", "A", early, early, now) {
		t.Fatal("quiet request not recognized")
	}
	if e.order("tcp", "one")[0] != "B" || e.order("udp", "one")[0] != "A" || e.order("tcp", "another")[0] != "A" {
		t.Fatal("unexpected wider cooldown")
	}
	m := e.metric("tcp", "A")
	if m.Bad != 1 || m.Good != 0 || m.Streak != 0 || m.Silences != 1 {
		t.Fatal("timeout count")
	}
	e.observe("tcp", "one", "A", time.Millisecond*24, true, now.Add(time.Millisecond), early)
	if e.noteQuietTCP("one", "A", early, early, now.Add(2*time.Millisecond)) {
		t.Fatal("stale request demoted working path")
	}
	if sample := e.sites["tcp:one"].Samples["A"]; !sample.quietUntil.IsZero() {
		t.Fatal("stuck penalty")
	}
	e.networkChanged = now
	if e.noteQuietTCP("another", "A", early, early, now.Add(time.Second)) {
		t.Fatal("old network")
	}
}

func TestQuietIdleTime(t *testing.T) {
	e := scoreFixture()
	e.order("tcp", "video")
	now := time.Now()
	w := &firstResponseWatch{e: e, ctx: t.Context(), site: "video", node: "A", started: now.Add(-time.Minute), ready: now.Add(-time.Minute + 12*time.Millisecond)}
	w.submitted(now.Add(-51 * time.Millisecond))
	w.finish(true, now)
	w.finish(false, now)
	w.sent()
	if w.timer != nil {
		t.Fatal("started a timer after response")
	}
	if m := e.metric("tcp", "A"); m.Ms != 63 || m.Good != 1 || m.Bad != 0 {
		t.Fatalf("browser idle time in score: %+v", m)
	}
	w = &firstResponseWatch{e: e, ctx: t.Context(), site: "video", node: "B", started: now.Add(-3 * time.Hour), ready: now.Add(-3 * time.Hour)}
	w.finish(false, now)
	if e.metric("tcp", "B").Bad != 0 {
		t.Fatal("unused socket")
	}
}

func TestQuietConcurrent(t *testing.T) {
	e := scoreFixture()
	now := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		e.order("tcp", "media")
		w := &firstResponseWatch{ctx: t.Context(), e: e, site: "media", node: "A", flow: &flowRecord{}, started: now.Add(-8 * time.Second), ready: now.Add(-8 * time.Second)}
		w.submitted(now.Add(-6 * time.Second))
		w.lastSent = now.Add(-5 * time.Second)
		wg.Go(w.quiet)
		wg.Go(func() { w.finish(true, time.Now()) })
	}
	wg.Wait()
	if m := e.metric("tcp", "A"); m.Good != 0 || m.Bad != 200 || m.Silences != 200 {
		t.Fatal("lost or double recorded")
	}
}

// Real SOCKS clients, instrumented sing-box and two fake upstreams. Hold A
// until the second client has received B, then return A to the original
// caller. Success requires exactly two commands and two complete responses.
func TestQuietLiveNoReplay(t *testing.T) {
	c, doc := traceCore(t, false)
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	a, b := newGatedReviewNode(t, 'A', gate), newReviewNode(t, 'B')
	d := doc("Smart A")
	d.Plans[0].Outbounds = []string{"A", "B"}
	d.Plans[0].Priority = "A:0.5;B:2"
	for _, it := range arr(d.Config["outbounds"]) {
		obj := asMap(it)
		switch obj["tag"] {
		case "Smart A":
			obj["outbounds"] = []any{"A", "B"}
		case "A":
			obj["server_port"] = float64(a.port)
		case "B":
			obj["server_port"] = float64(b.port)
		}
	}
	if err := c.apply(t.Context(), d, true); err != nil {
		t.Fatal(err)
	}
	p := c.current()
	e := p.pool.engines[0]
	connect := func() net.Conn {
		t.Helper()
		conn, err := traceClient(p, "stable.example.org")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		if _, err := conn.Write([]byte("X")); err != nil {
			t.Fatal(err)
		}
		return conn
	}
	read := func(conn net.Conn, id byte) {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		v, err := recv(conn, transferWindow+1)
		if err != nil || !bytes.Equal(v, bytes.Repeat([]byte{id}, transferWindow+1)) {
			t.Fatalf("expected %c, length=%d, error=%v", id, len(v), err)
		}
	}
	started := time.Now()
	primary := connect()
	until := started.Add(8 * time.Second)
	for {
		e.mu.Lock()
		m := *e.metric("tcp", "A")
		e.mu.Unlock()
		if m.Silences == 1 {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("no demotion: %v", e.snapshot())
		}
		time.Sleep(20 * time.Millisecond)
	}
	elapsed := time.Since(started)
	if elapsed < 3*time.Second || a.payloads.Load() != 1 || b.payloads.Load() != 0 {
		t.Fatal("replayed before new client")
	}
	backup := connect()
	read(backup, 'B')
	release()
	read(primary, 'A')
	if a.payloads.Load() != 1 || b.payloads.Load() != 1 {
		t.Fatal("duplicated application data")
	}
	e.mu.Lock()
	ma, mb := *e.metric("tcp", "A"), *e.metric("tcp", "B")
	e.mu.Unlock()
	if ma.Bad != 1 || ma.Good != 0 || mb.Bad != 0 || mb.Good != 1 || ma.Silences != 1 {
		t.Fatalf("incorrect counts: %+v %+v", ma, mb)
	}
	book := &p.pool.flows
	book.mu.Lock()
	ids := append([]string(nil), book.order...)
	book.mu.Unlock()
	found := false
	for _, id := range ids {
		if v, ok := book.snapshot(id); ok && v.Winner == "A" && v.QuietMS >= 3000 && v.LateReplyMS >= v.QuietMS {
			found = true
		}
	}
	if !found {
		t.Fatal("quiet and late reply not linked to winning connection")
	}
	t.Logf("quiet at %v. Second client received B; original received A. No replay, 2x%d bytes", elapsed, transferWindow+1)
}

type slowReceiver struct {
	bytes.Buffer
	once sync.Once
}

func (s *slowReceiver) Write(p []byte) (int, error) {
	s.once.Do(func() { time.Sleep(120 * time.Millisecond) })
	return s.Buffer.Write(p)
}
func TestQuietSlowLocalReceiver(t *testing.T) {
	dst := &slowReceiver{}
	data := bytes.Repeat([]byte("0123456789abcdef"), 1+transferWindow/16)
	first := make([]byte, 16384)
	n := copy(first, data[:7171])
	samples := 0
	forwardResponseBuffer(dst, bytes.NewReader(data[n:]), first[:n], first, time.Now(), func(time.Duration) { samples++ })
	if samples != 0 || !bytes.Equal(dst.Bytes(), data) {
		t.Fatal("local stall attributed to upstream or response corrupted")
	}
	e := scoreFixture()
	e.networkChanged = time.Now().Add(-time.Minute)
	e.recordTransferFrom("one", "A", 500*time.Millisecond, time.Now().Add(-time.Hour))
	if len(e.transfers) > 0 {
		t.Fatal("old connection polluted new network")
	}
}

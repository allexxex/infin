package main

import (
	"sync"
	"testing"
	"time"
)

func TestSmartRecentBusinessSuccess(t *testing.T) {
	e := scoreFixture()
	check := func(recent, last string, a, b int) {
		t.Helper()
		s := e.snapshot()
		rows := s["members"].([]result)
		if s["recent"] != recent || s["last"] != last || s["recentSeconds"] != 300 ||
			s["recentBasis"] != "success_samples" || rows[0]["recentCount"] != a || rows[1]["recentCount"] != b {
			t.Fatal(s)
		}
	}
	e.order("tcp", "web.test")
	e.order("udp", "game.test")
	e.record("tcp", "", "B", time.Millisecond, true)
	e.record("tcp", "web.test", "A", time.Millisecond, false)
	e.record("udp", "game.test", "B", time.Millisecond, false)
	e.recordSpeed("A", 1<<20)
	e.recordTransfer("web.test", "B", time.Second)
	e.recordLoss("B", .1)
	e.record("tcp", "web.test", "foreign", time.Millisecond, true)
	e.control("pin", "B", 0)
	check("", "", 0, 0)
	// Count slow but successful replies too. These may not update latency.
	e.record("tcp", "web.test", "A", 5*time.Second, true)
	e.record("udp", "game.test", "A", time.Millisecond, true)
	e.record("tcp", "web.test", "B", time.Millisecond, true)
	check("A", "B", 2, 1)
	e.record("udp", "game.test", "B", time.Millisecond, true)
	e.record("tcp", "", "A", time.Millisecond, true)
	check("B", "B", 2, 2)
	if len(e.recent) != 2 || e.successSeq != 4 || e.pin != "B" {
		t.Fatal("unbound sample or modified control")
	}
}

func TestSmartRecentWindow(t *testing.T) {
	e := scoreFixture()
	start := time.Unix(1800000000, 0)
	e.noteSuccess("A", start)
	e.noteSuccess("A", start)
	e.noteSuccess("B", start.Add(100*time.Second))
	e.noteSuccess("B", start.Add(200*time.Second))
	e.noteSuccess("A", start.Add(250*time.Second))
	if recent, last := e.recentUsage(start.Add(299 * time.Second)); recent != "A" || last != "A" {
		t.Fatal(recent, last)
	}
	if recent, last := e.recentUsage(start.Add(300 * time.Second)); recent != "B" || last != "A" || e.recent["A"].count != 1 {
		t.Fatal("expired samples still influence selection", recent, last)
	}
	if recent, last := e.recentUsage(start.Add(400 * time.Second)); recent != "A" || last != "A" {
		t.Fatal("wrong tie break", recent, last)
	}
	if recent, last := e.recentUsage(start.Add(550 * time.Second)); recent != "" || last != "" || len(e.recent) != 0 {
		t.Fatal("idle sample retained", recent, last)
	}
	for i := range 1000 {
		e.noteSuccess("B", start.Add(time.Duration(i)*time.Second))
	}
	if e.recent["B"].count != 300 {
		t.Fatal("rolling window not bounded")
	}
	e.noteSuccess("A", start.Add(time.Hour))
	if recent, last := e.recentUsage(start.Add(time.Hour)); recent != "A" || last != "A" || len(e.recent) != 1 {
		t.Fatal("idle gap", recent, last)
	}
}

func TestSmartRecentConcurrent(t *testing.T) {
	e := scoreFixture()
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 64 {
				switch i % 3 {
				case 0:
					e.snapshot()
				case 1:
					e.record("tcp", "web.test", "A", time.Millisecond, true)
				case 2:
					e.record("udp", "game.test", "B", time.Millisecond, true)
				}
			}
		}()
	}
	wg.Wait()
	for _, row := range e.snapshot()["members"].([]result) {
		if row["recentCount"] != 128 {
			t.Fatal(row)
		}
	}
}

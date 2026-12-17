package main

import (
	"sync"
	"sync/atomic"
	"testing"
)

// No OS hooks or real network changes are required for lifecycle coverage.
func TestNetworkWatchLifecycle(t *testing.T) {
	var set networkWatchSet
	registrations, stops := 0, 0
	var notify func()
	start := func(signal func()) func() {
		registrations++
		notify = signal
		return func() {
			if !set.mu.TryLock() {
				t.Fatal("OS cancellation ran under a subscriber lock")
			}
			set.mu.Unlock()
			stops++
			// A late callback cannot leak into the next registration.
			signal()
		}
	}
	a := set.open(start)
	for range 128 {
		notify()
	}
	if !a.changed() || len(a.wake) != 1 {
		t.Fatal("missed or unbounded wake-up")
	}
	b := set.open(start)
	if b.changed() || registrations != 1 {
		t.Fatal("did not establish an independent starting generation")
	}
	a.close()
	a.close()
	if stops != 0 {
		t.Fatal("one active user lost their network subscription")
	}
	notify()
	if !b.changed() || len(b.wake) != 1 {
		t.Fatal("remaining observer not notified")
	}
	old := notify
	b.close()
	if stops != 1 || set.current != nil {
		t.Fatal("last observer did not release its subscription")
	}
	c := set.open(start)
	old()
	if c.changed() || len(c.wake) != 0 {
		t.Fatal("late callback notified a different session")
	}
	c.close()
	if registrations != 2 || stops != 2 {
		t.Fatal("unbalanced registration")
	}
	plain := set.open(func(func()) func() { return nil })
	if plain.changed() {
		t.Fatal("unsupported source invented an event")
	}
	plain.close()
}

func TestNetworkWatchConcurrent(t *testing.T) {
	var set networkWatchSet
	var active atomic.Int32
	start := func(signal func()) func() {
		active.Add(1)
		signal()
		return func() { signal(); active.Add(-1) }
	}
	for range 3 {
		pinned := set.open(start)
		var workers sync.WaitGroup
		for range 8 {
			workers.Go(func() {
				for range 60 {
					w := set.open(start)
					w.source.signal()
					if !w.changed() {
						t.Error("generation lost")
					}
					w.close()
				}
			})
		}
		workers.Go(func() {
			for range 400 {
				pinned.source.signal()
			}
		})
		workers.Go(pinned.close)
		workers.Go(pinned.close)
		workers.Wait()
		if active.Load() != 0 || set.current != nil {
			t.Fatal("concurrent unsubscribe leaked a listener")
		}
	}
}

package main

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestSmartGatePinAndLateHealthyNode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPool()
		defer p.cancel()
		e := newEngine(GroupPlan{Type: "smart", EvaluateBeforeUse: true, Outbounds: []string{"A", "B", "C", "D", "E", "F", "G"}})
		var calls atomic.Int32
		p.testCheck = func(ctx context.Context, node string) bool {
			calls.Add(1)
			if node == "G" {
				time.Sleep(100 * time.Millisecond)
				return ctx.Err() == nil
			}
			<-ctx.Done()
			return false
		}
		if err := e.control("pin", "A", 1); err != nil {
			t.Fatal(err)
		}
		if !p.beforeUse(e) || calls.Load() != 0 || e.initialStatus() != "waiting" {
			t.Fatal("pin should bypass the gate without marking it ready")
		}
		time.Sleep(2 * time.Second)
		start := time.Now()
		if !p.beforeUse(e) || calls.Load() != 7 || time.Since(start) >= 8*time.Second || e.order("tcp", "")[0] != "G" {
			t.Fatal("healthy last node missed", calls.Load(), time.Since(start), e.initialStatus())
		}
	})
}

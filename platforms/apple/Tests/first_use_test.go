package tunnel

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAppleFirstCheckAndControl(t *testing.T) {
	cfg := jsonText(sample("smart", []int{1, 2}, true))
	_, p, err := prepare(cfg, "smart", `{"names":["PrivateA","PrivateB"],"evaluateBeforeUse":true}`)
	if err != nil {
		t.Fatal(err)
	}
	defer p.cancel()
	e := p.engines[0]
	var count atomic.Int32
	var ok atomic.Bool
	p.testCheck = func(ctx context.Context, n string) bool {
		count.Add(1)
		time.Sleep(50 * time.Millisecond)
		return ok.Load() && n == "edge-1"
	}
	if e.initialStatus() != "waiting" {
		t.Fatal(e.initialStatus())
	}
	round := func(want bool) {
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if p.beforeUse(e) != want {
					t.Errorf("wanted %v", want)
				}
			}()
		}
		wg.Wait()
	}
	round(false)
	if count.Load() != 2 || e.initialStatus() != "retry" {
		t.Fatal(count.Load(), e.initialStatus())
	}
	ok.Store(true)
	time.Sleep(3100 * time.Millisecond)
	round(true)
	if count.Load() != 4 || e.initialStatus() != "ready" {
		t.Fatal(count.Load(), e.initialStatus())
	}
	get := func(s string) map[string]any {
		var r map[string]any
		if err := json.Unmarshal([]byte(smartMessage(p, s)), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	bad := get(`{"action":"test","node":"edge-0"}`)
	if bad["error"] == nil || count.Load() != 5 {
		t.Fatal("manual failure ignored")
	}
	success := get(`{"action":"test","node":"edge-1"}`)
	if success["error"] != nil || count.Load() != 6 {
		t.Fatal("manual success ignored")
	}
	if asMap(asMap(arr(success["members"])[1])["tcp"])["good"].(float64) != 2 {
		t.Fatal("not recorded")
	}
	pin := get(`{"action":"pin","node":"edge-0","seconds":1}`)
	if pin["pinned"] != "edge-0" {
		t.Fatal("no pin")
	}
	time.Sleep(1100 * time.Millisecond)
	expired := get(`{"action":"status"}`)
	if expired["pinned"] != "" {
		t.Fatal("stale pin")
	}
	for i := 0; i < 180; i++ {
		site := fmt.Sprintf("example-%03d.com", i)
		node := e.order("tcp", site)[0]
		e.record("tcp", site, node, 20*time.Millisecond, true)
	}
	s := get(`{"action":"status"}`)
	if len(arr(s["decisions"])) != 80 {
		t.Fatal("history length", len(arr(s["decisions"])))
	}
}

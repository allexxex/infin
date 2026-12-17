package tunnel

import (
	"testing"
	"time"
)

func TestMobileHandoffWakesSmart(t *testing.T) {
	p := newPool()
	defer p.cancel()
	e := newEngine(groupPlan{Type: "smart", Scheduled: true, Outbounds: []string{"edge-0"}})
	p.engines = []*engine{e}
	p.monitorNetwork()
	started := time.Now()
	e.recordSpeed("edge-0", 42)
	mobileNetwork.Add(1)
	signalMobileNetwork()
	select {
	case <-e.probeWake:
	case <-time.After(2 * time.Second):
		t.Fatal("Smart waited for the five-second fallback instead of a native path change")
	}
	p.recordProbeSpeed("edge-0", result{"bps": int64(43)}, started)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.metric("tcp", "edge-0").Speed != 0 {
		t.Fatal("handoff retained an old download or accepted a stale completion")
	}
}

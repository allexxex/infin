package main

import "testing"

func TestSmartSharedAvoid(t *testing.T) {
	p := newPool()
	defer p.cancel()
	for _, tag := range []string{"one", "two", "three"} {
		p.engines = append(p.engines, newEngine(GroupPlan{Tag: tag, Type: "smart", Outbounds: []string{"A", "B"}}))
	}
	ctl := func(tag, action string) {
		if err := p.smartControl(t.Context(), tag, action, "A", 0); err != nil {
			t.Fatal(err)
		}
	}
	ctl("three", "pin")
	ctl("one", "avoid")
	if p.engines[1].order("tcp", "test.site")[0] != "B" || p.engines[2].order("tcp", "test.site")[0] != "A" {
		t.Fatal("shared avoidance or pin")
	}
	ctl("one", "unavoid")
	if len(p.engines[1].avoid) > 0 {
		t.Fatal("avoid not cleared")
	}
}

package tunnel

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/group"
	sbjson "github.com/sagernet/sing/common/json"
)

const fixtureSession = "0123456789abcdef0123456789abcdef"
const fixtureCommand = "m1:" + fixtureSession + ":"

// Two independent, fully local SOCKS servers prove that the requested
// edge is used even when a different edge is selected for normal traffic.
func TestEmbeddedActiveMeasurements(t *testing.T) {
	var outbounds []any
	fixtures := []*measureFixture{newMeasureFixture(t), newMeasureFixture(t)}
	for index, f := range fixtures {
		l, err := localListener(0)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go f.serveFixture(c)
			}
		}()
		outbounds = append(outbounds, map[string]any{"type": "socks", "tag": fmt.Sprintf("edge-%d", index),
			"version": "5", "server": "127.0.0.1", "server_port": l.Addr().(*net.TCPAddr).Port})
	}
	outbounds = append(outbounds,
		map[string]any{"type": "selector", "tag": "PROXY", "outbounds": []string{"edge-0", "edge-1"}},
		map[string]any{"type": "direct", "tag": "direct"})
	config := jsonText(map[string]any{"log": map[string]any{"disabled": true}, "outbounds": outbounds, "route": map[string]string{"final": "PROXY"}})
	ctx := include.Context(context.Background())
	opts, err := sbjson.UnmarshalExtendedContext[option.Options](ctx, []byte(config))
	if err != nil {
		t.Fatal(err)
	}
	instance, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		t.Fatal(err)
	}
	if err = instance.Start(); err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	selected := instance.Outbound().Default()
	if selected.Tag() != "PROXY" || group.RealTag(selected, "tcp") != "edge-0" {
		t.Fatal("expected initial edge-0")
	}
	relay := newPool()
	defer relay.cancel()
	relay.engines = []*engine{
		newEngine(groupPlan{Type: "smart", Outbounds: []string{"edge-0", "edge-1"}}),
		newEngine(groupPlan{Type: "smart", Outbounds: []string{"edge-1"}}),
		newEngine(groupPlan{Type: "fallback", Outbounds: []string{"edge-1"}}),
	}
	active := bindMeasures(fixtureSession, config, instance.Outbound(), relay)
	if active == nil || len(active.edges) != 2 {
		t.Fatal("active edge mapping")
	}
	defer active.close()
	active.networkChanged(true)
	if bindMeasures("broken-id", config, instance.Outbound(), relay) != nil {
		t.Fatal("invalid session")
	}
	invalid := bindMeasures(fixtureSession, `{"outbounds":[{"tag":"edge-0","type":"direct"},{"tag":"edge-1","type":"socks","detour":"direct"}]}`, instance.Outbound(), relay)
	if invalid == nil || len(invalid.edges) != 0 {
		t.Fatal("non-node or detour accepted")
	}
	for _, addr := range []string{"example.invalid:443", "www.gstatic.com:80", "1.1.1.1:53"} {
		if _, err = active.edges[0].dial(ctx, "tcp", addr); err != badPlan {
			t.Fatal("arbitrary target accepted")
		}
	}
	for _, task := range []struct {
		message string
		edge    int
	}{
		{"1:0:1:delay:0:0", 1}, {"1:1:0:delay:0:0", 0}, {"2:0:0:udp:0:0", 0},
		{"3:0:1:download:1:2", 1}, {"4:0:0:upload:1:2", 0},
	} {
		raw := active.handle(fixtureCommand+task.message, fixtures[task.edge].roots)
		row := measureResult(t, raw)
		if row["status"] != "ok" || strings.Contains(raw, fixtureSession) || asMap(row["stages"])["direct"] == true {
			t.Fatalf("%s: %s", task.message, raw)
		}
	}
	for i, f := range fixtures {
		if f.heads.Load() != 2 || f.udp.Load() != int64(1-i) || f.up.Load() != int64(1-i)<<20 || f.down.Load() != int64(i)<<20 {
			t.Fatalf("edge %d did not carry exactly its own requests", i)
		}
	}
	if group.RealTag(selected, "tcp") != "edge-0" {
		t.Fatal("normal traffic selection changed")
	}
	for i, e := range relay.engines {
		if got := e.metric("tcp", "edge-1").Speed; (got > 0) != (i < 2) {
			t.Fatalf("wrong download feedback for engine %d: %d", i, got)
		}
		if e.metric("tcp", "edge-0").Speed != 0 {
			t.Fatal("upload leaked into Smart download scores")
		}
	}
}

func TestMeasureActiveWire(t *testing.T) {
	if MeasureActive(fixtureCommand+"1:0:0:delay:0:0") != measureStale {
		t.Fatal("inactive provider")
	}
	p := &providerMeasures{key: fixtureSession, online: true, edges: map[int]providerEdge{}}
	for _, i := range []int{0, 1, 2, 3, 4, 63} {
		p.edges[i] = providerEdge{tcpOnly: true, dial: func(context.Context, string, string) (net.Conn, error) { return nil, net.ErrClosed }}
	}
	activeMeasures.Store(p)
	defer func() { activeMeasures.Store(nil); p.close() }()
	for _, msg := range []string{
		"m1:00000000000000000000000000000000:1:0:0:delay:0:0",
		`{"action":"delay","node":{"type":"direct"}}`,
		fixtureCommand + "1:0:0:delay:0:0:server", fixtureCommand + "1:0:0:delay:0:0\n",
		fixtureCommand + "1:0:0:direct:0:0", fixtureCommand + "1:0:0:download:65:1",
		fixtureCommand + "1:0:0:download:1:9", fixtureCommand + "1:0:0:udp:1:1",
		fixtureCommand + "1:0:64:delay:0:0", fixtureCommand + "1:0:5:delay:0:0",
		fixtureCommand + "1:0:0:udp:0:+0", fixtureCommand + "1:0:0:udp:0:00",
		fixtureCommand + "1:1:0:udp:0:0", fixtureCommand + "01:0:0:udp:0:0",
		fixtureCommand + "0:cancel", fixtureCommand + "9223372036854775808:cancel",
	} {
		r := MeasureActive(msg)
		if r != measureInvalid && r != measureStale || p.last != 0 {
			t.Fatal("unexpected acceptance", msg, r)
		}
	}
	if MeasureActive(fixtureCommand+"1:cancel") != measureCanceled ||
		MeasureActive(fixtureCommand+"1:0:0:udp:0:0") != measureStale {
		t.Fatal("late first item")
	}
	if MeasureActive(fixtureCommand+"2:0:63:udp:0:0") != `{"status":"unsupported"}` ||
		MeasureActive(fixtureCommand+"1:cancel") != measureStale {
		t.Fatal("stale cancellation")
	}
	for _, cmd := range []string{"2:1:63:udp:0:0", "2:0:0:udp:0:0", "2:1:0:delay:0:0", "2:2:0:udp:0:0"} {
		if MeasureActive(fixtureCommand+cmd) != measureInvalid {
			t.Fatal("replay or modified batch", cmd)
		}
	}
	for i := 0; i < 5; i++ {
		r := measureResult(t, MeasureActive(fixtureCommand+fmt.Sprintf("3:%d:%d:download:64:1", i, i)))
		if (i == 4) != (r["status"] == "limit") {
			t.Fatal("payload limit", i, r)
		}
	}
	p.batch.stop()
	if MeasureActive(fixtureCommand+"3:4:4:download:64:1") != measureCanceled {
		t.Fatal("expired run")
	}
}

func TestMeasureActiveInterruption(t *testing.T) {
	started := make(chan struct{}, 3)
	p := &providerMeasures{key: fixtureSession, online: true, edges: map[int]providerEdge{
		0: {dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			started <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		}},
	}}
	defer p.close()
	start := func(id int) chan string {
		answer := make(chan string, 1)
		go func() { answer <- p.handle(fixtureCommand+fmt.Sprintf("%d:0:0:delay:0:0", id), nil) }()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("no probe")
		}
		return answer
	}
	check := func(out chan string, expected string) {
		t.Helper()
		select {
		case reply := <-out:
			if reply != expected {
				t.Fatal("interruption", reply)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("cancellation blocked behind probe")
		}
	}
	first := start(1)
	if p.handle(fixtureCommand+"2:0:0:delay:0:0", nil) != `{"status":"busy"}` {
		t.Fatal("parallel dispatch")
	}
	p.handle(fixtureCommand+"1:cancel", nil)
	check(first, measureCanceled)
	second := start(2)
	p.networkChanged(false)
	p.networkChanged(true)
	check(second, measureChanged)
	if p.handle(fixtureCommand+"2:0:0:delay:0:0", nil) != measureChanged {
		t.Fatal("handoff reused old run")
	}
	third := start(3)
	p.close()
	check(third, measureCanceled)
	if p.handle(fixtureCommand+"4:0:0:delay:0:0", nil) != measureStale {
		t.Fatal("closed provider")
	}
}

// http.Transport may return from RoundTrip before a detached DialContext
// unwinds. Stop must wait until the outbound is no longer being touched.
func TestMeasureActiveDialDrain(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})
	release, closed := make(chan struct{}), make(chan struct{})
	p := &providerMeasures{key: fixtureSession, online: true, edges: map[int]providerEdge{
		0: {dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 24*time.Second {
				t.Error("missing transfer deadline")
			}
			close(started)
			<-ctx.Done()
			close(canceled)
			<-release
			return nil, ctx.Err()
		}},
	}}
	answer := make(chan string, 1)
	go func() { answer <- p.handle(fixtureCommand+"1:0:0:download:1:1", nil) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("no transfer")
	}
	go func() { p.close(); close(closed) }()
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("dial not canceled")
	}
	select {
	case <-closed:
		close(release)
		t.Fatal("provider returned before the dial unwound")
	case <-time.After(500 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown blocked")
	}
	if <-answer != measureCanceled {
		t.Fatal("late sample accepted")
	}
}

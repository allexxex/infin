package tunnel

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestSmartAvoidOnlyAfterFailure(t *testing.T) {
	for _, healthy := range []bool{true, false} {
		e := newEngine(groupPlan{Type: "smart", Tag: "group", Outbounds: []string{"A", "B", "C"}})
		if err := e.control("avoid", "C", 60); err != nil {
			t.Fatal(err)
		}
		e.handshake = map[string]time.Duration{"A": time.Millisecond}
		var tried atomic.Bool
		a, b := net.Pipe()
		got, ok := chooseConnection(context.Background(), e, "example.org", func(ctx context.Context, node string) (net.Conn, error) {
			switch node {
			case "A":
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(330 * time.Millisecond):
				}
				if healthy {
					return a, nil
				}
			case "C":
				tried.Store(true)
				return a, nil
			}
			return nil, net.ErrClosed
		})
		a.Close()
		b.Close()
		if !ok || healthy && (got.node != "A" || tried.Load()) || !healthy && got.node != "C" {
			t.Fatalf("healthy=%t, winner=%s, avoided dialed=%t", healthy, got.node, tried.Load())
		}
	}
}

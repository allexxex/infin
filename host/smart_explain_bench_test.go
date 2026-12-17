package main

import (
	"fmt"
	"testing"
	"time"
)

// Measure the same two snapshots as a preview dialog. Fixtures use
// a deliberately unsorted sample set and no sockets or live profiles.
func BenchmarkExplainPair(b *testing.B) {
	for _, n := range []int{16, 128, 512} {
		b.Run(fmt.Sprintf("members-%d", n), func(b *testing.B) {
			nodes := make([]string, n)
			for i := range nodes {
				nodes[i] = fmt.Sprintf("route-%03d", i)
			}
			e := newEngine(GroupPlan{Tag: "bench", Type: "smart", Outbounds: nodes, Tolerance: 50})
			for i, name := range nodes {
				for _, network := range []string{"tcp", "udp"} {
					e.record(network, "example.org", name, time.Duration(20+(37*i)%160)*time.Millisecond, true)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, network := range []string{"tcp", "udp"} {
					res, err := e.explain(network, "www.example.org")
					if err != nil || res["total"] != n {
						b.Fatalf("preview %s: %v, members=%v", network, err, res["total"])
					}
				}
			}
		})
	}
}

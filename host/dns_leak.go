//go:build !infin_router

package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"
)

// The only names this diagnostic may expose are disposable public probes.
// Match the core's lease, not just the range: a second VPN can also use FakeIP.
func diagnosticDNSLeak(ctx context.Context, req dnsCheck, d subscriptionResolver, c *console) (result, error) {
	if req.SubscriptionDoH || req.Type != "" {
		return nil, errors.New("请重新选择 DNS 泄露检测范围")
	}
	switch req.Name {
	case "":
		req.Name = "example.org"
	case "example.org", "google.com", "github.com":
	default:
		return nil, errors.New("仅支持内置的公共测试域名")
	}
	if c == nil || !c.enhanced {
		return nil, errors.New("DNS 泄露检测需要随应用提供的增强内核")
	}
	p := c.current()
	if p == nil {
		return nil, errors.New("请先启动代理或 TUN，再检测运行中的 DNS")
	}
	generation := p.hot.revision.Load()
	start := time.Now()
	changes := watchNetwork()
	defer changes.close()
	sample := observeNetwork()
	name := "infin-" + randomToken()[:20] + "." + req.Name
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var rows [2]result
	var probes sync.WaitGroup
	for i, kind := range []string{"A", "AAAA"} {
		probes.Go(func() {
			rows[i] = probeDNSFamily(ctx, p.target, d, name, kind)
		})
	}
	probes.Wait()
	if p != c.current() || generation != p.hot.revision.Load() {
		return nil, errCoreChanged
	}
	if sample.Key != observeNetwork().Key || changes.changed() {
		return nil, errors.New("当前网络已变化，请重新检测")
	}
	return result{"ok": true, "kind": "leak", "tun": p.tun, "name": name, "checks": rows, "ms": time.Since(start).Milliseconds()}, nil
}

func probeDNSFamily(ctx context.Context, t *target, d subscriptionResolver, name, kind string) result {
	out := result{"type": kind, "state": "core-error", "system": "skipped"}
	info, err := t.observeDNS(ctx, name, kind)
	if err != nil {
		return out
	}
	out["resolver"], out["status"], out["restored"] = info.Resolver, info.Status, info.Restored
	if info.Status == 5 {
		// Do not circumvent a domain block by asking the OS independently.
		out["state"] = "blocked"
		return out
	}
	family, pool := "ip4", fakeV4
	if kind == "AAAA" {
		family, pool = "ip6", fakeV6
	}
	if !info.Virtual || info.Status != 0 || len(info.Answers) != 1 || !pool.Contains(info.Answers[0]) {
		out["state"] = "not-virtual"
		return out
	}
	if !info.Restored {
		out["state"] = "not-restored"
		return out
	}
	lease := info.Answers[0]
	out["lease"] = lease
	// The trailing dot prevents probing private search suffixes. This is a
	// native lookup only, without the subscription resolver's DoH fallback.
	addrs, err := d.system(ctx, family, name+".")
	out["state"], out["system"] = compareDNSLease(lease, addrs, err)
	return out
}

func compareDNSLease(lease netip.Addr, addrs []netip.Addr, err error) (string, string) {
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return "mismatch", "missing"
		}
		return "inconclusive", "error"
	}
	if len(addrs) == 0 {
		return "inconclusive", "empty"
	}
	for _, ip := range addrs {
		if ip.Unmap() != lease {
			return "mismatch", "different"
		}
	}
	return "match", "same"
}

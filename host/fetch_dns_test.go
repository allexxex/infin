package main

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func dnsIPs(s string) []netip.Addr {
	var ips []netip.Addr
	for _, ip := range strings.Fields(s) {
		ips = append(ips, netip.MustParseAddr(ip))
	}
	return ips
}

func TestSubscriptionResolve(t *testing.T) {
	const fake = "198.18.0.94 2001:2::58"
	const host = "api.github.com"
	for _, tc := range []struct {
		name, domain, initial string
		enabled               bool
		remote                string
		want                  error
	}{
		{"default", host, fake, false, "", errFakeDNS},
		{"public only", host, "1.1.1.1", true, "", nil},
		{"fake", host, fake, true, "8.8.4.4", nil},
		{"mixed public", host, fake + " 1.1.1.1", true, "8.8.4.4", nil},
		{"mapped", host, "::ffff:198.19.255.254", true, "8.8.4.4", nil},
		{"literal", "198.18.0.94", fake, true, "", errUnsafe},
		{"no public host", "local.internal", fake, true, "", errUnsafe},
		{"invalid domain", "api.github.com/secret?key=test", fake, true, "", errUnsafe},
		{"ipv6 benchmark only", host, "2001:2::42", true, "", errUnsafe},
		{"mixed private", host, fake + " 192.168.0.1", true, "", errUnsafe},
		{"mixed loopback", host, fake + " ::ffff:127.0.0.1", true, "", errUnsafe},
		{"mixed ULA", host, fake + " fd00::1", true, "", errUnsafe},
		{"mixed ULA fc", host, fake + " fc00::1", true, "", errUnsafe},
		{"mixed reserved", host, fake + " 192.0.2.2", true, "", errUnsafe},
		{"mixed link local", host, fake + " fe80::10", true, "", errUnsafe},
		{"mixed scoped", host, fake + " 2001:2::12%eth0", true, "", errUnsafe},
		{"empty", host, "", true, "", errUnsafe},
		{"remote mixed", host, fake, true, "8.8.8.8 10.1.2.3", errDoH},
		{"remote synthetic", host, fake, true, fake, errDoH},
		{"remote empty", host, fake, true, " ", errDoH},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			ips, err := resolveSubscription(context.Background(), tc.domain, dnsIPs(tc.initial), tc.enabled, func(ctx context.Context, q string) ([]netip.Addr, error) {
				if called || q != host {
					t.Fatal("unexpected external DNS query")
				}
				called = true
				return dnsIPs(tc.remote), nil
			})
			if !errors.Is(err, tc.want) || called != (tc.remote != "") {
				t.Fatalf("error %v called %v", err, called)
			}
			if err == nil {
				want := tc.initial
				if called {
					want = tc.remote
				}
				if len(ips) != 1 || ips[0].String() != want {
					t.Fatalf("unexpected target %v", ips)
				}
			}
		})
	}
}

func TestSubscriptionDNSResponse(t *testing.T) {
	const good = `{"Status":0,"TC":false,"Question":[{"name":"api.github.com","type":1}],"Answer":[{"type":5,"name":"api.github.com.","data":"edge.github.com."},{"type":1,"name":"edge.github.com","data":"1.1.1.1"}]}`
	const noAAAA = `{"Status":0,"TC":false,"Question":[{"name":"api.github.com","type":28}]}`
	ips, err := parseDoH([]byte(good), "api.github.com", 1)
	if err != nil || len(ips) != 1 || ips[0].String() != "1.1.1.1" {
		t.Fatal("CNAME rejected")
	}
	if ips, err := parseDoH([]byte(noAAAA), "api.github.com", 28); err != nil || len(ips) != 0 {
		t.Fatal("no AAAA")
	}
	for _, change := range [][2]string{
		{"0,", "2,"}, {"false", "true"}, {"api.github.com", "other.net"}, {"edge.github.com.", "localhost."},
		{"1.1.1.1", "127.0.0.1"}, {"1.1.1.1", "169.254.169.254"}, {"1.1.1.1", "198.19.0.1"}, {"1.1.1.1", "::ffff:1.1.1.1"},
		{"1.1.1.1", "bad"}, {"1.1.1.1", "fd00::10"}, {`"Answer":`, `"Additional":[{"type":1,"data":"10.0.0.1"}],"Answer":`},
	} {
		if _, err := parseDoH([]byte(strings.Replace(good, change[0], change[1], 1)), "api.github.com", 1); err == nil {
			t.Fatalf("accepted altered answer: %v", change)
		}
	}
}

// Explicitly opt in to a public HTTPS smoke test. No user URLs or secrets.
func TestPublicSubscriptionDNS(t *testing.T) {
	if os.Getenv("INFIN_TEST_PUBLIC_DOH") != "1" {
		t.Skip("offline by default")
	}
	ctx := context.Background()
	ips, err := lookupDoH(ctx, "api.github.com")
	if err != nil || len(ips) == 0 {
		t.Fatalf("DoH unavailable: %v", err)
	}
	old := subscriptionDoH
	defer func() { subscriptionDoH = old }()
	subscriptionDoH = true
	body, err := loadSubscription(ctx, "https://api.github.com/")
	if err != nil || !strings.Contains(body, "current_user_url") {
		t.Fatalf("public endpoint failed: %v", err)
	}
}

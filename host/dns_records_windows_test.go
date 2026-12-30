//go:build windows && !infin_router

package main

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestDNSLeakWindowsRecordSelection(t *testing.T) {
	const name = "infin-probe.example.org."
	ip4 := netip.MustParseAddr("198.18.0.23")
	ip6 := netip.MustParseAddr("2001:2::d")
	owner, _ := windows.UTF16PtrFromString("INFIN-probe.example.org")
	other, _ := windows.UTF16PtrFromString("different.example.org")
	addr := func(ip netip.Addr) *windows.DNSRecord {
		r := &windows.DNSRecord{Name: owner, Dw: windows.DnsSectionAnswer | 0x8, Type: windows.DNS_TYPE_AAAA}
		if ip.Is4() {
			r.Type = windows.DNS_TYPE_A
		}
		r.Length = uint16(copy(r.Data[:], ip.AsSlice()))
		return r
	}
	head := addr(ip4)
	extra, wrongName, short, correct := addr(ip6.Next()), addr(ip6.Next()), addr(ip6.Next()), addr(ip6)
	extra.Dw = windows.DnsSectionAdditional
	wrongName.Name = other
	short.Length = 4
	head.Next, extra.Next, wrongName.Next, short.Next = extra, wrongName, short, correct
	if got := leakRecordAddresses(name, windows.DNS_TYPE_A, head); !slices.Equal(got, []netip.Addr{ip4}) {
		t.Fatalf("A answers: %v", got)
	}
	got := leakRecordAddresses(name, windows.DNS_TYPE_AAAA, head)
	if !slices.Equal(got, []netip.Addr{ip6}) {
		t.Fatalf("AAAA answers: %v", got)
	}
	correct.Next = addr(ip6.Next())
	got = leakRecordAddresses(name, windows.DNS_TYPE_AAAA, head)
	if state, _ := compareDNSLease(ip6, got, nil); state != "mismatch" {
		t.Fatal("mixed answers must not be accepted")
	}
}

func TestDNSLeakWindowsResolverScope(t *testing.T) {
	if dnsCheckResolver("subscription").doh == nil || dnsCheckResolver("leak").doh != nil {
		t.Fatal("incorrect subscription fallback")
	}
	lookup := dnsCheckResolver("leak").system
	if _, err := lookup(t.Context(), "ip", "invalid."); err == nil {
		t.Fatal("expected explicit family")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := lookup(ctx, "ip6", "invalid."); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestDNSLeakWindowsSlowRecordClient(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	done := make(chan error, 1)
	go func() {
		_, err := runDNSRecordQuery(ctx, func() ([]netip.Addr, error) {
			cancel()
			<-release
			return nil, nil
		})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked on the synchronous DNS client")
	}
}

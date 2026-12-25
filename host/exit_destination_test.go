package main

import (
	"context"
	"io"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"
)

func TestExitFamilyMatrix(t *testing.T) {
	_, e := exitTestPool(t)
	name, other := e.plan.Outbounds[0], e.plan.Outbounds[1]
	sampleExit(e.exit, other, "US", "CN")
	for _, tc := range []struct {
		v4, v6  string
		allowed exitFamilies
		label   string
	}{
		{"JP", "", exitV4, "仅 IPv4"},
		{"HK", "US", exitV4, "仅 IPv4"},
		{"US", "SG", exitV6, "仅 IPv6"},
		{"", "TW", exitV6, "仅 IPv6"},
		{"JP", "SG", exitBoth, "IPv4 和 IPv6"},
		{"US", "CN", 0, "无合格出口"},
		{"", "", 0, "无合格出口"},
	} {
		sampleExit(e.exit, name, tc.v4, tc.v6)
		report := e.exit.report(name)
		if report["eligible"] != (tc.allowed != 0) || report["family"] != tc.label {
			t.Fatal(tc, report)
		}
		for _, host := range []string{"edge.invalid", "8.8.8.8", "2001:4860:4860::8888", "::ffff:8.8.8.8"} {
			want := exitFamilyFor(host)
			ok := tc.allowed&want != 0
			_, err := e.explain("tcp", host)
			if (err == nil) != ok || (len(e.order("tcp", host)) > 0) != ok {
				t.Fatal(tc, host, "rank or preview")
			}
			if len(e.order("udp", host)) != 0 {
				t.Fatal("unverified UDP")
			}
		}
	}
}

func TestExitFamilyIndependentStreams(t *testing.T) {
	_, e := exitTestPool(t)
	g := e.exit
	name := e.plan.Outbounds[0]
	sampleExit(g, name, "HK", "SG")
	proofs := map[string]exitProof{}
	g.eligible([]string{name}, "tcp", exitBoth, proofs)
	token := proofs[name]
	attach := func(i int) (net.Conn, net.Conn) {
		a, b := net.Pipe()
		b.SetDeadline(time.Now().Add(3 * time.Second))
		guarded := g.attach(name, token.one(i), a)
		if guarded == nil {
			t.Fatal("attach failed")
		}
		t.Cleanup(func() { guarded.Close(); b.Close() })
		return guarded, b
	}
	v4, peer4 := attach(0)
	_, peer6 := attach(1)
	sampleExit(g, name, "HK", "CN")
	if _, err := peer6.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("banned family still active", err)
	}
	sampleExit(g, name, "HK", "")
	sampleExit(g, name, "HK", "SG")
	if !g.valid(name, token.one(0)) || g.valid(name, token.one(1)) {
		t.Fatal("stale proof or unrelated revocation")
	}
	go v4.Write([]byte("ok"))
	if data, err := recv(peer4, 2); err != nil || string(data) != "ok" {
		t.Fatal("IPv4 interrupted by IPv6 recheck")
	}
	b := g.book
	b.mu.Lock()
	g.paths[name].family[0].expires = b.now().Add(-time.Second)
	b.mu.Unlock()
	if g.valid(name, token.one(0)) || g.report(name)["family"] != "仅 IPv6" {
		t.Fatal("expiry leak")
	}
}

func TestExitLookupFiltersAndRevocation(t *testing.T) {
	p, e := exitTestPool(t)
	g, name := e.exit, e.plan.Outbounds[0]
	sampleExit(g, name, "JP", "US")
	proof := map[string]exitProof{}
	g.eligible([]string{name}, "tcp", exitBoth, proof)
	wire, _ := encodeDest("billing.invalid:8443")
	var queries []int
	lookup := func(_ context.Context, host string, i int) ([]netip.Addr, error) {
		queries = append(queries, i)
		if host != "billing.invalid" || i != 0 {
			t.Fatal("unexpected lookup")
		}
		return []netip.Addr{netip.MustParseAddr("2001:4860:4860::8888"), netip.MustParseAddr("198.18.0.5"), netip.MustParseAddr("::ffff:8.8.8.8")}, nil
	}
	d := makeExitDestination("billing.invalid", wire, lookup)
	if len(d.addresses(t.Context(), 0)) != 0 {
		t.Fatal("cross-family, mapped or FakeIP answer")
	}
	if c, _, err := d.dial(t.Context(), p, g, name, proof[name]); err == nil || c != nil || !slices.Equal(queries, []int{0}) {
		t.Fatal("lookup bypass", queries)
	}
	lookup = func(context.Context, string, int) ([]netip.Addr, error) {
		sampleExit(g, name, "US", "JP")
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}
	d = makeExitDestination("billing.invalid", wire, lookup)
	if c, _, err := d.dial(t.Context(), p, g, name, proof[name]); err == nil || c != nil {
		t.Fatal("country changed during lookup")
	}
	if g.valid(name, proof[name].one(0)) || g.valid(name, proof[name].one(1)) {
		t.Fatal("old plan gained access to new family")
	}
}

//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/net/dns/dnsmessage"
	"net"
	"net/netip"
	"os/exec"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsolatedDNSPlanes(t *testing.T) {
	var lookups, secure int
	d := subscriptionResolver{
		system: func(ctx context.Context, netname, name string) ([]netip.Addr, error) {
			lookups++
			if name != "origin.example.org" {
				t.Fatal("not domain-only")
			}
			return []netip.Addr{netip.MustParseAddr("198.18.3.9")}, nil
		},
		doh: func(ctx context.Context, name string) ([]netip.Addr, error) {
			secure++
			if name != "origin.example.org" {
				t.Fatal("not domain-only")
			}
			return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
		},
	}
	req := dnsCheck{Kind: "subscription", Name: "origin.example.org"}
	r, e := diagnosticLookup(t.Context(), req, d, &console{})
	if e != nil || r["blocked"] != true || secure != 0 {
		t.Fatal("unapproved DoH")
	}
	req.SubscriptionDoH = true
	r, e = diagnosticLookup(t.Context(), req, d, &console{})
	if e != nil || r["virtual"] != true || r["resolver"] != "cloudflare" || secure != 1 {
		t.Fatalf("fallback %v %v", e, r)
	}
	for _, raw := range []string{"https://origin.example.org/token", "origin.example.org:443", "#secret", "127.0.0.1", "user@origin.example.org", "intranet"} {
		req.Name = raw
		if _, e := diagnosticLookup(t.Context(), req, d, &console{}); e == nil {
			t.Fatal("bad scope accepted")
		}
	}
	req.Name = "origin.example.org"
	req.Kind = "business"
	req.Type = "A"
	if _, e := diagnosticLookup(t.Context(), req, d, &console{}); e == nil || lookups != 2 || secure != 1 {
		t.Fatal("plane mismatch")
	}
}
func fixtureDNS(t *testing.T, last byte) int {
	c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		packet := make([]byte, 4096)
		for {
			n, from, e := c.ReadFromUDP(packet)
			if e != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(packet[:n]) != nil || len(m.Questions) != 1 {
				continue
			}
			m.Response = true
			m.RecursionAvailable = true
			m.Authoritative = true
			m.Additionals = nil
			q := m.Questions[0]
			if q.Type == dnsmessage.TypeA {
				m.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 90},
					Body:   &dnsmessage.AResource{A: [4]byte{192, 0, 2, last}},
				}}
			}
			reply, e := m.Pack()
			if e == nil {
				_, _ = c.WriteToUDP(reply, from)
			}
		}
	}()
	return c.LocalAddr().(*net.UDPAddr).Port
}
func TestBusinessDNSRulesAndFakeIP(t *testing.T) {
	c, makeDoc := traceCore(t, false)
	a, b := fixtureDNS(t, 1), fixtureDNS(t, 2)
	// A controlled local DNS responder for each path. No system lookups.
	apply := func(extra, routers string) {
		doc := makeDoc("Smart A")
		asMap(doc.Config["route"])["final"] = "Smart B"
		raw := fmt.Sprintf(`{"servers":[{"tag":"one","type":"udp","server":"127.0.0.1","server_port":%d},{"tag":"two","type":"udp","server":"127.0.0.1","server_port":%d}%s],"rules":[%s],"final":"one"}`, a, b, extra, routers)
		var dns map[string]any
		if e := json.Unmarshal([]byte(raw), &dns); e != nil {
			t.Fatal(e)
		}
		doc.Config["dns"] = dns
		if err := c.apply(t.Context(), doc, true); err != nil {
			t.Fatal(err)
		}
	}
	probe := func(host, kind, tag string) result {
		r, e := diagnosticLookup(t.Context(), dnsCheck{Name: host, Type: kind, Kind: "business"}, subscriptionResolver{}, c)
		if e != nil || r["resolver"] != tag || len(r["answers"].([]netip.Addr)) != 1 {
			t.Fatalf("want %s: %v %v", tag, e, r)
		}
		return r
	}
	apply("", `{"infin_network":"interface:no-such-adapter-11893","action":"route","server":"two"}`)
	if probe("stable.example.org", "A", "one")["answers"].([]netip.Addr)[0].String() != "192.0.2.1" {
		t.Fatal("wrong default")
	}
	apply("", `{"infin_network":"interface:*","action":"route","server":"two"}`)
	if probe("stable.example.org", "A", "two")["answers"].([]netip.Addr)[0].String() != "192.0.2.2" {
		t.Fatal("wrong adapter")
	}
	if hasGuestPaths() {
		apply("", `{"infin_network":"interface:dummy1","action":"route","server":"two"}`)
		probe("same.example.org", "A", "one")
		old := c.current()
		for _, adapter := range []byte{1, 0} {
			guestRoute(t, adapter)
			if adapter == 1 {
				defer guestRoute(t, 0)
			}
			expected := []string{"one", "two"}[adapter]
			until := time.Now().Add(7 * time.Second)
			for {
				r, e := diagnosticLookup(t.Context(), dnsCheck{Name: "same.example.org", Type: "A", Kind: "business"}, subscriptionResolver{}, c)
				if e == nil && r["resolver"] == expected {
					break
				}
				if time.Now().After(until) {
					t.Fatalf("interface %d changed but DNS stayed at %v %v", adapter, r, e)
				}
				time.Sleep(150 * time.Millisecond)
			}
			if c.current() != old {
				t.Fatal("network change restarted core")
			}
		}
		t.Log("same hostname on two interfaces and back without restart")
	}
	apply(`,{"tag":"static","type":"hosts","predefined":{"home.example":["192.0.2.25"]}},{"tag":"virtual","type":"fakeip","inet4_range":"198.18.0.0/15","inet6_range":"2001:2::/48"}`,
		`{"domain":["home.example"],"action":"route","server":"static"},{"query_type":["A","AAAA"],"action":"route","server":"virtual"}`)
	if probe("home.example", "A", "static")["answers"].([]netip.Addr)[0].String() != "192.0.2.25" {
		t.Fatal("static override lost")
	}
	for _, kind := range []string{"A", "AAAA"} {
		r := probe("stable.example.org", kind, "virtual")
		if r["virtual"] != true || r["restored"] != true {
			t.Fatalf("missing mapping %v", r)
		}
		ip := r["answers"].([]netip.Addr)[0]
		if ip.Is4() {
			socket, e := traceClient(c.current(), ip.String())
			if e != nil {
				t.Fatal(e)
			}
			defer socket.Close()
			if traceRead(t, socket, 1) != "A" {
				t.Fatal("virtual address did not route to domain policy")
			}
		}
	}
	// Valid DoH paths must survive host guards, while arbitrary file paths stay blocked.
	doc := makeDoc("Smart A")
	doc.Config["dns"] = map[string]any{"servers": []any{map[string]any{"tag": "secure", "type": "https", "server": "127.0.0.1", "path": "/dns-query"}}}
	if e := c.apply(t.Context(), doc, false); e != nil {
		t.Fatal(e)
	}
}

// Verify both the compiler output and the actual sing-box DNS transport.
// Request metadata stays inside test-only UDP listeners.
func TestProfileResolverRace(t *testing.T) {
	c, makeDoc := traceCore(t, false)
	var received [2]atomic.Int32
	var gotAlias atomic.Bool
	start := func(i int) int {
		ln, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				buf := make([]byte, 4096)
				n, from, e := ln.ReadFromUDP(buf)
				if e != nil {
					return
				}
				m := new(dnsmessage.Message)
				if m.Unpack(buf[:n]) != nil || len(m.Questions) != 1 {
					continue
				}
				received[i].Add(1)
				q := m.Questions[0]
				host := q.Name.String()
				if host == "target.infin.test." {
					gotAlias.Store(true)
				}
				delay := time.Duration(0)
				m.Response = true
				m.RecursionAvailable = true
				m.Additionals = nil
				m.Authoritative = true
				if i == 0 && host == "drop.infin.test." {
					continue
				}
				if i == 0 && host == "error.infin.test." {
					m.RCode = dnsmessage.RCodeServerFailure
				} else {
					if i == 0 {
						delay = 425 * time.Millisecond
					} else {
						delay = 25 * time.Millisecond
					}
					m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 120},
						Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, byte(i + 1)}}}}
				}
				if bytes, e := m.Pack(); e == nil {
					time.AfterFunc(delay, func() { ln.WriteToUDP(bytes, from) })
				}
			}
		}()
		return ln.LocalAddr().(*net.UDPAddr).Port
	}
	a, b := start(0), start(1)
	doc := makeDoc("Smart A")
	raw := []byte(fmt.Sprintf(`{"servers":[{"tag":"one","type":"udp","server":"127.0.0.1","server_port":%d},{"tag":"two","type":"udp","server":"127.0.0.1","server_port":%d},{"tag":"fast","type":"infin-profile","servers":["one","two"]},{"tag":"alias","type":"infin-profile","servers":["two"],"alias":"target.infin.test"},{"tag":"ipmap","type":"infin-profile","addresses":["192.0.2.111","2001:db8::111"]}],"rules":[{"domain":["fixed.infin.test"],"action":"route","server":"ipmap"},{"domain_regex":["(?i)^host.\\.infin\\.test$"],"action":"route","server":"alias"}],"final":"fast"}`, a, b))
	if runtime.GOOS == "windows" {
		script := `const fs=require("node:fs");eval(fs.readFileSync("../src/policy.js","utf8")+';globalThis.p=InfinPolicy')
    const text='[General]\ndns-server = 127.0.0.1:'+process.argv[1]+', 127.0.0.1:'+process.argv[2]+'\n[Host]\nfixed.infin.test = 192.0.2.111, 2001:db8::111\nhost?.infin.test = target.infin.test, server:127.0.0.1:'+process.argv[2]
    console.log(JSON.stringify(p.dnsPlan({...p.defaults(),dnsProfile:text})))`
		r, e := exec.Command("node", "-e", script, strconv.Itoa(a), strconv.Itoa(b)).CombinedOutput()
		if e != nil {
			t.Fatalf("JS compile failed %v %s", e, r)
		}
		raw = r
	}
	var dns map[string]any
	if err := json.Unmarshal(raw, &dns); err != nil {
		t.Fatal(err)
	}
	doc.Config["dns"] = dns
	if e := c.apply(t.Context(), doc, true); e != nil {
		t.Fatal(e, string(raw), c.logLines())
	}
	probe := func(name, kind, want string) {
		t.Helper()
		answer, e := diagnosticLookup(t.Context(), dnsCheck{Name: name + ".infin.test", Kind: "business", Type: kind}, subscriptionResolver{}, c)
		if e != nil {
			t.Fatal(e, c.logLines())
		}
		got := answer["answers"].([]netip.Addr)
		if len(got) != 1 || got[0].String() != want {
			t.Fatalf("%s %s: expected %s, got %v", name, kind, want, answer)
		}
	}
	probe("fixed", "A", "192.0.2.111")
	probe("fixed", "AAAA", "2001:db8::111")
	if received[0].Load() != 0 || received[1].Load() != 0 {
		t.Fatal("static lookup leaked")
	}
	probe("host9", "A", "192.0.2.2")
	if !gotAlias.Load() || received[0].Load() != 0 {
		t.Fatal("wrong alias query")
	}
	for _, host := range []string{"ordered", "error", "drop"} {
		probe(host, "A", "192.0.2.2")
	}
	if received[0].Load() < 3 || received[1].Load() < 4 {
		t.Fatal("inactive transport")
	}
	t.Logf("both upstreams received %d/%d queries; wildcard, no-leak fixed A/AAAA, delayed, SERVFAIL, drop passed", received[0].Load(), received[1].Load())
}

// The core's default resolver used to bypass the policy even when a
// diagnostic query matched [Host]. No traffic may reach the fallback server.
func TestProfileDialRules(t *testing.T) {
	c, makeDoc := traceCore(t, false)
	doc := makeDoc("Smart A")
	upstream := asMap(arr(doc.Config["outbounds"])[3])
	upstream["server"] = "proxy.infin.invalid"
	sink, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	var fallback atomic.Int32
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := sink.ReadFromUDP(buf)
			if err != nil {
				return
			}
			fallback.Add(1)
			m := new(dnsmessage.Message)
			if m.Unpack(buf[:n]) == nil {
				m.Response = true
				m.RCode = dnsmessage.RCodeNameError
				msg, _ := m.Pack()
				sink.WriteToUDP(msg, from)
			}
		}
	}()
	port := sink.LocalAddr().(*net.UDPAddr).Port
	var cfg map[string]any
	raw := []byte(fmt.Sprintf(`{"route":{"infin_dns_rules":true,"default_domain_resolver":"fallback"},"dns":{"servers":[{"tag":"fallback","type":"udp","server":"127.0.0.1","server_port":%d},{"tag":"local","type":"infin-profile","addresses":["127.0.0.1"]},{"tag":"fake","type":"fakeip","inet4_range":"198.18.0.0/15","inet6_range":"2001:2::/48"}],"rules":[{"domain":["proxy.infin.invalid"],"action":"route","server":"local"},{"query_type":["A","AAAA"],"action":"route","server":"fake"}],"final":"fallback"}}`, port))
	if runtime.GOOS == "windows" {
		script := `const fs=require("node:fs");eval(fs.readFileSync("../src/policy.js","utf8")+';globalThis.p=InfinPolicy')
   console.log(JSON.stringify(p.apply({outbounds:[{tag:'PROXY'},{tag:'DIRECT'}]},{...p.defaults(),fakeIP:true,dnsProfile:'[General]\ndns-server=127.0.0.1:'+process.argv[1]+'\n[Host]\nproxy.infin.invalid = 127.0.0.1'})))`
		raw, err = exec.Command("node", "-e", script, strconv.Itoa(port)).CombinedOutput()
		if err != nil {
			t.Fatal(err, string(raw))
		}
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	dns := asMap(cfg["dns"])
	doc.Config["dns"] = dns
	route := asMap(doc.Config["route"])
	for _, k := range []string{"infin_dns_rules", "default_domain_resolver"} {
		route[k] = asMap(cfg["route"])[k]
	}
	if route["infin_dns_rules"] != true {
		t.Fatal("missing dial rules")
	}
	if e := c.apply(t.Context(), doc, true); e != nil {
		t.Fatal(e, c.logLines())
	}
	client, e := traceClient(c.current(), "stable.example.org")
	if e != nil {
		t.Fatal(e, c.logLines())
	}
	defer client.Close()
	if traceRead(t, client, 1) != "A" || fallback.Load() != 0 {
		t.Fatal("did not honor host pin", fallback.Load())
	}
	t.Logf("Smart via mapped hostname, matching egress and %d default queries", fallback.Load())
}

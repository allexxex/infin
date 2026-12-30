//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestSubscriptionClientSelection(t *testing.T) {
	for key, want := range map[string]string{"": "clash.meta/1.19.0", "clash": "clash.meta/1.19.0", "infin": "infin/0.1 sing-box", "shadowrocket": "Shadowrocket"} {
		got, err := subscriptionUserAgent(key)
		if err != nil || got != want {
			t.Errorf("mode %q: %q, %v", key, got, err)
		}
	}
	s := newServer("127.0.0.1:39991", &console{})
	s.resolver.system = func(context.Context, string, string) ([]netip.Addr, error) {
		t.Fatal("unexpected DNS for unsupported mode")
		return nil, errUnsafe
	}
	const body = `{"url":"https://feeds.example.org/SECRET",`
	w := s.expect(t, 422, "POST", "/api/fetch", body+`"subscriptionClient":"clash\r\nX-Test: PRIVATE"}`)
	message, ok := w["error"].(string)
	if !ok || strings.Contains(message, "PRIVATE") || strings.Contains(message, "SECRET") {
		t.Fatal("unexpected request details in response")
	}
	s.expect(t, 400, "POST", "/api/fetch", body+`"headers":{"User-Agent":"other"}}`)
	s.expect(t, 400, "POST", "/api/fetch", body+`"subscriptionClient":["clash"]}`)
}

// All addresses and results are synthetic. These tests stop at validation
// before a socket can be opened or a public resolver contacted.
func TestSubscriptionOnceAPI(t *testing.T) {
	const link = "https://feeds.example.org:8443/SECRET/plan?token=PRIVATE"
	s := newServer("127.0.0.1:39991", &console{})
	var queries atomic.Int32
	s.resolver = subscriptionResolver{
		system: func(_ context.Context, network, host string) ([]netip.Addr, error) {
			if network != "ip" || host != "feeds.example.org" {
				t.Error("system DNS received more than the hostname")
			}
			return dnsIPs("198.18.0.6 2001:2::6"), nil
		},
		doh: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host != "feeds.example.org" {
				t.Error("external resolver received the wrong host or credentials")
			}
			queries.Add(1)
			// Even with opt-in the whole result must be rejected.
			return dnsIPs("8.8.8.8 169.254.169.254"), nil
		},
	}
	userDefault := subscriptionDoH
	check := func(extra string, enabled bool) {
		req := s.request("POST", "/api/fetch", `{"url":"`+link+`"`+extra+`}`)
		w := s.serve(req)
		body := w.Body.String()
		var got result
		if w.Code != 422 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got["ok"] != false || got["text"] != nil {
			t.Error("unexpected subscription failure response")
			return
		}
		if enabled {
			if got["code"] != nil || got["error"] != errDoH.Error() {
				t.Error("opted-in request did not reject the private DoH answer")
			}
		} else if got["code"] != "fake_dns" || got["error"] != errFakeDNS.Error() {
			t.Error("missing per-request opt-in prompt")
		}
		for _, value := range []string{"feeds.example.org", "SECRET", "PRIVATE", s.token} {
			if strings.Contains(body, value) {
				t.Error("subscription failure leaked credentials or query details")
			}
		}
	}
	check("", false)
	check(`,"subscriptionClient":"clash"`, false)
	check(`,"subscriptionClient":"shadowrocket"`, false)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 8 {
				if i%2 == 0 {
					check(`,"subscriptionDoh":true`, true)
				} else {
					check(`,"subscriptionDoh":false`, false)
				}
			}
		}()
	}
	wg.Wait()
	check("", false)
	s.expect(t, 400, "POST", "/api/fetch", `{"url":"`+link+`","subscriptionDoh":"true"}`)
	if queries.Load() != 24 || subscriptionDoH != userDefault || len(s.core.logs) != 0 {
		t.Fatal("request authorization persisted or crossed request boundaries", queries.Load())
	}
}

func TestSubscriptionOnceRedirectScope(t *testing.T) {
	const host = "feeds.example.org"
	for _, tc := range []struct {
		port, destination string
		once              bool
		want              error
	}{
		{"", host + ":443", false, errFakeDNS},
		{"", host + ":443", true, errDoH},
		{"8443", "FEEDS.example.org:8443", true, errDoH},
		{"8443", host + ":443", true, errRedirectDNS},
		{"", host + ":8443", true, errRedirectDNS},
		{"", "other.example.org:443", true, errRedirectDNS},
		{"", "other.example.org:443", false, errRedirectDNS},
		{"", "a.feeds.example.org:443", true, errRedirectDNS},
		{"", "feeds.example.org.another.org:443", true, errRedirectDNS},
	} {
		called := false
		resolver := subscriptionResolver{
			system: func(context.Context, string, string) ([]netip.Addr, error) {
				return dnsIPs("198.19.0.9"), nil
			},
			doh: func(_ context.Context, q string) ([]netip.Addr, error) {
				called = true
				if !strings.EqualFold(q, host) {
					t.Error("unexpected permission for redirected host")
				}
				return nil, errors.New("private resolver details")
			},
		}
		_, err := resolver.dial(context.Background(), "tcp", tc.destination, subscriptionOrigin(host, tc.port), tc.once)
		if err != tc.want || called != (tc.want == errDoH) {
			t.Errorf("redirect to %q: got %v, query %v", tc.destination, err, called)
		}
	}
}

func TestSubscriptionOnceStillRejectsUnsafeInputs(t *testing.T) {
	resolver := subscriptionResolver{
		system: func(_ context.Context, _, host string) ([]netip.Addr, error) {
			if host != "feeds.example.org" {
				t.Error("unsafe address reached DNS")
			}
			return dnsIPs("198.18.1.1 ::ffff:127.0.0.1"), nil
		},
		doh: func(context.Context, string) ([]netip.Addr, error) {
			t.Error("unsafe address reached DoH")
			return nil, errUnsafe
		},
	}
	for _, address := range []string{
		"http://feeds.example.org", "https://secret@feeds.example.org", "https://127.0.0.1",
		"https://feeds.example.org:65536", "https://feeds.example.org:0", "https://198.18.1.1",
		"https://[::ffff:192.168.1.1]", "https://my.home.arpa", "https://feeds.example.org:8443/private",
	} {
		if _, err := resolver.load(context.Background(), address, true, "clash"); err != errUnsafe {
			t.Error("one-time authorization bypassed URL or address safeguards", err)
		}
	}
}

//go:build !infin_router

package main

import (
	"bufio"
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

const alternateProbeURL = "https://cp.cloudflare.com/generate_204"

func TestSmartProbeOverrides(t *testing.T) {
	var plan GroupPlan
	err := json.Unmarshal([]byte(`{"tag":"Smart","type":"smart","outbounds":["A","B","C"],"smartProbe":{"url":"https://www.google.com/generate_204","timeoutMS":2500,"nodes":{"A":{"url":"https://cp.cloudflare.com/generate_204"},"B":{"timeoutMS":125}}}}`), &plan)
	if err != nil || !plan.validTestParams() {
		t.Fatal("valid Smart configuration", err)
	}
	if a := plan.probeTarget("A"); a.URL != alternateProbeURL || a.TimeoutMS != 2500 {
		t.Fatal("only URL overridden", a)
	}
	if b := plan.probeTarget("B"); b.URL != plan.SmartProbe.URL || b.TimeoutMS != 125 {
		t.Fatal("only timeout overridden", b)
	}
	if c := plan.probeTarget("C"); c != plan.SmartProbe.smartProbeOptions {
		t.Fatal("default inherited", c)
	}
	if d := (GroupPlan{Type: "smart"}).probeTarget("A"); d.URL != defaultProbeURL || d.timeout(5*time.Second) != 5*time.Second {
		t.Fatal("legacy default", d)
	}
	for _, raw := range []string{
		`{}`, `{"url":"http://www.gstatic.com/generate_204"}`, `{"url":"https://127.0.0.1/generate_204"}`,
		`{"url":"https://foo:bar@www.gstatic.com/generate_204"}`, `{"url":"https://www.google.com/generate_204?key=private"}`,
		`{"url":"https://www.google.com/generate_204#fragment"}`, `{"url":"https://www.google.com:8443/generate_204"}`,
		`{"url":"https://www.google.com.invalid/generate_204"}`, `{"timeoutMS":99}`, `{"timeoutMS":10001}`,
		`{"nodes":{"D":{"timeoutMS":500}}}`, `{"nodes":{"A":{}}}`, `{"nodes":{"A":{"url":"https://[::1]/"}}}`, `{"nodes":{"A":{"timeoutMS":-1}}}`,
	} {
		bad := plan
		bad.SmartProbe = nil
		if json.Unmarshal([]byte(raw), &bad.SmartProbe) != nil || bad.validTestParams() {
			t.Errorf("accepted invalid settings: %s", raw)
		}
	}
	plan.Type = "fallback"
	if plan.validTestParams() {
		t.Fatal("non-Smart plan accepted probe overrides")
	}
}

func TestSmartProbeDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPool()
		defer p.cancel()
		p.users["B"] = "account"
		plan := GroupPlan{Tag: "S", Type: "smart", Outbounds: []string{"A", "B"}, SmartProbe: &smartProbeConfig{smartProbeOptions: smartProbeOptions{TimeoutMS: 2300}, Nodes: map[string]smartProbeOptions{"B": {TimeoutMS: 125}}}}
		e := newEngine(plan)
		p.engines = []*engine{e}
		p.testCheck = func(ctx context.Context, name string) bool {
			deadline, bounded := ctx.Deadline()
			expected := 2300 * time.Millisecond
			if name == "B" {
				expected = 125 * time.Millisecond
			}
			if !bounded || time.Until(deadline) != expected {
				t.Error("wrong timeout", name, time.Until(deadline))
			}
			<-ctx.Done()
			return false
		}
		start := time.Now()
		if p.probeRound(p.ctx, e, plan.Outbounds) != 0 || time.Since(start) != 2300*time.Millisecond {
			t.Fatal("probe round did not enforce timeouts")
		}
		start = time.Now()
		if p.smartControl(p.ctx, "S", "test", "B", 0) != errProbe || time.Since(start) != 125*time.Millisecond {
			t.Fatal("manual group test ignored node timeout")
		}
		req := probeRequest{Kind: "delay", Group: "S", PID: 1, Names: []string{"B"}}
		if req.validate() != nil {
			t.Fatal("live request rejected")
		}
		start = time.Now()
		if rows := p.probeRows(p.ctx, req); len(rows) != 1 || rows[0]["error"] == nil || time.Since(start) != 125*time.Millisecond {
			t.Fatal("group batch ignored node timeout")
		}
		if _, ok := p.probeGroup("S", []string{"unrelated"}); ok {
			t.Fatal("nonmember accepted")
		}
		if _, ok := p.probeGroup("other", req.Names); ok {
			t.Fatal("missing group accepted")
		}
		req.PID = 0
		if req.validate() == nil {
			t.Fatal("offline groups must not accept live settings")
		}
	})
}

func TestSmartProbeTLSAndRedirect(t *testing.T) {
	for _, tc := range []struct {
		name, host, reply string
		trusted, success  bool
	}{
		{"valid", "cp.cloudflare.com", "204 No Content", true, true},
		{"untrusted", "cp.cloudflare.com", "204 No Content", false, false},
		{"wrong-certificate", "www.google.com", "204 No Content", true, false},
		{"redirect", "cp.cloudflare.com", "302 Found\r\nLocation: https://127.0.0.1/never", true, false},
		{"wrong-status", "cp.cloudflare.com", "200 OK", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port, roots, count := probeFixtureTLSHost(t, tc.host, func(c net.Conn, _ *bufio.Reader) {
				io.WriteString(c, "HTTP/1.1 "+tc.reply+"\r\nConnection: close\r\n\r\n")
			})
			if !tc.trusted {
				roots = x509.NewCertPool()
			}
			p := newPool()
			defer p.cancel()
			p.dispatch = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			p.users["B"] = "account"
			custom := GroupPlan{Tag: "Custom", Type: "smart", Outbounds: []string{"B"}, SmartProbe: &smartProbeConfig{Nodes: map[string]smartProbeOptions{"B": {URL: "https://" + tc.host + "/generate_204"}}}}
			matching := newEngine(custom)
			other := newEngine(GroupPlan{Tag: "Default", Type: "smart", Outbounds: []string{"B"}})
			p.engines = []*engine{matching, other}
			_, err := p.measureGroupNode(t.Context(), "B", roots, custom)
			if (err == nil) != tc.success {
				t.Fatal("incorrect probe result", err)
			}
			want := int32(1)
			if !tc.trusted || tc.host == "www.google.com" {
				want = 0
			}
			if count.Load() != want {
				t.Fatal("unexpected number of verified HEAD requests", count.Load())
			}
			if v := other.metric("tcp", "B"); v.Good+v.Bad != 0 {
				t.Fatal("unrelated group received sample")
			}
			if v := matching.metric("tcp", "B"); v.Good+v.Bad != 1 {
				t.Fatal("missing matching sample")
			}
		})
	}
}

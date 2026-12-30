//go:build !infin_router

package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Only a SOCKS CONNECT can reach the local DoH fixture. Accepting a raw
// TLS connection here would hide a broken or missing detour.
type smartDNSListener struct{ net.Listener }

func (l smartDNSListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	greeting, err := recv(c, 2)
	if err == nil && greeting[0] == 5 {
		_, _ = recv(c, int(greeting[1]))
		c.Write([]byte{5, 0})
		request, err := recv(c, 3)
		if err == nil && bytes.Equal(request, []byte{5, 1, 0}) {
			_, host, err := readDest(c)
			if err == nil && host == "127.0.0.1" {
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				c.SetDeadline(time.Time{})
				return c, nil
			}
		}
	}
	c.Close()
	return nil, badSOCKS
}

// Address-family restricted Smart groups use /infin/exit-lookup, which must
// skip the synthetic lease and perform real lookups through a proxy. Exercise
// the frontend compiler, console pool and unmodified core API together.
func TestSmartDNSExitLookup(t *testing.T) {
	c, makeDoc := traceCore(t, false)
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("requires node for the policy compiler")
	}
	const host = "restricted.example.org"
	var queries atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
		var m dnsmessage.Message
		if err != nil || r.URL.Path != "/dns-query" || m.Unpack(raw) != nil || len(m.Questions) != 1 || m.Questions[0].Name.String() != host+"." {
			http.Error(w, "unexpected DNS question", 400)
			return
		}
		queries.Add(1)
		q := m.Questions[0]
		var body dnsmessage.ResourceBody = &dnsmessage.AResource{A: [4]byte{192, 0, 2, 9}}
		if q.Type == dnsmessage.TypeAAAA {
			body = &dnsmessage.AAAAResource{AAAA: netip.MustParseAddr("2001:db8::9").As16()}
		}
		m.Response, m.RecursionAvailable = true, true
		m.Additionals = nil
		m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: dnsmessage.ClassINET, TTL: 30}, Body: body}}
		reply, err := m.Pack()
		if err != nil {
			http.Error(w, "packing", 500)
			return
		}
		w.Header().Set("Content-Type", "application/dns-message")
		w.Write(reply)
	}))
	srv.Listener = smartDNSListener{srv.Listener}
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	doc := makeDoc("Smart A")
	outs := arr(doc.Config["outbounds"])
	asMap(outs[3])["server_port"] = port
	outs = append(outs, map[string]any{"type": "direct", "tag": "DIRECT"}, map[string]any{"type": "selector", "tag": "PROXY", "outbounds": []any{"Smart A"}, "default": "Smart A"})
	input, _ := json.Marshal(outs)
	script := "const fs=require('node:fs');eval(fs.readFileSync('../src/policy.js','utf8')+';globalThis.p=InfinPolicy');" +
		"const cfg=p.apply({outbounds:JSON.parse(process.argv[1])},{...p.defaults(),smartDNS:true,final:'Smart A',rules:[{type:'domain',value:'restricted.example.org',target:'Smart A',enabled:true},{type:'domain',value:'local.example.org',target:'DIRECT',enabled:true}]});" +
		"console.log(JSON.stringify({dns:cfg.dns,route:cfg.route}))"
	raw, err := exec.Command("node", "-e", script, string(input)).CombinedOutput()
	if err != nil {
		t.Fatalf("compile DNS: %v %s", err, raw)
	}
	var plan map[string]any
	if err = json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	doc.Config["route"], doc.Config["dns"], doc.Config["outbounds"] = plan["route"], plan["dns"], outs
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	var remote, domestic bool
	for i, x := range arr(asMap(plan["dns"])["servers"]) {
		transport := asMap(x)
		switch transport["tag"] {
		case "smart-remote":
			if transport["type"] != "https" || (transport["detour"] != "Smart A" && transport["detour"] != "PROXY") {
				t.Fatalf("unprotected remote DNS %v", transport)
			}
			transport["server"], transport["server_port"] = "127.0.0.1", port
			transport["tls"] = map[string]any{"certificate": cert}
			remote = true
		case "smart-cn":
			arr(asMap(plan["dns"])["servers"])[i] = map[string]any{"type": "udp", "tag": "smart-cn", "server": "127.0.0.1", "server_port": fixtureDNS(t, 8)}
			domestic = true
		}
	}
	if !remote || !domestic || asMap(plan["route"])["default_domain_resolver"] != "smart-cn" {
		t.Fatal("missing split or unsafe bootstrap")
	}
	if err := c.apply(t.Context(), doc, true); err != nil {
		t.Fatal(err, c.logLines())
	}
	for i, kind := range []string{"A", "AAAA"} {
		r, err := diagnosticLookup(t.Context(), dnsCheck{Kind: "business", Name: host, Type: kind}, subscriptionResolver{}, c)
		if err != nil || r["resolver"] != "virtual" || r["restored"] != true || queries.Load() != int32(i) {
			t.Fatal("unexpected external lookup for synthetic response", r, err, queries.Load())
		}
		ips, err := c.current().lookupExit(t.Context(), host, i)
		if err != nil || len(ips) != 1 || ips[0].String() != []string{"192.0.2.9", "2001:db8::9"}[i] || queries.Load() != int32(i+1) {
			t.Fatal("real lookup bypassed Smart", ips, err, queries.Load(), c.logLines())
		}
	}
	ips, err := c.current().lookupExit(t.Context(), "local.example.org", 0)
	if err != nil || len(ips) != 1 || ips[0].String() != "192.0.2.8" || queries.Load() != 2 {
		t.Fatal("wrong local resolver", ips, err)
	}
}

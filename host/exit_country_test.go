package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestExitModes(t *testing.T) {
	for _, raw := range []string{"null", "[]", "[\"ZZ\"]", "[\"\"]", "[\"USA\"]", "[null]"} {
		var pl GroupPlan
		if json.Unmarshal([]byte("{\"includeExitCountries\":"+raw+"}"), &pl) == nil {
			t.Fatal(raw)
		}
	}
	var pl GroupPlan
	if json.Unmarshal([]byte(`{"type":"smart","includeExitCountries":[" hk ","HK","MO","tw"]}`), &pl) != nil || strings.Join(pl.IncludeExitCountries, ",") != "HK,MO,TW" {
		t.Fatal("normalize")
	}
	if len(strings.Fields(isoExitCodes)) != 249 {
		t.Fatal("ISO coverage")
	}
	for _, ip := range []string{"", "127.0.0.1", "192.168.0.1", "192.0.2.2", "100.65.0.2", "::1", "::ffff:8.8.8.8", "2001:db8::1", "8.8.8.8\n1.1.1.1"} {
		for i := range 2 {
			if exitFromAddress(ip, i).code != "" {
				t.Fatal("invalid response")
			}
		}
	}
	for _, kind := range []string{"smart", "chain"} {
		for _, tc := range []struct {
			allow, deny exitCountries
			regions     string
		}{
			{nil, exitCountries{"US", "CN"}, "HK,MO,TW,JP,SG"},
			{exitCountries{"HK", "JP", "SG"}, nil, "HK,JP,SG"},
			{exitCountries{"HK", "JP", "SG"}, exitCountries{"JP"}, "HK,SG"},
			{exitCountries{"SG"}, exitCountries{"SG"}, ""},
		} {
			p := newPool()
			defer p.cancel()
			m := map[string]any{"outbounds": []any{map[string]any{"type": "socks", "tag": "A"}, map[string]any{"type": "socks", "tag": "B", "detour": "A"}}}
			plan := GroupPlan{Tag: "G", Type: kind, Outbounds: []string{"B"}, IncludeExitCountries: tc.allow, ExcludeExitCountries: tc.deny}
			guards, err := p.bindExits(m, []GroupPlan{plan})
			if err != nil {
				t.Fatal(err)
			}
			e := newEngine(plan)
			e.exit = guards["G"]
			for _, cc := range []string{"", "XX", "US", "CN", "HK", "MO", "TW", "JP", "SG"} {
				sampleExit(e.exit, "B", cc, cc)
				good := slices.Contains(strings.Split(tc.regions, ","), cc) && cc != ""
				if (len(e.order("tcp", "test.example")) > 0) != good || len(e.order("udp", "test.example")) != 0 {
					t.Fatalf("%s %q %v", kind, cc, good)
				}
			}
		}
	}
}

func sampleExit(g *exitGuard, node, v4, v6 string) {
	b := g.book
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, cc := range []string{v4, v6} {
		b.updateLocked(g.paths[node], i, exitResult{code: cc})
	}
}
func exitTestPool(t *testing.T) (*pool, *engine) {
	t.Helper()
	tags := []string{"日本 01", "美国 02"}
	p := newPool()
	t.Cleanup(p.cancel)
	var rows []any
	for i, tag := range tags {
		rows = append(rows, map[string]any{"type": "socks", "tag": tag, "server_port": 8000 + i})
	}
	var plans []GroupPlan
	for _, tag := range []string{"FilteredA", "FilteredB", "FilteredC", "Smart"} {
		pl := GroupPlan{Tag: tag, Type: "smart", Outbounds: tags}
		if tag != "Smart" {
			pl.ExcludeExitCountries = exitCountries{"US", "CN"}
		}
		plans = append(plans, pl)
	}
	guards, err := p.bindExits(map[string]any{"outbounds": rows}, plans)
	if err != nil {
		t.Fatal(err)
	}
	for _, pl := range plans {
		e := newEngine(pl)
		e.exit = guards[pl.Tag]
		p.engines = append(p.engines, e)
	}
	if len(p.exits.entries) != 2 || p.engines[3].exit != nil {
		t.Fatal("incorrect sharing")
	}
	return p, p.engines[0]
}
func TestExitEnforcement(t *testing.T) {
	p, e := exitTestPool(t)
	bad, good := e.plan.Outbounds[0], e.plan.Outbounds[1]
	now := time.Now()
	p.exits.now = func() time.Time { return now }
	if len(e.order("tcp", "sample.org")) != 0 {
		t.Fatal("unconfirmed route")
	}
	sampleExit(e.exit, bad, "US", "US")
	sampleExit(e.exit, good, "JP", "JP")
	if e.control("pin", bad, 0) == nil || e.control("pin", good, 0) != nil {
		t.Fatal("pin")
	}
	for i, g := range p.engines {
		got := g.order("tcp", "sample.org")
		if i == 3 && len(got) != 2 || i != 3 && !slices.Equal(got, []string{good}) {
			t.Fatal(got)
		}
	}
	if r, err := e.explain("tcp", "sample.org"); err != nil || r["total"] != 1 {
		t.Fatal(r, err)
	}
	sampleExit(e.exit, bad, "HK", "HK")
	sampleExit(e.exit, good, "JP", "CN")
	if !slices.Equal(e.order("tcp", "sample.org"), []string{good}) {
		t.Fatal("qualified IPv4 pin lost")
	}
	if _, err := e.explain("tcp", "2001:4860:4860::8888"); err == nil {
		t.Fatal("pin allowed the forbidden family")
	}
	sampleExit(e.exit, good, "US", "CN")
	if !slices.Equal(e.order("tcp", "sample.org"), []string{bad}) {
		t.Fatal("invalid pin did not expire")
	}
	sampleExit(e.exit, bad, "US", "US")
	if _, err := e.explain("tcp", "sample.org"); err != errNoExit {
		t.Fatal(err)
	}
	if _, ok := chooseConnection(t.Context(), e, "sample.org", func(context.Context, string) (net.Conn, error) { t.Error("forbidden attempt"); return nil, badPlan }); ok {
		t.Fatal("fail open")
	}
	sampleExit(e.exit, good, "JP", "JP")
	now = now.Add(exitTTL)
	if len(e.order("tcp", "sample.org")) != 0 {
		t.Fatal("expired")
	}
	sampleExit(e.exit, good, "JP", "JP")
	left, right := net.Pipe()
	defer right.Close()
	_, ok := chooseConnection(t.Context(), e, "sample.org", func(ctx context.Context, n string) (net.Conn, error) {
		if n != good {
			t.Error("wrong dial")
		}
		sampleExit(e.exit, n, "US", "US")
		return left, nil
	})
	if ok {
		t.Fatal("delivered invalid winner")
	}
	right.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := right.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("undelivered connection open", err)
	}
	sampleExit(e.exit, good, "HK", "SG")
	c, d := net.Pipe()
	defer d.Close()
	winner, ok := chooseConnection(t.Context(), e, "sample.org", func(context.Context, string) (net.Conn, error) { return c, nil })
	if !ok {
		t.Fatal("missing approved route")
	}
	defer winner.conn.Close()
	sampleExit(e.exit, good, "", "SG")
	if _, err := winner.conn.Write([]byte{1}); err == nil {
		t.Fatal("active flow survived")
	}
	d.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := d.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("no revocation", err)
	}
	u, v := net.Pipe()
	defer u.Close()
	defer v.Close()
	go p.packetFlow(u, e, nil)
	if reply, err := recv(v, 10); err != nil || reply[1] == 0 {
		t.Fatal("UDP allowed")
	}
	if len(e.snapshot()["members"].([]result)) != 2 {
		t.Fatal("lost static members")
	}
}

func TestExitCacheAndNetwork(t *testing.T) {
	p, e := exitTestPool(t)
	b := p.exits
	var calls atomic.Int32
	start := make(chan struct{}, 4)
	release := make(chan struct{})
	b.probe = func(ctx context.Context, n string, i int) exitResult {
		if calls.Add(1) <= 4 {
			start <- struct{}{}
			<-release
			return exitResult{code: "JP"}
		}
		return exitResult{code: "US"}
	}
	b.start()
	for range 4 {
		select {
		case <-start:
		case <-time.After(2 * time.Second):
			t.Fatal("preheat")
		}
	}
	b.invalidate()
	close(release)
	waitExit(t, func() bool {
		return calls.Load() >= 8 && e.exit.report(e.plan.Outbounds[0])["v6"].(result)["country"] == "US"
	})
	if calls.Load() != 8 || len(e.order("tcp", "sample.org")) != 0 {
		t.Fatal("late probe, cache or sharing", calls.Load())
	}
	if err := p.smartControl(t.Context(), "FilteredB", "exit-recheck", e.plan.Outbounds[0], 0); err != nil {
		t.Fatal(err)
	}
	waitExit(t, func() bool { return calls.Load() == 10 })
	b.mu.Lock()
	if len(b.entries) != 2 {
		t.Error("cache")
	}
	b.mu.Unlock()
}
func waitExit(t *testing.T, f func() bool) {
	t.Helper()
	until := time.Now().Add(6 * time.Second)
	for time.Now().Before(until) {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout")
}
func TestExitIdentity(t *testing.T) {
	p := newPool()
	defer p.cancel()
	row := func(name string, id int, via string) any {
		n := map[string]any{"type": "socks", "tag": name, "server_port": id}
		if via != "" {
			n["detour"] = via
		}
		return n
	}
	rows := []any{row("A", 1, ""), row("B", 2, ""), row("C", 3, ""), row("AB", 2, "A"), row("BC", 3, "B"), row("AC", 3, "A"), row("ABC", 3, "AB"), row("BA", 1, "B"), row("BAC", 3, "BA")}
	pl := GroupPlan{Tag: "Pool", Type: "smart", Outbounds: []string{"A", "B", "C", "AB", "BC", "AC", "ABC", "BA", "BAC"}, ExcludeExitCountries: exitCountries{"CN", "US"}}
	guards, err := p.bindExits(map[string]any{"outbounds": rows}, []GroupPlan{pl})
	if err != nil || len(p.exits.entries) != len(pl.Outbounds) {
		t.Fatal("identity", err)
	}
	g := guards["Pool"]
	sampleExit(g, "C", "JP", "JP")
	sampleExit(g, "ABC", "CN", "CN")
	if !slices.Equal(g.eligible(pl.Outbounds, "tcp", exitBoth, nil), []string{"C"}) {
		t.Fatal("path contamination")
	}
	rows[2] = row("C", 4, "")
	newer, err := p.bindExits(map[string]any{"outbounds": rows}, []GroupPlan{pl})
	if err != nil || len(newer["Pool"].eligible(pl.Outbounds, "tcp", exitBoth, nil)) != 0 {
		t.Fatal("server refresh")
	}
}

// Use the same embedded country table, real TLS verification, real private
// SOCKS dispatch and production chain compiler. Every destination is handled
// by a fixture. A direct connection cannot reach the synthetic business host.
func testExitAddress(t *testing.T, cc string, i int) string {
	b := infinRegionTable
	offset, width := 12, 4
	if i == 1 {
		width = 16
		offset += int(binary.BigEndian.Uint32(b[4:8])) * 6
	}
	n := int(binary.BigEndian.Uint32(b[4+4*i:]))
	for k := 0; k < n; k++ {
		row := b[offset+k*(width+2):]
		if string(row[width:width+2]) == cc {
			ip, _ := netip.AddrFromSlice(row[:width])
			if publicIP(ip) && infinRegion(ip) == cc {
				return ip.String()
			}
		}
	}
	t.Fatal("country fixture unavailable", cc, i)
	return ""
}
func testExitTLS(t *testing.T) (*tls.Config, *x509.CertPool) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(9), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"api.ipify.org", "api6.ipify.org"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, roots
}

type exitLab struct {
	cfg              *tls.Config
	routes           sync.Map
	hosts            map[int]bool
	mu               sync.Mutex
	country          map[string]string
	address          map[string][2]string
	checks, requests []string
	targets          []string
}

func (l *exitLab) hop(t *testing.T, tag string) int {
	listener, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	port := listener.Addr().(*net.TCPAddr).Port
	l.hosts[port] = true
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			go l.serve(c, tag)
		}
	}()
	return port
}
func (l *exitLab) serve(c net.Conn, tag string) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	header, err := recv(c, 2)
	if err != nil || header[0] != 5 {
		return
	}
	if _, err := recv(c, int(header[1])); err != nil {
		return
	}
	c.Write([]byte{5, 0})
	if _, err := recv(c, 3); err != nil {
		return
	}
	raw, h, err := readDest(c)
	if err != nil {
		return
	}
	port := int(binary.BigEndian.Uint16(raw[len(raw)-2:]))
	if base, ok := l.routes.LoadAndDelete(c.RemoteAddr().String()); ok {
		tag = base.(string) + ">" + tag
	}
	success := []byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}
	if h == "127.0.0.1" && l.hosts[port] {
		upstream, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err != nil {
			return
		}
		defer upstream.Close()
		l.routes.Store(upstream.LocalAddr().String(), tag)
		c.Write(success)
		go func() { io.Copy(upstream, c); upstream.Close() }()
		io.Copy(c, upstream)
		return
	}
	if port != 443 {
		return
	}
	c.Write(success)
	switch h {
	case "api.ipify.org", "api6.ipify.org":
		conn := tls.Server(c, l.cfg)
		defer conn.Close()
		req, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil || req.Host != h || req.RequestURI != "/" || req.Method != "GET" || req.UserAgent() != "" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			return
		}
		family := 0
		if h == "api6.ipify.org" {
			family = 1
		}
		l.mu.Lock()
		l.checks = append(l.checks, tag)
		data := l.address[l.country[tag]][family]
		l.mu.Unlock()
		fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", len(data), data)
	default:
		// Capture the actual outgoing SOCKS request, including attempts that
		// never transmit a payload. The fixture never opens external sockets.
		l.mu.Lock()
		l.targets = append(l.targets, h)
		l.mu.Unlock()
		if _, err := recv(c, 1); err != nil {
			return
		}
		l.mu.Lock()
		l.requests = append(l.requests, tag)
		l.mu.Unlock()
		c.Write([]byte{'X'})
	}
}

func TestExitLocalChains(t *testing.T) {
	core := os.Getenv("INFIN_TEST_EXTENDED")
	if core == "" {
		t.Skip("set INFIN_TEST_EXTENDED for live loopback forwarding")
	}
	cfg, roots := testExitTLS(t)
	addresses := map[string][2]string{}
	for _, cc := range []string{"US", "JP", "CN", "SG", "HK"} {
		addresses[cc] = [2]string{testExitAddress(t, cc, 0), testExitAddress(t, cc, 1)}
	}
	addresses["v4only"] = [2]string{addresses["SG"][0], ""}
	addresses["v6only"] = [2]string{addresses["US"][0], addresses["SG"][1]}
	addresses["hkUS"] = [2]string{addresses["HK"][0], addresses["US"][1]}
	for _, tc := range []struct {
		name, line, good, bad, region string
		family                        int
	}{
		{"Single", "Smart", "A", "D", "v4only", 0},
		{"SmartExit", "A, Pool", "A>B", "A>C", "v4only", 0},
		{"SmartEntry", "Pool, D", "B>D", "C>D", "v6only", 1},
		{"Fixed", "A, B", "A>B", "", "SG", 0},
		{"Multi", "A, C, D", "A>C>D", "", "hkUS", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab := &exitLab{cfg: cfg, hosts: map[int]bool{}, address: addresses, country: map[string]string{"A": "US", "B": "JP", "C": "HK", "D": "US", tc.good: tc.region}}
			if tc.bad != "" {
				lab.country[tc.bad] = "US"
			}
			var ports []string
			for _, s := range []string{"A", "B", "C", "D"} {
				ports = append(ports, fmt.Sprint(lab.hop(t, s)))
			}
			js := `require('../src/groups.js')
   const tags=['A','B','C','D']
   const nodes=tags.map((tag,k)=>({type:'socks',tag,server:'127.0.0.1',server_port:+process.argv[2+k],version:'5'}))
   const path=process.argv[1]==='Smart'?'smart, A, D':'chain, '+process.argv[1]
   const raw='[Proxy Group]\nPool = smart, B, C, include-exit-country="HK,JP,SG"\nPath = '+path+', exclude-exit-country="US,CN,JP"'
   const groups=InfinGroups.parseConfig(raw,tags)
   const config={outbounds:[...nodes,...InfinGroups.build(groups,tags,nodes)],route:{final:"Path"}}
   console.log(JSON.stringify({config,plans:InfinGroups.plan(groups,tags).map(({default:_,...p})=>p)}))`
			cmd := exec.Command("node", append([]string{"-e", js, tc.line}, ports...)...)
			data, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatal(err, string(data))
			}
			var in configRequest
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.UseNumber()
			if decoder.Decode(&in) != nil {
				t.Fatal("config decode")
			}
			p := newPool()
			defer p.cancel()
			socket, err := localListener(0)
			if err != nil {
				t.Fatal(err)
			}
			port := socket.Addr().(*net.TCPAddr).Port
			socket.Close()
			in.Config["inbounds"] = []any{map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": port, "tag": "test"}}

			control, err := localListener(0)
			if err != nil {
				t.Fatal(err)
			}
			bridge := &target{address: control.Addr().String(), secret: "infin-v1-" + randomToken()}
			control.Close()
			p.lookupExit = bridge.lookupExit
			in.Config["experimental"] = map[string]any{"clash_api": map[string]any{"external_controller": bridge.address, "secret": bridge.secret}}
			// Both A and AAAA are present. Resolution must bypass the FakeIP pool.
			in.Config["dns"] = map[string]any{"servers": []any{
				map[string]any{"tag": "static", "type": "hosts", "predefined": map[string]any{"billing.invalid": []string{addresses["JP"][0], addresses["JP"][1]}}},
				map[string]any{"tag": "virtual", "type": "fakeip", "inet4_range": "198.18.0.0/15", "inet6_range": "2001:2::/48"}},
				"rules": []any{map[string]any{"query_type": []string{"A", "AAAA"}, "action": "route", "server": "virtual"}}, "final": "static"}
			if err := p.configure(in.Config, in.Plans); err != nil {
				t.Fatal(err)
			}
			p.exits.probe = func(ctx context.Context, n string, i int) exitResult { return p.checkExit(ctx, n, i, roots) }
			path := filepath.Join(t.TempDir(), "local.json")
			data, err = json.Marshal(in.Config)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			child := exec.CommandContext(ctx, core, "run", "-c", path)
			child.Stderr = io.Discard
			if err = child.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { cancel(); child.Wait() }()
			waitExit(t, func() bool {
				c, err := net.DialTimeout("tcp", p.dispatch, 100*time.Millisecond)
				if err != nil {
					return false
				}
				c.Close()
				return true
			})
			p.exits.start()
			e := p.engines[1]
			waitExit(t, func() bool {
				b := p.exits
				b.mu.Lock()
				defer b.mu.Unlock()
				for _, entry := range b.entries {
					for _, f := range entry.family {
						if f.checked.IsZero() {
							return false
						}
					}
				}
				return true
			})
			if allowed := e.order("tcp", "billing.invalid"); len(allowed) != 1 {
				t.Fatal("qualification", allowed, e.snapshot()["members"])
			}
			proc := &process{target: &target{pool: p, port: port}}
			if tc.region != "SG" {
				// With one family qualified, a literal of the opposite family must
				// never reach a proxy. No automatic rewrite of the destination.
				addr := addresses["JP"][1-tc.family]
				if tc.family == 0 {
					addr = "[" + addr + "]"
				}
				blocked, err := traceClient(proc, addr)
				if err == nil {
					blocked.SetDeadline(time.Now().Add(time.Second))
					blocked.Write([]byte{1})
					if _, err = recv(blocked, 1); err == nil {
						t.Error("denied literal reached the proxy")
					}
					blocked.Close()
				}
			}
			conn, err := traceClient(proc, "billing.invalid")
			if err != nil {
				t.Fatal(err)
			}
			if traceRead(t, conn, 1) != "X" {
				t.Fatal("missing fixture response")
			}
			conn.Close()
			p.flows.mu.Lock()
			ids := slices.Clone(p.flows.order)
			p.flows.mu.Unlock()
			proved := false
			for _, id := range ids {
				if ev, ok := p.flows.snapshot(id); ok && ev.Group == e.plan.Tag && ev.Winner != "" {
					if ev.DNSMode != "exit" {
						t.Fatalf("expected exit lookup, got %q", ev.DNSMode)
					}
					proved = true
				}
			}
			if !proved {
				t.Fatal("missing exit lookup evidence")
			}
			lab.mu.Lock()
			lab.country[tc.good] = "CN"
			lab.mu.Unlock()
			for _, n := range e.plan.Outbounds {
				if err := e.exit.recheck(n); err != nil {
					t.Fatal(err)
				}
			}
			waitExit(t, func() bool { return len(e.order("tcp", "billing.invalid")) == 0 })
			conn, err = traceClient(proc, "billing.invalid")
			if err == nil {
				conn.SetDeadline(time.Now().Add(time.Second))
				conn.Write([]byte{1})
				if _, err = recv(conn, 1); err == nil {
					t.Error("refused request delivered")
				}
				conn.Close()
			}
			lab.mu.Lock()
			defer lab.mu.Unlock()
			t.Log("HTTPS", lab.checks, "business", lab.requests)
			if !slices.Equal(lab.targets, []string{addresses["JP"][tc.family]}) {
				t.Fatalf("wanted one IPv%d literal, got %d unexpected destinations", 4+tc.family*2, len(lab.targets))
			}
			t.Logf("verified final TCP destination IPv%d", 4+tc.family*2)

			if !slices.Contains(lab.checks, tc.good) || tc.bad != "" && !slices.Contains(lab.checks, tc.bad) || !slices.Equal(lab.requests, []string{tc.good}) {
				t.Fatal("invalid path")
			}
		})
	}
}

func TestExitConcurrentWinner(t *testing.T) {
	_, e := exitTestPool(t)
	for _, name := range e.plan.Outbounds {
		sampleExit(e.exit, name, "SG", "SG")
	}
	// Hold the first TCP setup until the hedge starts. The former winner
	// loses eligibility while the second is still connecting.
	var first atomic.Bool
	var rejected string
	a, b := net.Pipe()
	defer b.Close()
	c, d := net.Pipe()
	defer d.Close()
	hedge := make(chan struct{})
	chosen, ok := chooseConnection(t.Context(), e, "test.invalid", func(ctx context.Context, n string) (net.Conn, error) {
		if first.CompareAndSwap(false, true) {
			select {
			case <-hedge:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			rejected = n
			sampleExit(e.exit, n, "US", "SG")
			return a, nil
		}
		close(hedge)
		b.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := b.Read(make([]byte, 1)); err != io.EOF {
			t.Error("disqualified race winner remained open", err)
		}
		return c, nil
	})
	if !ok || chosen.node == rejected {
		t.Fatal("hedge fallback failed")
	}
	defer chosen.conn.Close()
	e.exit.book.invalidate()
	d.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := d.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("old session survived network change")
	}
}
func TestExitExpiryAndBackoff(t *testing.T) {
	p, e := exitTestPool(t)
	b := p.exits
	now := time.Now()
	b.now = func() time.Time { return now }
	for _, name := range e.plan.Outbounds {
		sampleExit(e.exit, name, "SG", "SG")
	}
	n := e.plan.Outbounds[0]
	f := &e.exit.paths[n].family[0]
	if f.retry != now.Add(9*time.Minute) || f.expires != now.Add(10*time.Minute) {
		t.Fatal("expiry or early renewal")
	}
	now = now.Add(9 * time.Minute)
	sampleExit(e.exit, n, "", "SG")
	if f.retry != now.Add(15*time.Second) || len(e.order("tcp", "test.invalid")) != 2 || len(e.exit.eligible(e.plan.Outbounds, "tcp", exitV4, nil)) != 1 {
		t.Fatal("unexpected fallback")
	}
	sampleExit(e.exit, n, "", "SG")
	if f.retry != now.Add(30*time.Second) {
		t.Fatal("retry did not back off")
	}
	sampleExit(e.exit, n, "MO", "TW")
	if f.failures != 0 || len(e.order("tcp", "test.invalid")) != 2 {
		t.Fatal("retry did not restore path")
	}
}

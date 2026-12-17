//go:build !infin_router

// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const debugExample = "alpha.example.org"
const debugPass = "second.example.org"
const debugProgram = `[Header Rewrite]
http-request ^https://alpha\.example\.org/api header-set X-Debug-Mode test
http-request ^https://alpha\.example\.org/api header-del X-Lab-Discard
http-response ^https://alpha\.example\.org/api header-set X-Debug-Result trial
http-response ^https://alpha\.example\.org/api header-replace X-Lab-Original changed
http-response ^https://alpha\.example\.org/api header-add X-Lab-Multi extra
http-response token header-set X-Debug-Query wrong`

func debugCmd() httpsDebugCommand {
	return httpsDebugCommand{Action: "start", Confirm: true, Minutes: 15, Targets: []string{debugExample}, Module: debugProgram}
}

func debugDo(t *testing.T, c *httpsDebugController, action, id string) result {
	t.Helper()
	out, err := c.handle(context.Background(), httpsDebugCommand{Action: action, Session: id})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestHTTPSDebugAuthorization(t *testing.T) {
	s := &server{host: "127.0.0.1:43811", token: randomToken()}
	t.Cleanup(s.httpsDebug.stop)
	cmd := debugCmd()
	call := func(cmd httpsDebugCommand, token string, want int) result {
		t.Helper()
		body, _ := json.Marshal(cmd)
		verb := http.MethodPost
		if cmd.Action == "status" {
			verb = http.MethodGet
		}
		r := httptest.NewRequest(verb, "/api/https-debug", bytes.NewReader(body))
		r.Host = s.host
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		var out result
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), &out) != nil || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("expected %d, got %d", want, w.Code)
		}
		return out
	}
	call(cmd, "", 401)
	if s.httpsDebug.running() {
		t.Fatal("started without authorization")
	}
	cmd.Confirm = false
	call(cmd, s.token, 422)
	cmd.Confirm = true
	x := call(cmd, s.token, 200)
	if x["active"] != true || !s.httpsDebug.running() || x["password"] != nil || x["certificate"] != nil || !strings.HasPrefix(x["address"].(string), "127.0.0.1:") {
		t.Fatal("unexpected activation state")
	}
	call(cmd, s.token, 422)
	call(httpsDebugCommand{Action: "credentials"}, s.token, 422)
	call(httpsDebugCommand{Action: "stop", Session: "stale"}, s.token, 422)
	id := x["session"].(string)
	secret := call(httpsDebugCommand{Action: "credentials", Session: id}, s.token, 200)
	block, extra := pem.Decode([]byte(secret["certificate"].(string)))
	if block == nil || block.Type != "CERTIFICATE" || len(extra) > 0 {
		t.Fatal("public certificate only")
	}
	cert, e := x509.ParseCertificate(block.Bytes)
	fp := sha256.Sum256(block.Bytes)
	if e != nil || !cert.IsCA || !cert.MaxPathLenZero || cert.NotAfter.After(time.Now().Add(15*time.Minute)) ||
		len(cert.PermittedDNSDomains) != 1 || cert.PermittedDNSDomains[0] != debugExample ||
		secret["fingerprint"] != strings.ToUpper(hex.EncodeToString(fp[:])) || secret["username"] != "infin" ||
		len(secret["password"].(string)) != 64 {
		t.Fatal("wrong identity")
	}
	x = call(httpsDebugCommand{Action: "status"}, s.token, 200)
	if x["password"] != nil || x["certificate"] != nil || len(x["events"].([]any)) != 2 {
		t.Fatal("credentials leak or missing audit")
	}
	x = call(httpsDebugCommand{Action: "stop", Session: id}, s.token, 200)
	if x["active"] != false || x["session"] != nil || s.httpsDebug.running() {
		t.Fatal("not stopped")
	}
	call(httpsDebugCommand{Action: "credentials", Session: id}, s.token, 422)
	y := call(cmd, s.token, 200)
	if y["fingerprint"] == secret["fingerprint"] || y["session"] == id {
		t.Fatal("stale identity reused")
	}
}

func TestHTTPSDebugScope(t *testing.T) {
	for _, d := range []string{"", "example.org.", "*", "*.example.org", "192.168.0.1", "127.0.0.1", "127.1", "1.2.3.4", "localhost", "service.local", "demo.home.arpa", "a.internal", "a.localhost", "a.onion", "a.invalid", "a.test", "a.example", "http://example.org", "a.co:443", "a@b.co", "foo-.co", "evil..org", "x.org/x", "a\\x.org", "hø.st", "a-.org", "xn--x-a./y", "::1", "a%00.org", "*.example.org", "any\x00.example.org", strings.Repeat("a", 64) + ".org"} {
		if _, ok := httpsDebugDomain(d); ok {
			t.Fatalf("unexpected acceptance of %q", d)
		}
	}
	host, ok := httpsDebugDomain("ExAmPlE.OrG")
	if !ok || host != "example.org" {
		t.Fatal("case-folding mismatch")
	}
	for _, module := range []string{
		"[Script]\nname = value", "[Body Rewrite]\nhttp-response . replace a b",
		"[Header Rewrite]\nhttp-request . header-set Authorization secret",
		"[Header Rewrite]\nhttp-response . header-del Set-Cookie",
		"[Header Rewrite]\nhttp-request . header-del Cookie",
		"[Header Rewrite]\nhttp-request . header-set X-Lab- secret",
		"[Header Rewrite]\nhttp-request . header-set Host other.example.org",
		"[Header Rewrite]\nhttp-request . header-replace-regex X-Debug-Value .* secret",
		"[Header Rewrite]\nhttp-request . header-set X-Debug-Value a\x00b",
		"[Header Rewrite]\n" + strings.Repeat("http-request . header-del X-Debug-Secret\n", 17),
		"http-request . header-set X-Debug-Val literal",
	} {
		if _, err := parseHTTPSDebugRules(module); err == nil {
			t.Fatalf("unsafe rule accepted %q", module)
		}
	}
	var ctl httpsDebugController
	t.Cleanup(ctl.stop)
	for _, cmd := range []httpsDebugCommand{
		{Action: "start", Confirm: true, Minutes: 15},
		{Action: "start", Confirm: true, Minutes: 1, Targets: []string{debugExample, strings.ToUpper(debugExample)}},
		{Action: "start", Confirm: true, Minutes: 0, Targets: []string{debugExample}},
		{Action: "start", Confirm: true, Minutes: 61, Targets: []string{debugExample}},
		{Action: "start", Confirm: true, Minutes: 5, Targets: make([]string, 9)},
	} {
		if _, err := ctl.handle(context.Background(), cmd); err == nil || ctl.running() {
			t.Fatal("invalid activation accepted")
		}
	}
}

type httpsDebugFixture struct {
	ctl            *httpsDebugController
	s              *httpsDebugSession
	origin         *httptest.Server
	originIdentity *httpsDebugIdentity
	link           *url.URL
	counter        atomic.Int64
	dials          atomic.Int64
	entered        chan struct{}
	release        chan struct{}
	once           sync.Once
}

func (f *httpsDebugFixture) resume() { f.once.Do(func() { close(f.release) }) }

func newDebugFixture(t *testing.T, minutes time.Duration, trusted bool) *httpsDebugFixture {
	t.Helper()
	identity, err := newHTTPSDebugIdentity([]string{debugExample, debugPass}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	f := &httpsDebugFixture{ctl: &httpsDebugController{}, originIdentity: identity, entered: make(chan struct{}, 1), release: make(chan struct{})}
	f.origin = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.counter.Add(1)
		if r.Header.Get("Proxy-Authorization") != "" || r.Header.Get("Proxy-Connection") != "" || r.Header.Get("X-Remove") != "" || r.Header.Get("X-Infin-Local-Check") != "" {
			http.Error(w, "Proxy credentials forwarded", 500)
			return
		}
		switch r.URL.Path {
		case "/":
			if r.Method != "HEAD" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
				http.Error(w, "invalid head", 400)
				return
			}
			http.Redirect(w, r, "https://"+debugPass+"/forbidden", 302)
			return
		case "/api/private":
			data, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || string(data) != "body-secret" || r.URL.RawQuery != "token=not-for-the-log" ||
				r.Header.Get("Cookie") != "private=secret-1" || r.Header.Get("Authorization") != "Bearer user-secret" ||
				r.Header.Get("X-Debug-Mode") != "test" || r.Header.Get("X-Lab-Discard") != "" {
				http.Error(w, "unexpected request", 500)
				return
			}
		case "/block":
			select {
			case f.entered <- struct{}{}:
			default:
			}
			select {
			case <-f.release:
			case <-r.Context().Done():
				return
			}
		case "/redirect":
			http.Redirect(w, r, "https://"+debugPass+"/api/opaque", 302)
			return
		}
		w.Header().Set("X-Lab-Original", "original")
		w.Header().Set("X-Lab-Multi", "initial")
		w.Header().Set("Set-Cookie", "secret-response=7; Secure")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("private-output"))
	}))
	f.origin.Config.ErrorLog = log.New(io.Discard, "", 0)
	f.origin.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{identity.certificates[debugExample], identity.certificates[debugPass]}}
	f.origin.StartTLS()
	t.Cleanup(f.origin.Close)
	t.Cleanup(f.resume)
	s, err := openHTTPSDebug(debugCmd())
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
	// This substitution exists only in a private test session; production has
	// no option to set an address, a trust override or an upstream certificate.
	roots := x509.NewCertPool()
	if trusted && !roots.AppendCertsFromPEM([]byte(identity.publicPEM)) {
		t.Fatal("invalid fixture root")
	}
	s.transport.TLSClientConfig.RootCAs = roots
	s.transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != debugExample+":443" && address != debugPass+":443" {
			return nil, errUnsafe
		}
		f.dials.Add(1)
		return (&net.Dialer{}).DialContext(ctx, "tcp", f.origin.Listener.Addr().String())
	}
	if minutes > 0 {
		s.expires = time.Now().Add(minutes)
	}
	f.link = &url.URL{Scheme: "http", Host: s.listener.Addr().String(), User: url.UserPassword("infin", s.password)}
	f.ctl.launchLocked(s)
	t.Cleanup(f.ctl.stop)
	return f
}

func (f *httpsDebugFixture) client(t *testing.T, roots ...string) *http.Client {
	t.Helper()
	pool := x509.NewCertPool()
	for _, p := range roots {
		if !pool.AppendCertsFromPEM([]byte(p)) {
			t.Fatal("bad CA")
		}
	}
	tr := &http.Transport{Proxy: http.ProxyURL(f.link), TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func debugWait(t *testing.T, match func() bool) {
	t.Helper()
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if match() {
			return
		}
	}
	t.Fatal("condition timed out")
}
func debugRows(t *testing.T, f *httpsDebugFixture, minimum int) []httpsDebugRow {
	t.Helper()
	var rows []httpsDebugRow
	debugWait(t, func() bool {
		rows = debugDo(t, f.ctl, "status", "")["rows"].([]httpsDebugRow)
		return len(rows) >= minimum
	})
	return rows
}
func TestHTTPSDebugAuthorizedRoundTrip(t *testing.T) {
	f := newDebugFixture(t, 0, true)
	client := f.client(t, f.s.identity.publicPEM)
	req, err := http.NewRequest("POST", "https://"+debugExample+"/api/private?token=not-for-the-log", strings.NewReader("body-secret"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", "private=secret-1")
	req.Header.Set("Authorization", "Bearer user-secret")
	req.Header.Set("Proxy-Authorization", "inner-proxy-secret")
	req.Header.Set("Connection", "X-Remove")
	req.Header.Set("X-Remove", "secret")
	req.Header.Set("X-Lab-Discard", "value")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(body) != "private-output" || res.Header.Get("X-Debug-Result") != "trial" || res.Header.Get("X-Lab-Original") != "changed" ||
		res.Header.Get("X-Debug-Query") != "" || len(res.Header.Values("X-Lab-Multi")) != 2 || res.Header.Get("Set-Cookie") != "secret-response=7; Secure" {
		t.Fatalf("unexpected response %d", res.StatusCode)
	}
	rows := debugRows(t, f, 1)
	if row := rows[0]; row.Method != "POST" || row.Code != 200 || row.Failed || row.Host != debugExample || row.Up != 11 || row.Down != 14 || row.Hits != 5 {
		t.Fatalf("bad counters %#v", row)
	}
	res, err = client.Get("https://" + debugExample + "/redirect")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 302 || f.counter.Load() != 2 {
		t.Fatal("unexpected redirect handling")
	}
	debugRows(t, f, 2)
	status := debugDo(t, f.ctl, "status", "")
	raw, _ := json.Marshal(status)
	for _, s := range []string{f.s.password, f.s.identity.publicPEM, "body-secret", "private-output", "/api/private", "token", "not-for-the-log", "secret-1", "secret-response", "user-secret", "inner-proxy-secret", "X-Lab", "Set-Cookie", "/redirect"} {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatal("private information in status")
		}
	}
	stats := status["stats"].(httpsDebugStats)
	if stats.Requests != 2 || stats.Failed != 0 || stats.Hits != 5 || stats.Connections != 1 || stats.Open != 1 {
		t.Fatalf("connection should be reused: %#v", stats)
	}
	debugDo(t, f.ctl, "stop", f.s.id)
	if _, err := net.DialTimeout("tcp", f.link.Host, 300*time.Millisecond); err == nil {
		t.Fatal("listener still open")
	}
}

func TestHTTPSDebugOutsideScopeTunnel(t *testing.T) {
	f := newDebugFixture(t, 0, true)
	// Only the actual server root is trusted: a substituted certificate fails.
	res, err := f.client(t, f.originIdentity.publicPEM).Get("https://" + debugPass + "/api/opaque?token=private")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("X-Debug-Result") != "" || res.Header.Get("X-Lab-Original") != "original" || res.TLS.PeerCertificates[0].Issuer.CommonName == "" {
		t.Fatal("tunnel changed the response")
	}
	if !bytes.Equal(res.TLS.PeerCertificates[0].Raw, f.originIdentity.certificates[debugPass].Certificate[0]) {
		t.Fatal("origin certificate was replaced")
	}
	status := debugDo(t, f.ctl, "status", "")
	if status["stats"].(httpsDebugStats) != (httpsDebugStats{}) || len(status["rows"].([]httpsDebugRow)) != 0 {
		t.Fatal("out-of-scope recording")
	}
	debugDo(t, f.ctl, "stop", f.s.id)
}

func TestHTTPSDebugTLSValidation(t *testing.T) {
	f := newDebugFixture(t, 0, false)
	res, err := f.client(t, f.s.identity.publicPEM).Get("https://" + debugExample + "/private")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 502 || f.counter.Load() != 0 || !strings.Contains(debugRows(t, f, 1)[0].Reason, "证书验证失败") {
		t.Fatal("upstream certificate not validated")
	}
	if _, err := f.client(t, f.originIdentity.publicPEM).Get("https://" + debugExample + "/api"); err == nil {
		t.Fatal("untrusted local debugger CA should fail")
	}
	if debugRows(t, f, 2)[0].Method != "TLS" {
		t.Fatal("missing client TLS failure")
	}
	if f.dials.Load() != 1 {
		t.Fatal("untrusted client reached upstream")
	}
}

func debugConnect(t *testing.T, f *httpsDebugFixture, authority, authorization string, code int) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", f.link.Host, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, err = fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\n\r\n", authority, authority, authorization)
	if err != nil {
		t.Fatal(err)
	}
	b := bufio.NewReader(c)
	line, err := b.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "HTTP/1.1 "+strconv.Itoa(code)+" ") {
		t.Fatalf("expected %d got %s err=%v", code, line, err)
	}
	for {
		s, e := b.ReadString('\n')
		if e != nil {
			t.Fatal(e)
		}
		if s == "\r\n" {
			break
		}
	}
	return c
}
func TestHTTPSDebugConnectBoundaries(t *testing.T) {
	f := newDebugFixture(t, 0, true)
	for _, addr := range []string{"127.0.0.1:443", "example.org:22", "internal.local:443", "[::1]:443", "0x7f000001:443"} {
		debugConnect(t, f, addr, f.s.authorization, 403).Close()
	}
	for _, addr := range []string{debugExample + ":443", debugPass + ":443"} {
		debugConnect(t, f, addr, "Basic wrong", 407).Close()
	}
	if f.dials.Load() != 0 {
		t.Fatal("connected before authorization")
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(f.s.identity.publicPEM))
	for _, sni := range []string{"", debugPass} {
		tunnel := debugConnect(t, f, debugExample+":443", f.s.authorization, 200)
		c := tls.Client(tunnel, &tls.Config{ServerName: sni, RootCAs: pool, MinVersion: tls.VersionTLS12})
		if c.Handshake() == nil {
			t.Fatal("unexpected SNI accepted")
		}
		c.Close()
	}
	client := f.client(t, f.s.identity.publicPEM)
	for _, tt := range []struct {
		method, host string
		code         int
	}{
		{"GET", debugPass, 421}, {"GET", debugExample + ":8080", 421}, {"PATCH", "127.0.0.1", 421}, {"AUTHSECRET", debugExample, 405},
	} {
		req, _ := http.NewRequest(tt.method, "https://"+debugExample+"/path", nil)
		req.Host = tt.host
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tt.code {
			t.Fatalf("got %d want %d", res.StatusCode, tt.code)
		}
	}
	if f.dials.Load() != 0 {
		t.Fatal("invalid inner authority reached upstream")
	}
	for _, row := range debugRows(t, f, 4) {
		if row.Host != debugExample || row.Method == "AUTHSECRET" {
			t.Fatal("untrusted metadata captured")
		}
	}
}
func TestHTTPSDebugClearAndStop(t *testing.T) {
	f := newDebugFixture(t, 0, true)
	client := f.client(t, f.s.identity.publicPEM)
	gate := make(chan error, 1)
	wait := func() {
		select {
		case <-f.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("no upstream request")
		}
	}
	go func() {
		res, err := client.Get("https://" + debugExample + "/block")
		if err == nil {
			_, err = io.Copy(io.Discard, res.Body)
			res.Body.Close()
		}
		gate <- err
	}()
	wait()
	debugDo(t, f.ctl, "clear", f.s.id)
	f.resume()
	if err := <-gate; err != nil {
		t.Fatal(err)
	}
	res, err := client.Get("https://" + debugExample + "/api")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if n := len(debugRows(t, f, 1)); n != 1 {
		t.Fatal("clear allowed late completion to reappear")
	}
	c := debugConnect(t, f, debugExample+":443", f.s.authorization, 200)
	out := debugDo(t, f.ctl, "stop", f.s.id)
	if len(out["rows"].([]httpsDebugRow)) != 0 || out["stats"].(httpsDebugStats).Open != 0 {
		t.Fatal("stale active state")
	}
	_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err := c.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
		t.Fatal("TLS socket remains active after stop")
	}
	events := out["events"].([]httpsDebugEvent)
	if !strings.Contains(events[len(events)-1].Event, "停止") {
		t.Fatal("no audit")
	}
}
func TestHTTPSDebugExpiry(t *testing.T) {
	f := newDebugFixture(t, 700*time.Millisecond, true)
	c := f.client(t, f.s.identity.publicPEM)
	done := make(chan error, 1)
	go func() {
		res, e := c.Get("https://" + debugExample + "/block")
		if res != nil {
			res.Body.Close()
		}
		done <- e
	}()
	select {
	case <-f.entered:
	case <-time.After(4 * time.Second):
		t.Fatal("no upstream request")
	}
	debugWait(t, func() bool { return !f.ctl.running() })
	select {
	case e := <-done:
		if e == nil {
			t.Fatal("expired request forwarded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("expired socket still open")
	}
	status := debugDo(t, f.ctl, "status", "")
	events := status["events"].([]httpsDebugEvent)
	if status["active"] != false || !strings.Contains(events[len(events)-1].Event, "自动停止") || status["stats"].(httpsDebugStats).Open != 0 {
		t.Fatal("missing expiry audit")
	}
	if c, err := net.DialTimeout("tcp", f.link.Host, time.Second); err == nil {
		c.Close()
		t.Fatal("listener remains after expiry")
	}
}
func TestHTTPSDebugCurl(t *testing.T) {
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("external curl unavailable")
	}
	f := newDebugFixture(t, 0, true)
	cert := filepath.Join(t.TempDir(), "session.pem")
	if err := os.WriteFile(cert, []byte(f.s.identity.publicPEM), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// The password goes through the private stdin pipe, never through argv,
	// environment variables, a shell or an on-disk configuration file.
	args := []string{"-q", "--config", "-", "-sS", "--max-time", "6", "--http1.1", "--proxy", "http://" + f.link.Host, "--noproxy", "no-bypass.invalid", "--cacert", cert, "--pinnedpubkey", f.s.identity.pins[debugExample], "--dump-header", "-"}
	// The throwaway issuer has no public revocation service. On Schannel,
	// tolerate that offline status only on this explicitly pinned test leaf.
	version, err := exec.CommandContext(ctx, curl, "-q", "-V").Output()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(version, []byte("Schannel")) {
		args = append(args, "--ssl-revoke-best-effort")
	}
	cmd := exec.CommandContext(ctx, curl, append(args, "https://"+debugExample+"/api")...)
	cmd.Stdin = strings.NewReader("proxy-user = \"infin:" + f.s.password + "\"\n")
	cmd.Env = append(os.Environ(), "SSLKEYLOGFILE=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("curl exit: %v", err)
	}
	if !bytes.Contains(bytes.ToLower(out), []byte("x-debug-result: trial")) || !bytes.Contains(out, []byte("private-output")) || f.counter.Load() != 1 {
		t.Fatal("client traffic missing")
	}
}

func TestHTTPSDebugVerify(t *testing.T) {
	for _, trusted := range []bool{true, false} {
		f := newDebugFixture(t, 0, trusted)
		ctx := context.Background()
		cmd := httpsDebugCommand{Action: "verify", Session: f.s.id, Target: debugPass}
		for _, host := range []string{debugPass, "127.0.0.1", "https://" + debugExample + "/", debugExample + ":443", "user@" + debugExample, "sub." + debugExample} {
			cmd.Target = host
			if _, err := f.ctl.handle(ctx, cmd); err == nil {
				t.Fatal("unapproved verification target")
			}
		}
		if f.dials.Load() != 0 {
			t.Fatal("verification ran unexpectedly")
		}
		cmd.Target = debugExample
		out, err := f.ctl.handle(ctx, cmd)
		if err != nil {
			t.Fatal(err)
		}
		answer := out["verification"].(result)
		rows := out["rows"].([]httpsDebugRow)
		if len(rows) != 1 || rows[0].Method != "HEAD" || answer["target"] != debugExample || answer["ok"] != trusted || f.dials.Load() != 1 {
			t.Fatalf("status mismatch: %+v rows=%v", answer, rows)
		}
		if trusted && (answer["code"] != 302 || f.counter.Load() != 1) {
			t.Fatal("redirect followed or request changed")
		}
		if !trusted && (answer["code"] != 502 || f.counter.Load() != 0 || !strings.Contains(answer["reason"].(string), "证书")) {
			t.Fatal("upstream certificate error ignored")
		}
	}
}
func TestHTTPSDebugVerifyCancel(t *testing.T) {
	f := newDebugFixture(t, 0, true)
	cmd := httpsDebugCommand{Action: "verify", Target: debugExample, Session: f.s.id}
	// No user request has started. Replace only this test origin connection
	// to model a stalled upstream independently of the desktop/network.
	block := make(chan struct{}, 1)
	f.s.transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		block <- struct{}{}
		select {
		case <-f.release:
		case <-ctx.Done():
		case <-f.s.ctx.Done():
		}
		return nil, context.Canceled
	}
	done := make(chan error, 1)
	go func() { _, err := f.ctl.handle(context.Background(), cmd); done <- err }()
	select {
	case <-block:
	case <-time.After(4 * time.Second):
		t.Fatal("verification did not enter upstream")
	}
	if _, err := f.ctl.handle(context.Background(), cmd); err == nil {
		t.Fatal("multiple simultaneous probes")
	}
	f.ctl.stop()
	select {
	case err := <-done:
		if err != errHTTPSDebugGone {
			t.Fatal("stale check returned data")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("verification blocked stop")
	}
}

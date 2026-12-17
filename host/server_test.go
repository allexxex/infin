//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func (s *server) request(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = s.host
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://"+s.host)
	r.Header.Set("Authorization", "Bearer "+s.token)
	return r
}
func (s *server) serve(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func (s *server) expect(t *testing.T, status int, method, path, body string) map[string]any {
	t.Helper()
	w := s.serve(s.request(method, path, body))
	if w.Code != status {
		t.Fatalf("%s %s: got %d expected %d", method, path, w.Code, status)
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("API headers")
	}
	out := map[string]any{}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatal("invalid response")
	}
	return out
}
func TestAuthBoundary(t *testing.T) {
	s := newServer("127.0.0.1:39991", &console{})
	r := s.request("GET", "/", "")
	r.Header.Del("Authorization")
	w := s.serve(r)
	if w.Code != 200 || strings.Contains(w.Body.String(), s.token) || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("index")
	}
	for _, tamper := range []func(*http.Request){
		func(r *http.Request) { r.Host = "example.com" },
		func(r *http.Request) { r.Header.Del("Authorization") },
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer invalid") },
		func(r *http.Request) { r.Header.Set("Origin", "null") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		func(r *http.Request) { r.URL.RawQuery = "token=" + s.token },
	} {
		r = s.request("GET", "/api/status", "")
		tamper(r)
		if s.serve(r).Code < 400 {
			t.Fatal("unsafe request accepted")
		}
	}
	s.expect(t, 404, "GET", "/api/../status", "")
	s.expect(t, 400, "DELETE", "/api/connections/../status", "")
	s.expect(t, 400, "PUT", "/api/select", `{"group":"..","name":"test"}`)
	s.expect(t, 400, "POST", "/api/start", "{}{}")
	s.expect(t, 200, "GET", "/api/logs", "")
	if s.expect(t, 200, "GET", "/api/status", "")["available"] != false {
		t.Fatal("no core")
	}
	s.expect(t, 409, "GET", "/api/connections", "")
}

func TestExpectedPIDOnStart(t *testing.T) {
	s := newServer("127.0.0.1:18652", &console{})
	for _, value := range []string{"0", "-1", "null", "1.1", `"1"`} {
		s.expect(t, 400, "POST", "/api/start", `{"expectedPID":`+value+`}`)
	}
	s.expect(t, 400, "POST", "/api/check", `{"expectedPID":1}`)
	s.expect(t, 409, "POST", "/api/start", `{"expectedPID":1}`)
	if s.core.current() != nil {
		t.Fatal("conditional update started a stopped core")
	}
}

func TestSubscriptionURL(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "::1", "169.254.169.254", "10.0.0.1", "0.0.0.0", "192.168.1.3", "::ffff:172.16.1.2", "224.0.0.1", "100.64.0.1", "198.18.0.1", "203.0.113.1", "2001:db8::1", "fd00::1", "64:ff9b::7f00:1", "fe80::1", "2002:7f00::1", "3fff::1"} {
		if publicIP(netip.MustParseAddr(addr)) {
			t.Fatalf("nonpublic IP %s", addr)
		}
	}
	for _, addr := range []string{"https://localhost", "http://example.org", "https://user@sub.example.org", "https://[::1]", "https://[::ffff:127.0.0.1]", "https://192.0.2.2", "file:///tmp/xx", "https://a.local"} {
		if u, err := url.Parse(addr); err == nil && validSubscription(u) {
			t.Fatalf("unsafe URL %s", addr)
		}
	}
	for _, addr := range []string{"https://example.org/sub?token=VALUE", "https://1.1.1.1:8443/abc"} {
		u, _ := url.Parse(addr)
		if !validSubscription(u) {
			t.Fatal("public url")
		}
	}
	if _, err := publicDial(context.Background(), "tcp", "127.0.0.1:80"); err == nil {
		t.Fatal("loopback dial")
	}
	s := newServer("127.0.0.1:39991", &console{})
	r := s.expect(t, 422, "POST", "/api/fetch", `{"url":"https://127.0.0.1:65530/SECRET"}`)
	if strings.Contains(r["error"].(string), "SECRET") {
		t.Fatal("leaked")
	}
}
func TestConfigGuard(t *testing.T) {
	s := newServer("127.0.0.1:39991", &console{version: "test"})
	for _, config := range []string{
		`{"inbounds":[{"type":"mixed","listen":"0.0.0.0","listen_port":8000}]}`,
		`{"inbounds":[{"type":"tun"}]}`,
		`{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":8000,"set_system_proxy":true}]}`,
		`{"outbounds":[{"type":"shadowsocks","plugin":"test"}]}`,
		`{"route":{"rule_set":[{"type":"local","path":"test"}]}}`,
		`{"services":[]}`,
	} {
		s.expect(t, 422, "POST", "/api/start", `{"config":`+config+`}`)
	}
}
func TestBridge(t *testing.T) {
	calls := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer internal" {
			t.Error("internal secret")
		}
		calls <- r.Method + " " + r.URL.Path
		switch r.Method {
		case "GET":
			if r.URL.Query().Get("url") != "https://www.gstatic.com/generate_204" || r.URL.Query().Get("timeout") != "6000" {
				t.Error("delay target")
			}
			fmt.Fprint(w, `{"delay":52}`)
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	s := newServer("127.0.0.1:39991", &console{running: &process{target: &target{address: strings.TrimPrefix(srv.URL, "http://"), secret: "internal"}, done: make(chan struct{})}})
	if s.expect(t, 200, "POST", "/api/delay", `{"name":"东京 01"}`)["delay"] != float64(52) {
		t.Fatal("delay")
	}
	s.expect(t, 200, "PUT", "/api/select", `{"group":"自动选择","name":"东京 01"}`)
	s.expect(t, 200, "DELETE", "/api/connections/1234-5678", "")
	if !reflect.DeepEqual([]string{<-calls, <-calls, <-calls}, []string{"GET /proxies/东京 01/delay", "PUT /proxies/自动选择", "DELETE /connections/1234-5678"}) {
		t.Fatal("URL mapping")
	}
}
func TestCoreIntegration(t *testing.T) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" {
		t.Skip("provide INFIN_TEST_CORE")
	}
	c := findCore(path)
	if c.version == "" {
		t.Fatal("no usable core")
	}
	defer c.stop(true)
	s := newServer("127.0.0.1:39991", c)
	listener, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	cfg := fmt.Sprintf(`{"config":{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"type":"selector","tag":"PROXY","outbounds":["直连 A","直连 B"]},{"type":"direct","tag":"直连 A"},{"type":"direct","tag":"直连 B"}]}}`, port)
	s.expect(t, 200, "POST", "/api/check", cfg)
	s.expect(t, 200, "POST", "/api/start", cfg)
	p := c.current()
	if p == nil || p.port != port {
		t.Fatal("missing run")
	}
	t.Logf("sing-box %s started, verified protected controller", c.version)
	s.expect(t, 200, "GET", "/api/connections", "")
	s.expect(t, 200, "PUT", "/api/select", `{"group":"PROXY","name":"直连 B"}`)
	res := s.expect(t, 200, "GET", "/api/proxies", "")
	group := res["proxies"].(map[string]any)["PROXY"].(map[string]any)
	if group["now"] != "直连 B" {
		t.Fatal("selection not applied")
	}
	s.expect(t, 422, "POST", "/api/start", `{"config":{"outbounds":[{"type":"PRIVATE_MARKER"}]}}`)
	if c.current() != p {
		t.Fatal("failed check changed process")
	}
	if strings.Contains(strings.Join(c.logLines(), " "), "PRIVATE_MARKER") {
		t.Fatal("secret leaked to log")
	}
	occupied, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	busy := occupied.Addr().(*net.TCPAddr).Port
	bad := strings.Replace(cfg, fmt.Sprint(port), fmt.Sprint(busy), 1)
	failure := s.expect(t, 422, "POST", "/api/start", bad)
	if !strings.Contains(failure["error"].(string), "已恢复") || c.current() == nil || c.current().port != port {
		t.Fatal("failed launch did not roll back")
	}
	t.Log("blocked port: previous config restored")
	recovered := c.current()
	conditional := fmt.Sprintf(`{"expectedPID":%d,`, recovered.cmd.Process.Pid) + cfg[1:]
	s.expect(t, 200, "POST", "/api/start", conditional)
	if next := c.current(); next == nil || next == recovered || next.port != port {
		t.Fatal("matching PID did not replace the running core")
	}
	before := time.Now()
	if s.expect(t, 200, "POST", "/api/stop", "")["running"] != false {
		t.Fatal("still running")
	}
	t.Log("stop", time.Since(before))
	if _, err := os.Stat(p.dir); !os.IsNotExist(err) {
		t.Fatal("lingering temp directory")
	}
}

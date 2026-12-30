//go:build !infin_router

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func makeServerTest(t *testing.T, c *console) *server {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ws := &serverWorkspace{dir: dir}
	if err := ws.load(); err != nil {
		t.Fatal(err)
	}
	s := newServer("127.0.0.1:18652", c)
	s.headless, s.token = ws, ws.token
	return s
}

func TestServerWorkspaceBoundary(t *testing.T) {
	s := makeServerTest(t, &console{})
	root := s.serve(s.request("GET", "/", ""))
	if root.Code != 200 || !bytes.Contains(root.Body.Bytes(), []byte("data-start=\"auto\" data-server>")) || strings.Contains(root.Body.String(), s.token) {
		t.Fatal("server page or secret exposure")
	}
	plain := newServer(s.host, &console{})
	plain.expect(t, 404, "GET", "/api/server/state", "")
	for _, path := range []string{"/api/gateway", "/api/lab", "/api/mesh", "/api/https-debug"} {
		s.expect(t, 403, "POST", path, "{}")
	}
	r := s.request("GET", "/api/server/state", "")
	r.Header.Del("Authorization")
	if s.serve(r).Code != 401 {
		t.Fatal("accepted anonymous state read")
	}
	r = s.request("GET", "/api/server/state", "")
	r.Header.Set("Origin", "https://example.invalid")
	if s.serve(r).Code != 403 {
		t.Fatal("accepted foreign origin")
	}
	s.expect(t, 403, "POST", "/api/start", `{"revision":1,"allowTun":true}`)
	s.expect(t, 403, "POST", "/api/check", `{"allowSystemProxy":true}`)
	s.expect(t, 409, "POST", "/api/stop", "{}")
	s.expect(t, 400, "POST", "/api/server/state", `{"revision":1,"model":{"schema":1}}`)
	const draft = `{"revision":1,"model":{"schema":1,"policy":{"tun":false},"system":false,"mode":2,"profiles":[],"groups":[]}}`
	s.expect(t, 400, "POST", "/api/server/state", strings.Replace(draft, "false", "true", 1))
	s.expect(t, 200, "POST", "/api/server/state", draft)
	s.expect(t, 409, "POST", "/api/server/state", draft)
	s.expect(t, 422, "POST", "/api/start", `{"revision":2,"config":{}}`)
	ws := &serverWorkspace{dir: s.headless.dir}
	if err := ws.load(); err != nil || ws.token != s.token || ws.current.Load().Revision != 2 || len(ws.current.Load().Runtime) != 0 {
		t.Fatal("inconsistent reload", err)
	}
	if err := os.WriteFile(filepath.Join(ws.dir, "workspace.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := ws.load(); err == nil {
		t.Fatal("damaged workspace accepted")
	}
}

func TestServerRestoreFailure(t *testing.T) {
	s := makeServerTest(t, &console{version: "unavailable"})
	ws := s.headless
	next := *ws.current.Load()
	next.Runtime = json.RawMessage(`{"config":{"inbounds":[{"type":"tun"}]},"allowTun":true}`)
	if err := ws.commit(next); err != nil {
		t.Fatal(err)
	}
	ws.resume(t.Context(), s.core)
	if s.status()["serverRestoreFailed"] != true {
		t.Fatal("missing restore failure")
	}
	s.expect(t, 409, "POST", "/api/stop", `{"revision":2,"expectedPID":42}`)
	s.expect(t, 200, "POST", "/api/stop", `{"revision":2,"expectedPID":0}`)
	if s.status()["serverResume"] != false {
		t.Fatal("cancel restore failed")
	}
}

// Optional full-browser test against the actual handlers and a disposable
// loopback core. No real subscriptions, TUN or system proxy are used.
func TestServerBrowser(t *testing.T) {
	script := os.Getenv("INFIN_SERVER_BROWSER_TEST")
	if script == "" {
		t.Skip("set INFIN_SERVER_BROWSER_TEST with INFIN_TEST_CORE and PLAYWRIGHT_CORE")
	}
	c := findCore(os.Getenv("INFIN_TEST_CORE"))
	if !c.enhanced {
		t.Fatal("provide the enhanced test core")
	}
	defer c.stop(true)
	s := makeServerTest(t, c)
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	s.host = l.Addr().String()
	web := http.Server{Handler: s}
	go web.Serve(l)
	defer web.Close()
	proxy, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := strings.Cut(proxy.Addr().String(), ":")
	proxy.Close()
	cmd := exec.CommandContext(t.Context(), "node", script, fmt.Sprintf("http://%s/", s.host), port)
	cmd.Stdin = strings.NewReader(s.token)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
	if c.current() != nil || len(s.headless.current.Load().Runtime) != 0 {
		t.Fatal("stop was not persisted")
	}
}

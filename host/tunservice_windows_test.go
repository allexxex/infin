//go:build windows && !infin_router

package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"
)

func TestTunServiceImagePin(t *testing.T) {
	payload := []byte("test-only stand-in")
	helper := filepath.Join(t.TempDir(), tunServiceFile)
	if err := os.WriteFile(helper, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if h, err := verifiedTunImage(helper, tunServiceHash); err == nil {
		h.Close()
		t.Fatal("accepted unexpected helper")
	}
	h, err := verifiedTunImage(helper, fmt.Sprintf("%x", sha256.Sum256(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if err := os.WriteFile(helper, nil, 0600); err == nil {
		t.Fatal("could write to locked helper")
	}
	if err := os.Rename(helper, helper+".moved"); err == nil {
		t.Fatal("could rename locked helper")
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(tunShellExecuteInfo{}) != 112 {
		t.Fatal("unexpected shell ABI")
	}
}

// This suite must never invoke runas, create a service or start an adapter.
func TestTunManagementGuards(t *testing.T) {
	s, _ := newNativeTest(t)
	const path = "/api/desktop/tun-service"
	for _, body := range []string{"{}", `{"action":"start"}`, `{"action":"install","path":"ignored"}`, `{"action":"uninstall","owner":"S-1-5-18"}`} {
		s.expect(t, 400, "POST", path, body)
	}
	s.core.running = &process{target: &target{tun: true}, done: make(chan struct{})}
	s.expect(t, 409, "POST", path, "{\"action\":\"uninstall\"}")
	s.core.running = nil
	s.core.tunChanging.Store(true)
	s.expect(t, 409, "POST", path, "{\"action\":\"install\"}")
	if err := s.core.checkTunPermission(&target{}); err == nil {
		t.Fatal("started while changing service")
	}
	r := s.request("GET", path, "")
	r.Header.Del("Authorization")
	if w := s.serve(r); w.Code == 200 {
		t.Fatal("unauthenticated service query")
	}
	s.desktop = false
	s.expect(t, 404, "GET", path, "")
}

func TestTunServiceStatusReadOnly(t *testing.T) {
	s, _ := newNativeTest(t)
	s.core.tunBridge = true
	data := s.expect(t, 200, "GET", "/api/desktop/tun-service", "")
	for _, key := range []string{"installed", "ready", "supported", "elevated"} {
		if _, ok := data[key].(bool); !ok {
			t.Fatal("missing service flag", key)
		}
	}
	if data["ready"] == true && data["installed"] != true {
		t.Fatal("uninstalled service cannot be ready")
	}
}

func TestTunClientEnvironment(t *testing.T) {
	t.Setenv("INFIN_TUN_SERVICE", "1")
	for _, enabled := range []bool{false, true} {
		for _, action := range []string{"run", "check"} {
			cmd := (&target{tun: true, tunService: enabled}).command(t.Context(), "example.exe", action)
			var got string
			for _, e := range cmd.Env {
				if strings.HasPrefix(e, "INFIN_TUN_SERVICE=") {
					got = e
				}
			}
			if (got == "INFIN_TUN_SERVICE=1") != (enabled && action == "run") {
				t.Fatal(got, action)
			}
		}
	}
}

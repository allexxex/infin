//go:build !infin_router

package main

import (
	"strings"
	"testing"
)

func TestDesktopWindow(t *testing.T) {
	s := newServer("127.0.0.1:18652", &console{})
	const page = "/?desktop=1"
	if s.serve(s.request("GET", page, "")).Code != 400 {
		t.Fatal("standalone console accepted desktop route")
	}
	s.desktop = true
	ok := s.serve(s.request("GET", page, ""))
	if ok.Code != 200 || strings.Contains(ok.Body.String(), s.token) {
		t.Fatal("desktop document")
	}
	for _, path := range []string{"/?desktop=1&extra=true", "/?desktop=2", "/api/status?desktop=1", "/?token=bad"} {
		if s.serve(s.request("GET", path, "")).Code != 400 {
			t.Errorf("accepted %s", path)
		}
	}
	req := s.request("GET", "/api/status", "")
	req.Header.Del("Authorization")
	if s.serve(req).Code == 200 {
		t.Fatal("desktop bypassed API credentials")
	}
	addr := "http://" + s.host + page + "#token=" + s.token
	for _, tc := range []struct{ input, want string }{
		{"open\nnope\nexit\nwindow\n", ""},
		{"window\nexit\nwindow\n", "infin-window " + addr + "\n"},
		{"window\nwindow\n", strings.Repeat("infin-window "+addr+"\n", 2)},
	} {
		var out strings.Builder
		stopped := 0
		desktopPipe(strings.NewReader(tc.input), &out, s.core, addr, func() { stopped++ })
		if out.String() != tc.want || stopped != 1 {
			t.Fatal("unexpected desktop pipe response or shutdown")
		}
	}
}

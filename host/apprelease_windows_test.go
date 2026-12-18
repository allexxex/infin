//go:build windows && !infin_router

package main

import "testing"

func TestAppReleaseWindowsProxy(t *testing.T) {
	for _, row := range [][3]string{
		{"127.0.0.1:2080", "<local>", "http://127.0.0.1:2080"},
		{"http=localhost:8;https=localhost:9", "*.example.org;localhost", "http://localhost:9"},
		{"http=localhost:8", "", ""},
		{"https=localhost:9", "<local>;*.github.com", ""},
	} {
		u, err := appWindowsProxy(row[0], row[1], "api.github.com")
		if err != nil || row[2] == "" && u != nil || row[2] != "" && (u == nil || u.String() != row[2]) {
			t.Fatal(row)
		}
	}
	if _, err := appWindowsProxy("http://example:password@localhost:8080", "", "github.com"); err == nil {
		t.Fatal("accepted credentials")
	}
}

//go:build !infin_router

package main

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestHTTPTraceNative(t *testing.T) {
	s := newServer("127.0.0.1:39991", &console{})
	const path = "/api/http-match"
	const secret = "private-marker"
	body := func(u, a string, p ...string) string {
		b, _ := json.Marshal(traceHTTPQuery{URL: u, Alternate: a, Patterns: p})
		return string(b)
	}
	example := "http://example.invalid:8080/page/123?session=" + secret
	alias := "http://alternate.invalid/page/123?session=" + secret
	data := body(example, alias, `^http://example\.invalid:8080/`, `(?i)^http://ALTERNATE\.invalid/`, `page/\d{1,4}\?`, `/gone`)
	r := s.expect(t, 200, "POST", path, data)
	if !reflect.DeepEqual(arr(r["matches"]), []any{true, false, true, false}) || !reflect.DeepEqual(arr(r["alternate"]), []any{false, true, true, false}) {
		t.Fatalf("matches: %v", r)
	}
	unauth := s.request("POST", path, data)
	unauth.Header.Del("Authorization")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, unauth)
	if w.Code != 401 {
		t.Fatal("unauthenticated trace")
	}
	for _, payload := range []string{
		data, body(example, "", secret+"(?=x)"), body(example, "", strings.Repeat("x", 2049)), body(example, ""),
		body("https://example.invalid/", "", "."), body("http://user:pw@example.invalid/", "", "."), body(example+"#oops", "", "."), body(example, alias+"2", "."),
		body("http://a.invalid/"+strings.Repeat("x", 8192), "", "."), body(example, "", make([]string, 129)...), body("file:///not-allowed", "", "."), body("http:///x", "", "."),
	} {
		code := 400
		if payload == data {
			code = 200
		}
		out := s.expect(t, code, "POST", path, payload)
		raw, _ := json.Marshal(out)
		if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "invalid/") {
			t.Fatal("trace contains input data")
		}
	}
}

//go:build !infin_router

package main

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Only the synthetic URL entered in the trace dialog and the rule patterns
// reach this handler. It cannot perform DNS/network I/O, and never returns
// the URL, patterns, matched text or captures. Use the same RE2 engine as the
// router instead of running an imported regex in the WebView.
var traceHTTPWorkers = make(chan struct{}, 2)

type traceHTTPQuery struct {
	URL       string
	Alternate string
	Patterns  []string
}

func validTraceURL(raw string) (*url.URL, bool) {
	if !strings.HasPrefix(raw, "http://") || len(raw) > 8711 || strings.ContainsAny(raw, "# \x00\r\n\t\\") {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Opaque != "" || u.Hostname() == "" || len(u.Host) > 512 || !strings.HasPrefix(u.Path, "/") || len(u.RequestURI()) > 8192 {
		return nil, false
	}
	return u, true
}

func serveHTTPTrace(w http.ResponseWriter, r *http.Request) {
	select {
	case traceHTTPWorkers <- struct{}{}:
		defer func() { <-traceHTTPWorkers }()
	default:
		fail(w, 429, "分流测试繁忙，请稍后重试。")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
	var q traceHTTPQuery
	if !decode(w, r, &q) {
		return
	}
	bad := func() {
		fail(w, 400, "请检查模拟 HTTP 路径和网址正则，表达式须符合 Go RE2 语法。")
	}
	u, ok := validTraceURL(q.URL)
	if !ok || len(q.Patterns) < 1 || len(q.Patterns) > 128 {
		bad()
		return
	}
	if q.Alternate != "" {
		alt, valid := validTraceURL(q.Alternate)
		if !valid || alt.RequestURI() != u.RequestURI() {
			bad()
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	matched := make([]bool, len(q.Patterns))
	extra := make([]bool, len(q.Patterns))
	for i, p := range q.Patterns {
		if ctx.Err() != nil {
			fail(w, 408, "分流测试已超时，请缩短模拟网址或简化正则。")
			return
		}
		if len(p) == 0 || len(p) > 2048 {
			bad()
			return
		}
		exp, err := regexp.Compile(p)
		if err != nil {
			bad()
			return
		}
		matched[i] = exp.MatchString(q.URL)
		if q.Alternate != "" {
			extra[i] = exp.MatchString(q.Alternate)
		}
	}
	reply(w, 200, result{"ok": true, "matches": matched, "alternate": extra})
}

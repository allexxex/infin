//go:build !infin_router

package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const labEcho = "http://echo.invalid"

var errLabOrigin = errors.New("请选择内置回显、本机测试服务或已授权的单一公网 HTTPS 源站")
var errLabData = errors.New("仅允许同一源站的测试请求和 512 KiB 以内的内容")
var errLabHTTP = errors.New("回源未完成。请检查测试服务、响应类型和网络")
var errLabStopped = errors.New("调试会话已结束，请重新打开")

type labInput struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Body    string            `json:"body"`
	Headers map[string]string `json:"headers"`
}
type labFrame struct {
	method  string
	address string
	headers http.Header
	body    []byte
	status  int
}
type labRecord struct {
	ID       int64    `json:"id"`
	At       int64    `json:"at"`
	Method   string   `json:"method"`
	Route    string   `json:"route"`
	Code     int      `json:"code"`
	Up       int      `json:"up"`
	Down     int      `json:"down"`
	Duration int64    `json:"duration"`
	Connect  int64    `json:"connect,omitempty"`
	First    int64    `json:"first,omitempty"`
	Hits     []string `json:"hits"`
	Local    bool     `json:"local"`
	Failed   bool     `json:"failed"`
}

func normalizedOrigin(raw, control string, p *process) (string, error) {
	if raw == "" || raw == labEcho {
		return labEcho, nil
	}
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 512 || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || u.Path != "" && u.Path != "/" || strings.ContainsAny(raw, "\x00\t\r\n\\?#") {
		return "", errLabOrigin
	}
	if u.Scheme == "https" && validSubscription(u) {
		return "https://" + u.Host, nil
	}
	ip, e := netip.ParseAddr(u.Hostname())
	n, err := strconv.Atoi(u.Port())
	_, ctl, _ := net.SplitHostPort(control)
	if e != nil || err != nil || n < 1024 || n > 65535 || !ip.IsLoopback() || u.Scheme != "http" || strconv.Itoa(n) == ctl {
		return "", errLabOrigin
	}
	if p != nil && (p.port == n || u.Host == p.address || p.pool != nil && u.Host == p.pool.dispatch) {
		return "", errLabOrigin
	}
	return "http://" + u.Host, nil
}
func sameLabURL(origin, raw string) (string, error) {
	if len(raw) > 4096 || strings.ContainsAny(raw, "\r\n\t\\\x00#") {
		return "", errLabOrigin
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		raw = origin + raw
	}
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Scheme+"://"+u.Host != origin || u.Opaque != "" || u.Fragment != "" || strings.HasPrefix(u.Path, "//") {
		return "", errLabOrigin
	}
	return u.String(), nil
}
func validLabHeader(k, v string) bool {
	if !headerLab(k) || len(v) > 4096 || !utf8.ValidString(v) {
		return false
	}
	for _, ch := range v {
		if ch < 32 || ch == 127 {
			return false
		}
	}
	return true
}
func labMethod(origin, method string) bool {
	switch method {
	case "GET", "HEAD":
		return true
	case "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		return !strings.HasPrefix(origin, "https:")
	}
	return false
}
func (r *labRule) apply(frame *labFrame) error {
	switch r.category {
	case "header rewrite":
		switch r.action {
		case "header-del":
			frame.headers.Del(r.key)
		case "header-add":
			frame.headers.Add(r.key, r.value)
		case "header-replace", "header-set":
			if r.action == "header-set" || frame.headers.Values(r.key) != nil {
				frame.headers.Set(r.key, r.value)
			}
		case "header-replace-regex":
			if frame.headers.Values(r.key) != nil {
				val, e := labReplace(r.replace, frame.headers.Get(r.key), r.value, 4096)
				if e != nil {
					return e
				}
				frame.headers.Set(r.key, val)
			}
		}
		for _, val := range frame.headers.Values(r.key) {
			if !validLabHeader(r.key, val) {
				return errLabData
			}
		}
	case "body rewrite":
		if !utf8.Valid(frame.body) {
			return errLabData
		}
		val, e := labReplace(r.replace, string(frame.body), r.value, labBodyMax)
		if e != nil {
			return e
		}
		frame.body = []byte(val)
	}
	return nil
}
func labObject(f *labFrame, include bool) map[string]any {
	headers := map[string]string{}
	for k := range f.headers {
		if headerLab(k) {
			headers[k] = f.headers.Get(k)
		}
	}
	data := map[string]any{"url": f.address, "method": f.method, "headers": headers}
	if f.status > 0 {
		data["status"] = f.status
	}
	if include && utf8.Valid(f.body) {
		data["body"] = string(f.body)
	}
	return data
}

type labChanges struct {
	URL      string            `json:"url"`
	Method   string            `json:"method"`
	Status   int               `json:"status"`
	Headers  map[string]string `json:"headers"`
	Body     *string           `json:"body"`
	Response *labChanges       `json:"response"`
}

func (s *labSession) transform(f *labFrame, v labChanges) error {
	if v.Response != nil {
		return errLabData
	}
	if v.URL != "" {
		next, e := sameLabURL(s.plan.origin, v.URL)
		if e != nil || f.status != 0 {
			return errLabData
		}
		f.address = next
	}
	if v.Method != "" {
		if !labMethod(s.plan.origin, v.Method) || f.status != 0 {
			return errLabData
		}
		f.method = v.Method
	}
	if v.Status != 0 {
		if f.status == 0 || v.Status < 200 || v.Status > 599 {
			return errLabData
		}
		f.status = v.Status
	}
	if v.Body != nil {
		if len(*v.Body) > labBodyMax {
			return errLabData
		}
		f.body = []byte(*v.Body)
	}
	if v.Headers != nil {
		if len(v.Headers) > 48 {
			return errLabData
		}
		next := make(http.Header)
		for k, val := range v.Headers {
			if !validLabHeader(k, val) {
				return errLabData
			}
			next.Set(k, val)
		}
		f.headers = next
	}
	return nil
}
func (s *labSession) processPhase(ctx context.Context, req, resp *labFrame, record *labRecord) error {
	frame, kind := req, "http-request"
	if resp.status != 0 {
		frame, kind = resp, "http-response"
	}
	for _, rule := range s.plan.rules {
		if rule.kind != kind || !rule.re.MatchString(req.address) {
			continue
		}
		if e := rule.apply(frame); e != nil {
			return e
		}
		record.Hits = append(record.Hits, rule.origin)
	}
	for _, hook := range s.plan.scripts {
		if hook.kind != kind || !hook.regex.MatchString(req.address) {
			continue
		}
		vars := map[string]any{"request": labObject(req, hook.body)}
		if kind == "http-response" {
			vars["response"] = labObject(resp, hook.body)
		}
		raw, e := s.script(ctx, hook, vars)
		if e != nil {
			return e
		}
		var changes labChanges
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if dec.Decode(&changes) != nil {
			return errLabScript
		}
		record.Hits = append(record.Hits, hook.name)
		if changes.Response != nil && kind == "http-request" {
			resp.status = 200
			record.Local = true
			return s.transform(resp, *changes.Response)
		}
		if e = s.transform(frame, changes); e != nil {
			return e
		}
	}
	return nil
}
func (s *labSession) upstream(ctx context.Context, req, resp *labFrame, record *labRecord) error {
	if s.plan.origin == labEcho {
		resp.status = 200
		resp.body = bytes.Clone(req.body)
		resp.headers = req.headers.Clone()
		if resp.headers.Get("Content-Type") == "" {
			resp.headers.Set("Content-Type", "text/plain; charset=utf-8")
		}
		record.Local = true
		return nil
	}
	if _, e := sameLabURL(s.plan.origin, req.address); e != nil || !labMethod(s.plan.origin, req.method) {
		return errLabOrigin
	}
	if strings.HasPrefix(s.plan.origin, "https:") && len(req.body) != 0 {
		return errLabData
	}
	originStart := time.Now()
	var connected, first atomic.Int64
	defer func() { record.Connect = connected.Load(); record.First = first.Load() }()
	trace := &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) {
			connected.Store(time.Since(originStart).Microseconds())
		},
		GotFirstResponseByte: func() { first.Store(time.Since(originStart).Microseconds()) },
	}
	r, e := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), req.method, req.address, bytes.NewReader(req.body))
	if e != nil {
		return errLabOrigin
	}
	r.Header = req.headers.Clone()
	r.Header.Set("Accept-Encoding", "gzip")
	r.Header.Set("Cache-Control", "no-store")
	upstream, e := s.client.Do(r)
	if e != nil {
		return errLabHTTP
	}
	defer upstream.Body.Close()
	var reader io.Reader = upstream.Body
	switch strings.ToLower(upstream.Header.Get("Content-Encoding")) {
	case "gzip":
		gz, e := gzip.NewReader(upstream.Body)
		if e != nil {
			return errLabHTTP
		}
		defer gz.Close()
		reader = gz
	case "", "identity":
	default:
		return errLabHTTP
	}
	data, e := io.ReadAll(io.LimitReader(reader, labBodyMax+1))
	if e != nil || len(data) > labBodyMax {
		return errLabHTTP
	}
	for k := range upstream.Header {
		v := upstream.Header.Get(k)
		if validLabHeader(k, v) {
			resp.headers.Set(k, v)
		}
	}
	resp.body = data
	resp.status = upstream.StatusCode
	return nil
}
func (s *labSession) prepareLabRequest(ctx context.Context, req, resp *labFrame, record *labRecord) error {
	for _, rule := range s.plan.rules {
		if rule.category != "url rewrite" || !rule.re.MatchString(req.address) {
			continue
		}
		record.Hits = append(record.Hits, rule.origin)
		switch rule.action {
		case "header", "302", "307":
			transformed, e := labReplace(rule.re, req.address, rule.value, 4096)
			if e != nil {
				return e
			}
			newURL, e := sameLabURL(s.plan.origin, transformed)
			if e != nil {
				return e
			}
			if rule.action == "header" {
				req.address = newURL
				resp.address = newURL
			} else {
				resp.status, _ = strconv.Atoi(rule.action)
				record.Local = true
				dest, _ := url.Parse(newURL)
				resp.headers.Set("Location", dest.RequestURI())
			}
		default:
			record.Local = true
			resp.status = 403
			if rule.action != "reject" {
				resp.status = 200
			}
		}
		break
	}
	if resp.status == 0 {
		for _, rule := range s.plan.rules {
			if rule.category != "map local" || !rule.re.MatchString(req.address) {
				continue
			}
			record.Hits = append(record.Hits, rule.origin)
			record.Local = true
			resp.status = rule.status
			resp.body = bytes.Clone(rule.body)
			resp.headers = rule.headers.Clone()
			break
		}
	}
	if resp.status == 0 {
		if e := s.processPhase(ctx, req, resp, record); e != nil {
			return e
		}
	}
	return nil
}
func (s *labSession) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.address || r.Header.Get("Origin") != "" || r.URL.IsAbs() || r.Method == "CONNECT" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Infin-Lab")), []byte(s.token)) != 1 {
		http.Error(w, "Not found", 404)
		return
	}
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, labBodyMax))
	if e != nil || !utf8.Valid(body) {
		w.WriteHeader(413)
		return
	}
	input := labInput{Method: r.Method, Path: r.URL.RequestURI(), Body: string(body), Headers: make(map[string]string)}
	for k := range r.Header {
		if headerLab(k) {
			input.Headers[k] = r.Header.Get(k)
		}
	}
	resp, _, err := s.exchange(r.Context(), input)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	for k, v := range resp.headers {
		w.Header()[k] = v
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Length", fmt.Sprint(len(resp.body)))
	w.WriteHeader(resp.status)
	_, _ = w.Write(resp.body)
}

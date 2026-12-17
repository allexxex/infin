//go:build !infin_router

// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

func (s *httpsDebugSession) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "close")
	if r.Method != http.MethodConnect || r.Header.Get("Origin") != "" {
		http.Error(w, "CONNECT required", http.StatusMethodNotAllowed)
		return
	}
	auth := r.Header.Values("Proxy-Authorization")
	if len(auth) != 1 || subtle.ConstantTimeCompare([]byte(auth[0]), []byte(s.authorization)) != 1 {
		w.Header().Set("Proxy-Authenticate", `Basic realm="infin temporary debugging"`)
		http.Error(w, "Proxy authentication required", http.StatusProxyAuthRequired)
		return
	}
	name, port, err := net.SplitHostPort(r.RequestURI)
	host, ok := httpsDebugDomain(name)
	if err != nil || port != "443" || !ok || r.RequestURI != name+":443" || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		http.Error(w, "Only DNS names on port 443 are permitted", http.StatusForbidden)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		http.Error(w, "Busy", http.StatusServiceUnavailable)
		return
	}

	h, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "Unsupported transport", http.StatusHTTPVersionNotSupported)
		return
	}
	conn, buf, err := h.Hijack()
	if err != nil {
		return
	}
	_, target := s.identity.certificates[host]
	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		_ = conn.Close()
		return
	}
	s.conns[conn] = true
	var verification *httpsDebugCheck
	if v := s.check; v != nil && v.host == host && r.Header.Get("X-Infin-Local-Check") == v.id {
		verification = v
	}
	if target {
		s.stats.Connections++
		s.stats.Open++
	}
	s.handlers.Add(1)
	s.mu.Unlock()
	defer func() {
		_ = conn.Close()
		s.mu.Lock()
		delete(s.conns, conn)
		if target {
			s.stats.Open--
		}
		s.mu.Unlock()
		s.handlers.Done()
	}()
	// Hijack leaves the server's socket deadline and possibly buffered TLS
	// bytes behind. Preserve those bytes for either path.
	_ = conn.SetDeadline(s.expires)
	client := &httpsDebugClient{Conn: conn, reader: buf.Reader}
	if !target {
		s.tunnel(client, host)
		return
	}
	if _, err = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	s.inspect(client, host, verification)
}

type httpsDebugClient struct {
	net.Conn
	reader *bufio.Reader
}

func (c *httpsDebugClient) Read(p []byte) (int, error) { return c.reader.Read(p) }

// Non-target destinations are never terminated, parsed, rewritten or logged.
// The same public-only dialer serves both paths, without environment proxies.
func (s *httpsDebugSession) tunnel(c net.Conn, host string) {
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	out, err := s.transport.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if err != nil {
		_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\nContent-Length: 0\r\n\r\n")
		return
	}
	defer out.Close()
	stop := context.AfterFunc(s.ctx, func() { _ = out.Close() })
	defer stop()
	if _, err = io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(out, c)
		if half, ok := out.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		} else {
			_ = out.Close()
		}
	}()
	_, _ = io.Copy(c, out)
	_ = c.Close()
	_ = out.Close()
	<-done
}

// One connection per synthetic listener. net/http enforces its normal
// framing, duplicate Host and invalid request/header validation on plaintext.
type httpsDebugSingle struct{ net.Conn }

func (l *httpsDebugSingle) Accept() (net.Conn, error) {
	if l.Conn == nil {
		return nil, io.EOF
	}
	c := l.Conn
	l.Conn = nil
	return c, nil
}
func (*httpsDebugSingle) Close() error   { return nil }
func (*httpsDebugSingle) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func (s *httpsDebugSession) inspect(c net.Conn, host string, verification *httpsDebugCheck) {
	began, epoch := time.Now(), s.currentEpoch()
	peer := tls.Server(c, s.identity.config(host))
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	err := peer.HandshakeContext(ctx)
	cancel()
	if err != nil {
		s.record(epoch, httpsDebugRow{Host: host, Method: "TLS", Reason: "客户端未完成 TLS 握手，请核对本次证书及目标域名"}, began)
		return
	}
	done := make(chan struct{})
	inner := &http.Server{
		Handler:        http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.request(w, r, host, verification) }),
		BaseContext:    func(net.Listener) context.Context { return s.ctx },
		MaxHeaderBytes: 64 << 10, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 90 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 25 * time.Second,
		ErrorLog: log.New(io.Discard, "", 0),
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateClosed {
				close(done)
			}
		},
	}
	_ = inner.Serve(&httpsDebugSingle{Conn: peer})
	<-done
}

func httpsDebugStrip(h http.Header) {
	for _, list := range h.Values("Connection") {
		for _, field := range strings.Split(list, ",") {
			h.Del(strings.TrimSpace(field))
		}
	}
	for _, name := range []string{"Connection", "Proxy-Connection", "Proxy-Authorization", "Proxy-Authenticate", "Proxy-Authentication-Info", "Keep-Alive", "Upgrade", "Transfer-Encoding", "Te", "Trailer"} {
		h.Del(name)
	}
}

func (s *httpsDebugSession) rewrite(kind, host, path string, h http.Header) int {
	hits := 0
	address := "https://" + host + path
	for _, rule := range s.rules {
		if rule.kind != kind || !rule.re.MatchString(address) {
			continue
		}
		// Restricted at parse time to literal values and two test namespaces.
		// Never provide request headers or bodies to scripts, panels or logs.
		switch rule.action {
		case "header-set":
			h.Set(rule.key, rule.value)
		case "header-add":
			h.Add(rule.key, rule.value)
		case "header-del":
			if h.Values(rule.key) == nil {
				continue
			}
			h.Del(rule.key)
		case "header-replace":
			if h.Values(rule.key) == nil {
				continue
			}
			h.Set(rule.key, rule.value)
		default:
			continue
		}
		hits++
	}
	return hits
}

type httpsDebugReadCounter struct {
	io.ReadCloser
	n atomic.Int64
}

func (b *httpsDebugReadCounter) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n.Add(int64(n))
	return n, err
}

func (s *httpsDebugSession) request(w http.ResponseWriter, r *http.Request, host string, verification *httpsDebugCheck) {
	began, epoch := time.Now(), s.currentEpoch()
	row := httpsDebugRow{Host: host, Method: "OTHER"}
	var body *httpsDebugReadCounter
	defer func() {
		if body != nil {
			row.Up = body.n.Load()
		}
		s.record(epoch, row, began)
		if verification != nil {
			select {
			case verification.receipt <- row:
			default:
			}
		}
	}()
	reject := func(code int, reason string) {
		row.Code = code
		row.Reason = reason
		w.Header().Set("Connection", "close")
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, http.StatusText(code), code)
	}
	switch r.Method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		row.Method = r.Method
	default:
		reject(http.StatusMethodNotAllowed, "不支持此请求方式")
		return
	}
	if !(strings.EqualFold(r.Host, host) || strings.EqualFold(r.Host, host+":443")) ||
		r.URL.IsAbs() || r.URL.Host != "" || r.URL.User != nil || r.URL.Opaque != "" ||
		!strings.HasPrefix(r.RequestURI, "/") || strings.HasPrefix(r.RequestURI, "//") ||
		strings.ContainsAny(r.RequestURI, "\\#") || !r.ProtoAtLeast(1, 1) || r.ProtoMajor != 1 {
		reject(http.StatusMisdirectedRequest, "请求的源站或格式与授权范围不符")
		return
	}
	if r.Header.Get("Upgrade") != "" || len(r.Trailer) > 0 {
		reject(http.StatusBadRequest, "不支持升级协议或尾部字段")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 80*time.Second)
	defer cancel()
	if verification != nil {
		stop := context.AfterFunc(verification.ctx, cancel)
		defer stop()
	}
	// No redirects, no retry loop, no forwarding to a host from a header.
	out := r.Clone(ctx)
	out.RequestURI = ""
	out.Host = host
	out.URL.Scheme = "https"
	out.URL.Host = host
	out.TLS = nil
	out.RemoteAddr = ""
	out.Trailer = nil
	out.TransferEncoding = nil
	out.Close = true
	httpsDebugStrip(out.Header)
	if _, ok := out.Header["User-Agent"]; !ok {
		out.Header["User-Agent"] = []string{""}
	}
	path := out.URL.EscapedPath()
	row.Hits += s.rewrite("http-request", host, path, out.Header)
	if r.Body != nil && r.Body != http.NoBody {
		body = &httpsDebugReadCounter{ReadCloser: r.Body}
		out.Body = body
	}
	res, err := s.transport.RoundTrip(out)
	if err != nil {
		reason := "上游连接或响应失败"
		var verify *tls.CertificateVerificationError
		switch {
		case errors.As(err, &verify):
			reason = "上游 TLS 证书验证失败"
		case errors.Is(err, context.DeadlineExceeded):
			reason = "上游超时"
		case errors.Is(err, errUnsafe), errors.Is(err, errFakeDNS):
			reason = "目标未解析到可用的公网地址"
		}
		reject(http.StatusBadGateway, reason)
		return
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 599 || res.Header.Get("Upgrade") != "" {
		reject(http.StatusBadGateway, "上游返回不支持的状态或协议")
		return
	}
	httpsDebugStrip(res.Header)
	row.Hits += s.rewrite("http-response", host, path, res.Header)
	for k, values := range res.Header {
		w.Header()[k] = values
	}
	row.Code = res.StatusCode
	w.WriteHeader(res.StatusCode)
	if row.Down, err = io.Copy(w, res.Body); err != nil {
		row.Reason = "响应未传输完整"
		panic(http.ErrAbortHandler)
	}
}

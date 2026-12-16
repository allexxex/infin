package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// Remote rule sets are fetched by the same public-only dialer as subscriptions.
// Only the ephemeral, unguessable local URL is passed to sing-box.
func (p *pool) ruleMirror(cfg map[string]any) error {
	sets := arr(asMap(cfg["route"])["rule_set"])
	if len(sets) == 0 {
		return nil
	}
	if len(sets) > 96 {
		return errors.New("规则集数量超过 96")
	}
	mux := http.NewServeMux()
	listener, err := localListener(0)
	if err != nil {
		return err
	}
	tr := &http.Transport{DialContext: publicDial, DisableKeepAlives: true, TLSHandshakeTimeout: 6 * time.Second, MaxResponseHeaderBytes: 128 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	client := &http.Client{Timeout: 20 * time.Second, Transport: tr, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	service := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 25 * time.Second}
	context.AfterFunc(p.ctx, func() { service.Close(); listener.Close(); tr.CloseIdleConnections() })
	for _, raw := range sets {
		m := asMap(raw)
		if m["type"] == "inline" {
			continue
		}
		link, _ := m["url"].(string)
		u, err := url.Parse(link)
		if err != nil || len(link) > 8192 || !validSubscription(u) || m["type"] != "remote" || (m["format"] != "source" && m["format"] != "binary") {
			return errors.New("仅支持公网 HTTPS 规则集")
		}
		key := "/" + randomToken()
		m["url"] = "http://" + listener.Addr().String() + key
		m["http_client"] = map[string]any{"version": 1}
		delete(m, "download_detour")
		mux.HandleFunc(key, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.Host != listener.Addr().String() {
				http.NotFound(w, r)
				return
			}
			req, err := http.NewRequestWithContext(r.Context(), "GET", link, nil)
			if err != nil {
				w.WriteHeader(400)
				return
			}
			if x := r.Header.Get("If-None-Match"); x != "" {
				req.Header.Set("If-None-Match", x)
			}
			res, err := client.Do(req)
			if err != nil {
				w.WriteHeader(502)
				return
			}
			defer res.Body.Close()
			if res.StatusCode == 304 {
				w.WriteHeader(304)
				return
			}
			if res.StatusCode != 200 || res.ContentLength > 16<<20 {
				w.WriteHeader(502)
				return
			}
			body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20+1))
			if err != nil || len(body) == 0 || len(body) > 16<<20 {
				w.WriteHeader(502)
				return
			}
			if etag := res.Header.Get("ETag"); etag != "" {
				w.Header().Set("ETag", etag)
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(body)
		})
	}
	go service.Serve(listener)
	return nil
}
func (p *pool) bandwidth(ctx context.Context, name string) (result, error) {
	if p.users[name] == "" {
		return nil, badPlan
	}
	tr := &http.Transport{
		DisableCompression: true, DisableKeepAlives: true, TLSHandshakeTimeout: 7 * time.Second, MaxResponseHeaderBytes: 64 << 10,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			d, err := encodeDest(addr)
			if err != nil {
				return nil, err
			}
			c, _, err := p.dial(ctx, name, 1, d)
			return c, err
		},
	}
	defer tr.CloseIdleConnections()
	client := http.Client{Timeout: 23 * time.Second, Transport: tr, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quit := context.AfterFunc(p.ctx, cancel)
	defer quit()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://speed.cloudflare.com/__down?bytes=4194304", nil)
	req.Header.Set("Cache-Control", "no-store")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("测速站不可用")
	}
	return streamRate(resp.Body, start)
}
func streamRate(r io.Reader, start time.Time) (result, error) {
	first := time.Since(start).Milliseconds()
	size, err := io.Copy(io.Discard, io.LimitReader(r, 4194304))
	elapsed := time.Since(start)
	if err != nil || size != 4194304 || elapsed <= 0 {
		return nil, errors.New("下载未完成")
	}
	return result{"ok": true, "bytes": size, "first": first, "ms": elapsed.Milliseconds(), "bps": int64(float64(size) / elapsed.Seconds())}, nil
}

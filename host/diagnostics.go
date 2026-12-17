package main

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// Remote rule sets are fetched by the same public-only dialer as subscriptions.
// Only the ephemeral, unguessable local URL is passed to sing-box.
func (p *pool) ruleMirror(cfg map[string]any, store *ruleStore) error {
	sets := arr(asMap(cfg["route"])["rule_set"])
	if len(sets) == 0 {
		return nil
	}
	if len(sets) > 96 {
		return errors.New("规则集数量超过 96")
	}
	mux := http.NewServeMux()
	listener, err := planListener(cfg)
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
		if store == nil || store.core == "" {
			return errors.New("远程规则集缺少本机校验内核")
		}
		tag, _ := m["tag"].(string)
		format, _ := m["format"].(string)
		key := "/" + randomToken()
		m["url"] = "http://" + listener.Addr().String() + key
		m["http_client"] = map[string]any{"version": 1}
		delete(m, "download_detour")
		mux.HandleFunc(key, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.Host != listener.Addr().String() {
				http.NotFound(w, r)
				return
			}
			snap, err := store.refresh(r.Context(), client, link, format, tag)
			if err != nil {
				w.WriteHeader(502)
				return
			}
			etag := "\"" + snap.Status.SHA256 + "\""
			w.Header().Set("ETag", etag)
			w.Header().Set("Cache-Control", "no-store")
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(304)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(snap.Body)
		})
	}
	go service.Serve(listener)
	return nil
}

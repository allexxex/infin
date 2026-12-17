//go:build !infin_router

// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"
)

// A receipt identifies this exact manual HEAD even if other authorized
// clients are making simultaneous requests to the same origin. Its random
// ID exists only on the loopback CONNECT exchange, never at the destination.
type httpsDebugCheck struct {
	id, host string
	ctx      context.Context
	receipt  chan httpsDebugRow
}

func (ctl *httpsDebugController) verify(ctx context.Context, cmd httpsDebugCommand) (result, error) {
	host, ok := httpsDebugDomain(cmd.Target)
	if !ok {
		return nil, errHTTPSDebugDomain
	}
	ctl.mu.Lock()
	s := ctl.active
	if s == nil || cmd.Session != s.id || s.ctx.Err() != nil {
		ctl.mu.Unlock()
		return nil, errHTTPSDebugGone
	}
	if _, ok = s.identity.certificates[host]; !ok {
		ctl.mu.Unlock()
		return nil, errors.New("仅能验证已授权列表中的确切域名")
	}
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	abort := context.AfterFunc(s.ctx, cancel)
	defer abort()
	s.mu.Lock()
	if s.check != nil {
		s.mu.Unlock()
		ctl.mu.Unlock()
		return nil, errors.New("上次验证尚未结束")
	}
	v := &httpsDebugCheck{id: randomToken(), host: host, ctx: checkCtx, receipt: make(chan httpsDebugRow, 1)}
	s.check = v
	s.mu.Unlock()
	ctl.eventLocked("已请求单次 HEAD 验证")
	ctl.mu.Unlock()

	status, reason := s.verifyOnce(v)

	ctl.mu.Lock()
	defer ctl.mu.Unlock()
	s.mu.Lock()
	s.check = nil
	s.mu.Unlock()
	if ctl.active != s || s.ctx.Err() != nil {
		return nil, errHTTPSDebugGone
	}
	out := ctl.viewLocked()
	out["verification"] = result{"ok": reason == "", "code": status, "target": host, "reason": reason}
	return out, nil
}

func (s *httpsDebugSession) verifyOnce(v *httpsDebugCheck) (int, string) {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(s.identity.publicPEM)) {
		return 0, "本次调试证书不可用"
	}
	addr := s.listener.Addr().String()
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
		ServerName: v.host,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.VerifiedChains) == 0 {
				return errHTTPSDebugGone
			}
			fp := sha256.Sum256(state.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if "sha256//"+base64.StdEncoding.EncodeToString(fp[:]) != s.identity.pins[v.host] {
				return errHTTPSDebugGone
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: addr}),
		ProxyConnectHeader: http.Header{
			"Proxy-Authorization": {s.authorization},
			"X-Infin-Local-Check": {v.id},
		},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != addr || network != "tcp" || s.ctx.Err() != nil || v.ctx.Err() != nil {
				return nil, errHTTPSDebugGone
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
		TLSClientConfig: cfg, DisableKeepAlives: true, DisableCompression: true,
		MaxResponseHeaderBytes: 64 << 10,
	}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(v.ctx, http.MethodHead, "https://"+v.host+"/", nil)
	if err != nil {
		return 0, "测试请求不可用"
	}
	req.Header.Set("User-Agent", "infin-local-check")
	// RoundTrip has no redirect policy, cookie jar, retries on reused sockets
	// or implicit credentials taken from the caller.
	res, err := tr.RoundTrip(req)
	if err != nil {
		if v.ctx.Err() != nil {
			return 0, "验证超时或已取消"
		}
		return 0, "本机调试代理或证书校验失败"
	}
	res.Body.Close()
	select {
	case row := <-v.receipt:
		if row.Code != res.StatusCode || row.Host != v.host || row.Method != http.MethodHead {
			return 0, "未取得本次验证结果"
		}
		return row.Code, row.Reason
	case <-v.ctx.Done():
		return 0, "验证超时或已取消"
	}
}

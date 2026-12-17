//go:build !infin_router

// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The HTTPS debugger has a separate authority, operating lifetime and rule
// allowlist. Importing or applying a profile must never open this listener.
type httpsDebugController struct {
	mu     sync.Mutex
	active *httpsDebugSession
	events []httpsDebugEvent
	last   httpsDebugStats
}

type httpsDebugEvent struct {
	At    int64  `json:"at"`
	Event string `json:"event"`
}

type httpsDebugCommand struct {
	Action  string   `json:"action"`
	Session string   `json:"session"`
	Targets []string `json:"targets"`
	Target  string   `json:"target"`
	Minutes int      `json:"minutes"`
	Confirm bool     `json:"confirm"`
	Module  string   `json:"module"`
}

type httpsDebugStats struct {
	Requests    int64 `json:"requests"`
	Failed      int64 `json:"failed"`
	Up          int64 `json:"up"`
	Down        int64 `json:"down"`
	Hits        int64 `json:"hits"`
	Connections int64 `json:"connections"`
	Open        int64 `json:"open"`
}

type httpsDebugRow struct {
	ID       int64  `json:"id"`
	At       int64  `json:"at"`
	Host     string `json:"host"`
	Method   string `json:"method"`
	Code     int    `json:"code"`
	Duration int64  `json:"duration"`
	Up       int64  `json:"up"`
	Down     int64  `json:"down"`
	Hits     int    `json:"hits"`
	Failed   bool   `json:"failed"`
	Reason   string `json:"reason,omitempty"`
}

type httpsDebugSession struct {
	ctx                         context.Context
	cancel                      context.CancelFunc
	id, password, authorization string
	listener                    net.Listener
	server                      *http.Server
	identity                    *httpsDebugIdentity
	targets                     []string
	rules                       []labRule
	expires                     time.Time
	timer                       *time.Timer
	transport                   *http.Transport
	slots                       chan struct{}
	mu                          sync.Mutex
	stats                       httpsDebugStats
	check                       *httpsDebugCheck
	rows                        []httpsDebugRow
	epoch                       uint64
	conns                       map[net.Conn]bool
	handlers                    sync.WaitGroup
}

var errHTTPSDebugGone = errors.New("HTTPS 调试会话已过期或已结束")
var errHTTPSDebugRules = errors.New("仅支持 [Header Rewrite] 中最多 16 条 X-Debug- 或 X-Lab- 头部增删替换规则")

func parseHTTPSDebugRules(raw string) ([]labRule, error) {
	if len(raw) > 16<<10 {
		return nil, errHTTPSDebugRules
	}
	var plan labPlan
	section := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.EqualFold(line, "[Header Rewrite]") {
			section = true
			continue
		}
		if !section || len(plan.rules) >= 16 || plan.parseRewrite("header rewrite", line, "") != nil {
			return nil, errHTTPSDebugRules
		}
		r := plan.rules[len(plan.rules)-1]
		name := strings.TrimPrefix(strings.TrimPrefix(r.key, "X-Debug-"), "X-Lab-")
		if name == r.key || name == "" || r.action == "header-replace-regex" || !validLabHeader(r.key, r.value) {
			return nil, errHTTPSDebugRules
		}
	}
	return plan.rules, nil
}

func openHTTPSDebug(cmd httpsDebugCommand) (*httpsDebugSession, error) {
	if !cmd.Confirm {
		return nil, errors.New("请先确认仅调试您拥有或已获授权的客户端和服务")
	}
	if cmd.Minutes < 1 || cmd.Minutes > 60 {
		return nil, errors.New("请选择 1–60 分钟的调试时长")
	}
	if len(cmd.Targets) == 0 || len(cmd.Targets) > 8 {
		return nil, errHTTPSDebugDomain
	}
	targets := make([]string, 0, len(cmd.Targets))
	seen := make(map[string]bool)
	for _, raw := range cmd.Targets {
		host, ok := httpsDebugDomain(strings.TrimSpace(raw))
		if !ok || seen[host] {
			return nil, errHTTPSDebugDomain
		}
		seen[host] = true
		targets = append(targets, host)
	}
	rules, err := parseHTTPSDebugRules(cmd.Module)
	if err != nil {
		return nil, err
	}
	expires := time.Now().Add(time.Duration(cmd.Minutes) * time.Minute)
	identity, err := newHTTPSDebugIdentity(targets, expires)
	if err != nil {
		return nil, errors.New("无法创建临时调试证书")
	}
	l, err := localListener(0)
	if err != nil {
		return nil, errors.New("无法打开本机 HTTPS 调试端口")
	}
	ctx, cancel := context.WithDeadline(context.Background(), expires)
	pass := randomToken()
	s := &httpsDebugSession{
		id: randomToken()[:24], password: pass, authorization: "Basic " + base64.StdEncoding.EncodeToString([]byte("infin:"+pass)),
		listener: l, ctx: ctx, cancel: cancel, expires: expires, identity: identity, targets: targets, rules: rules,
		slots: make(chan struct{}, 12), conns: make(map[net.Conn]bool),
		transport: &http.Transport{
			DialContext:         publicDial,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 20 * time.Second,
			MaxResponseHeaderBytes: 64 << 10, DisableCompression: true, DisableKeepAlives: true,
		},
	}
	s.server = &http.Server{
		Handler: s, BaseContext: func(net.Listener) context.Context { return ctx },
		MaxHeaderBytes: 16 << 10, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 10 * time.Second,
		// Never write errors containing packet fragments, addresses or headers to logs.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	return s, nil
}

func (s *httpsDebugSession) record(epoch uint64, row httpsDebugRow, began time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if epoch != s.epoch || s.ctx.Err() != nil {
		return
	}
	row.At = began.UnixMilli()
	row.Duration = time.Since(began).Milliseconds()
	row.Failed = row.Reason != ""
	s.stats.Requests++
	if row.Failed {
		s.stats.Failed++
	}
	s.stats.Up += row.Up
	s.stats.Down += row.Down
	s.stats.Hits += int64(row.Hits)
	row.ID = s.stats.Requests
	s.rows = append([]httpsDebugRow{row}, s.rows...)
	if len(s.rows) > 128 {
		s.rows = s.rows[:128]
	}
}
func (s *httpsDebugSession) currentEpoch() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.epoch
}
func (s *httpsDebugSession) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.epoch++
	s.rows = nil
	s.stats = httpsDebugStats{Open: s.stats.Open, Connections: s.stats.Open}
}

func (ctl *httpsDebugController) running() bool {
	ctl.mu.Lock()
	defer ctl.mu.Unlock()
	return ctl.active != nil && ctl.active.ctx.Err() == nil
}

func (ctl *httpsDebugController) eventLocked(name string) {
	ctl.events = append(ctl.events, httpsDebugEvent{At: time.Now().UnixMilli(), Event: name})
	if len(ctl.events) > 24 {
		ctl.events = ctl.events[len(ctl.events)-24:]
	}
}
func (ctl *httpsDebugController) stop() {
	ctl.mu.Lock()
	defer ctl.mu.Unlock()
	ctl.closeLocked("已停止调试")
}

// Close() on http.Server ignores hijacked CONNECT connections, so these are
// registered until their TLS session / non-target relay has completely exited.
func (ctl *httpsDebugController) closeLocked(event string) {
	s := ctl.active
	if s == nil {
		return
	}
	ctl.active = nil
	s.cancel()
	if s.timer != nil {
		s.timer.Stop()
	}
	s.listener.Close()
	s.server.Close()
	s.mu.Lock()
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
	s.handlers.Wait()
	s.transport.CloseIdleConnections()
	s.mu.Lock()
	ctl.last = s.stats
	s.rows = nil
	s.mu.Unlock()
	ctl.eventLocked(event)
}

func (ctl *httpsDebugController) launchLocked(s *httpsDebugSession) {
	ctl.active = s
	ctl.last = httpsDebugStats{}
	ctl.eventLocked("已授权并开启限时调试")
	stop := func(event string) {
		ctl.mu.Lock()
		defer ctl.mu.Unlock()
		if ctl.active == s {
			ctl.closeLocked(event)
		}
	}
	s.timer = time.AfterFunc(time.Until(s.expires), func() { stop("调试时限已到，已自动停止") })
	go func() {
		err := s.server.Serve(s.listener)
		if err != nil && s.ctx.Err() == nil {
			stop("调试监听异常，已停止")
		}
	}()
}
func (ctl *httpsDebugController) viewLocked() result {
	out := result{"ok": true, "active": ctl.active != nil, "events": append([]httpsDebugEvent{}, ctl.events...), "stats": ctl.last, "rows": []httpsDebugRow{}}
	if s := ctl.active; s != nil {
		out["session"] = s.id
		out["address"] = s.listener.Addr().String()
		out["targets"] = append([]string{}, s.targets...)
		out["fingerprint"] = s.identity.fingerprint
		out["expires"] = s.expires.UnixMilli()
		out["rules"] = len(s.rules)
		s.mu.Lock()
		out["stats"] = s.stats
		out["rows"] = append([]httpsDebugRow{}, s.rows...)
		s.mu.Unlock()
	}
	return out
}
func (ctl *httpsDebugController) handle(ctx context.Context, cmd httpsDebugCommand) (result, error) {
	if cmd.Action == "verify" {
		return ctl.verify(ctx, cmd)
	}
	ctl.mu.Lock()
	defer ctl.mu.Unlock()
	if s := ctl.active; s != nil && s.ctx.Err() != nil {
		ctl.closeLocked("调试时限已到，已自动停止")
	}
	switch cmd.Action {
	case "status":
		return ctl.viewLocked(), nil
	case "start":
		if ctl.active != nil {
			return nil, errors.New("请先停止已有 HTTPS 调试会话")
		}
		s, err := openHTTPSDebug(cmd)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			s.cancel()
			s.listener.Close()
			return nil, errHTTPSDebugGone
		}
		ctl.launchLocked(s)
		return ctl.viewLocked(), nil
	case "clear":
		if ctl.active == nil && cmd.Session == "" {
			ctl.events = nil
			ctl.last = httpsDebugStats{}
			return ctl.viewLocked(), nil
		}
	}
	s := ctl.active
	if s == nil || cmd.Session != s.id {
		return nil, errHTTPSDebugGone
	}
	switch cmd.Action {
	case "credentials":
		ctl.eventLocked("已读取本次连接信息与临时公钥证书")
		return result{"ok": true, "address": s.listener.Addr().String(), "session": s.id, "expires": s.expires.UnixMilli(),
			"username": "infin", "password": s.password, "certificate": s.identity.publicPEM, "fingerprint": s.identity.fingerprint, "pins": s.identity.pins}, nil
	case "stop":
		ctl.closeLocked("已停止调试")
	case "clear":
		s.clear()
		ctl.eventLocked("已清除调试记录")
	default:
		return nil, errors.New("未知 HTTPS 调试操作")
	}
	return ctl.viewLocked(), nil
}

func (s *server) serveHTTPSDebug(w http.ResponseWriter, r *http.Request) {
	cmd := httpsDebugCommand{Action: "status"}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
		if !decode(w, r, &cmd) {
			return
		}
	}
	out, err := s.httpsDebug.handle(r.Context(), cmd)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	reply(w, http.StatusOK, out)
}

//go:build !infin_router

package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type labController struct {
	mu     sync.Mutex
	active *labSession
}
type labSession struct {
	ctx                context.Context
	cancel             context.CancelFunc
	plan               *labPlan
	slots              chan struct{}
	address, token, id string
	server             *http.Server
	client             *http.Client
	mu, js             sync.Mutex
	epoch              uint64
	paused             map[string]*labStep
	sequence           int64
	rows               []labRecord
	notices            []string
	store              map[string]string
	panels             []labPanel
	events             chan string
	done               chan struct{}
}
type labCmd struct {
	Action           string
	Session          string
	Spec             labSpec
	Request          labInput
	Ticket           string
	Edit             *labChanges
	Name             string
	Confirm          bool
	ScriptsConfirmed bool
}

func (s *labSession) record(row *labRecord, epoch uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || epoch != s.epoch {
		return
	}
	s.sequence++
	row.ID = s.sequence
	s.rows = append([]labRecord{*row}, s.rows...)
	if len(s.rows) > 128 {
		s.rows = s.rows[:128]
	}
	select {
	case s.events <- "request-finished":
	default:
	}
}
func (s *labSession) notify(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notices = append([]string{message}, s.notices...)
	if len(s.notices) > 10 {
		s.notices = s.notices[:10]
	}
}
func (s *labSession) script(ctx context.Context, h labHook, vars map[string]any) (json.RawMessage, error) {
	s.js.Lock()
	defer s.js.Unlock()
	if ctx.Err() != nil || s.ctx.Err() != nil {
		return nil, errLabStopped
	}
	s.mu.Lock()
	total := s.sequence
	s.mu.Unlock()
	vars["script"] = result{"name": h.name, "type": h.kind}
	vars["environment"] = result{"app-name": "infin", "session-count": total}
	vars["argument"] = h.argument
	data, e := runLabScript(ctx, scriptInput{Code: h.code, Values: vars, Store: s.store})
	if e != nil {
		return nil, e
	}
	s.store = data.Store
	for _, notice := range data.Notices {
		s.notify(notice)
	}
	return data.Done, nil
}
func labDue(parts []string, now time.Time) bool {
	if len(parts) != 5 {
		return false
	}
	values := []int{now.Minute(), now.Hour(), now.Day(), int(now.Month()), int(now.Weekday())}
	for i, v := range parts {
		if v == "*" {
			continue
		}
		n, e := strconv.Atoi(strings.TrimPrefix(v, "*/"))
		if e != nil {
			return false
		}
		if strings.HasPrefix(v, "*/") {
			if n == 0 || values[i]%n != 0 {
				return false
			}
		} else if n != values[i] {
			return false
		}
	}
	return true
}
func (s *labSession) runHook(h labHook, reason string) error {
	data, err := s.script(s.ctx, h, map[string]any{"event": result{"name": reason}})
	if err != nil {
		return err
	}
	var panel labPanel
	if json.Unmarshal(data, &panel) != nil || len(panel.Title) > 200 || len(panel.Content) > 2048 {
		return errLabScript
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for j, p := range s.panels {
		if p.Script == h.name {
			s.panels[j].Title = panel.Title
			s.panels[j].Content = panel.Content
			switch panel.Style {
			case "info", "alert", "error", "good":
				s.panels[j].Style = panel.Style
			}
		}
	}
	return nil
}
func (s *labSession) watch() {
	defer close(s.done)
	if len(s.plan.scripts) == 0 {
		<-s.ctx.Done()
		return
	}
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	previous := ""
	var minute int64
	periods := map[string]time.Time{}
	nextNetwork := time.Time{}
	event := "lab-started"
	for {
		now := time.Now()
		if now.After(nextNetwork) {
			for _, h := range s.plan.scripts {
				if h.event == "network-changed" {
					current := observeNetwork().Key
					if previous != "" && previous != current {
						select {
						case s.events <- "network-changed":
						default:
						}
					}
					previous = current
					break
				}
			}
			nextNetwork = now.Add(5 * time.Second)
		}
		due := map[string]bool{}
		for _, p := range s.plan.panels {
			if p.Script != "" && (event == "lab-started" || p.Period > 0 && now.After(periods[p.ID])) {
				due[p.Script] = true
				periods[p.ID] = now.Add(time.Duration(p.Period) * time.Second)
			}
		}
		for _, h := range s.plan.scripts {
			if s.ctx.Err() != nil {
				return
			}
			run := due[h.name] || h.kind == "event" && event == h.event || h.kind == "cron" && minute != now.Unix()/60 && labDue(h.schedule, now)
			if run {
				if err := s.runHook(h, event); err != nil && s.ctx.Err() == nil {
					s.notify("脚本「" + h.name + "」执行失败")
				}
			}
		}
		minute = now.Unix() / 60
		select {
		case <-s.ctx.Done():
			return
		case event = <-s.events:
		case <-timer.C:
			event = "tick"
		}
	}
}
func (s *labSession) view() result {
	if s == nil {
		return result{"ok": true, "active": false}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	actions := []string{}
	for _, h := range s.plan.scripts {
		if h.kind == "generic" || h.kind == "panel" {
			actions = append(actions, h.name)
		}
	}
	return result{"ok": true, "active": true, "session": s.id, "origin": s.plan.origin, "address": s.address,
		"total": s.sequence, "rows": append([]labRecord{}, s.rows...), "panels": append([]labPanel{}, s.panels...), "actions": actions, "notices": append([]string{}, s.notices...)}
}
func (s *labSession) close() {
	if s == nil {
		return
	}
	s.cancel()
	if s.server != nil {
		s.server.Close()
	}
	s.client.CloseIdleConnections()
	<-s.done
	s.js.Lock()
	s.store = nil
	s.js.Unlock()
	s.mu.Lock()
	s.resetStepsLocked()
	s.rows = nil
	s.panels = nil
	s.notices = nil
	s.mu.Unlock()
}
func (ctl *labController) stop() {
	ctl.mu.Lock()
	defer ctl.mu.Unlock()
	ctl.active.close()
	ctl.active = nil
}

func newLab(plan *labPlan, listen bool) (*labSession, error) {
	ctx, cancel := context.WithCancel(context.Background())
	dial := publicDial
	if strings.HasPrefix(plan.origin, "http://") {
		// Exact origin has already been checked to be a loopback literal.
		dial = (&net.Dialer{Timeout: 3 * time.Second}).DialContext
	}
	tr := &http.Transport{DialContext: dial, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, MaxResponseHeaderBytes: 32 << 10, DisableCompression: true, DisableKeepAlives: true, MaxConnsPerHost: 3}
	s := &labSession{ctx: ctx, cancel: cancel, plan: plan, token: randomToken(), id: randomToken()[:18], slots: make(chan struct{}, 3), done: make(chan struct{}), events: make(chan string, 1),
		client: &http.Client{Timeout: 10 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		panels: append([]labPanel{}, plan.panels...)}
	if listen {
		l, e := localListener(0)
		if e != nil {
			cancel()
			return nil, errors.New("无法打开回环调试端口")
		}
		s.address = l.Addr().String()
		s.server = &http.Server{Handler: s, BaseContext: func(net.Listener) context.Context { return s.ctx }, MaxHeaderBytes: 16 << 10, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 7 * time.Second, WriteTimeout: 18 * time.Second, IdleTimeout: 4 * time.Second}
		go s.server.Serve(l)
	}
	go s.watch()
	return s, nil
}
func (ctl *labController) handle(ctx context.Context, cmd labCmd, host string, core *console) (result, error) {
	ctl.mu.Lock()
	s := ctl.active
	if cmd.Action == "stop" {
		if s != nil && cmd.Session != s.id {
			ctl.mu.Unlock()
			return nil, errLabStopped
		}
		ctl.active = nil
		ctl.mu.Unlock()
		s.close()
		return result{"ok": true, "active": false}, nil
	}
	ctl.mu.Unlock()
	switch cmd.Action {
	case "status":
		return s.view(), nil
	case "check", "start":
		spec := cmd.Spec
		origin, e := normalizedOrigin(spec.Origin, host, core.current())
		if e != nil {
			return nil, e
		}
		spec.Origin = origin
		plan, e := parseLab(ctx, spec)
		if e != nil {
			return nil, e
		}
		if cmd.Action == "check" {
			return result{"ok": true, "origin": plan.origin, "modules": len(plan.sources), "rules": len(plan.rules), "scripts": len(plan.scripts), "panels": len(plan.panels)}, nil
		}
		if !cmd.Confirm || len(plan.scripts) > 0 && !cmd.ScriptsConfirmed {
			return nil, errors.New("请确认调试范围及本地脚本授权")
		}
		ctl.mu.Lock()
		defer ctl.mu.Unlock()
		if ctl.active != nil {
			return nil, errors.New("已有调试会话，请先停止")
		}
		if ctx.Err() != nil {
			return nil, errLabStopped
		}
		opened, e := newLab(plan, spec.Listen)
		if e != nil {
			return nil, e
		}
		ctl.active = opened
		reply := opened.view()
		if spec.Listen {
			reply["token"] = opened.token
		}
		return reply, nil
	}
	if s == nil || s.id != cmd.Session || s.ctx.Err() != nil {
		return nil, errLabStopped
	}
	switch cmd.Action {
	case "clear":
		s.js.Lock()
		s.store = nil
		s.mu.Lock()
		s.resetStepsLocked()
		s.rows = nil
		s.sequence = 0
		s.notices = nil
		s.panels = append([]labPanel{}, s.plan.panels...)
		s.mu.Unlock()
		s.js.Unlock()
	case "run":
		for _, h := range s.plan.scripts {
			if h.name == cmd.Name && (h.kind == "generic" || h.kind == "panel") {
				if e := s.runHook(h, "manual"); e != nil {
					return nil, e
				}
				return s.view(), nil
			}
		}
		return nil, errLabScript
	case "send", "inspect", "resume", "discard":
		return s.manual(ctx, cmd)
	default:
		return nil, errors.New("未知调试操作")
	}
	return s.view(), nil
}
func (s *server) serveLab(w http.ResponseWriter, r *http.Request) {
	req := labCmd{Action: "status"}
	if r.Method == "POST" && !decode(w, r, &req) {
		return
	}
	replyData, e := s.lab.handle(r.Context(), req, s.host, s.core)
	if e != nil {
		fail(w, 422, e.Error())
		return
	}
	reply(w, 200, replyData)
}

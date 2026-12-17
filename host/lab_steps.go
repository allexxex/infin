//go:build !infin_router

package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Breakpoints exist only on requests sent from the manual composer. They
// don't suspend listeners or record application traffic. No user agent, URL,
// body or header is copied to a status response, history, log or export.
type labStep struct {
	req, resp labFrame
	phase     string
	record    labRecord
	epoch     uint64
	spent     time.Duration
	until     time.Time
	timer     *time.Timer
}

const labStepLifetime = 2 * time.Minute
const labEditable = 64 << 10

var errLabResume = errors.New("此断点已结束、超时或清空，请重新准备测试")
var errLabSteps = errors.New("已有 4 个断点在等待，先继续或丢弃一个")

func (s *labSession) begin(in labInput) (*labStep, error) {
	if !labMethod(s.plan.origin, in.Method) || len(in.Body) > labBodyMax || len(in.Headers) > 48 || !strings.HasPrefix(in.Path, "/") {
		return nil, errLabData
	}
	if strings.HasPrefix(s.plan.origin, "https:") && len(in.Body) != 0 {
		return nil, errLabData
	}
	address, e := sameLabURL(s.plan.origin, in.Path)
	if e != nil {
		return nil, e
	}
	req := labFrame{method: in.Method, address: address, headers: make(http.Header), body: []byte(in.Body)}
	for k, v := range in.Headers {
		if !validLabHeader(k, v) || len(req.headers.Values(k)) != 0 {
			return nil, errLabData
		}
		req.headers.Set(k, v)
	}
	route, _, _ := strings.Cut(in.Path, "?")
	now := time.Now()
	label := ruleDigest([]byte(s.token + "|" + route))[:12]
	record := labRecord{At: now.UnixMilli(), Method: in.Method, Route: label, Up: len(req.body), Hits: []string{}}
	s.mu.Lock()
	generation := s.epoch
	s.mu.Unlock()
	return &labStep{epoch: generation, req: req, resp: labFrame{headers: make(http.Header), method: req.method, address: req.address}, record: record}, nil
}

func (s *labSession) exchange(ctx context.Context, in labInput) (labFrame, labRecord, error) {
	x, err := s.begin(in)
	if err != nil {
		return labFrame{}, labRecord{}, err
	}
	err = s.advance(ctx, x, false)
	return x.resp, x.record, err
}

func (s *labSession) advance(outer context.Context, x *labStep, pause bool) (err error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return errors.New("调试服务繁忙，请稍后重试")
	}
	if s.ctx.Err() != nil || outer.Err() != nil {
		return errLabStopped
	}
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	stop := context.AfterFunc(outer, cancel)
	defer stop()
	start := time.Now()
	req, resp, record := &x.req, &x.resp, &x.record
	defer func() {
		x.spent += time.Since(start)
		if err == nil && x.phase != "done" {
			return
		}
		record.Duration = x.spent.Microseconds()
		record.Failed = err != nil
		record.Code = resp.status
		record.Down = len(resp.body)
		if err != nil {
			record.Code = 502
			record.Down = 0
		}
		if ctx.Err() == nil {
			s.record(record, x.epoch)
		}
	}()
	if x.phase == "" {
		if err = s.prepareLabRequest(ctx, req, resp, record); err != nil {
			return err
		}
		if pause && resp.status == 0 {
			x.phase = "request"
			return nil
		}
	}
	if resp.status == 0 {
		resp.method = req.method
		resp.address = req.address
		record.Method = req.method
		record.Up = len(req.body)
		if ctx.Err() != nil || outer.Err() != nil {
			return errLabStopped
		}
		if err = s.upstream(ctx, req, resp, record); err != nil {
			return err
		}
	}
	if pause && x.phase != "response" {
		x.phase = "response"
		return nil
	}
	if err = s.processPhase(ctx, req, resp, record); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return errLabStopped
	}
	if req.method == "HEAD" || resp.status == 204 || resp.status == 304 {
		resp.body = nil
	}
	x.phase = "done"
	return nil
}

func (s *labSession) resetStepsLocked() {
	s.epoch++
	for _, x := range s.paused {
		x.timer.Stop()
	}
	s.paused = nil
}

// The resume capability is sent only to its caller. Invalid edits keep the
// same pause available. Valid edits consume the handle before any network I/O.
func (s *labSession) takeStep(id string, changes *labChanges, discard bool) (*labStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.paused[id]
	if x == nil || x.epoch != s.epoch || !time.Now().Before(x.until) || s.ctx.Err() != nil {
		return nil, errLabResume
	}
	if !discard && changes != nil {
		f := x.req
		if x.phase == "response" {
			f = x.resp
		}
		if changes.Body != nil && (len(*changes.Body) > labEditable || len(f.body) > labEditable || !utf8.Valid(f.body)) {
			return nil, errLabData
		}
		if err := s.transform(&f, *changes); err != nil {
			return nil, err
		}
		if x.phase == "request" {
			if strings.HasPrefix(s.plan.origin, "https:") && len(f.body) != 0 {
				return nil, errLabData
			}
			x.req = f
		} else {
			x.resp = f
		}
	}
	x.timer.Stop()
	delete(s.paused, id)
	return x, nil
}

func (s *labSession) pauseView(x *labStep) (result, error) {
	id := randomToken()
	frame := &x.req
	if x.phase == "response" {
		frame = &x.resp
	}
	uri, err := url.Parse(frame.address)
	if err != nil {
		return nil, errLabData
	}
	headers := map[string]string{}
	for k := range frame.headers {
		v := frame.headers.Get(k)
		if validLabHeader(k, v) {
			headers[k] = v
		}
	}
	x.until = time.Now().Add(labStepLifetime)
	info := result{"id": id, "phase": x.phase, "expires": x.until.UnixMilli(), "method": frame.method, "path": uri.RequestURI(), "status": frame.status, "headers": headers, "bytes": len(frame.body), "hits": x.record.Hits, "local": x.record.Local}
	if len(frame.body) <= labEditable && utf8.Valid(frame.body) {
		info["body"] = string(frame.body)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || s.epoch != x.epoch {
		return nil, errLabStopped
	}
	if len(s.paused) >= 4 {
		return nil, errLabSteps
	}
	if s.paused == nil {
		s.paused = make(map[string]*labStep)
	}
	s.paused[id] = x
	x.timer = time.AfterFunc(labStepLifetime, func() { s.mu.Lock(); delete(s.paused, id); s.mu.Unlock() })
	return result{"ok": true, "active": true, "step": info}, nil
}

func (s *labSession) manual(ctx context.Context, cmd labCmd) (result, error) {
	var x *labStep
	var err error
	switch cmd.Action {
	case "send", "inspect":
		x, err = s.begin(cmd.Request)
	case "discard", "resume":
		x, err = s.takeStep(cmd.Ticket, cmd.Edit, cmd.Action == "discard")
		if err == nil && cmd.Action == "discard" {
			return s.view(), nil
		}
	default:
		return nil, errLabData
	}
	if err != nil {
		return nil, err
	}
	if err = s.advance(ctx, x, cmd.Action != "send"); err != nil {
		return nil, err
	}
	if ctx.Err() != nil || s.ctx.Err() != nil {
		return nil, errLabStopped
	}
	if x.phase != "done" {
		return s.pauseView(x)
	}
	s.mu.Lock()
	stale := s.epoch != x.epoch
	s.mu.Unlock()
	if stale {
		return nil, errLabStopped
	}
	out := s.view()
	reply := x.resp
	text := "（二进制数据）"
	if utf8.Valid(reply.body) {
		text = string(reply.body)
		if len(text) > 8192 {
			text = strings.ToValidUTF8(text[:8192], "") + "…"
		}
	}
	out["response"] = result{"status": reply.status, "headers": reply.headers, "preview": text, "record": x.record.ID}
	return out, nil
}

//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// The editor draft may be incomplete. Only a successfully checked and launched
// runtime is eligible for restoration. They share one atomic commit and revision.
type serverRecord struct {
	Revision uint64          `json:"revision"`
	Model    json.RawMessage `json:"model,omitempty"`
	Runtime  json.RawMessage `json:"runtime,omitempty"`
	Pending  bool            `json:"pending,omitempty"`
}

type serverWorkspace struct {
	dir, token    string
	lock          *os.File
	page          []byte
	write         operationGate
	current       atomic.Pointer[serverRecord]
	restoreFailed atomic.Bool
}

var errServerSave = errors.New("无法写入服务器存档，请检查目录权限和可用空间")
var errServerRead = errors.New("服务器存档或令牌无效，请核对 0600 权限及备份，原文件未覆盖")

func openServerWorkspace(path string) (*serverWorkspace, error) {
	dir, err := filepath.Abs(path)
	if err != nil {
		return nil, errServerRead
	}
	lock, err := lockServerDir(dir)
	if err != nil {
		return nil, err
	}
	ws := &serverWorkspace{dir: dir, lock: lock}
	if err = ws.load(); err != nil {
		lock.Close()
		return nil, err
	}
	return ws, nil
}

func (ws *serverWorkspace) read(name string, limit int64) ([]byte, error) {
	path := filepath.Join(ws.dir, name)
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode().Perm() != 0600 || st.Size() < 1 || st.Size() > limit {
		return nil, errServerRead
	}
	b, err := os.ReadFile(path)
	if err != nil || int64(len(b)) != st.Size() {
		return nil, errServerRead
	}
	return b, nil
}

func (ws *serverWorkspace) load() error {
	if !bytes.Contains(page, []byte("function serverLogin(")) || !bytes.Contains(page, []byte(`<body data-start="auto">`)) {
		return errors.New("请先重新构建内嵌服务器网页")
	}
	ws.page = bytes.Replace(page, []byte(`<body data-start="auto">`), []byte(`<body data-start="auto" data-server>`), 1)
	b, err := ws.read("admin.token", 65)
	if err != nil {
		return err
	}
	if b == nil {
		ws.token = randomToken()
		if err = ws.replace("admin.token", []byte(ws.token+"\n")); err != nil {
			return err
		}
	} else {
		ws.token = strings.TrimSuffix(string(b), "\n")
		if _, err = hex.DecodeString(ws.token); err != nil || len(ws.token) != 64 || strings.ToLower(ws.token) != ws.token {
			return errServerRead
		}
	}
	b, err = ws.read("workspace.json", 24<<20)
	if err != nil {
		return err
	}
	record := serverRecord{Revision: 1}
	if b != nil {
		record = serverRecord{}
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if d.Decode(&record) != nil || d.Decode(new(any)) != io.EOF || record.Revision == 0 || record.Revision >= 1<<53 ||
			len(record.Model) > 0 && !validServerModel(record.Model) {
			return errServerRead
		}
	}
	ws.current.Store(&record)
	return nil
}

func (ws *serverWorkspace) replace(name string, b []byte) error {
	tmp, err := stageConfig(ws.dir, b)
	if err != nil {
		return errServerSave
	}
	if os.Rename(tmp, filepath.Join(ws.dir, name)) != nil {
		os.Remove(tmp)
		return errServerSave
	}
	// The rename has committed even if this filesystem cannot sync directories.
	if ws.lock != nil {
		_ = ws.lock.Sync()
	}
	return nil
}

func (ws *serverWorkspace) commit(next serverRecord) error {
	next.Revision++
	b, err := json.Marshal(next)
	if err != nil || len(b) > 24<<20 {
		return errServerSave
	}
	if err = ws.replace("workspace.json", b); err != nil {
		return err
	}
	ws.current.Store(&next)
	return nil
}

func validServerModel(b []byte) bool {
	var m struct {
		Schema           int
		Profiles, Groups []json.RawMessage
		Policy           *struct{ Tun bool }
		Mode             int
		System           bool
	}
	return len(b) <= 8<<20 && json.Unmarshal(b, &m) == nil && m.Schema == 1 && m.Profiles != nil &&
		m.Groups != nil && m.Policy != nil && m.Mode >= 0 && m.Mode <= 2 && !m.System && !m.Policy.Tun
}

func decodeServerRuntime(b []byte) (configRequest, error) {
	var in configRequest
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || in.Config == nil || in.AllowTun || in.AllowSystemProxy {
		return configRequest{}, errServerRead
	}
	return in, nil
}

func (ws *serverWorkspace) resume(ctx context.Context, c *console) {
	raw := ws.current.Load().Runtime
	if len(raw) == 0 {
		return
	}
	in, err := decodeServerRuntime(raw)
	if err == nil {
		in.startStopped = true
		err = c.apply(ctx, in, true)
	}
	if err != nil {
		ws.restoreFailed.Store(true)
		c.event("未能恢复上次运行方案，请检查端口、内核和配置，或在概览中取消恢复。")
	} else {
		c.event("已恢复上次成功应用的运行方案")
	}
}

// Stop commits the user's intent before touching the listener. A failed
// write leaves the original process and its restart policy together.
func (ws *serverWorkspace) stop(ctx context.Context, c *console, pid int) error {
	if !c.op.lock(ctx) {
		return errCoreChanged
	}
	defer c.op.Unlock()
	p := c.current()
	if c.closed || (p == nil && pid != 0) || (p != nil && p.cmd.Process.Pid != pid) {
		return errCoreChanged
	}
	next := *ws.current.Load()
	next.Runtime = nil
	next.Pending = false
	if err := ws.commit(next); err != nil {
		return err
	}
	c.stopCurrent().dispose()
	return nil
}

func (s *server) serveWorkspace(w http.ResponseWriter, r *http.Request, action string) {
	ws := s.headless
	// Only one editor or lifecycle mutation may commit at a time. Never queue
	// arbitrarily many large bodies behind a slow sing-box preflight.
	select {
	case s.jobs <- struct{}{}:
		defer func() { <-s.jobs }()
	default:
		fail(w, 429, "操作繁忙，请稍后重试")
		return
	}
	if !ws.write.lock(r.Context()) {
		fail(w, 409, "操作已取消")
		return
	}
	defer ws.write.Unlock()
	next := *ws.current.Load()
	if action == "GET /api/server/state" {
		state := s.status()
		state["model"] = next.Model
		reply(w, 200, state)
		return
	}
	var change struct {
		Revision     uint64
		Model        json.RawMessage
		UnchangedPID int
	}
	var pid int
	var start configRequest
	var group, name string
	switch action {
	case "POST /api/server/state":
		if !decode(w, r, &change) {
			return
		}
	case "POST /api/stop":
		var req struct {
			Revision    uint64
			ExpectedPID int
		}
		if !decode(w, r, &req) {
			return
		}
		change.Revision, pid = req.Revision, req.ExpectedPID
	case "POST /api/server/selection":
		var req struct {
			Revision    uint64
			Model       json.RawMessage
			ExpectedPID int
			Group, Name string
		}
		if !decode(w, r, &req) {
			return
		}
		change.Revision, change.Model, pid, group, name = req.Revision, req.Model, req.ExpectedPID, req.Group, req.Name
	case "POST /api/start":
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(95 * time.Second))
		var req struct {
			configRequest
			Revision    uint64
			Model       json.RawMessage
			ExpectedPID int
			HotOnly     bool
		}
		if !decodeLimit(w, r, &req, 16) {
			return
		}
		change.Revision, change.Model, pid = req.Revision, req.Model, req.ExpectedPID
		start = req.configRequest
		start.HotOnly = req.HotOnly
		start.startStopped = pid == 0
		if start.AllowTun || start.AllowSystemProxy {
			fail(w, 403, "服务器模式只支持本机代理端口")
			return
		}
		if pid < 0 || (start.HotOnly && pid == 0) {
			fail(w, 400, "请核对内核进程编号")
			return
		}
	}
	if change.Revision != next.Revision {
		reply(w, 409, result{"ok": false, "error": "另一页面已更改服务器配置，请刷新后再编辑。", "code": "server_conflict"})
		return
	}
	if action == "POST /api/server/state" || action == "POST /api/server/selection" || len(change.Model) > 0 {
		if !validServerModel(change.Model) {
			fail(w, 400, "工作区无效，请关闭系统代理和 TUN 并核对配置大小")
			return
		}
		next.Model = change.Model
	}
	var err error
	switch action {
	case "POST /api/server/state":
		// Refresh timestamps and error details alone do not invalidate a live
		// selector. Never let an editor clear an existing pending draft here.
		p := s.core.current()
		unchanged := p != nil && p.cmd.Process.Pid == change.UnchangedPID
		next.Pending = len(next.Runtime) > 0 && (next.Pending || !unchanged)
		err = ws.commit(next)
	case "POST /api/stop":
		err = ws.stop(r.Context(), s.core, pid)
	case "POST /api/server/selection":
		err = ws.selectNode(r.Context(), s.core, next, pid, group, name)
	case "POST /api/start":
		// prepare rewrites the config with private API credentials and listeners.
		// Save only the original request, before any of those rewrites.
		next.Runtime, err = json.Marshal(start)
		if err != nil || len(next.Runtime) > 8<<20 {
			fail(w, 400, "运行方案超过 8 MiB 或格式无效")
			return
		}
		next.Pending = false
		err = s.core.applyIfCurrent(r.Context(), start, true, pid, func() error { return ws.commit(next) })
	}
	if err != nil {
		code := 422
		if errors.Is(err, errCoreChanged) {
			code = 409
		}
		fail(w, code, err.Error())
		return
	}
	if action == "POST /api/stop" || action == "POST /api/start" {
		ws.restoreFailed.Store(false)
	}
	reply(w, 200, s.status())
}

// A permanent selector change should survive the next unattended restart,
// without restarting the core or copying a pending draft into the live plan.
func (ws *serverWorkspace) selectNode(ctx context.Context, c *console, next serverRecord, pid int, group, name string) error {
	if !validTag(group) || name == "" || len(name) > 512 || strings.ContainsAny(name, "\r\n\x00") || next.Pending {
		return errCoreChanged
	}
	if !c.op.lock(ctx) {
		return errCoreChanged
	}
	defer c.op.Unlock()
	p := c.current()
	if p == nil || p.cmd.Process.Pid != pid {
		return errCoreChanged
	}
	in, err := decodeServerRuntime(next.Runtime)
	if err != nil {
		return err
	}
	for _, raw := range arr(in.Config["outbounds"]) {
		node := asMap(raw)
		if node["type"] != "selector" || node["tag"] != group {
			continue
		}
		previous, _ := node["default"].(string)
		members := arr(node["outbounds"])
		found := false
		for _, member := range members {
			if member == name {
				found = true
			}
		}
		if !found {
			return errCoreChanged
		}
		if previous == "" && len(members) > 0 {
			previous, _ = members[0].(string)
		}
		node["default"] = name
		next.Runtime, err = json.Marshal(in)
		if err != nil {
			return errServerSave
		}
		choose := func(ctx context.Context, value string) error {
			b, _ := json.Marshal(map[string]string{"name": value})
			_, err := p.call(ctx, "PUT", "/proxies/"+url.PathEscape(group), b)
			return err
		}
		if choose(ctx, name) != nil || c.current() != p {
			return errors.New("节点切换未确认，请刷新后核对运行线路")
		}
		if err = ws.commit(next); err != nil {
			undo, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if choose(undo, previous) != nil {
				return errors.New("保存和撤销均失败，请核对实际出口并重新应用配置")
			}
			return err
		}
		c.event("已切换并保存策略组节点")
		return nil
	}
	return errCoreChanged
}

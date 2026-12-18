//go:build windows && !infin_router

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// The on-disk file is only a scheduling preference. Neither executable paths
// nor download URLs/digests are accepted from the renderer or the cache.
type appUpdatePrefs struct {
	Disabled  bool
	LastCheck int64
	Available string
}
type appUpdateView struct {
	OK        bool   `json:"ok"`
	Phase     string `json:"phase"`
	Current   string `json:"current"`
	Version   string `json:"version"`
	Automatic bool   `json:"automatic"`
	CheckedAt int64  `json:"checkedAt"`
	Received  int64  `json:"received"`
	Total     int64  `json:"total"`
	MSI       bool   `json:"msi"`
	Message   string `json:"message"`
}
type appUpdateRequest struct {
	Action      string
	Enabled     *bool
	Version     string
	ExpectedPID *int
}

type appUpdater struct {
	mu          sync.Mutex
	ctx         context.Context
	root, dir   string
	prefs       appUpdatePrefs
	view        appUpdateView
	release     *appRelease
	work        string
	cancel      context.CancelFunc
	job         uint64
	preparing   bool
	lastAttempt time.Time
	check       func(context.Context, string, bool) (*appRelease, error)
	fetch       func(context.Context, *appRelease, string, func(int64)) error
}

func newAppUpdater(ctx context.Context, root, dir string, msi bool) *appUpdater {
	u := &appUpdater{ctx: ctx, root: root, dir: dir, check: checkAppRelease}
	u.fetch = func(ctx context.Context, r *appRelease, dest string, progress func(int64)) error {
		return r.download(ctx, dest, progress)
	}
	var pref appUpdatePrefs
	if loadReceipt(filepath.Join(dir, "preferences.json"), &pref) > 0 {
		if pref.LastCheck < 0 || pref.LastCheck > time.Now().UnixMilli() {
			pref.LastCheck = 0
		}
		u.prefs = pref
	}
	u.view = appUpdateView{OK: true, Phase: "idle", Current: appVersion, MSI: msi, Automatic: !u.prefs.Disabled, CheckedAt: u.prefs.LastCheck}
	return u
}

func (u *appUpdater) savePrefs(p appUpdatePrefs) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(u.dir, "prefs-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(b)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = commitNative(file.Name(), filepath.Join(u.dir, "preferences.json")); err != nil {
		return err
	}
	u.prefs = p
	return nil
}

func (s *server) startAppUpdater(ctx context.Context) {
	// No traffic from CLI, web-only sessions, integration tests or a standalone
	// --desktop host. Only a packaged infin.exe can authorize an app handoff.
	root, err := desktopAppRoot()
	if err != nil {
		return
	}
	dir, err := appUpdateDir()
	if err != nil {
		return
	}
	u := newAppUpdater(ctx, root, dir, appUsesMSI(root))
	s.native.updates = u
	go func() {
		cleanupUpdateHelpers(dir)
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				u.mu.Lock()
				if u.cancel != nil {
					u.cancel()
				}
				if !u.preparing && u.view.Phase != "installing" {
					u.discard()
				}
				u.mu.Unlock()
				return
			case now := <-timer.C:
				u.mu.Lock()
				u.automatic(now)
				u.mu.Unlock()
				timer.Reset(15 * time.Minute)
			}
		}
	}()
}

// The caller holds mu. Check again after waking from sleep. If an update was
// offered previously, get a fresh authenticated release on the next launch.
func (u *appUpdater) automatic(now time.Time) {
	if !u.view.Automatic || u.busy() || u.view.Phase == "ready" || now.Sub(u.lastAttempt) < time.Hour {
		return
	}
	pending := u.lastAttempt.IsZero() && newerAppVersion(u.prefs.Available, appVersion)
	if !pending && now.Sub(time.UnixMilli(u.view.CheckedAt)) < 24*time.Hour {
		return
	}
	u.beginCheck()
}
func (u *appUpdater) busy() bool {
	return u.cancel != nil || u.preparing || u.view.Phase == "installing"
}

func (u *appUpdater) beginCheck() {
	ctx, cancel := context.WithCancel(u.ctx)
	u.job++
	id := u.job
	u.cancel = cancel
	u.lastAttempt = time.Now()
	u.release = nil
	u.view.Phase = "checking"
	u.view.Version, u.view.Message = "", ""
	u.view.Total, u.view.Received = 0, 0
	msi := u.view.MSI
	go func() {
		defer cancel()
		rel, err := u.check(ctx, appVersion, msi)
		u.mu.Lock()
		defer u.mu.Unlock()
		if id != u.job || ctx.Err() != nil {
			return
		}
		u.cancel = nil
		if err != nil {
			u.view.Phase = "error"
			u.view.Message = err.Error()
			return
		}
		u.view.CheckedAt = time.Now().UnixMilli()
		u.view.Phase = "current"
		if rel != nil && rel.MSI == msi && newerAppVersion(rel.Version, appVersion) {
			u.release = rel
			u.view.Version, u.view.Total, u.view.Phase = rel.Version, rel.Size, "available"
		}
		pref := u.prefs
		pref.LastCheck, pref.Available = u.view.CheckedAt, u.view.Version
		if u.savePrefs(pref) != nil {
			u.view.Message = "无法保存上次检查时间。"
		}
	}()
}
func (u *appUpdater) discard() {
	if u.work != "" {
		removeUpdateWork(u.work)
		u.work = ""
	}
}

func (u *appUpdater) beginDownload() error {
	work, err := os.MkdirTemp(u.dir, "pending-")
	if err != nil {
		return errors.New("无法创建更新目录，请检查本机磁盘空间和权限。")
	}
	rel := u.release
	ctx, cancel := context.WithCancel(u.ctx)
	u.job++
	id := u.job
	u.cancel = cancel
	u.view.Phase, u.view.Message, u.view.Received = "downloading", "", 0
	go func() {
		defer cancel()
		dest := filepath.Join(work, rel.Name)
		err := u.fetch(ctx, rel, dest, func(n int64) {
			u.mu.Lock()
			defer u.mu.Unlock()
			if id == u.job && n >= u.view.Received && n <= rel.Size {
				u.view.Received = n
			}
		})
		if err == nil {
			err = preflightAppUpdate(ctx, u.root, work, rel)
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		if id != u.job || ctx.Err() != nil {
			removeUpdateWork(work)
			return
		}
		u.cancel = nil
		if err != nil {
			removeUpdateWork(work)
			u.view.Phase, u.view.Message = "error", err.Error()
			return
		}
		u.work = work
		u.view.Phase, u.view.Received = "ready", rel.Size
	}()
	return nil
}

func (u *appUpdater) action(req appUpdateRequest) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch req.Action {
	case "auto":
		if req.Enabled == nil {
			return errors.New("缺少自动检查设置。")
		}
		pref := u.prefs
		pref.Disabled = !*req.Enabled
		if u.savePrefs(pref) != nil {
			return errors.New("无法保存自动检查设置。")
		}
		u.view.Automatic = *req.Enabled
		if u.view.Automatic {
			u.automatic(time.Now())
		}
		return nil
	case "cancel":
		if u.preparing || u.view.Phase == "installing" {
			return errors.New("正在交接更新，无法取消。")
		}
		u.job++
		if u.cancel != nil {
			u.cancel()
			u.cancel = nil
		}
		u.discard()
		u.view.Phase, u.view.Message, u.view.Received = "idle", "", 0
		if u.release != nil {
			u.view.Phase = "available"
		}
		return nil
	}
	if u.busy() {
		return errors.New("更新任务正在运行。")
	}
	switch req.Action {
	case "check":
		u.discard()
		u.beginCheck()
		return nil
	case "download":
		if u.release == nil || req.Version != u.release.Version || u.work != "" {
			return errors.New("请先重新检查最新版本。")
		}
		if windows.GetCurrentProcessToken().IsElevated() {
			return errors.New("请用普通权限重新打开 infin 后再更新。")
		}
		return u.beginDownload()
	}
	return errors.New("无效的更新操作。")
}

func (s *server) serveAppUpdate(w http.ResponseWriter, r *http.Request) {
	u := s.native.updates
	if u == nil {
		fail(w, 409, "请从 Windows 桌面客户端检查应用更新。")
		return
	}
	if r.Method == http.MethodPost {
		var req appUpdateRequest
		if !decode(w, r, &req) {
			return
		}
		var err error
		if req.Action == "install" {
			err = s.installAppUpdate(r.Context(), req)
		} else {
			err = u.action(req)
		}
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
	}
	u.mu.Lock()
	state := u.view
	u.mu.Unlock()
	reply(w, 200, state)
}

func (s *server) installAppUpdate(ctx context.Context, req appUpdateRequest) error {
	u := s.native.updates
	if !s.native.mu.lock(ctx) {
		return errors.New("更新已取消。")
	}
	defer s.native.mu.Unlock()
	u.mu.Lock()
	if u.busy() || u.work == "" || u.view.Phase != "ready" || u.release == nil || req.Version != u.release.Version || req.ExpectedPID == nil {
		u.mu.Unlock()
		return errors.New("版本或运行状态已变化，请重新检查。")
	}
	rel, work := u.release, u.work
	u.preparing = true
	u.mu.Unlock()
	defer func() { u.mu.Lock(); u.preparing = false; u.mu.Unlock() }()
	if windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("请用普通权限重新打开 infin 后再更新。")
	}
	if s.starts.currentStage() != "" {
		return errors.New("正在切换连接，请稍后更新。")
	}
	status := s.status()
	pid, _ := status["pid"].(int)
	if pid != *req.ExpectedPID || status["running"] != (*req.ExpectedPID != 0) {
		return errors.New("连接状态已变化，请重新确认更新。")
	}
	for _, key := range []string{"gateway", "lab", "mesh", "httpsDebug", "share"} {
		if status[key] == true {
			return errors.New("请先停止正在运行的共享、网关、跨网连接或调试服务。")
		}
	}
	if err := backupAppState(u.dir); err != nil {
		return err
	}
	if err := launchUpdateHelper(ctx, work, rel, func() {
		// The renderer may disappear during handoff. A timed-out helper
		// never leaves a still-running client stuck on "installing".
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.ctx.Err() == nil && u.work == work && u.view.Phase == "installing" {
			u.view.Phase, u.view.Message = "error", "未能完成重启，请重新检查更新。"
			u.discard()
		}
	}); err != nil {
		return err
	}
	u.mu.Lock()
	u.view.Phase = "installing"
	u.mu.Unlock()
	return nil
}

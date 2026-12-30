//go:build linux && !infin_router

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

const serverUpdateFile = "server-update.json"

// The original executable remains the launcher even after several updates.
// The HTTP API can never choose a filesystem path, a URL, or an executable.
func init() {
	if runtime.GOOS != "linux" {
		return
	}
	startServerUpdater = newLinuxUpdater
	if len(os.Args) < 2 {
		return
	}
	switch os.Args[1] {
	case "--server-boot", "--server-rollback":
	default:
		return
	}
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	root := filepath.Dir(exe)
	if os.Args[1] == "--server-boot" && len(os.Args) == 4 {
		err = execServer(root, os.Args[2], os.Args[3])
	} else if os.Args[1] == "--server-rollback" && len(os.Args) == 3 {
		err = offlineServerRollback(root, os.Args[2])
		if err == nil {
			fmt.Println("已切换到上一版并暂停自动更新。请重新启动服务。")
			os.Exit(0)
		}
	} else {
		os.Exit(2)
	}
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func activeServerDir(root string) (string, error) {
	v, err := readServerPointer(root, serverCurrent)
	if err != nil {
		return "", err
	}
	if v == "base" {
		return root, nil
	}
	return filepath.Join(root, serverReleases, v), nil
}

func execServer(root, state, port string) error {
	bin, err := activeServerDir(root)
	if err != nil {
		return err
	}
	if bin != root {
		if _, err = checkedServerPair(context.Background(), root, filepath.Base(bin)); err != nil {
			return err
		}
	}
	if err = os.Setenv("INFIN_SERVER_ROOT", root); err != nil {
		return errServerInstall
	}
	app := filepath.Join(bin, "infin-console")
	if err = syscall.Exec(app, []string{app, "--core", filepath.Join(bin, "sing-box"), "--server-dir", state, "--port", port}, os.Environ()); err != nil {
		return errors.New("未能启动服务器版本。请停止服务后运行 ./infin-server rollback")
	}
	return nil
}
func offlineServerRollback(root, state string) error {
	ws, err := openServerWorkspace(state)
	if err != nil {
		return err
	}
	defer ws.lock.Close()
	if _, err = readServerPointer(root, serverPrevious); err != nil {
		return errors.New("未找到可回退版本")
	}
	if err = writeServerPrefs(ws, serverPrefs{Disabled: true}); err != nil {
		return err
	}
	return rollbackServerUpdate(root)
}

type serverPrefs struct {
	Disabled       bool   `json:"disabled"`
	Checked        int64  `json:"checked,omitempty"`
	Trial          string `json:"trial,omitempty"`
	RequireRunning bool   `json:"requireRunning,omitempty"`
}

func writeServerPrefs(ws *serverWorkspace, p serverPrefs) error {
	b, _ := json.Marshal(p)
	return ws.replace(serverUpdateFile, b)
}

type linuxUpdater struct {
	ctx                              context.Context
	cancel                           context.CancelFunc
	done                             chan struct{}
	jobs                             chan string
	restart                          chan func() error
	root, port                       string
	s                                *server
	mu                               sync.Mutex
	prefs                            serverPrefs
	stage, message, latest, previous string
}

func newLinuxUpdater(ctx context.Context, s *server) (serverUpdater, <-chan func() error) {
	root := os.Getenv("INFIN_SERVER_ROOT")
	if root == "" || !filepath.IsAbs(root) {
		return nil, nil
	}
	bin, err := activeServerDir(root)
	exe, e := os.Executable()
	if err != nil || e != nil || exe != filepath.Join(bin, "infin-console") || s.core.core != filepath.Join(bin, "sing-box") {
		return nil, nil
	}
	_, port, _ := net.SplitHostPort(s.host)
	run, cancel := context.WithCancel(ctx)
	u := &linuxUpdater{ctx: run, cancel: cancel, root: root, s: s, port: port, stage: "idle", jobs: make(chan string, 1), done: make(chan struct{}), restart: make(chan func() error, 1)}
	u.previous, _ = readServerPointer(root, serverPrevious)
	raw, err := s.headless.read(serverUpdateFile, 4096)
	if err != nil || raw != nil && json.Unmarshal(raw, &u.prefs) != nil {
		u.prefs = serverPrefs{Disabled: true}
		u.message = "更新设置无法读取，已暂停自动更新。"
	}
	if u.prefs.Trial != "" {
		rollback := u.prefs.Trial == serverVersion && u.prefs.RequireRunning && s.headless.restoreFailed.Load()
		u.prefs.Trial = ""
		u.prefs.RequireRunning = false
		if rollback {
			u.prefs.Disabled = true
			if rollbackServerUpdate(root) == nil {
				_ = writeServerPrefs(s.headless, u.prefs)
				s.core.event("新版恢复代理失败，正在回退并暂停自动更新。")
				u.restart <- u.exec
			} else {
				u.message = "自动回退失败，请核对运行方案和服务目录。"
			}
		}
		if writeServerPrefs(s.headless, u.prefs) != nil {
			u.prefs.Disabled = true
			u.message = "无法写入更新设置。"
		}
	}
	go u.loop()
	return u, u.restart
}
func (u *linuxUpdater) close()      { u.cancel(); <-u.done }
func (u *linuxUpdater) exec() error { return execServer(u.root, u.s.headless.dir, u.port) }
func (u *linuxUpdater) snapshot() result {
	u.mu.Lock()
	defer u.mu.Unlock()
	return result{"enabled": !u.prefs.Disabled, "checked": u.prefs.Checked, "stage": u.stage, "message": u.message, "latest": u.latest, "previous": u.previous}
}
func (u *linuxUpdater) command(action string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.stage != "idle" || u.ctx.Err() != nil {
		return errors.New("更新正在进行，请稍后再试")
	}
	switch action {
	case "enable", "disable":
		next := u.prefs
		next.Disabled = action == "disable"
		if err := writeServerPrefs(u.s.headless, next); err != nil {
			return err
		}
		u.prefs = next
		u.message = ""
		return nil
	case "rollback":
		if u.previous == "" {
			return errors.New("没有可回退的版本")
		}
	case "check", "install":
	default:
		return errors.New("更新操作无效")
	}
	u.message = ""
	u.stage = "checking"
	u.jobs <- action
	return nil
}

func (u *linuxUpdater) loop() {
	defer close(u.done)
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	var retry time.Time
	for {
		var action string
		select {
		case <-u.ctx.Done():
			return
		case action = <-u.jobs:
		case now := <-tick.C:
			u.mu.Lock()
			age := now.Sub(time.UnixMilli(u.prefs.Checked))
			due := !u.prefs.Disabled && u.stage == "idle" && !now.Before(retry) && (age >= 24*time.Hour || age < 0)
			if due {
				u.stage = "checking"
				u.message = ""
			}
			u.mu.Unlock()
			if !due {
				continue
			}
			action = "install"
		}
		err := u.run(action)
		if u.ctx.Err() != nil {
			return
		}
		u.mu.Lock()
		if err != nil {
			u.message = err.Error()
			retry = time.Now().Add(time.Hour)
			u.s.core.event("更新未完成：" + u.message)
		} else if u.stage == "restarting" {
			u.mu.Unlock()
			u.restart <- u.exec
			return
		}
		u.stage = "idle"
		u.mu.Unlock()
	}
}
func (u *linuxUpdater) phase(stage string) {
	u.mu.Lock()
	u.stage = stage
	u.mu.Unlock()
}
func (u *linuxUpdater) run(action string) error {
	var version string
	rollback := action == "rollback"
	if !rollback {
		client := appReleaseClient()
		defer client.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(u.ctx, 45*time.Second)
		release, err := queryPlatform(ctx, client, serverVersion, "server", releaseArch())
		cancel()
		if err != nil {
			return err
		}
		u.mu.Lock()
		u.latest = ""
		if release != nil {
			u.latest = release.Version
		}
		if action == "check" || release == nil {
			next := u.prefs
			next.Checked = time.Now().UnixMilli()
			err = writeServerPrefs(u.s.headless, next)
			if err == nil {
				u.prefs = next
			}
			if release == nil {
				u.message = "当前已是最新版本。"
			}
			u.mu.Unlock()
			return err
		}
		u.mu.Unlock()
		version = release.Version
		u.phase("downloading")
		tmp, err := os.MkdirTemp(u.s.headless.dir, ".download-*")
		if err != nil {
			return errServerSave
		}
		defer os.RemoveAll(tmp)
		archive := filepath.Join(tmp, "server.tar.gz")
		if err = release.downloadWith(u.ctx, client, archive, nil); err != nil {
			return err
		}
		u.phase("verifying")
		if err = stageServerUpdate(u.ctx, archive, u.root, version); err != nil {
			return err
		}
	} else {
		version = u.previous
	}
	return u.switchPair(version, rollback)
}
func (u *linuxUpdater) switchPair(version string, rollback bool) error {
	u.phase("verifying")
	ws := u.s.headless
	if !ws.write.lock(u.ctx) {
		return context.Canceled
	}
	defer ws.write.Unlock()
	if _, err := checkedServerPair(u.ctx, u.root, version); err != nil {
		return err
	}
	live := u.s.core.current() != nil
	if live {
		in, err := decodeServerRuntime(ws.current.Load().Runtime)
		if err != nil {
			return err
		}
		bin := u.root
		if version != "base" {
			bin = filepath.Join(u.root, serverReleases, version)
		}
		candidate := findCore(filepath.Join(bin, "sing-box"))
		candidate.resources.init(ws.dir)
		if !candidate.enhanced || candidate.apply(u.ctx, in, false) != nil {
			return errors.New("目标内核无法通过现有方案校验，保留当前版本")
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.ctx.Err() != nil {
		return context.Canceled
	}
	next := u.prefs
	next.Checked = time.Now().UnixMilli()
	if rollback {
		next.Disabled = true
	} else {
		next.Trial = version
		next.RequireRunning = live
	}
	if err := writeServerPrefs(ws, next); err != nil {
		return err
	}
	var err error
	if rollback {
		err = rollbackServerUpdate(u.root)
	} else {
		err = activateServerUpdate(u.root, version)
	}
	if err != nil {
		_ = writeServerPrefs(ws, u.prefs)
		return err
	}
	u.prefs = next
	u.stage = "restarting"
	u.s.core.event("已校验服务器程序和增强内核，准备切换版本。")
	return nil
}

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func randomToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func localListener(port int) (net.Listener, error) {
	return net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
}

type configRequest struct {
	startStopped     bool // internal guard for native atomic first launch
	resources        *ruleStore
	Config           map[string]any
	Plans            []GroupPlan
	Probe            bool
	AllowTun         bool
	AllowSystemProxy bool
	HotOnly          bool `json:"-"`
}

var attachLinkMonitor func(*target)

// Darwin authorizes one adapter before interrupting the current connection.
// Other platforms continue to manage their own TUN lifetimes.
var acquireTunAdapter func(context.Context, *console, *target, map[string]any) error
var configureDesktopTun func(map[string]any) string

const (
	// Until the native menu sends a verified state, never initiate a prompt.
	macTunNotInstalled = iota
	macTunPending
	macTunRegistered
	macTunTemporary
)

type target struct {
	linkState             func() (string, int64)
	hot                   routeState
	dir, address, secret  string
	pool                  *pool
	probe                 bool
	port                  int
	mixedPort             int
	systemProxy, tun      bool
	tunService, strictTun bool
	tunAdapter            *os.File
	tunProfile            string
	tunEgress             string
	tunDNSLease           *os.File
	tunReady              func(context.Context) error
	tunLog                io.Writer
}
type process struct {
	*target
	started time.Time
	cmd     *exec.Cmd
	done    chan struct{}
}
type console struct {
	crashed             bool
	resources           ruleStore
	onStopping          func(*process)
	enhanced            bool
	tunBridge           bool
	macTunMode          atomic.Uint32
	tunChanging         atomic.Bool
	op                  operationGate
	mu                  sync.Mutex
	core, version       string
	managed, autoUpdate bool
	updateInfo          string
	running             *process
	logs                []string
	closed              bool
}

func (c *console) event(s string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.logs = append(c.logs, time.Now().Format("15:04:05")+"  "+s)
	if len(c.logs) > 120 {
		c.logs = c.logs[len(c.logs)-120:]
	}
}
func (c *console) logLines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.logs...)
}
func (c *console) current() *process {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.running
	if p != nil {
		select {
		case <-p.done:
			return nil
		default:
		}
	}
	return p
}
func (c *console) status() map[string]any {
	state := map[string]any{"ok": true, "available": c.version != "", "version": c.version, "running": false, "systemProxy": false, "tun": false}
	state["network"] = observeNetwork().Key
	state["enhanced"] = c.enhanced
	state["managed"] = c.managed
	state["autoUpdate"] = c.autoUpdate
	state["updateInfo"] = c.updateInfo
	if p := c.current(); p != nil {
		state["running"] = true
		state["systemProxy"], state["tun"] = p.systemProxy, p.tun
		state["generation"] = p.hot.revision.Load()
		if p.hot.notices.Load() {
			state["ruleNotices"] = true
		}
		state["pid"] = p.cmd.Process.Pid
		if !p.started.IsZero() {
			state["uptime"] = int64(time.Since(p.started).Seconds())
		}
		if p.port != 0 {
			state["port"] = p.port
		}
	}
	return state
}

var coreVersion = regexp.MustCompile(`(?m)^sing-box version ([a-zA-Z0-9.+_-]{1,96})\s*$`)

func findCore(core string) *console {
	c := &console{}
	path, err := exec.LookPath(core)
	if err != nil {
		return c
	}
	if path, err = filepath.Abs(path); err != nil {
		return c
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return c
	}
	v := coreVersion.FindSubmatch(out)
	if len(v) == 2 {
		c.enhanced = bytes.Contains(out, []byte("infin telemetry v1"))
		c.tunBridge = bytes.Contains(out, []byte("infin tun service v1"))
		c.core = path
		c.resources.core = path
		c.version = string(v[1])
	}
	return c
}

func restricted(v any) bool {
	switch t := v.(type) {
	case []any:
		for _, item := range t {
			if restricted(item) {
				return true
			}
		}
	case map[string]any:
		for k, item := range t {
			name := strings.ToLower(k)
			if strings.HasSuffix(name, "_path") || name == "directory" || name == "plugin" || name == "plugin_opts" || name == "include" || name == "exec" || name == "command" || name == "detour_script" {
				return true
			}
			if name == "path" {
				// The HTTP and WS transport path is a request path, unrelated to host files.
				switch t["type"] {
				case "ws", "http", "httpupgrade", "quic":
				case "https":
					path, ok := item.(string)
					if !ok || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "\\\r\n") {
						return true
					}
				default:
					return true
				}
			}
			if restricted(item) {
				return true
			}
		}
	}
	return false
}

func prepare(in configRequest) (*target, error) {
	m := in.Config
	if m == nil {
		return nil, errors.New("缺少内核配置")
	}
	for k := range m {
		switch k {
		case "log", "experimental", "dns", "route", "inbounds", "outbounds", "endpoints", "ntp":
		default:
			return nil, errors.New("控制台不支持该顶层配置项")
		}
	}
	delete(m, "experimental")
	delete(m, "log")
	if restricted(m) {
		return nil, errors.New("控制台不支持外部文件与插件，请使用独立核心验证可信配置")
	}
	if rows, exists := m["endpoints"]; exists {
		es, ok := rows.([]any)
		if !ok || len(es) > 256 {
			return nil, errors.New("应用内隧道列表无效")
		}
		for _, v := range es {
			if !wireEndpoint(asMap(v)) {
				return nil, errors.New("仅支持配置了对端的应用内 WireGuard，禁止系统接口、监听和外部文件")
			}
		}
	}
	for _, raw := range arr(m["outbounds"]) {
		n := asMap(raw)
		if n["type"] == "ssh" && n["host_key"] == nil {
			return nil, errors.New("SSH 需要配置服务器公钥")
		}
		if n["type"] == "snell" && n["mode"] == "unsafe-raw" {
			return nil, errors.New("Snell 不允许关闭加密")
		}
	}
	var port, mixedPort int
	var systemProxy, tun, strictTun bool
	if val, exists := m["inbounds"]; exists {
		list, ok := val.([]any)
		if !ok {
			return nil, errors.New("入站必须是数组")
		}
		for _, raw := range list {
			entry, ok := raw.(map[string]any)
			if !ok {
				return nil, errors.New("无效入站")
			}
			switch entry["type"] {
			case "tun":
				if !in.AllowTun {
					return nil, errors.New("请明确确认 TUN 权限")
				}
				tun = true
				strictTun = strictTun || entry["strict_route"] == true
			case "mixed", "http", "socks":
				switch entry["listen"] {
				case "127.0.0.1", "::1":
				default:
					return nil, errors.New("控制台只允许本机回环入站")
				}
				n, ok := entry["listen_port"].(json.Number)
				if !ok {
					return nil, errors.New("请指定有效的本机监听端口")
				}
				num, err := n.Int64()
				if err != nil || num < 1 || num > 65535 {
					return nil, errors.New("无效监听端口")
				}
				if entry["type"] == "mixed" && entry["listen"] == "127.0.0.1" {
					mixedPort = int(num)
				}
				if port == 0 || entry["type"] == "mixed" {
					port = int(num)
				}
			default:
				return nil, errors.New("仅支持 mixed、HTTP、SOCKS 和 TUN 入站")
			}
			if setting, exists := entry["set_system_proxy"]; exists && setting != false && !in.AllowSystemProxy {
				return nil, errors.New("请明确确认修改系统代理")
			}
			systemProxy = systemProxy || entry["set_system_proxy"] == true
		}
	}
	ln, err := planListener(m)
	if err != nil {
		return nil, errors.New("无法分配内核控制端口")
	}
	defer ln.Close()
	t := &target{address: ln.Addr().String(), secret: "infin-v1-" + randomToken(), port: port, mixedPort: mixedPort, pool: newPool(), probe: in.Probe}
	t.systemProxy, t.tun = systemProxy, tun
	t.pool.lookupExit = t.lookupExit
	t.strictTun = strictTun
	if tun && configureDesktopTun != nil {
		t.tunEgress = configureDesktopTun(m)
	}
	if err := t.hot.capture(in); err != nil {
		t.dispose()
		return nil, errors.New("配置快照无效")
	}
	addTunnelDNS(m)
	if err := t.pool.ruleMirror(m, in.resources); err != nil {
		t.dispose()
		return nil, err
	}
	if attachLinkMonitor != nil && !in.Probe {
		attachLinkMonitor(t)
	}
	if err := t.pool.configure(m, in.Plans); err != nil {
		t.dispose()
		return nil, err
	}
	t.hot.private = len(arr(asMap(m["route"])["rules"])) - t.hot.public
	m["experimental"] = map[string]any{"clash_api": map[string]any{"external_controller": t.address, "secret": t.secret}}
	m["log"] = map[string]any{"level": "warn", "timestamp": true, "disabled": false}
	data, err := json.Marshal(m)
	if err != nil {
		t.dispose()
		return nil, errors.New("无效 JSON 配置")
	}
	t.dir, err = os.MkdirTemp("", "infin-console-")
	if err != nil {
		t.dispose()
		return nil, errors.New("无法创建临时目录")
	}
	err = os.WriteFile(filepath.Join(t.dir, "config.json"), data, 0600)
	if err != nil {
		t.dispose()
		return nil, errors.New("无法写入临时配置")
	}
	return t, nil
}
func (t *target) dispose() {
	if t != nil && t.tunDNSLease != nil {
		_ = t.tunDNSLease.Close()
	}
	if t != nil && t.tunAdapter != nil {
		_ = t.tunAdapter.Close()
	}
	if t != nil && t.pool != nil {
		t.pool.cancel()
	}
	if t != nil && t.dir != "" {
		_ = os.RemoveAll(t.dir)
	}
}

var coreClient = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
	DialContext: (&net.Dialer{Timeout: 700 * time.Millisecond}).DialContext, DisableKeepAlives: true,
}, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}

func (t *target) call(ctx context.Context, method, path string, payload []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+t.address+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+t.secret)
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := coreClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, errors.New("接口未成功返回")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil || len(b) > 8<<20 {
		return nil, errors.New("响应超限")
	}
	return b, nil
}
func (t *target) command(ctx context.Context, core, action string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, core, action, "-D", t.dir, "-c", filepath.Join(t.dir, "config.json"), "--disable-color")
	cmd.Dir = t.dir
	cmd.WaitDelay = time.Second
	setupChild(cmd)
	if t.tun || os.Getenv("INFIN_TUN_SERVICE") != "" {
		service := "0"
		if t.tunService && action == "run" {
			service = "1"
		}
		cmd.Env = append(cmd.Environ(), "INFIN_TUN_SERVICE="+service)
	}
	if t.tunAdapter != nil && action == "run" {
		cmd.ExtraFiles = []*os.File{t.tunAdapter}
		cmd.Env = append(cmd.Environ(), "INFIN_MAC_UTUN=3")
		cmd.Stdout, cmd.Stderr = t.tunLog, t.tunLog
	}
	return cmd
}
func (c *console) stopCurrent() *target {
	c.mu.Lock()
	p := c.running
	c.running = nil
	c.mu.Unlock()
	if p == nil {
		return nil
	}
	select {
	case <-p.done:
	default:
		if c.onStopping != nil {
			c.onStopping(p)
		}
		signalChild(p.cmd)
		select {
		case <-p.done:
		case <-time.After(4 * time.Second):
			_ = p.cmd.Process.Kill()
			<-p.done
			c.event("内核未正常退出，请检查系统代理和路由设置")
		}
	}
	c.event("已停止本控制台启动的内核")
	return p.target
}
func (c *console) stop(closeHost bool) {
	c.op.Lock()
	defer c.op.Unlock()
	if closeHost {
		c.closed = true
	}
	c.stopCurrent().dispose()
}

func (c *console) stopIfCurrent(ctx context.Context, expectedPID int) error {
	if !c.op.lock(ctx) {
		return errCoreChanged
	}
	defer c.op.Unlock()
	if expectedPID != 0 {
		p := c.current()
		if p == nil || p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid != expectedPID {
			return errCoreChanged
		}
	}
	c.stopCurrent().dispose()
	return nil
}

// Rollback must have its own startup deadline even when the request that
// replaced this target has been cancelled.
func (c *console) start(t *target) bool {
	return c.launch(context.Background(), t) == nil
}

func (t *target) checkMixedPort() error {
	if t.mixedPort != 0 {
		l, err := localListener(t.mixedPort)
		if err != nil {
			return fmt.Errorf("本机混合端口 %d 被占用或受系统限制，请在网络设置中更换端口", t.mixedPort)
		}
		l.Close()
	}
	return nil
}

func (t *target) launchError() error {
	if err := t.checkMixedPort(); err != nil {
		return err
	}
	if t.tun {
		if t.tunAdapter != nil {
			return errors.New("Mac 已授权虚拟网卡，但内核未能接管。请切换到随附增强内核，检查端口及其他 VPN")
		}
		if t.tunService {
			return errors.New("无法建立 TUN 服务连接，请在网络设置中检查服务状态和虚拟网卡")
		}
		return errors.New("TUN 启动失败，请检查虚拟网卡、路由冲突和管理员权限")
	}
	return errors.New("启动失败，请检查端口占用、内核是否支持 Clash API 及所需权限")
}

func (c *console) launch(parent context.Context, t *target) error {
	if parent.Err() != nil {
		return errStartCancelled
	}
	t.hot.revision.Store(0)
	// The request owns readiness only. Closing a successful request must
	// never terminate the now-running process.
	p := &process{started: time.Now(), target: t, cmd: t.command(context.Background(), c.core, "run"), done: make(chan struct{})}
	if p.cmd.Start() != nil {
		return errors.New("无法运行内核，请检查程序路径和权限")
	}
	go func() {
		_ = p.cmd.Wait()
		close(p.done)
		c.mu.Lock()
		active := c.running == p
		if active {
			c.crashed = true
			c.running = nil
		}
		c.mu.Unlock()
		if active {
			p.dispose()
			c.event("内核意外退出，请检查代理端口、路由与权限")
		}
	}()
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-p.done:
			if parent.Err() != nil {
				return errStartCancelled
			}
			return t.launchError()
		case <-ctx.Done():
			signalChild(p.cmd)
			select {
			case <-p.done:
			case <-time.After(2 * time.Second):
				_ = p.cmd.Process.Kill()
				<-p.done
			}
			if parent.Err() != nil {
				return errStartCancelled
			}
			return errors.New("内核启动超时，请检查远程规则集和本机控制端口")
		case <-ticker.C:
			// Read a tiny authenticated response, regardless of profile size.
			response, err := t.call(ctx, http.MethodGet, "/version", nil)
			var info struct{ Version string }
			if err == nil && json.Unmarshal(response, &info) == nil && info.Version == "sing-box "+c.version && ctx.Err() == nil {
				if t.tunReady != nil {
					if err := t.tunReady(ctx); err != nil {
						_ = p.cmd.Process.Kill()
						<-p.done
						return err
					}
				}
				c.mu.Lock()
				select {
				case <-p.done:
					c.mu.Unlock()
					return t.launchError()
				default:
				}
				c.running = p
				c.crashed = false
				c.mu.Unlock()
				if t.pool != nil {
					t.pool.monitorNetwork()
					ctx, stop := context.WithCancel(t.pool.ctx)
					go func() { <-p.done; stop() }()
					initial := time.Duration(-1)
					if t.probe {
						initial = 0
					}
					if t.hot.enabled {
						t.pool.monitorQUIC(ctx, t.readQUIC)
					}
					t.pool.periodicProbes(ctx, initial)
				}
				c.event("内核已启动，本地控制通道已就绪")
				return nil
			}
		}
	}
}
func (c *console) apply(ctx context.Context, in configRequest, start bool) error {
	return c.applyIfCurrent(ctx, in, start, 0, nil)
}

var errCoreChanged = errors.New("内核运行状态已变化，请刷新后重试")

// A live import must not start a stopped core or replace a different run.
// Keep the old target until both the replacement and the optional persistent
// commit succeed. A saved editor record may differ from the actual old run.
func (c *console) applyIfCurrent(ctx context.Context, in configRequest, start bool, expectedPID int, commit func() error) error {
	if !c.op.lock(ctx) {
		return errStartCancelled
	}
	defer c.op.Unlock()
	if c.closed {
		return errors.New("控制台已退出")
	}
	if in.startStopped && c.current() != nil {
		return errCoreChanged
	}
	var expected *process
	if expectedPID != 0 {
		expected = c.current()
		if expected == nil || expected.cmd == nil || expected.cmd.Process == nil || expected.cmd.Process.Pid != expectedPID {
			return errCoreChanged
		}
	}
	if c.version == "" {
		return errors.New("未找到可用的 sing-box，请通过 --core 指定程序路径")
	}
	if !startStage(ctx, "checking") {
		return errStartCancelled
	}
	in.resources = &c.resources
	t, err := prepare(in)
	if err != nil {
		return err
	}
	if start && t.tun {
		if err := c.checkTunPermission(t); err != nil {
			t.dispose()
			return err
		}
	}
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err = t.command(checkCtx, c.core, "check").Run(); err != nil {
		t.dispose()
		if ctx.Err() != nil {
			return errStartCancelled
		}
		if checkCtx.Err() != nil {
			return errors.New("配置检查超时，未切换运行中的配置")
		}
		c.event("配置检查失败，未切换运行中的配置")
		return errors.New("内核配置检查失败，请检查协议、规则、DNS 与内核版本")
	}
	c.event("配置检查通过")
	if ctx.Err() != nil {
		t.dispose()
		return errStartCancelled
	}
	if !start {
		t.dispose()
		return nil
	}
	if expected != nil && c.current() != expected {
		t.dispose()
		return errCoreChanged
	}
	t.hot.enabled = c.enhanced
	if expected != nil && expected.hot.compatible(&t.hot) {
		if !startStage(ctx, "saving") {
			t.dispose()
			return errStartCancelled
		}
		return c.updateRules(ctx, expected, in, t, commit)
	}
	if in.HotOnly {
		t.dispose()
		return errors.New("本次变更需要手工应用，未重启内核")
	}
	// A guarded switch to a new port can be checked without interrupting
	// the old listener. The same port is only free after that listener exits.
	if in.startStopped || expected != nil && expected.mixedPort != t.mixedPort {
		if err := t.checkMixedPort(); err != nil {
			t.dispose()
			return err
		}
	}
	if !startStage(ctx, "starting") {
		t.dispose()
		return errStartCancelled
	}
	if t.tun && acquireTunAdapter != nil {
		if err := acquireTunAdapter(ctx, c, t, in.Config); err != nil {
			t.dispose()
			return err
		}
		if ctx.Err() != nil || expected != nil && c.current() != expected {
			t.dispose()
			if ctx.Err() != nil {
				return errStartCancelled
			}
			return errCoreChanged
		}
	}
	old := c.stopCurrent()
	if expected != nil && old == nil {
		t.dispose()
		return errCoreChanged
	}
	if err = c.launch(ctx, t); err == nil {
		if !startStage(ctx, "saving") {
			err = errStartCancelled
		} else if commit != nil {
			if c.current() == nil {
				err = errors.New("运行或保存已中断")
			} else {
				err = commit()
			}
		}
		if err == nil {
			old.dispose()
			return nil
		}
		c.stopCurrent().dispose()
		c.event("新配置未提交")
	} else {
		t.dispose()
		c.event(err.Error())
	}
	if old != nil {
		startStage(ctx, "restoring")
		if c.start(old) {
			return fmt.Errorf("%w，已恢复上一份配置", err)
		}
		old.dispose()
		return fmt.Errorf("%w，运行回退也未完成，请检查端口占用、内核及权限", err)
	}
	return err
}

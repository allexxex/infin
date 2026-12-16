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
	Config           map[string]any
	Plans            []GroupPlan
	Probe            bool
	AllowTun         bool
	AllowSystemProxy bool
}
type target struct {
	dir, address, secret string
	pool                 *pool
	probe                bool
	port                 int
}
type process struct {
	*target
	cmd  *exec.Cmd
	done chan struct{}
}
type console struct {
	op                  sync.Mutex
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
	state := map[string]any{"ok": true, "available": c.version != "", "version": c.version, "running": false}
	state["managed"] = c.managed
	state["autoUpdate"] = c.autoUpdate
	state["updateInfo"] = c.updateInfo
	if p := c.current(); p != nil {
		state["running"] = true
		state["pid"] = p.cmd.Process.Pid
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
		c.core = path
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
		case "log", "experimental", "dns", "route", "inbounds", "outbounds", "ntp":
		default:
			return nil, errors.New("控制台不支持该顶层配置项")
		}
	}
	delete(m, "experimental")
	delete(m, "log")
	if restricted(m) {
		return nil, errors.New("控制台不支持外部文件与插件，请使用独立核心验证可信配置")
	}
	var port int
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
				if port == 0 || entry["type"] == "mixed" {
					port = int(num)
				}
			default:
				return nil, errors.New("仅支持 mixed、HTTP、SOCKS 和 TUN 入站")
			}
			if setting, exists := entry["set_system_proxy"]; exists && setting != false && !in.AllowSystemProxy {
				return nil, errors.New("请明确确认修改系统代理")
			}
		}
	}
	ln, err := localListener(0)
	if err != nil {
		return nil, errors.New("无法分配内核控制端口")
	}
	defer ln.Close()
	t := &target{address: ln.Addr().String(), secret: randomToken(), port: port, pool: newPool(), probe: in.Probe}
	if err := t.pool.ruleMirror(m); err != nil {
		t.dispose()
		return nil, err
	}
	if err := t.pool.configure(m, in.Plans); err != nil {
		t.dispose()
		return nil, err
	}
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
func (c *console) start(t *target) bool {
	p := &process{target: t, cmd: t.command(context.Background(), c.core, "run"), done: make(chan struct{})}
	if p.cmd.Start() != nil {
		return false
	}
	go func() {
		_ = p.cmd.Wait()
		close(p.done)
		c.mu.Lock()
		active := c.running == p
		if active {
			c.running = nil
		}
		c.mu.Unlock()
		if active {
			p.dispose()
			c.event("内核意外退出，请检查代理端口、路由与权限")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-p.done:
			return false
		case <-ctx.Done():
			signalChild(p.cmd)
			select {
			case <-p.done:
			case <-time.After(2 * time.Second):
				_ = p.cmd.Process.Kill()
				<-p.done
			}
			return false
		case <-ticker.C:
			response, err := t.call(ctx, http.MethodGet, "/proxies", nil)
			if err == nil && json.Valid(response) {
				c.mu.Lock()
				select {
				case <-p.done:
					c.mu.Unlock()
					return false
				default:
				}
				c.running = p
				c.mu.Unlock()
				if t.probe && t.pool != nil {
					ctx, stop := context.WithCancel(t.pool.ctx)
					go func() { <-p.done; stop() }()
					t.pool.periodicProbes(ctx, 0)
				}
				c.event("内核已启动，本地控制通道已就绪")
				return true
			}
		}
	}
}
func (c *console) apply(ctx context.Context, in configRequest, start bool) error {
	c.op.Lock()
	defer c.op.Unlock()
	if c.closed {
		return errors.New("控制台已退出")
	}
	if c.version == "" {
		return errors.New("未找到可用的 sing-box，请通过 --core 指定程序路径")
	}
	t, err := prepare(in)
	if err != nil {
		return err
	}
	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err = t.command(checkCtx, c.core, "check").Run(); err != nil {
		t.dispose()
		c.event("配置检查失败，未切换运行中的配置")
		return errors.New("内核配置检查失败，请检查协议、规则、DNS 与内核版本")
	}
	c.event("配置检查通过")
	if !start || ctx.Err() != nil {
		t.dispose()
		return ctx.Err()
	}
	old := c.stopCurrent()
	if c.start(t) {
		old.dispose()
		return nil
	}
	t.dispose()
	c.event("新配置未能启动")
	if old != nil {
		if c.start(old) {
			return errors.New("启动失败，已恢复上一份配置")
		}
		old.dispose()
		return errors.New("启动与回退均失败，请检查端口占用、内核及权限")
	}
	return errors.New("启动失败，请检查端口占用、内核是否支持 Clash API 及所需权限")
}

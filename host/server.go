//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

//go:embed infin.html
var page []byte

type server struct {
	host  string
	token string
	core  *console
	jobs  chan struct{}
}

func newServer(host string, c *console) *server {
	return &server{host: host, token: randomToken(), core: c, jobs: make(chan struct{}, 8)}
}

type result map[string]any

func reply(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, result{"ok": false, "error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, dest any) bool {
	ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || ct != "application/json" {
		fail(w, 415, "请使用 JSON")
		return false
	}
	reader := http.MaxBytesReader(w, r.Body, 8<<20)
	dec := json.NewDecoder(reader)
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if dec.Decode(dest) != nil || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, "请求无效或超过 8 MiB")
		return false
	}
	return true
}

var connectionID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func validTag(name string) bool {
	return len(name) > 0 && len(name) <= 512 && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\r\n\x00")
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; object-src 'none'")
	if r.Host != s.host || r.URL.IsAbs() || r.URL.RawPath != "" || r.URL.RawQuery != "" {
		fail(w, 400, "请求来源或路径无效")
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+s.host {
		fail(w, 403, "仅限本机控制台")
		return
	}
	if scope := r.Header.Get("Sec-Fetch-Site"); scope != "" && scope != "same-origin" && scope != "none" {
		fail(w, 403, "不允许跨站访问")
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.token)) != 1 {
		fail(w, 401, "会话已失效，请从终端中的新地址进入")
		return
	}

	c := s.core
	action := r.Method + " " + r.URL.Path
	switch action {
	case "GET /api/status":
		reply(w, 200, c.status())
		return
	case "GET /api/strategies":
		groups := []result{}
		if p := c.current(); p != nil && p.pool != nil {
			for _, engine := range p.pool.engines {
				groups = append(groups, engine.snapshot())
			}
		}
		reply(w, 200, result{"ok": true, "groups": groups})
		return
	case "GET /api/logs":
		reply(w, 200, result{"ok": true, "lines": c.logLines()})
		return
	case "POST /api/stop":
		c.stop(false)
		reply(w, 200, c.status())
		return
	}
	select {
	case s.jobs <- struct{}{}:
		defer func() { <-s.jobs }()
	default:
		fail(w, 429, "操作繁忙，请稍后重试")
		return
	}
	switch action {
	case "POST /api/check", "POST /api/start":
		var in configRequest
		if !decode(w, r, &in) {
			return
		}
		if err := c.apply(r.Context(), in, r.URL.Path == "/api/start"); err != nil {
			fail(w, 422, err.Error())
			return
		}
		reply(w, 200, c.status())
		return
	case "GET /api/release":
		// User-triggered metadata lookup. This route cannot install or execute anything.
		client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: managedRedirect}
		var buf bytes.Buffer
		var meta managedMetadata
		_, err := managedFetch(client, managedLatest, &buf, 4<<20)
		if err != nil || json.Unmarshal(buf.Bytes(), &meta) != nil || meta.Prerelease || meta.Draft || !regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(meta.Tag) {
			fail(w, 502, "未能读取官方发布信息")
			return
		}
		reply(w, 200, result{"ok": true, "tag_name": meta.Tag})
		return
	case "POST /api/smart":
		var req struct {
			Group, Node, Action string
			Seconds             int
		}
		if !decode(w, r, &req) {
			return
		}
		p := c.current()
		if p == nil || p.pool == nil {
			fail(w, 409, "请先启动内核")
			return
		}
		if err := p.pool.smartControl(r.Context(), req.Group, req.Action, req.Node, req.Seconds); err != nil {
			if err == errProbe {
				fail(w, 502, err.Error())
				return
			}
			fail(w, 400, "Smart 策略组、节点或操作参数无效")
			return
		}
		reply(w, 200, result{"ok": true})
		return
	case "POST /api/bandwidth":
		var input struct{ Name string }
		if !decode(w, r, &input) {
			return
		}
		p := c.current()
		if p == nil || p.pool == nil {
			fail(w, 409, "内核未启动")
			return
		}
		metrics, err := p.pool.bandwidth(r.Context(), input.Name)
		if err != nil {
			fail(w, 502, "下载未完成，请检查所选节点与测速站的连接")
			return
		}
		if speed, ok := metrics["bps"].(int64); ok && speed > 0 {
			for _, e := range p.pool.engines {
				if e.plan.Type == "smart" && slices.Contains(e.plan.Outbounds, input.Name) {
					e.recordSpeed(input.Name, speed)
				}
			}
		}
		reply(w, 200, metrics)
		return
	case "POST /api/fetch":
		var req struct{ URL string }
		if !decode(w, r, &req) {
			return
		}
		text, err := loadSubscription(r.Context(), req.URL)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		reply(w, 200, result{"ok": true, "text": text})
		return
	}
	var endpoint string
	var payload []byte
	method := r.Method
	switch action {
	case "GET /api/proxies", "GET /api/connections":
		endpoint = strings.TrimPrefix(r.URL.Path, "/api")
	case "PUT /api/select":
		var req struct{ Group, Name string }
		if !decode(w, r, &req) {
			return
		}
		if !validTag(req.Group) || len(req.Name) == 0 || len(req.Name) > 512 {
			fail(w, 400, "策略组或节点名称无效")
			return
		}
		endpoint = "/proxies/" + url.PathEscape(req.Group)
		payload, _ = json.Marshal(map[string]string{"name": req.Name})
	case "POST /api/delay":
		var req struct{ Name string }
		if !decode(w, r, &req) {
			return
		}
		if p := c.current(); p != nil && p.pool != nil && p.pool.users[req.Name] != "" {
			delay, err := p.pool.measureNode(r.Context(), req.Name)
			if err != nil {
				fail(w, 502, "延迟测试失败或超时")
				return
			}
			reply(w, 200, result{"ok": true, "delay": delay})
			return
		}
		if !validTag(req.Name) {
			fail(w, 400, "节点名称无效")
			return
		}
		method = http.MethodGet
		endpoint = "/proxies/" + url.PathEscape(req.Name) + "/delay?timeout=6000&url=" + url.QueryEscape("https://www.gstatic.com/generate_204")
	default:
		if !strings.HasPrefix(action, "DELETE /api/connections/") {
			fail(w, 404, "接口不存在")
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/connections/")
		if !connectionID.MatchString(id) {
			fail(w, 400, "无效的连接编号")
			return
		}
		endpoint = "/connections/" + id
	}
	p := c.current()
	if p == nil {
		fail(w, 409, "内核尚未启动")
		return
	}
	data, err := p.call(r.Context(), method, endpoint, payload)
	if err != nil {
		if action == "POST /api/delay" {
			fail(w, 502, "延迟测试失败或超时")
			return
		}
		fail(w, 502, "内核操作失败，请检查运行状态和所选策略")
		return
	}
	switch action {
	case "GET /api/proxies", "GET /api/connections":
		if !json.Valid(data) {
			fail(w, 502, "未收到有效的内核数据")
			return
		}
		reply(w, 200, json.RawMessage(data))
	case "POST /api/delay":
		var value struct{ Delay *int }
		if json.Unmarshal(data, &value) != nil || value.Delay == nil || *value.Delay < 0 {
			fail(w, 502, "无可用延迟")
			return
		}
		reply(w, 200, result{"ok": true, "delay": *value.Delay})
	default:
		if action == "PUT /api/select" {
			c.event("已切换策略组节点")
		} else {
			c.event("已关闭所选连接")
		}
		reply(w, 200, result{"ok": true})
	}
}

func openConsole(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	case "darwin":
		cmd = exec.Command("/usr/bin/open", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func runHost() error {
	core := flag.String("core", "sing-box", "sing-box 可执行程序的路径")
	managed := flag.Bool("managed-core", false, "使用已安装的受管内核，不联网")
	update := flag.Bool("auto-update", false, "启动控制台时检查并安装官方稳定版 sing-box 1.14.x，使用受管目录")
	rollback := flag.Bool("rollback-core", false, "切换到上一个受管内核版本，不联网")
	port := flag.Int("port", 0, "本地控制台端口，0 为随机分配")
	flag.BoolVar(&subscriptionDoH, "subscription-doh", false, "仅遇到模拟 DNS 地址时向 Cloudflare DoH 查询订阅域名，不含路径或密钥")
	open := flag.Bool("open", false, "在默认浏览器中打开控制台")
	desktop := flag.Bool("desktop", false, "托盘子进程模式。关闭菜单或标准输入时安全退出")
	profile := flag.String("profile", "", "启动控制台时载入受信任的 infin 运行方案（明文 JSON）")
	verify := flag.Bool("check-profile", false, "仅校验 --profile 指定的运行方案，不启动代理")
	grantTun := flag.Bool("allow-tun", false, "允许指定的运行方案创建 TUN")
	grantProxy := flag.Bool("allow-system-proxy", false, "允许指定的运行方案修改系统代理")
	flag.Parse()
	if *verify && *profile == "" {
		return errors.New("需指定 --profile 文件")
	}
	if flag.NArg() != 0 || *port < 0 || *port > 65535 {
		return errors.New("端口或启动参数无效")
	}
	usingManaged := *managed || *update || *rollback
	coreArg := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "core" {
			coreArg = true
		}
	})
	if (*update && *rollback) || (coreArg && usingManaged) {
		return errors.New("--core 不能与受管模式同时使用，更新与回退也不能同时执行")
	}
	l, err := localListener(*port)
	if err != nil {
		return errors.New("无法监听本机端口，请选用未被占用的端口")
	}
	defer l.Close()
	var detail string
	if usingManaged {
		if *update {
			fmt.Println("正在检查受管 sing-box 内核，首次安装需要下载官方发布包。")
		}
		path, info, problem := managedCore(*update, *rollback)
		detail = info
		if detail != "" {
			fmt.Println(detail)
		}
		if path == "" {
			if problem != nil {
				return problem
			}
			return errors.New("尚未安装受管内核。首次安装请使用 --auto-update 或另行指定 --core")
		}
		if problem != nil {
			fmt.Fprintln(os.Stderr, problem)
			detail = "未完成操作，本次继续使用先前的受管内核。"
		}
		*core = path
	}
	c := findCore(*core)
	c.managed = usingManaged
	c.autoUpdate = *update
	c.updateInfo = detail
	defer c.stop(true)
	if *profile != "" {
		doc, e := readProfile(*profile, *grantTun, *grantProxy)
		if e != nil {
			return e
		}
		if e = c.apply(context.Background(), doc, !*verify); e != nil {
			return e
		}
		if *verify {
			fmt.Println("infin 运行方案校验通过")
			return nil
		}
	}
	s := newServer(l.Addr().String(), c)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	web := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 55 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	c.event("本地控制台已启动")
	if c.version != "" {
		c.event("sing-box " + c.version + " 已就绪")
	} else {
		c.event("未检测到 sing-box，请通过 --core 指定程序路径")
	}
	if *desktop {
		go desktopPipe(os.Stdin, c, "http://"+s.host+"/#token="+s.token, stop)
		fmt.Println("infin-ready")
	} else {
		fmt.Printf("infin · 本地控制台\n请在本机浏览器中打开，地址含授权令牌，请勿分享。\nhttp://%s/#token=%s\n按 Ctrl+C 退出并停止本程序启动的内核。\n", s.host, s.token)
	}
	done := make(chan error, 1)
	go func() { done <- web.Serve(l) }()
	if *open {
		if err := openConsole("http://" + s.host + "/#token=" + s.token); err != nil {
			fmt.Println("请复制上方地址到本机浏览器。")
		}
	}
	select {
	case <-ctx.Done():
		_ = web.Close()
		<-done
	case err := <-done:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return errors.New("本地控制台未能运行")
		}
	}
	return nil
}

func main() {
	if err := runHost(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

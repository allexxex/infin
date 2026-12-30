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
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed infin.html
var page []byte

type server struct {
	headless   *serverWorkspace
	updates    serverUpdater
	versions   result
	lab        labController
	gateway    lanGateway
	mesh       meshController
	httpsDebug httpsDebugController
	usage      usageLedger
	resolver   subscriptionResolver
	desktop    bool
	native     nativeDesktop
	host       string
	token      string
	core       *console
	jobs       chan struct{}
	probeMu    sync.RWMutex // readers are active probe jobs, writer drains children at shutdown
	probeCtrl  probeControl
	starts     startControl
}

func newServer(host string, c *console) *server {
	return &server{versions: installedVersions(c), host: host, token: randomToken(), core: c, jobs: make(chan struct{}, 8), resolver: defaultSubscriptionResolver()}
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
	return decodeLimit(w, r, dest, 8)
}
func decodeLimit(w http.ResponseWriter, r *http.Request, dest any, mib int64) bool {
	ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || ct != "application/json" {
		fail(w, 415, "请使用 JSON")
		return false
	}
	reader := http.MaxBytesReader(w, r.Body, mib<<20)
	dec := json.NewDecoder(reader)
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if dec.Decode(dest) != nil || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, fmt.Sprintf("请求无效或超过 %d MiB", mib))
		return false
	}
	return true
}

var connectionID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var operationID = regexp.MustCompile("^[0-9a-f]{32}$")

// Register before waiting for any desktop or core lock. Callers without
// an ID retain the original API and cannot be cancelled by a later request.
func (s *server) beginStart(w http.ResponseWriter, r *http.Request, raw json.RawMessage) (*http.Request, func()) {
	var id string
	if json.Unmarshal(raw, &id) != nil || !operationID.MatchString(id) {
		fail(w, 400, "启动请求编号无效")
		return nil, nil
	}
	ctx, finish := s.starts.begin(r.Context(), id)
	if ctx == nil {
		fail(w, 409, "已有启动请求正在处理")
		return nil, nil
	}
	return r.WithContext(ctx), finish
}

func validTag(name string) bool {
	return len(name) > 0 && len(name) <= 512 && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\r\n\x00")
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; object-src 'none'")
	desktopPage := s.desktop && r.Method == http.MethodGet && r.URL.Path == "/" && r.URL.RawQuery == "desktop=1"
	if r.Host != s.host || r.URL.IsAbs() || r.URL.RawPath != "" || (r.URL.RawQuery != "" && !desktopPage) {
		fail(w, 400, "请求来源或路径无效")
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		body := page
		if s.headless != nil {
			body = s.headless.page
		}
		_, _ = w.Write(body)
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
		if s.headless != nil {
			fail(w, 401, "管理令牌无效，请在服务器上运行 ./infin-server token 后重新登录。")
			return
		}
		fail(w, 401, "会话已失效，请从终端中的新地址进入")
		return
	}

	c := s.core
	action := r.Method + " " + r.URL.Path
	if s.headless != nil {
		switch r.URL.Path {
		case "/api/server/update":
			if r.Method != http.MethodPost || s.updates == nil {
				fail(w, 404, "请从 infin-server 启动更新服务")
				return
			}
			var req struct{ Action string }
			if !decode(w, r, &req) {
				return
			}
			if err := s.updates.command(req.Action); err != nil {
				fail(w, 409, err.Error())
				return
			}
			reply(w, 200, s.status())
			return
		case "/api/gateway", "/api/mesh", "/api/lab", "/api/https-debug":
			fail(w, 403, "服务器模式未开放额外监听服务")
			return
		}
		switch action {
		case "GET /api/server/state", "POST /api/server/state", "POST /api/server/selection", "POST /api/start", "POST /api/stop":
			s.serveWorkspace(w, r, action)
			return
		}
	}
	switch action {
	case "GET /api/mesh", "POST /api/mesh":
		s.serveMesh(w, r)
		return
	case "GET /api/https-debug", "POST /api/https-debug":
		s.serveHTTPSDebug(w, r)
		return
	case "GET /api/lab", "POST /api/lab":
		s.serveLab(w, r)
		return
	case "GET /api/gateway", "POST /api/gateway":
		s.serveGateway(w, r)
		return
	case "POST /api/http-match":
		serveHTTPTrace(w, r)
		return
	case "POST /api/address-info":
		var query struct{ IP string }
		if !decode(w, r, &query) {
			return
		}
		ip, err := netip.ParseAddr(query.IP)
		if err != nil || ip.Zone() != "" {
			fail(w, 400, "请提供 IP 地址。")
			return
		}
		reply(w, 200, result{"ok": true, "region": infinRegion(ip), "asn": asnSite(query.IP)})
		return
	case "POST /api/dns-check":
		s.serveDNSCheck(w, r)
		return
	case "GET /api/resources", "DELETE /api/resources":
		reply(w, 200, c.resources.snapshot(r.Method == http.MethodDelete))
		return
	case "GET /api/usage", "POST /api/usage":
		s.serveUsage(w, r)
		return
	case "POST /api/probe/cancel":
		var req struct{ ID string }
		if !decode(w, r, &req) {
			return
		}
		reply(w, 200, result{"ok": true, "stopped": s.probeCtrl.stop(req.ID)})
		return
	case "GET /api/status":
		state := s.status()
		if stage := s.starts.currentStage(); stage != "" {
			state["startStage"] = stage
		}
		reply(w, 200, state)
		return
	case "POST /api/start/cancel":
		var req struct{ ID string }
		if !decode(w, r, &req) {
			return
		}
		if !operationID.MatchString(req.ID) {
			fail(w, 400, "启动请求编号无效")
			return
		}
		reply(w, 200, result{"ok": true, "cancelled": s.starts.abort(req.ID)})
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
		var pid int
		// The legacy CLI sends an empty body. A supplied guard is checked
		// inside the same critical section that stops the matching process.
		if r.ContentLength != 0 {
			var req *struct{ ExpectedPID json.RawMessage }
			if !decode(w, r, &req) {
				return
			}
			if req == nil || len(req.ExpectedPID) != 0 && (json.Unmarshal(req.ExpectedPID, &pid) != nil || pid <= 0) {
				fail(w, 400, "请指定有效的运行中内核进程编号")
				return
			}
		}
		if err := c.stopIfCurrent(r.Context(), pid); err != nil {
			fail(w, 409, err.Error())
			return
		}
		reply(w, 200, s.status())
		return
	}
	select {
	case s.jobs <- struct{}{}:
		defer func() { <-s.jobs }()
	default:
		fail(w, 429, "操作繁忙，请稍后重试")
		return
	}
	if action == "POST /api/start" || action == "POST /api/desktop/apply" {
		// Validation, replacement and a possible rollback can together exceed
		// the normal response deadline. Keep the short limit for other routes.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(95 * time.Second))
	}
	if strings.HasPrefix(r.URL.Path, "/api/desktop/") {
		if !s.desktop || runtime.GOOS != "windows" {
			fail(w, 404, "接口不存在")
			return
		}
		s.serveNative(w, r, action)
		return
	}
	switch action {
	case "GET /api/rule-notices", "DELETE /api/rule-notices":
		p := c.current()
		if p == nil || !p.hot.enabled {
			fail(w, 409, "请先启动增强内核")
			return
		}
		if !p.hot.notices.Load() {
			reply(w, 200, result{"ok": true, "rows": []any{}})
			return
		}
		generation := p.hot.revision.Load()
		b, err := p.call(r.Context(), r.Method, "/infin/rule-notices", nil)
		var page struct {
			Rows []struct {
				ID   uint64 `json:"id"`
				At   int64  `json:"at"`
				Rule int    `json:"rule"`
				Text string `json:"text"`
				DNS  bool   `json:"dns"`
			}
			Generation uint64
		}
		if err != nil || json.Unmarshal(b, &page) != nil || len(page.Rows) > 32 || page.Rows == nil {
			fail(w, 502, "无法读取本机规则提醒")
			return
		}
		if c.current() != p || page.Generation != generation || generation != p.hot.revision.Load() {
			fail(w, 409, "运行规则已更改，请刷新")
			return
		}
		reply(w, 200, result{"ok": true, "rows": page.Rows, "generation": generation, "pid": p.cmd.Process.Pid})
		return
	case "GET /api/connections", "GET /api/history", "DELETE /api/history":
		p := c.current()
		if p == nil {
			fail(w, 409, "内核尚未启动")
			return
		}
		history := r.URL.Path == "/api/history"
		if history && !p.hot.enabled {
			fail(w, 409, "当前内核不提供已结束连接记录")
			return
		}
		if r.Method == http.MethodDelete {
			open, err := p.connections(r.Context(), false)
			if err != nil {
				fail(w, 502, "无法核对运行连接")
				return
			}
			if _, err = p.call(r.Context(), "DELETE", "/infin/history", nil); err != nil {
				fail(w, 502, "清除记录失败")
				return
			}
			keep := map[string]bool{}
			for _, row := range arr(open["connections"]) {
				id, _ := asMap(row)["id"].(string)
				keep[id] = true
			}
			if p.pool != nil {
				p.pool.flows.clear(keep)
			}
			reply(w, 200, result{"ok": true})
			return
		}
		stats, err := p.connections(r.Context(), history)
		if err != nil {
			fail(w, 502, "无法读取连接记录")
			return
		}
		reply(w, 200, stats)
		return
	case "POST /api/probe":
		s.serveProbe(w, r)
		return
	case "POST /api/check", "POST /api/start":
		var in struct {
			configRequest
			OperationID json.RawMessage
			ExpectedPID json.RawMessage
			HotOnly     bool
		}
		if !decode(w, r, &in) {
			return
		}
		start := r.URL.Path == "/api/start"
		if s.headless != nil && (in.AllowTun || in.AllowSystemProxy) {
			fail(w, 403, "服务器模式只支持本机代理端口")
			return
		}
		var pid int
		if len(in.ExpectedPID) != 0 && (!start || json.Unmarshal(in.ExpectedPID, &pid) != nil || pid <= 0) {
			fail(w, 400, "请指定有效的运行中内核进程编号")
			return
		}
		if in.HotOnly && pid <= 0 {
			fail(w, 400, "仅支持已启动的内核")
			return
		}
		if len(in.OperationID) != 0 {
			if !start {
				fail(w, 400, "仅启动时可以指定请求编号")
				return
			}
			var finish func()
			r, finish = s.beginStart(w, r, in.OperationID)
			if r == nil {
				return
			}
			defer finish()
			in.startStopped = pid == 0
		}
		in.configRequest.HotOnly = in.HotOnly
		if err := c.applyIfCurrent(r.Context(), in.configRequest, start, pid, nil); err != nil {
			if errors.Is(err, errCoreChanged) {
				fail(w, 409, err.Error())
				return
			}
			fail(w, 422, err.Error())
			return
		}
		reply(w, 200, s.status())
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
	case "POST /api/smart/explain":
		var req struct {
			Group, Host, Network string
			PID                  *int
		}
		if !decode(w, r, &req) {
			return
		}
		if req.Group == "" || len(req.Group) > 512 || strings.ContainsAny(req.Group, "\r\n\x00") || (req.PID != nil && *req.PID <= 0) {
			fail(w, 400, "策略组或内核进程编号无效")
			return
		}
		p := c.current()
		if p == nil || p.target == nil || p.pool == nil || p.cmd == nil || p.cmd.Process == nil {
			fail(w, 409, "请先启动内核")
			return
		}
		pid := p.cmd.Process.Pid
		if req.PID != nil && *req.PID != pid {
			fail(w, 409, "内核已切换，请刷新后重试")
			return
		}
		for _, e := range p.pool.engines {
			if e.plan.Tag != req.Group || e.plan.Type != "smart" {
				continue
			}
			preview, err := e.explain(req.Network, req.Host)
			if err != nil {
				fail(w, 400, err.Error())
				return
			}
			if c.current() != p {
				fail(w, 409, "内核已切换，请刷新后重试")
				return
			}
			preview["pid"] = pid
			reply(w, 200, preview)
			return
		}
		fail(w, 400, "请选择运行中的 Smart 策略组")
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
		scope := beginProbeScope(r.Context())
		defer scope.close()
		metrics, err := p.pool.bandwidth(scope.ctx, input.Name)
		if scope.stale(w, c, p) {
			return
		}
		if err != nil {
			fail(w, 502, "下载未完成，请检查所选节点与测速站的连接")
			return
		}
		p.pool.recordProbeSpeed(input.Name, metrics, scope.started)
		stampMeasurement(metrics, scope.key)
		reply(w, 200, metrics)
		return
	case "POST /api/fetch":
		var req struct {
			URL                string
			SubscriptionDoH    bool   `json:"subscriptionDoh"`
			SubscriptionClient string `json:"subscriptionClient"`
		}
		if !decode(w, r, &req) {
			return
		}
		text, err := s.resolver.load(r.Context(), req.URL, req.SubscriptionDoH, req.SubscriptionClient)
		if errors.Is(err, errFakeDNS) {
			reply(w, 422, result{"ok": false, "error": errFakeDNS.Error(), "code": "fake_dns"})
			return
		}
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		reply(w, 200, result{"ok": true, "text": text})
		return
	}
	var delayScope *probeScope
	var networkPID int
	var endpoint string
	var payload []byte
	method := r.Method
	switch action {
	case "GET /api/proxies":
		endpoint = strings.TrimPrefix(r.URL.Path, "/api")
	case "PUT /api/select":
		var req struct {
			Group, Name string
			Seconds     *int
			PID         int
		}
		if !decode(w, r, &req) {
			return
		}
		if s.headless != nil && req.Seconds == nil {
			fail(w, 400, "请通过服务器工作区保存节点选择")
			return
		}
		if !validTag(req.Group) || len(req.Name) > 512 || strings.ContainsAny(req.Name, "\r\n\x00") || (req.Seconds == nil && req.Name == "") {
			fail(w, 400, "策略组或节点名称无效")
			return
		}
		endpoint = "/proxies/" + url.PathEscape(req.Group)
		if req.Seconds != nil {
			if !c.enhanced || req.PID <= 0 || *req.Seconds < 0 || *req.Seconds > 86400 || (*req.Seconds == 0) != (req.Name == "") {
				fail(w, 400, "请核对网络策略、临时出口和有效时长")
				return
			}
			networkPID = req.PID
			payload, _ = json.Marshal(map[string]any{"name": req.Name, "infin_seconds": *req.Seconds})
		} else {
			payload, _ = json.Marshal(map[string]string{"name": req.Name})
		}
	case "POST /api/delay":
		var req struct{ Name string }
		if !decode(w, r, &req) {
			return
		}
		delayScope = beginProbeScope(r.Context())
		defer delayScope.close()
		if p := c.current(); p != nil && p.pool != nil && p.pool.users[req.Name] != "" {
			delay, err := p.pool.measureNode(delayScope.ctx, req.Name)
			if delayScope.stale(w, c, p) {
				return
			}
			if err != nil {
				fail(w, 502, "延迟测试失败或超时")
				return
			}
			row := result{"ok": true}
			delay.writeTo(row)
			stampMeasurement(row, delayScope.key)
			reply(w, 200, row)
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
	if networkPID != 0 && (p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid != networkPID) {
		fail(w, 409, "内核已切换，请刷新后重试")
		return
	}
	requestCtx := r.Context()
	if delayScope != nil {
		requestCtx = delayScope.ctx
	}
	data, err := p.call(requestCtx, method, endpoint, payload)
	if networkPID != 0 && c.current() != p {
		fail(w, 409, "内核已切换，请刷新后重试")
		return
	}
	if delayScope != nil && delayScope.stale(w, c, p) {
		return
	}
	if err != nil {
		if action == "POST /api/delay" {
			fail(w, 502, "延迟测试失败或超时")
			return
		}
		fail(w, 502, "内核操作失败，请检查运行状态和所选策略")
		return
	}
	switch action {
	case "GET /api/proxies":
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
	if runtime.GOOS == "linux" && len(os.Args) == 2 && os.Args[1] == "--server-version" {
		fmt.Println(serverVersion)
		return nil
	}
	if runtime.GOOS == "windows" && len(os.Args) == 2 && os.Args[1] == "--finish-app-update" {
		return finishAppUpdate()
	}
	core := flag.String("core", "sing-box", "sing-box 可执行程序的路径")
	managed := flag.Bool("managed-core", false, "使用已安装的受管内核，不联网")
	update := flag.Bool("auto-update", false, "启动控制台时检查并安装官方稳定版 sing-box 1.14.x，使用受管目录")
	rollback := flag.Bool("rollback-core", false, "切换到上一个受管内核版本，不联网")
	port := flag.Int("port", 0, "本地控制台端口，0 为随机分配")
	serverDir := flag.String("server-dir", "", "Linux 无头 Web 服务的专用私有目录，默认监听 127.0.0.1:18652")
	flag.BoolVar(&subscriptionDoH, "subscription-doh", false, "仅遇到模拟 DNS 地址时向 Cloudflare DoH 查询订阅域名，不含路径或密钥")
	open := flag.Bool("open", false, "在默认浏览器中打开控制台")
	desktop := flag.Bool("desktop", false, "桌面子进程模式。通过专用管道与应用通信，标准输入关闭时退出")
	profile := flag.String("profile", "", "启动控制台时载入受信任的 infin 运行方案（明文 JSON）")
	verify := flag.Bool("check-profile", false, "仅校验 --profile 指定的运行方案，不启动代理")
	grantTun := flag.Bool("allow-tun", false, "允许指定的运行方案创建 TUN")
	grantProxy := flag.Bool("allow-system-proxy", false, "允许指定的运行方案修改系统代理")
	flag.Parse()
	if *desktop && *open {
		return errors.New("桌面窗口和外部浏览器请分别启动")
	}
	if *verify && *profile == "" {
		return errors.New("需指定 --profile 文件")
	}
	if flag.NArg() != 0 || *port < 0 || *port > 65535 {
		return errors.New("端口或启动参数无效")
	}
	usingManaged := *managed || *update || *rollback
	if *serverDir != "" {
		if runtime.GOOS != "linux" || *desktop || *open || *profile != "" || *grantTun || *grantProxy || usingManaged {
			return errors.New("--server-dir 只适用于 Linux，不能与桌面、自动打开、运行方案、额外网络授权或受管内核同时使用")
		}
		if *port == 0 {
			*port = 18652
		}
	}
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
	configDir, _ := os.UserConfigDir()
	var workspace *serverWorkspace
	if *serverDir != "" {
		workspace, err = openServerWorkspace(*serverDir)
		if err != nil {
			return err
		}
		defer workspace.lock.Close()
		configDir = workspace.dir
	}
	c.resources.init(configDir)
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
	var restart <-chan func() error
	if workspace != nil {
		s.headless, s.token = workspace, workspace.token
		s.versions["app"] = serverVersion
		workspace.resume(ctx, c)
		if startServerUpdater != nil {
			s.updates, restart = startServerUpdater(ctx, s)
			if s.updates != nil {
				defer s.updates.close()
			}
		}
	}
	s.usage.init(ctx, c, configDir)
	s.gateway.init(configDir)
	defer s.gateway.stop()
	defer s.lab.stop()
	defer s.mesh.stop()
	defer s.httpsDebug.stop()
	web := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 55 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	web.BaseContext = func(net.Listener) context.Context { return ctx }
	defer func() {
		// Stop temporary measurements and reap their children before exiting.
		stop()
		s.probeMu.Lock()
		s.probeMu.Unlock()
	}()
	c.event("本地控制台已启动")
	if c.version != "" {
		c.event("sing-box " + c.version + " 已就绪")
	} else {
		c.event("未检测到 sing-box，请通过 --core 指定程序路径")
	}
	if workspace != nil {
		fmt.Printf("infin Server %s · http://%s/ · 管理令牌请运行 ./infin-server token 查看\n", serverVersion, s.host)
	} else if *desktop {
		s.desktop = true
		s.startAppUpdater(ctx)
		go desktopPipe(os.Stdin, os.Stdout, c, "http://"+s.host+"/?desktop=1#token="+s.token, stop)
		fmt.Println("infin-ready")
	} else {
		if *profile == "" {
			go checkTerminalUpdate()
		}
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
	case restartServer = <-restart:
		stop()
		_ = web.Close()
		<-done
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
	err := runHost()
	if err == nil && restartServer != nil {
		err = restartServer()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

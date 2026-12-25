// Build together with a staged copy of the shared console sources.
// Only private stdio pipes are used. No HTTP console listens on Android.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"infin.local/console/internal/mactun"
)

func attachAndroidDiagnostics(c *console, p *process) {
	p.tunLog = mactun.NewCoreDiagnostics(func(kind string) { c.event("Android 网络 · " + kind) })
	p.cmd.Stdout, p.cmd.Stderr = p.tunLog, p.tunLog
}

type androidRequest struct {
	ID            int
	Interrupt     string
	NetworkChange uint64
	MobileLink    json.RawMessage
	Method        string
	Path          string
	Data          json.RawMessage
	VPNDomains    bool
	// Injected by the Activity after receiving a local start request.
	VPN *struct {
		Port int
		Key  string
	}
}

var allowedPath = regexp.MustCompile("^(status|history|lab|gateway|mesh|https-debug|dns-check|address-info|http-match|rule-notices|resources|usage|logs|bandwidth|probe|probe/cancel|strategies|smart|smart/explain|check|start|stop|fetch|release|connections(/[a-zA-Z0-9_-]{1,128})?|proxies|select|delay)$")

func dispatchAndroid(ctx context.Context, s *server, msg androidRequest) (result any) {
	defer func() {
		if recover() != nil {
			result = map[string]any{"ok": false, "error": "操作未完成"}
		}
	}()
	if !allowedPath.MatchString(msg.Path) {
		return map[string]any{"ok": false, "error": "不支持的接口"}
	}
	switch msg.Method {
	case "GET", "POST", "DELETE", "PUT":
	default:
		return map[string]any{"ok": false, "error": "不支持的请求"}
	}
	if msg.Path == "start" || msg.Path == "check" {
		// Forward the optional running-process guard for a live profile import,
		// including when the VPN listener is added before the API call.
		var in struct {
			configRequest
			HotOnly     bool            `json:"hotOnly,omitempty"`
			ExpectedPID json.RawMessage `json:"expectedPID,omitempty"`
		}
		dec := json.NewDecoder(bytes.NewReader(msg.Data))
		dec.UseNumber()
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || in.AllowSystemProxy || in.AllowTun {
			return map[string]any{"ok": false, "error": "请关闭桌面 TUN 和系统代理，启动后可另行授权 Android VPN。"}
		}
		if msg.VPN != nil && msg.Path == "start" {
			ep := msg.VPN
			if ep.Port < 1024 || ep.Port > 65535 || !regexp.MustCompile("^[a-f0-9]{32}$").MatchString(ep.Key) {
				return map[string]any{"ok": false, "error": "VPN 本机端口无效"}
			}
			ins, ok := in.Config["inbounds"].([]any)
			if !ok {
				return map[string]any{"ok": false, "error": "请先设置混合端口"}
			}
			const tag = "infin-android-vpn"
			in.Config["inbounds"] = append(ins, map[string]any{
				"type": "socks", "tag": tag, "listen": "127.0.0.1", "listen_port": ep.Port,
				"users": []any{map[string]string{"username": "infin", "password": ep.Key}},
			})
			route, _ := in.Config["route"].(map[string]any)
			if route == nil {
				route = map[string]any{}
				in.Config["route"] = route
			}
			rules, _ := route["rules"].([]any)
			route["rules"] = append([]any{map[string]any{"inbound": tag, "port": 53, "action": "hijack-dns"}}, rules...)
		}
		if os.Getenv("INFIN_ANDROID_X86") == "1" {
			tuneAndroidX86(in.Config)
		}
		if msg.VPNDomains && msg.VPN != nil && msg.Path == "start" {
			androidVPNDomains(in.Config)
		}
		msg.Data, _ = json.Marshal(in)
	}
	req, err := http.NewRequestWithContext(ctx, msg.Method, "/api/"+msg.Path, bytes.NewReader(msg.Data))
	if err != nil {
		return map[string]any{"ok": false, "error": "请求无效"}
	}
	req.Host = s.host
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	data := w.Body.Bytes()
	if !json.Valid(data) || len(data) > 12<<20 {
		return map[string]any{"ok": false, "error": "返回内容无效或过大"}
	}
	return json.RawMessage(data)
}

func main() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	core := filepath.Join(filepath.Dir(exe), "libsingbox.so")
	c := findCore(core)
	defer c.stop(true)
	if c.version != "" {
		c.event("Android 内核 " + c.version + " 已就绪")
	}
	s := newServer("infin.local", c)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	configDir, _ := os.UserConfigDir()
	c.resources.init(configDir)
	s.usage.init(ctx, c, configDir)
	s.gateway.init(configDir)
	defer s.gateway.stop()
	defer s.lab.stop()
	defer s.mesh.stop()
	defer s.httpsDebug.stop()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 8192), 10<<20)
	out := json.NewEncoder(os.Stdout)
	// Exactly one solicited response is outstanding. A cancel notification is
	// write-only and can arrive while that request owns the stdio read side.
	var done chan struct{}
	var interrupt context.CancelFunc
	var job string
	finish := func(shutdown bool) {
		if done == nil {
			return
		}
		if shutdown {
			interrupt()
		}
		<-done
		interrupt()
		job, done, interrupt = "", nil, nil
	}
	defer finish(true)
	for scanner.Scan() {
		var msg androidRequest
		d := json.NewDecoder(strings.NewReader(scanner.Text()))
		d.DisallowUnknownFields()
		valid := d.Decode(&msg) == nil
		if valid && msg.ID == 0 && msg.NetworkChange != 0 {
			androidLinks.update(msg.NetworkChange, msg.MobileLink)
			if msg.NetworkChange > mobileNetwork.Load() {
				mobileNetwork.Store(msg.NetworkChange)
				signalMobileNetwork()
			}
			continue
		}
		if valid && msg.ID == 0 && msg.Interrupt != "" {
			if done != nil && job == msg.Interrupt {
				interrupt()
			}
			continue
		}
		finish(false)
		if !valid || msg.ID < 1 || msg.NetworkChange != 0 || msg.MobileLink != nil || msg.Interrupt != "" {
			if out.Encode(map[string]any{"ok": false, "error": "请求格式错误"}) != nil {
				return
			}
			continue
		}
		// Keep reading network notifications even during DNS, legacy delay
		// and bandwidth requests. finish serializes all solicited responses.
		if msg.Path == "probe" && msg.Method == "POST" {
			var request struct{ ID string }
			if json.Unmarshal(msg.Data, &request) == nil && connectionID.MatchString(request.ID) {
				job = request.ID
			}
		}
		child, stop := context.WithCancel(ctx)
		wait := make(chan struct{})
		done, interrupt = wait, stop
		go func() {
			defer close(wait)
			_ = out.Encode(dispatchAndroid(child, s, msg))
		}()
	}
}

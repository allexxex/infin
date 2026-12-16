// Build together with a staged copy of the shared console sources.
// Only private stdio pipes are used. No HTTP console listens on Android.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type androidRequest struct {
	ID     int
	Method string
	Path   string
	Data   json.RawMessage
	// Injected by the Activity after receiving a local start request.
	VPN *struct {
		Port int
		Key  string
	}
}

var allowedPath = regexp.MustCompile("^(status|logs|bandwidth|strategies|smart|check|start|stop|fetch|release|connections(/[a-zA-Z0-9_-]{1,128})?|proxies|select|delay)$")

func dispatchAndroid(s *server, msg androidRequest) (result any) {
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
		var in configRequest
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
			msg.Data, _ = json.Marshal(in)
		}
	}
	req, err := http.NewRequest(msg.Method, "/api/"+msg.Path, bytes.NewReader(msg.Data))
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
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 8192), 10<<20)
	out := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var msg androidRequest
		d := json.NewDecoder(strings.NewReader(scanner.Text()))
		d.DisallowUnknownFields()
		if d.Decode(&msg) != nil || msg.ID < 1 {
			if out.Encode(map[string]any{"ok": false, "error": "请求格式错误"}) != nil {
				return
			}
			continue
		}
		if out.Encode(dispatchAndroid(s, msg)) != nil {
			return
		}
	}
}

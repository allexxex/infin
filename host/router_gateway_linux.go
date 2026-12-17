//go:build infin_router

package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// No management HTTP endpoint. Only the local root CLI can open the socket.
// Pairing creates the device key in that CLI. The router receives only a
// public key and sends back the public half of a WireGuard profile.
const routerGateSock = "/var/run/infin-router/gateway.sock"
const routerGateBase = "/etc/infin-router"
const routerGateMax = 8192

type routerGrant struct {
	Bind                                              string
	Port                                              int
	Label, Public, Mode, Node, Target, DNS, Transport string
	Ports                                             []int
	Minutes                                           int
}
type routerGateCommand struct {
	Action  string
	Value   string
	Minutes int
	Grant   *routerGrant
}

var errGateCLI = errors.New("gateway status | pair NEW_FILE < grant.json | start [resume] | stop | pause|resume|revoke ID | renew ID MINUTES | trust PROOF | forget REVISION")
var errGateIPC = errors.New("无法连接本机设备接入服务，请先启动动态运行方案并核对服务状态")
var errGateOutput = errors.New("无法安全创建配对文件，请指定一个不存在的新文件")

func setupGatewayChild(cmd *exec.Cmd) {
	setupChild(cmd)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}

// LAN mode is governed by a different source-IP allowlist. Never connect a
// WireGuard peer through that listener or synthesize the router's own IP.
func routerLoopbackPort(cfg map[string]any) int {
	in := arr(cfg["inbounds"])
	if len(in) != 1 {
		return 0
	}
	listener := asMap(in[0])
	if listener["type"] != "mixed" || listener["listen"] != "127.0.0.1" || listener["users"] != nil {
		return 0
	}
	p, err := strconv.Atoi(fmt.Sprint(listener["listen_port"]))
	if err != nil || p < 1024 || p > 65535 {
		return 0
	}
	return p
}

func trustedRouterDir(dir string) bool {
	st, err := os.Lstat(dir)
	return err == nil && st.IsDir() && st.Mode().Perm()&0077 == 0 && st.Sys().(*syscall.Stat_t).Uid == 0
}
func routerGatewayStore(dir string) (string, error) {
	if !trustedRouterDir(dir) {
		return "", errLocalKeys
	}
	sub := filepath.Join(dir, "gateway")
	if err := os.Mkdir(sub, 0700); err != nil && !os.IsExist(err) {
		return "", errLocalKeys
	}
	if !trustedRouterDir(sub) {
		return "", errLocalKeys
	}
	return filepath.Join(sub, "gateway.bin"), nil
}
func startRouterGateway(cmd *exec.Cmd, pool *pool, port int) (func(), error) {
	parent := &process{target: &target{pool: pool, port: port}, cmd: cmd, done: make(chan struct{})}
	g := &lanGateway{}
	var c *console
	var serial sync.Mutex
	closeSocket, err := listenRouterControl(routerGateSock, routerGateMax, func(d *json.Decoder) result {
		var q routerGateCommand
		if d.Decode(&q) != nil || !q.valid() {
			return result{"ok": false, "error": "设备接入命令无效"}
		}
		serial.Lock()
		defer serial.Unlock()
		if pool.ctx.Err() != nil {
			return nil
		}
		if c == nil {
			path, e := routerGatewayStore(routerGateBase)
			if e != nil {
				return result{"ok": false, "error": e.Error()}
			}
			g.path = path
			c = findCore("/usr/bin/sing-box")
			c.running = parent
		}
		data, e := q.run(g, c)
		if e != nil {
			return result{"ok": false, "error": e.Error()}
		}
		return data
	})
	if err != nil {
		return nil, err
	}
	return func() { close(parent.done); closeSocket(); g.stop() }, nil
}
func routerID(s string) bool {
	if len(s) != 32 {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func (q routerGateCommand) valid() bool {
	if q.Action != "pair" && q.Grant != nil || q.Action != "renew" && q.Minutes != 0 {
		return false
	}
	switch q.Action {
	case "status", "stop":
		return q.Value == ""
	case "start":
		return q.Value == "" || q.Value == "resume"
	case "pair":
		return q.Value == "" && q.Grant != nil && validWireKey(q.Grant.Public)
	case "renew":
		return routerID(q.Value) && q.Minutes >= 0 && q.Minutes <= 525600
	case "pause", "resume", "revoke", "trust", "forget":
		return routerID(q.Value)
	}
	return false
}
func (q routerGateCommand) run(g *lanGateway, c *console) (result, error) {
	if !q.valid() {
		return nil, errGateCLI
	}
	if q.Action == "status" || q.Action == "stop" {
		return g.handle(gatewayRequest{Action: q.Action}, c)
	}
	state, err := g.handle(gatewayRequest{Action: "status"}, c)
	if err != nil {
		return nil, err
	}
	if state["upgradePending"] == true {
		return nil, errLocalKeys
	}
	req := gatewayRequest{Action: q.Action, Confirm: true, ExpectedPID: state["pid"].(int), Revision: state["revision"].(string)}
	if req.ExpectedPID <= 0 {
		return nil, errCoreChanged
	}
	switch q.Action {
	case "pair":
		if !c.enhanced {
			return nil, errGatewayStart
		}
		a := q.Grant
		req.Bind, req.Port, req.Public, req.Label = a.Bind, a.Port, a.Public, a.Label
		req.Mode, req.Node, req.Target, req.DNS = a.Mode, a.Node, a.Target, a.DNS
		req.Transport, req.Ports, req.Minutes = a.Transport, a.Ports, a.Minutes
		if req.Mode == "rules" {
			if p := c.current(); p == nil || p.port == 0 {
				return nil, errors.New("配对使用当前规则需要仅本机监听的代理。LAN 代理开启时请选择固定节点或限定服务")
			}
		}
	case "start", "trust":
		req.Port = state["port"].(int)
		req.Bind = state["bind"].(string)
		if q.Action == "trust" {
			req.NetworkProof = q.Value
		} else {
			req.Resume = q.Value == "resume"
		}
	case "forget":
		if q.Value != req.Revision {
			return nil, errPeerChanged
		}
	default:
		req.ID, req.Minutes = q.Value, q.Minutes
	}
	return g.handle(req, c)
}

func routerGateExchange(q routerGateCommand) (result, error) {
	return routerGateExchangeAt(routerGateSock, q)
}
func routerGateExchangeAt(address string, q routerGateCommand) (result, error) {
	if !q.valid() {
		return nil, errGateCLI
	}
	if !trustedRouterDir(filepath.Dir(address)) {
		return nil, errGateIPC
	}
	st, e := os.Lstat(address)
	if e != nil || st.Mode()&os.ModeSocket == 0 || st.Mode().Perm()&0077 != 0 || st.Sys().(*syscall.Stat_t).Uid != 0 {
		return nil, errGateIPC
	}
	b, e := json.Marshal(q)
	if e != nil || len(b)+1 > routerGateMax {
		return nil, errGateCLI
	}
	conn, e := net.DialTimeout("unix", address, 2*time.Second)
	if e != nil {
		return nil, errGateIPC
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(22 * time.Second))
	if _, e = conn.Write(append(b, '\n')); e != nil {
		return nil, errGateIPC
	}
	var reply result
	dec := json.NewDecoder(io.LimitReader(conn, 1<<20))
	dec.UseNumber()
	if dec.Decode(&reply) != nil {
		return nil, errGateIPC
	}
	if reply["ok"] != true {
		if msg, _ := reply["error"].(string); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, errGateIPC
	}
	return reply, nil
}

func routerGateParse(args []string, in io.Reader) (routerGateCommand, string, string, error) {
	var q routerGateCommand
	if len(args) < 1 || len(args) > 3 {
		return q, "", "", errGateCLI
	}
	q.Action = args[0]
	var file, key string
	switch q.Action {
	case "pair":
		if len(args) != 2 {
			return q, "", "", errGateCLI
		}
		file = args[1]
		data, e := io.ReadAll(io.LimitReader(in, routerGateMax+1))
		if e != nil || len(data) > routerGateMax || file == "" {
			return q, "", "", errGateCLI
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		a := new(routerGrant)
		if d.Decode(a) != nil || d.Decode(new(any)) != io.EOF {
			return q, "", "", errGateCLI
		}
		if a.Public == "" {
			key, a.Public, e = wireKey()
			if e != nil {
				return q, "", "", errLocalKeys
			}
		}
		q.Grant = a
	case "renew":
		if len(args) != 3 {
			return q, "", "", errGateCLI
		}
		n, e := strconv.Atoi(args[2])
		if e != nil {
			return q, "", "", errGateCLI
		}
		q.Value, q.Minutes = args[1], n
	case "pause", "resume", "revoke", "trust", "forget":
		if len(args) != 2 {
			return q, "", "", errGateCLI
		}
		q.Value = args[1]
	case "start":
		if len(args) == 2 && args[1] == "resume" {
			q.Value = args[1]
		} else if len(args) != 1 {
			return q, "", "", errGateCLI
		}
	default:
		if len(args) != 1 {
			return q, "", "", errGateCLI
		}
	}
	if !q.valid() {
		return q, "", "", errGateCLI
	}
	return q, file, key, nil
}

// Reserve a new 0600 file before granting access. On a secret write failure,
// attempt to revoke that exact peer. Never send the file name to the daemon.
func pairRouterDevice(call func(routerGateCommand) (result, error), q routerGateCommand, file, key string) (result, error) {
	f, e := os.OpenFile(file, os.O_EXCL|os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return nil, errGateOutput
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
		f.Close()
		return nil, errGateOutput
	}
	saved := false
	defer func() {
		if !saved {
			f.Close()
			if now, e := os.Lstat(file); e == nil && os.SameFile(st, now) {
				_ = os.Remove(file)
			}
		}
	}()
	out, e := call(q)
	if e != nil {
		return nil, e
	}
	id, _ := out["id"].(string)
	profile, _ := out["profile"].(string)
	delete(out, "profile")
	if !routerID(id) || out["ownKey"] != true || !strings.HasPrefix(profile, "[Interface]\nAddress = ") || strings.Contains(profile, "PrivateKey") {
		e = errGateIPC
	} else {
		if key != "" {
			profile = strings.Replace(profile, "[Interface]\n", "[Interface]\nPrivateKey = "+key+"\n", 1)
			out["ownKey"] = false
		}
		if _, e = io.WriteString(f, profile); e == nil {
			e = f.Sync()
		}
		if ce := f.Close(); ce != nil {
			e = ce
		}
		if now, se := os.Lstat(file); se != nil || !os.SameFile(st, now) || now.Mode().Perm() != 0600 {
			e = errGateOutput
		}
	}
	if e != nil {
		if _, revokeErr := call(routerGateCommand{Action: "revoke", Value: id}); revokeErr != nil {
			return nil, errors.New("未保存设备文件，无法确认已撤销。请立即检查 gateway status 中的设备列表")
		}
		return nil, errGateOutput
	}
	saved = true
	return out, nil
}
func runRouterGatewayClient(args []string) error {
	if os.Geteuid() != 0 {
		return errors.New("设备配对仅限路由器本机管理员")
	}
	q, file, key, e := routerGateParse(args, os.Stdin)
	if e != nil {
		return e
	}
	var reply result
	if q.Action == "pair" {
		reply, e = pairRouterDevice(routerGateExchange, q, file, key)
	} else {
		reply, e = routerGateExchange(q)
	}
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(reply)
}

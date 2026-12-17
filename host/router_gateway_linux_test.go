//go:build linux && infin_router

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRouterGatewayValidation(t *testing.T) {
	id := strings.Repeat("1", 32)
	for _, args := range [][]string{{}, {"status", "anything"}, {"renew", id, "525601"}, {"renew", id, "-1"}, {"revoke", "1"}, {"pause", "foo"}, {"pair"}, {"start", "yes"}, {"trust", ""}, {"forget", "1"}, {"stop", "stop"}, {"unknown"}} {
		if _, _, _, e := routerGateParse(args, strings.NewReader("{}")); e == nil {
			t.Fatalf("accepted %s", args)
		}
	}
	for _, line := range []string{"", "null null", "{}{}", "{", strings.Repeat("a", 8200), "{\"private_key\":\"no\"}", "{\"confirm\":true}", "{\"public\":\"bad\"}"} {
		if _, _, _, e := routerGateParse([]string{"pair", "new"}, strings.NewReader(line)); e == nil {
			t.Fatal("invalid grant")
		}
	}
	for _, args := range [][]string{{"status"}, {"start", "resume"}, {"renew", id, "0"}, {"renew", id, "60"}, {"pause", id}, {"resume", id}, {"revoke", id}, {"trust", id}, {"stop"}, {"forget", id}} {
		if _, _, _, e := routerGateParse(args, nil); e != nil {
			t.Fatal(args, e)
		}
	}
	m := map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": 2080}
	cfg := map[string]any{"inbounds": []any{m}}
	if routerLoopbackPort(cfg) != 2080 {
		t.Fatal("port missing")
	}
	m["users"] = []any{"test"}
	if routerLoopbackPort(cfg) != 0 {
		t.Fatal("authenticated UCI port")
	}
	delete(m, "users")
	m["listen"] = "192.168.1.1"
	if routerLoopbackPort(cfg) != 0 {
		t.Fatal("LAN proxy is never a hidden route")
	}
}

const rtPairData = "{\"bind\":\"192.168.12.2/24\",\"port\":44444,\"label\":\"tv\",\"mode\":\"node\",\"node\":\"A\",\"minutes\":15,\"transport\":\"tcp\",\"ports\":[443]}"

func TestRouterGatewayReservation(t *testing.T) {
	temp := t.TempDir()
	file := filepath.Join(temp, "device.conf")
	q, _, private, e := routerGateParse([]string{"pair", file}, strings.NewReader(rtPairData))
	if e != nil || private == "" {
		t.Fatal("grant parse")
	}
	calls := 0
	call := func(q routerGateCommand) (result, error) { calls++; return nil, errPeer }
	if _, e = pairRouterDevice(call, q, file, private); !errors.Is(e, errPeer) || calls != 1 {
		t.Fatal("failed request")
	}
	if _, e = os.Stat(file); !os.IsNotExist(e) {
		t.Fatal("residue")
	}
	if os.WriteFile(file, []byte("keep"), 0600) != nil {
		t.Fatal("fixture")
	}
	link := filepath.Join(temp, "link")
	if os.Symlink(file, link) != nil {
		t.Fatal("fixture link")
	}
	for _, name := range []string{file, link, temp} {
		if _, e = pairRouterDevice(call, q, name, private); !errors.Is(e, errGateOutput) || calls != 1 {
			t.Fatal("overwritten target or extra grant")
		}
	}
	if data, e := os.ReadFile(file); e != nil || string(data) != "keep" {
		t.Fatal("lost file")
	}
	// A malformed daemon reply must not leave a granted but undisclosed identity.
	id := strings.Repeat("a", 32)
	revoked := false
	_, e = pairRouterDevice(func(req routerGateCommand) (result, error) {
		if req.Action == "revoke" && req.Value == id {
			revoked = true
			return result{}, nil
		}
		return result{"id": id, "profile": "projection failed"}, nil
	}, q, filepath.Join(temp, "incomplete"), private)
	if !revoked || e == nil {
		t.Fatal("orphaned grant")
	}
}

func TestRouterGatewayKeysAndAccess(t *testing.T) {
	dir := t.TempDir()
	var addr string
	pool := newPool()
	defer pool.cancel()
	pool.users["A"] = "user"
	proc, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Release()
	c := &console{enhanced: true, running: &process{cmd: &exec.Cmd{Process: proc}, target: &target{pool: pool, port: 2080}, done: make(chan struct{})}}
	g := &lanGateway{path: filepath.Join(dir, "keys", "gateway.bin"), network: func() networkSample { return networkSample{Key: "sample"} }, discover: func() []lanPort { return []lanPort{{Name: "br-test", Bind: "192.168.12.2/24"}} }}
	exchange := func(q routerGateCommand) (result, error) { return q.run(g, c) }
	if os.Geteuid() == 0 {
		if os.Chmod(dir, 0700) != nil {
			t.Fatal("chmod")
		}
		if _, e := routerGatewayStore(dir); e != nil {
			t.Fatal(e)
		}
		addr = filepath.Join(dir, "private.sock")
		closeSock, e := listenRouterControl(addr, routerGateMax, func(d *json.Decoder) result {
			var q routerGateCommand
			if d.Decode(&q) != nil {
				return nil
			}
			out, err := q.run(g, c)
			if err != nil {
				return result{"error": err.Error()}
			}
			return out
		})
		if e != nil {
			t.Fatal(e)
		}
		defer closeSock()
		exchange = func(q routerGateCommand) (result, error) { return routerGateExchangeAt(addr, q) }
	}
	file := filepath.Join(dir, "device.conf")
	q, _, private, e := routerGateParse([]string{"pair", file}, strings.NewReader(rtPairData))
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(q)
	if bytes.Contains(b, []byte(private)) || !validWireKey(q.Grant.Public) {
		t.Fatal("CLI secret left process")
	}
	resultData, e := pairRouterDevice(exchange, q, file, private)
	if e != nil || resultData["ownKey"] != false || resultData["profile"] != nil {
		t.Fatalf("pair %v", e)
	}
	id := resultData["id"].(string)
	if !routerID(id) {
		t.Fatal("ID")
	}
	data, e := os.ReadFile(file)
	if e != nil || !bytes.Contains(data, []byte("PrivateKey = "+private+"\n")) {
		t.Fatal("private profile missing")
	}
	st, e := os.Lstat(file)
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal("profile accessible")
	}
	state, e := exchange(routerGateCommand{Action: "status"})
	if e != nil || state["networkMatches"] != true {
		t.Fatal("status")
	}
	body, _ := json.Marshal(state)
	if bytes.Contains(body, []byte(private)) || bytes.Contains(body, []byte(q.Grant.Public)) || !bytes.Contains(body, []byte(id)) {
		t.Fatal("status information")
	}
	saved, e := os.ReadFile(g.path)
	if e != nil || bytes.Contains(saved, []byte(q.Grant.Public)) || bytes.Contains(saved, []byte(private)) || bytes.Contains(saved, []byte("infin-gateway-v2")) {
		t.Fatal("unprotected pairing data")
	}
	g2 := &lanGateway{path: g.path}
	if e = g2.load(); e != nil || g2.config.Peers[0].id() != id {
		t.Fatal("restart lost grant")
	}
	peer := g2.config.Peers[0]
	if peer.Transport != "tcp" || len(peer.Ports) != 1 || peer.Ports[0] != 443 || peer.Expires-peer.Created != 900000 {
		t.Fatal("lost constraints")
	}
	for _, action := range []string{"pause", "resume", "renew", "revoke"} {
		if _, e = exchange(routerGateCommand{Action: action, Value: id}); e != nil {
			t.Fatal(action, e)
		}
	}
	if _, e = exchange(routerGateCommand{Action: "resume", Value: id}); e == nil {
		t.Fatal("resurrected stale ID")
	}
	q.Grant.Label = "tablet"
	_, pub, e := wireKey()
	if e != nil {
		t.Fatal("local test key")
	}
	q.Grant.Public = pub
	file2 := filepath.Join(dir, "manual")
	data2, e := pairRouterDevice(exchange, q, file2, "")
	if e != nil || data2["ownKey"] != true {
		t.Fatalf("external public key %v", e)
	}
	raw, e := os.ReadFile(file2)
	if e != nil || bytes.Contains(raw, []byte("PrivateKey")) {
		t.Fatal("client-owned profile must be public only")
	}
	if addr != "" {
		if os.Chmod(addr, 0666) != nil {
			t.Fatal("chmod socket")
		}
		if _, e = exchange(routerGateCommand{Action: "status"}); e == nil {
			t.Fatal("unsafe control socket")
		}
	}
}

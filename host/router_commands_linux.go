//go:build infin_router

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// The helper accepts only a short list of action names and numeric indices.
// Never pass node names, destinations, credentials or raw profiles to rpcd.
const routerSocket = "/var/run/infin-router/smart.sock"
const routerPage = 16

type routerRequest struct {
	Action                 string
	Group, Member, Seconds int
	Generation             string
}

func runSmartClient(args []string) error {
	var req routerRequest
	if len(args) < 1 || len(args) > 5 {
		return badPlan
	}
	req.Action = args[0]
	switch req.Action {
	case "status":
	case "reset":
		if len(args) < 2 {
			return badPlan
		}
	case "test", "pin", "avoid", "unavoid":
		if len(args) < 3 {
			return badPlan
		}
	default:
		return badPlan
	}
	for i, key := range []*int{&req.Group, &req.Member, &req.Seconds} {
		if len(args) > i+1 {
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 || n > 86400 {
				return badPlan
			}
			*key = n
		}
	}
	if req.Seconds != 0 && req.Action != "pin" && req.Action != "avoid" {
		return badPlan
	}
	if len(args) == 5 {
		if len(args[4]) != 16 {
			return badPlan
		}
		req.Generation = args[4]
	}
	conn, err := net.DialTimeout("unix", routerSocket, time.Second)
	if err != nil {
		return errors.New("请先启动含 Smart 组的运行方案")
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	if err = json.NewEncoder(conn).Encode(req); err != nil {
		return err
	}
	reply, err := io.ReadAll(io.LimitReader(conn, 65536))
	if err != nil || !json.Valid(reply) {
		return errors.New("Smart 请求无效或服务已重启，请刷新状态")
	}
	fmt.Println(string(reply))
	return nil
}

func (p *pool) startRouterSocket() (func(), error) {
	generation := randomToken()[:16]
	return listenRouterControl(routerSocket, 512, func(d *json.Decoder) result {
		var req routerRequest
		if d.Decode(&req) != nil {
			return nil
		}
		return p.routerResponse(req, generation)
	})
}

// Runtime files are in the trusted directory created by the local renderer.
// These are Unix sockets only. No management API is bound on a LAN address.
func listenRouterControl(address string, limit int64, respond func(*json.Decoder) result) (func(), error) {
	// Directory is created by the root-only renderer. Refuse any weaker ACL.
	dir, err := os.Lstat(filepath.Dir(address))
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0077 != 0 || dir.Sys().(*syscall.Stat_t).Uid != 0 {
		return nil, errors.New("unsafe runtime directory")
	}
	if st, err := os.Lstat(address); err == nil {
		if st.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("unsafe socket path")
		}
		conn, dialErr := net.DialTimeout("unix", address, time.Second)
		if dialErr == nil {
			conn.Close()
			return nil, errors.New("router control is running")
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return nil, dialErr
		}
		if err = os.Remove(address); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", address)
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(address, 0600); err != nil {
		l.Close()
		return nil, err
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		slots := make(chan struct{}, 4)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() { c.Close(); <-slots }()
					c.SetReadDeadline(time.Now().Add(3 * time.Second))
					d := json.NewDecoder(io.LimitReader(c, limit))
					d.DisallowUnknownFields()
					if data := respond(d); data != nil {
						c.SetWriteDeadline(time.Now().Add(3 * time.Second))
						_ = json.NewEncoder(c).Encode(data)
					}
				}()
			default:
				c.Close()
			}
		}
	}()
	return func() { l.Close(); wg.Wait() }, nil
}

func routerLabel(s string) string {
	if len(s) > 64 {
		r := []rune(s)
		if len(r) > 64 {
			return string(r[:63]) + "…"
		}
	}
	return s
}

func (p *pool) routerResponse(req routerRequest, generation string) result {
	if p.ctx.Err() != nil || req.Seconds < 0 || req.Seconds > 86400 ||
		(req.Seconds != 0 && req.Action != "pin" && req.Action != "avoid") ||
		(req.Generation != "" && req.Generation != generation) {
		return nil
	}
	var engines []*engine
	var tags []string
	for _, e := range p.engines {
		if e.plan.Type == "smart" {
			engines = append(engines, e)
			tags = append(tags, routerLabel(e.plan.Tag))
		}
	}
	if req.Group < 0 || req.Group >= len(engines) {
		return nil
	}
	e := engines[req.Group]
	if req.Member < 0 || req.Member >= len(e.plan.Outbounds) {
		return nil
	}
	node := e.plan.Outbounds[req.Member]
	var notice string
	switch req.Action {
	case "status":
	case "pin", "avoid", "unavoid", "reset", "test":
		if req.Action == "reset" {
			node = ""
		}
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		if err := p.smartControl(ctx, e.plan.Tag, req.Action, node, req.Seconds); err != nil {
			if req.Action != "test" {
				return nil
			}
			notice = "测速未成功，请检查节点和设备时间。"
		}
	default:
		return nil
	}
	// Page member details to stay below the LuCI message size limit.
	snap := e.snapshot()
	list, _ := snap["members"].([]result)
	pinned, _ := snap["pinned"].(string)
	avoided := map[string]bool{}
	avoid, _ := snap["avoided"].([]string)
	for _, tag := range avoid {
		avoided[tag] = true
	}
	start := req.Member / routerPage * routerPage
	rows := []result{}
	for i := start; i < min(start+routerPage, len(list)); i++ {
		m := list[i]
		tag := e.plan.Outbounds[i]
		target := e.plan.probeTarget(tag)
		rows = append(rows, result{"index": i, "name": routerLabel(tag), "tcp": m["tcp"], "pin": tag == pinned, "avoid": avoided[tag],
			"probeURL": target.URL, "probeTimeoutMS": target.timeout(6 * time.Second).Milliseconds()})
	}
	history, _ := snap["decisions"].([]result)
	decisions := []result{}
	for _, item := range history[:min(len(history), 16)] {
		copy := result{}
		for _, k := range []string{"site", "network", "reason", "from", "to", "ms", "at"} {
			value := item[k]
			if s, ok := value.(string); ok {
				value = routerLabel(s)
			}
			copy[k] = value
		}
		decisions = append(decisions, copy)
	}
	return result{"groups": tags, "generation": generation, "group": req.Group, "total": len(list), "members": rows, "pinned": routerLabel(pinned), "decisions": decisions, "notice": notice, "initialCheck": snap["initialCheck"]}
}

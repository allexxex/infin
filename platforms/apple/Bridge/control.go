package tunnel

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"
)

// Only the read-only comparison accepts a host. It never reaches a dialer,
// a probe or the mutating Smart controls.
func smartMessage(p *pool, request string) string {
	const failed = `{"error":"Smart 操作未完成，请刷新并检查连接。"}`
	if p == nil || len(request) > 1024 || len(p.engines) == 0 || p.ctx.Err() != nil {
		return failed
	}
	reply := func(value any) string {
		data, err := json.Marshal(value)
		if err != nil || len(data) > 192*1024 || p.ctx.Err() != nil {
			return failed
		}
		return string(data)
	}
	var e *engine
	// Only flat, exactly named, non-repeated fields are allowed. Keep the
	// preview and control schemas disjoint, even for zero-valued fields.
	var req struct {
		Action, Node, Host, Group string
		Seconds                   int
	}
	fields := map[string]any{"group": &req.Group, "action": &req.Action, "node": &req.Node, "seconds": &req.Seconds, "host": &req.Host}
	seen := map[string]bool{}
	d := json.NewDecoder(strings.NewReader(request))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return failed
	}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] || fields[key] == nil || d.Decode(fields[key]) != nil {
			return failed
		}
		seen[key] = true
	}
	if end, err := d.Token(); err != nil || end != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return failed
	}
	// A scoped request can access exactly one declared Smart group.
	// Unscoped requests are reserved for the legacy single-group bridge.
	for _, candidate := range p.engines {
		if candidate.plan.Type != "smart" && !(candidate.plan.Type == "chain" && (req.Action == "status" || req.Action == "exit-recheck")) {
			continue
		}
		if seen["group"] && candidate.plan.Tag == req.Group || !seen["group"] && len(p.engines) == 1 && candidate.plan.Tag == "PROXY" {
			e = candidate
			break
		}
	}
	if e == nil {
		return failed
	}
	if req.Action == "explain" {
		if !seen["host"] || seen["node"] || seen["seconds"] {
			return failed
		}
		comparison := result{}
		for _, network := range []string{"tcp", "udp"} {
			route, err := e.explain(network, req.Host)
			if err != nil {
				return `{"error":"请只填写域名或 IP 地址，不含协议、端口或路径。"}`
			}
			comparison[network] = route
		}
		return reply(comparison)
	}
	if seen["host"] || req.Seconds < 0 || req.Seconds > 86400 {
		return failed
	}
	switch req.Action {
	case "status", "reset":
		if req.Node != "" || req.Seconds != 0 {
			return failed
		}
	case "pin", "avoid", "unavoid", "test", "exit-recheck":
		if req.Action == "exit-recheck" && (e.exit == nil || req.Seconds != 0) {
			return failed
		}
		found := false
		for _, tag := range e.plan.Outbounds {
			if req.Node == tag {
				found = true
				break
			}
		}
		if !found {
			return failed
		}
	default:
		return failed
	}
	var message string
	if req.Action != "status" {
		ctx, cancel := context.WithTimeout(p.ctx, 11*time.Second)
		defer cancel()
		if err := p.smartControl(ctx, e.plan.Tag, req.Action, req.Node, req.Seconds); err != nil {
			if req.Action != "test" {
				return failed
			}
			message = "节点测试未通过，已更新评分。"
		}
	}
	if p.ctx.Err() != nil {
		return failed
	}
	snapshot := e.snapshot()
	if message != "" {
		snapshot["error"] = message
	}
	return reply(snapshot)
}

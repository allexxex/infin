package tunnel

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"
)

// PacketTunnel IPC carries a single action for this session. The client
// cannot choose a destination, test URL, listening port or outbound type.
func smartMessage(p *pool, request string) string {
	const failed = `{"error":"Smart 操作未完成，请刷新并检查连接。"}`
	if p == nil || len(request) > 1024 || len(p.engines) != 1 || p.engines[0].plan.Type != "smart" || p.ctx.Err() != nil {
		return failed
	}
	var req struct {
		Action  string `json:"action"`
		Node    string `json:"node"`
		Seconds int    `json:"seconds"`
	}
	d := json.NewDecoder(strings.NewReader(request))
	d.DisallowUnknownFields()
	if d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || req.Seconds < 0 || req.Seconds > 86400 {
		return failed
	}
	e := p.engines[0]
	switch req.Action {
	case "status", "reset":
		if req.Node != "" || req.Seconds != 0 {
			return failed
		}
	case "pin", "avoid", "unavoid", "test":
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
		ctx, cancel := context.WithTimeout(p.ctx, 8*time.Second)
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
	data, err := json.Marshal(snapshot)
	if err != nil || len(data) > 192*1024 {
		return failed
	}
	return string(data)
}

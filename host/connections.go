package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func (p *process) connections(ctx context.Context, closed bool) (map[string]any, error) {
	path := "/connections"
	if closed {
		path = "/infin/history"
	}
	data, err := p.call(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if json.Unmarshal(data, &out) != nil || out == nil {
		return nil, errors.New("读取连接记录失败")
	}
	visible := make([]any, 0, len(arr(out["connections"])))
	// The core sees these local SOCKS relays as proxy outbounds. Only the
	// matching UUID's relay decision can confirm how the final node was used.
	relays := make(map[string]bool)
	if p.pool != nil {
		for _, e := range p.pool.engines {
			relays[e.plan.Tag] = true
		}
		for _, e := range p.pool.chainIngress {
			relays[e.plan.Tag] = true
		}
	}
	for _, raw := range arr(out["connections"]) {
		v := asMap(raw)
		if v == nil {
			continue
		}
		md := asMap(v["metadata"])
		if p.pool != nil && p.pool.dispatchTag != "" && md["type"] == "socks/"+p.pool.dispatchTag {
			continue
		}
		if rule, _ := v["rule"].(string); strings.Contains(rule, "auth_user") || strings.Contains(rule, "auth-user") || strings.Contains(rule, "auth_user=") {
			v["rule"] = "认证规则"
			delete(v, "rulePayload")
		}
		if !closed {
			delete(v, "closedAt")
		}
		id, _ := v["id"].(string)
		if t := asMap(v["timeline"]); t != nil {
			if path := asMap(t["dnsPath"]); path["mode"] == "node" {
				for _, rawTag := range arr(v["chains"]) {
					if tag, ok := rawTag.(string); ok && relays[tag] {
						path["mode"] = "relay"
						break
					}
				}
			}
			index, ok := t["ruleIndex"].(float64)
			if ok && index >= 0 {
				t["ruleIndex"] = int(index) - p.hot.private
			}
			if p.pool != nil && flowUUID.MatchString(id) {
				if ev, ok := p.pool.flows.snapshot(id); ok {
					// Fail closed if the returned chain cannot confirm the group.
					for _, tag := range arr(v["chains"]) {
						if tag == ev.Group {
							v["decision"] = ev
							break
						}
					}
				}
			}
		}
		visible = append(visible, v)
	}
	out["connections"] = visible
	delete(out, "tunIssue")
	if d, ok := p.tunLog.(interface{ LastIssue() string }); ok && !closed {
		if msg := d.LastIssue(); msg != "" {
			out["tunIssue"] = msg
		}
	}
	out["enhanced"] = p.hot.enabled
	out["generation"] = p.hot.revision.Load()
	return out, nil
}

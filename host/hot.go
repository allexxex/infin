package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

// Preserve the original listeners, ephemeral accounts, rule mirrors and
// sockets. Only route.rules may change in place. Anything else takes the
// regular checked restart path, with the same consent and rollback gates.
type routeState struct {
	rules     [32]byte
	enabled   bool
	base      [32]byte
	private   int
	public    int
	process   bool
	neighbors bool
	wifi      bool
	revision  atomic.Uint64
	notices   atomic.Bool
}

func (h *routeState) capture(in configRequest) error {
	route := asMap(in.Config["route"])
	raw, has := route["rules"]
	if has {
		delete(route, "rules")
		defer func() { route["rules"] = raw }()
	}
	h.public = len(arr(raw))
	b, err := json.Marshal([]any{in.Config, in.Plans, in.Probe})
	if err != nil {
		return err
	}
	h.base = sha256.Sum256(b)
	clear(b)
	b, err = json.Marshal(raw)
	if err != nil {
		return err
	}
	h.rules = sha256.Sum256(b)
	h.notices.Store(route["infin_final_notice"] != nil || bytes.Contains(b, []byte(`"infin_notice"`)))
	h.wifi = bytes.Contains(b, []byte(`"wifi_`)) || bytes.Contains(b, []byte(`"ssid:`)) || bytes.Contains(b, []byte(`"bssid:`))
	h.process = bytes.Contains(b, []byte(`"process_`)) || bytes.Contains(b, []byte(`"package_name`))
	h.neighbors = bytes.Contains(b, []byte(`"source_mac_address`)) || bytes.Contains(b, []byte(`"source_hostname`))
	return nil
}
func (h *routeState) compatible(n *routeState) bool {
	return h.enabled && h.base == n.base && h.rules != n.rules && (!n.wifi || h.wifi) && (!n.process || h.process) && (!n.neighbors || h.neighbors)
}

var errRules = errors.New("更新规则失败")

func (t *target) replaceRules(ctx context.Context, generation uint64, rules []any) error {
	payload, err := json.Marshal(map[string]any{"expected": generation, "rules": rules})
	if err != nil {
		return errRules
	}
	defer clear(payload)
	b, err := t.call(ctx, http.MethodPost, "/infin/rules", payload)
	var v struct{ Generation uint64 }
	if err != nil || json.Unmarshal(b, &v) != nil || v.Generation != generation+1 {
		return errRules
	}
	t.hot.revision.Store(v.Generation)
	return nil
}
func stageConfig(dir string, contents []byte) (string, error) {
	f, err := os.CreateTemp(dir, ".apply-*")
	if err != nil {
		return "", errRules
	}
	name := f.Name()
	if _, err = f.Write(contents); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); closeErr != nil {
		err = errRules
	}
	if err != nil {
		os.Remove(name)
		return "", errRules
	}
	return name, nil
}

// c.op is held. Prepare both rollback files before touching the running
// kernel. If the control channel is lost use the original checked target.
func (c *console) updateRules(ctx context.Context, p *process, in configRequest, t *target, commit func() error) error {
	defer t.dispose()
	cfg := filepath.Join(p.dir, "config.json")
	previous, err := os.ReadFile(cfg)
	if err != nil {
		return errRules
	}
	defer clear(previous)
	var old map[string]any
	decoder := json.NewDecoder(bytes.NewReader(previous))
	decoder.UseNumber()
	if decoder.Decode(&old) != nil {
		return errRules
	}
	route := asMap(old["route"])
	if route == nil {
		route = map[string]any{}
		old["route"] = route
	}
	last := append([]any{}, arr(route["rules"])...)
	proposed := arr(asMap(in.Config["route"])["rules"])
	if p.hot.private < 0 || p.hot.private > len(last) || t.hot.private < 0 || t.hot.private > len(proposed) {
		return errRules
	}
	next := append(append([]any{}, last[:p.hot.private]...), proposed[t.hot.private:]...)
	route["rules"] = next
	data, err := json.Marshal(old)
	if err != nil {
		return errRules
	}
	defer clear(data)
	stage, err := stageConfig(p.dir, data)
	if err != nil {
		return err
	}
	defer os.Remove(stage)
	restore, err := stageConfig(p.dir, previous)
	if err != nil {
		return err
	}
	defer os.Remove(restore)
	if ctx.Err() != nil || c.current() != p {
		return errCoreChanged
	}
	version := p.hot.revision.Load()
	// A canceled UI request must not abandon an indeterminate transaction.
	tx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	applied := p.replaceRules(tx, version, next) == nil
	swapped := false
	err = errRules
	if applied && ctx.Err() == nil && c.current() == p {
		if os.Rename(stage, cfg) == nil {
			swapped = true
			err = nil
			if commit != nil {
				err = commit()
			}
		}
	}
	if err == nil {
		p.hot.rules = t.hot.rules
		p.hot.notices.Store(t.hot.notices.Load())
		in.Config["experimental"] = old["experimental"]
		c.event("已增量更新路由规则，现有连接保持原出口")
		return nil
	}
	if swapped && os.Rename(restore, cfg) != nil {
		// Never leave a mismatched runtime after failed durable storage.
		c.stopCurrent().dispose()
		return errors.New("规则撤销文件恢复失败，内核已停止，本机保存的配置未替换")
	}
	undo, stop := context.WithTimeout(context.Background(), 12*time.Second)
	defer stop()
	if c.current() == p && p.replaceRules(undo, version+1, last) == nil {
		c.event("更新未提交，已撤销规则更改")
		return fmt.Errorf("%w，已撤销规则更改并保留原连接", err)
	}
	if c.current() != p {
		return errCoreChanged
	}
	// A CAS miss without a successful post can be a rejected transaction.
	// Never assume the old table is still active after a transport failure.
	original := c.stopCurrent()
	if original != nil && c.start(original) {
		return fmt.Errorf("%w，控制通道结果不明，已重启并恢复原配置", err)
	}
	original.dispose()
	return errors.New("更新规则未完成且无法启动原配置，请检查端口和内核状态")
}

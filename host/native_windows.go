//go:build windows && !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type nativeRecord struct {
	Model         map[string]any   `json:"model"`
	Runtime       *nativeRuntime   `json:"runtime"`
	Routes        []map[string]any `json:"routes,omitempty"`
	DirectRuntime *nativeRuntime   `json:"directRuntime,omitempty"`
	Mode          int              `json:"mode"`
	System        bool             `json:"system"`
	binding       nativeBinding    // Request-local metadata, never serialized.
}
type nativeRuntime struct {
	Config map[string]any  `json:"config"`
	Plans  json.RawMessage `json:"plans"`
	Probe  bool            `json:"probe"`
}
type nativeAction struct {
	ExpectedPID                int
	startStopped               bool
	HotOnly                    bool
	Action                     string
	Node                       string
	Group                      *string
	Enable                     *bool
	Mode                       *int
	AllowTun, AllowSystemProxy bool
}

func parseNative(data []byte) (*nativeRecord, error) {
	// Reject partial updates rather than interpreting missing fields as a
	// reset. An explicit runtime:null still represents an editable model.
	rec := nativeRecord{Mode: -1, Runtime: &nativeRuntime{}}
	wire := struct {
		*nativeRecord
		System *bool `json:"system"`
	}{nativeRecord: &rec}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	d.DisallowUnknownFields()
	if len(data) > nativeLimit || d.Decode(&wire) != nil || wire.System == nil || rec.Model == nil || rec.Mode < 0 || rec.Mode > 2 {
		return nil, errNativeData
	}
	rec.System = *wire.System
	if rec.Routes != nil && len(rec.Routes) != 3 || rec.Runtime != nil && rec.DirectRuntime != nil {
		return nil, errNativeData
	}
	for _, run := range []*nativeRuntime{rec.Runtime, rec.DirectRuntime} {
		if run == nil {
			continue
		}
		if run.Config == nil || run.selector() == nil {
			return nil, errNativeData
		}
		if len(run.Plans) > 0 {
			var plans []GroupPlan
			d = json.NewDecoder(bytes.NewReader(run.Plans))
			d.DisallowUnknownFields()
			if d.Decode(&plans) != nil {
				return nil, errNativeData
			}
		}
	}
	return &rec, nil
}
func (rec *nativeRecord) selector() map[string]any { return rec.Runtime.selector() }
func (run *nativeRuntime) selector() map[string]any {
	if run == nil {
		return nil
	}
	for _, v := range physicalRows(run.Config) {
		ob := asMap(v)
		if ob["tag"] == "PROXY" && ob["type"] == "selector" {
			return ob
		}
	}
	return nil
}

type nativeStep struct{ group, choice string }
type nativeSelection struct {
	plan   GroupPlan
	final  GroupPlan
	path   []nativeStep
	picked string
	nodes  []string
	valid  bool
}

// Build the node list from reachable physical outbounds. Follow only selector
// defaults to determine the active policy. A dynamic group's stored default is
// a fallback for standalone clients, never evidence of its current selection.
func (run *nativeRuntime) selection() nativeSelection {
	s := nativeSelection{nodes: []string{}}
	if run == nil {
		return s
	}
	index := map[string]map[string]any{}
	for _, raw := range physicalRows(run.Config) {
		ob := asMap(raw)
		if tag, _ := ob["tag"].(string); tag != "" {
			index[tag] = ob
		}
	}
	seen := map[string]bool{"PROXY": true}
	queue := []string{"PROXY"}
	// Independent rule destinations can be outside the PROXY branch. Keep
	// unreferenced physical entries out of the stopped-mode probe allowlist.
	addRoot := func(value any) {
		if name, _ := value.(string); name != "" && !seen[name] {
			seen[name] = true
			queue = append(queue, name)
		}
	}
	route := asMap(run.Config["route"])
	addRoot(route["final"])
	for _, rule := range arr(route["rules"]) {
		addRoot(asMap(rule)["outbound"])
	}
	for _, raw := range arr(run.Config["outbounds"]) {
		ob := asMap(raw)
		if ob["type"] == "selector" || ob["type"] == "urltest" {
			addRoot(ob["tag"])
		}
	}
	for i := 0; i < len(queue); i++ {
		name := queue[i]
		ob := index[name]
		switch ob["type"] {
		case "selector", "urltest":
			for _, value := range arr(ob["outbounds"]) {
				if child, _ := value.(string); child != "" && !seen[child] {
					seen[child] = true
					queue = append(queue, child)
				}
			}
		case "socks", "http", "shadowsocks", "trojan", "vless", "vmess", "hysteria2", "tuic", "anytls", "ssh", "snell", "wireguard":
			s.nodes = append(s.nodes, name)
		}
	}
	var plans []GroupPlan
	if len(run.Plans) > 0 && json.Unmarshal(run.Plans, &plans) != nil {
		return s
	}
	// The catch-all target of a rule file can be completely independent of
	// PROXY. Carry only its public tag, kind and valid members to the UI.
	if tag, _ := route["final"].(string); tag != "" && tag != "PROXY" && len(tag) <= 512 {
		ob := index[tag]
		switch {
		case tag == "DIRECT" || tag == "REJECT" || slices.Contains(s.nodes, tag):
			s.final = GroupPlan{Tag: tag, Type: "node"}
		case ob["type"] == "selector" || ob["type"] == "urltest":
			kind, _ := ob["type"].(string)
			if ob["infin_subnet"] != nil {
				kind = "subnet"
			}
			for _, plan := range plans {
				if plan.Tag == tag {
					kind = plan.Type
					break
				}
			}
			s.final = GroupPlan{Tag: tag, Type: kind}
			for _, v := range arr(ob["outbounds"]) {
				if n, _ := v.(string); n != "" {
					s.final.Outbounds = append(s.final.Outbounds, n)
				}
			}
		}
	}
	clear(seen)
	for name := "PROXY"; name != "" && !seen[name]; {
		seen[name] = true
		ob := index[name]
		if ob["type"] != "selector" {
			if name == "AUTO" || slices.Contains(s.nodes, name) {
				s.picked = name
			}
			s.valid = s.picked != "" || name == "DIRECT" || name == "REJECT" || ob["type"] == "urltest"
			return s
		}
		// A network selector's live target may change between two connections.
		// Stop the immutable profile path here. It has no fixed node or Smart plan.
		if ob["infin_subnet"] != nil {
			s.plan = GroupPlan{Tag: name, Type: "subnet"}
			for _, v := range arr(ob["outbounds"]) {
				if tag, _ := v.(string); tag != "" {
					s.plan.Outbounds = append(s.plan.Outbounds, tag)
				}
			}
			s.valid = true
			return s
		}
		for _, plan := range plans {
			if plan.Tag == name {
				s.plan = plan
				s.valid = true
				return s
			}
		}
		choice, _ := ob["default"].(string)
		options := arr(ob["outbounds"])
		if choice == "" && len(options) > 0 {
			choice, _ = options[0].(string)
		}
		if choice != "AUTO" && !slices.Contains(options, any(choice)) {
			return s
		}
		s.path = append(s.path, nativeStep{name, choice})
		name = choice
	}
	return s
}

func (rec *nativeRecord) strategy() string {
	if rec == nil {
		return ""
	}
	return rec.Runtime.selection().plan.Type
}

// Use the same enabled node set as the native list. Never pass the profile's
// listeners, route, system settings, rule sets or selectors to a test process.
func (s *server) storedProbeNodes(names []string) ([]map[string]any, error) {
	if !s.desktop {
		return nil, errProbeNodes
	}
	path, err := nativePath()
	if err != nil {
		return nil, err
	}
	s.native.mu.Lock()
	rec, err := loadNative(path)
	s.native.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, errProbeNodes
	}
	run := rec.Runtime
	if run == nil {
		run = rec.DirectRuntime
	}
	if run == nil {
		return nil, errProbeNodes
	}
	visible := run.selection().nodes
	for _, name := range names {
		if !slices.Contains(visible, name) {
			return nil, errProbeNodes
		}
	}
	var out []map[string]any
	for _, raw := range physicalRows(run.Config) {
		node := asMap(raw)
		if name, _ := node["tag"].(string); slices.Contains(names, name) {
			out = append(out, node)
		}
	}
	return out, nil
}

func nativeSmartEngine(p *process, summary result) *engine {
	if p == nil || p.target == nil || p.pool == nil || summary["smart"] != true {
		return nil
	}
	for _, e := range p.pool.engines {
		if e.plan.Type == "smart" && e.plan.Tag == summary["smartGroup"] {
			if len(e.plan.Outbounds) > 0 && !slices.Equal(e.plan.Outbounds, summary["smartMembers"].([]string)) {
				return nil
			}
			return e
		}
	}
	return nil
}

// Match the workspace's minute-based subscription refresh setting. Older
// profiles may store the interval as text instead of a JSON number.
func nativeScheduled(row map[string]any) bool {
	if url, _ := row["url"].(string); row["enabled"] != true || row["sourceEdited"] == true || url == "" {
		return false
	}
	var minutes float64
	var err error
	switch period := row["period"].(type) {
	case json.Number:
		minutes, err = period.Float64()
	case string:
		minutes, err = strconv.ParseFloat(strings.TrimSpace(period), 64)
	case float64:
		minutes = period
	default:
		return false
	}
	return err == nil && minutes >= 1 && !math.IsInf(minutes, 1)
}

// nativeSourceTime mirrors nextSourceCheck without exposing the URL or the
// profile to the desktop. The renderer rechecks the deadline after opening.
func nativeSourceTime(row map[string]any, now int64, rule bool) int64 {
	if rule {
		if url, _ := row["url"].(string); url == "" || (row["format"] != "surge" && row["format"] != "domains") {
			return 0
		}
	} else if !nativeScheduled(row) {
		return 0
	}
	number := func(key string) int64 {
		n, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(row[key])), 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) || n < 0 || n > 1<<53 {
			return 0
		}
		return int64(n)
	}
	seconds := number("seconds")
	if !rule && seconds == 0 {
		seconds = min(int64(525600), number("period")) * 60
	}
	if seconds < 60 || seconds > 31536000 || (rule && seconds > 2592000) {
		return 0
	}
	wait := seconds * 1000
	delay := min(wait, int64(time.Hour/time.Millisecond), int64(60000)<<min(max(int64(0), number("failures")-1), 6))
	due := max(min(now, number("at"))+wait, min(now, number("failedAt"))+delay)
	return max(now, due)
}

// Only names of physical members are included here. The native list should
// support the same scope as the editor, without disclosing profile content.
func (run *nativeRuntime) measureScopes(visible []string) map[string][]string {
	groups := map[string][]string{}
	physical := map[string]bool{}
	for _, n := range visible {
		physical[n] = true
	}
	for _, raw := range arr(run.Config["outbounds"]) {
		ob := asMap(raw)
		if ob["type"] != "selector" && ob["type"] != "urltest" {
			continue
		}
		name, _ := ob["tag"].(string)
		if name == "" || name == "PROXY" {
			continue
		}
		for _, member := range arr(ob["outbounds"]) {
			child, _ := member.(string)
			if child != "" && child != "PROXY" {
				groups[name] = append(groups[name], child)
			}
		}
	}
	scopes := map[string][]string{}
	count := 0
	for name := range groups {
		seen := map[string]bool{}
		pending := []string{name}
		for i := 0; i < len(pending); i++ {
			current := pending[i]
			if seen[current] {
				continue
			}
			seen[current] = true
			if physical[current] {
				count++
				if count > 65536 {
					return scopes
				}
				scopes[name] = append(scopes[name], current)
				continue
			}
			pending = append(pending, groups[current]...)
		}
	}
	return scopes
}

func (rec *nativeRecord) summary() result {
	nodes, profiles := []string{}, []string{}
	out := result{
		"ok": true, "mode": 0, "system": false, "tun": false, "port": 0,
		"strategy": "", "smart": false, "picked": "", "nodes": nodes,
		"smartGroup": "", "smartMembers": []string{}, "smartActive": false, "recent": "", "last": "",
		"profiles": profiles, "scheduled": false, "ready": false,
	}
	if rec == nil {
		return out
	}
	out["mode"], out["system"] = rec.Mode, rec.System
	var next int64
	now := time.Now().UnixMilli()
	consider := func(row map[string]any, rule bool) {
		if at := nativeSourceTime(row, now, rule); at > 0 && (next == 0 || at < next) {
			next = at
		}
	}
	for _, raw := range arr(rec.Model["profiles"]) {
		row := asMap(raw)
		consider(row, false)
		if name, _ := row["name"].(string); name != "" && row["enabled"] == true {
			profiles = append(profiles, name)
		}
	}
	for _, raw := range arr(rec.Model["modules"]) {
		row := asMap(raw)
		if row["seconds"] == nil && row["period"] != nil {
			consider(row, false)
		}
	}
	for _, raw := range arr(asMap(rec.Model["policy"])["ruleSets"]) {
		row := asMap(raw)
		consider(row, true)
	}
	out["profiles"], out["scheduled"], out["refreshAt"] = profiles, next > 0, next
	run := rec.Runtime
	if run == nil {
		run = rec.DirectRuntime
	}
	if run == nil {
		return out
	}
	selected := run.selection()
	out["nodes"] = selected.nodes
	out["nodeScopes"] = run.measureScopes(selected.nodes)
	// Expose only searchable transport names, never subscription links,
	// credentials, or server addresses in the native lightweight summary.
	types := map[string]string{}
	for _, raw := range physicalRows(run.Config) {
		ob := asMap(raw)
		tag, _ := ob["tag"].(string)
		ty, _ := ob["type"].(string)
		if tag != "" && len(ty) <= 24 {
			switch ob["infin_connect"] {
			case "h2":
				ty = "H2 CONNECT"
			case "masque":
				ty = "MASQUE · HTTP/3"
			case "trust-h2":
				ty = "Trust Tunnel · HTTP/2"
			case "trust-h3":
				ty = "Trust Tunnel · HTTP/3"
			default:
				if asMap(ob["tls"])["enabled"] == true {
					if ty == "socks" {
						ty = "SOCKS5 · TLS"
					} else if ty == "http" {
						ty = "HTTPS"
					}
				}
			}
			types[tag] = ty
		}
	}
	out["nodeTypes"] = types
	if rec.Mode == 0 && selected.final.Tag != "" {
		out["finalTag"], out["finalKind"] = selected.final.Tag, selected.final.Type
	}
	if options := asMap(rec.Model["probeOptions"]); options != nil {
		for _, entry := range []struct {
			name  string
			limit int64
		}{{"up", 64}, {"down", 64}, {"streams", 8}, {"budget", 4096}, {"seconds", 23}} {
			if number, ok := options[entry.name].(json.Number); ok {
				v, err := number.Int64()
				if err == nil && v > 0 && v <= entry.limit {
					out["probe_"+entry.name] = v
				}
			}
		}
	}
	rev := nodeKey(physicalRows(run.Config))
	out["nodeRev"] = fmt.Sprintf("%x", rev[:8])
	out["ready"] = rec.Runtime != nil && (len(selected.nodes) > 0 || rec.Mode == 2)
	strategy := selected.plan.Type
	out["strategy"] = strategy
	out["policyGroup"] = selected.plan.Tag
	// PROXY -> manual selector -> node is a group binding. Expose only the
	// selector next to the leaf, so a click can edit that group's choice
	// instead of replacing the PROXY binding with a physical node.
	if strategy == "" && selected.valid && len(selected.path) > 1 {
		out["manualGroup"] = selected.path[len(selected.path)-1].group
	}
	out["smart"] = strategy == "smart"
	out["picked"] = selected.picked
	if strategy == "smart" {
		out["smartGroup"], out["smartMembers"] = selected.plan.Tag, selected.plan.Outbounds
		out["recentSeconds"], out["recentBasis"] = recentSeconds, "success_samples"
	}
	system := false
	for _, raw := range arr(run.Config["inbounds"]) {
		in := asMap(raw)
		if in["type"] == "tun" {
			out["tun"] = true
		}
		if in["set_system_proxy"] == true {
			system = true
		}
		if in["type"] == "mixed" {
			if n, ok := in["listen_port"].(json.Number); ok {
				if p, e := n.Int64(); e == nil && p >= 1 && p <= 65535 {
					out["port"] = int(p)
				}
			}
		}
	}
	out["system"] = system
	return out
}

func (s *server) nativeSummary(ctx context.Context, path string) (result, error) {
	store := &s.native
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		store.file = nil
		store.summary = (*nativeRecord)(nil).summary()
		store.selection = nativeSelection{}
		store.digest = [32]byte{}
	} else if err != nil {
		return nil, errNativeCache
	} else if store.file == nil || info.Size() != store.file.Size() || !info.ModTime().Equal(store.file.ModTime()) || !os.SameFile(store.file, info) {
		rec, err := loadNative(path)
		if err != nil {
			return nil, err
		}
		store.summary = rec.summary()
		store.selection = rec.Runtime.selection()
		// The cached selector path includes only public names. Drop any plan
		// settings and never retain a record, a credential, or a network name.
		store.selection.nodes = nil
		if store.selection.plan.Type != "subnet" {
			store.selection.plan = GroupPlan{}
		}
		store.digest = rec.binding.digest
		store.file = info
	}
	out := result{}
	for key, val := range store.summary {
		out[key] = val
	}
	c := s.core
	p := c.current()
	if p != nil && p.cmd != nil && p.cmd.Process != nil {
		out["pid"] = p.cmd.Process.Pid
	}
	s.serviceState(out)
	out["managed"], out["enhanced"], out["updateInfo"] = c.managed, c.enhanced, c.updateInfo
	out["network"] = observeNetwork().Key
	c.mu.Lock()
	out["crashed"] = c.crashed
	c.mu.Unlock()
	out["version"], out["available"], out["running"] = c.version, c.version != "", p != nil
	if p == nil {
		return out, nil
	}
	// A stored selector is only a preference. Verify the short chain through
	// the local controller before reporting it as active or showing a pin.
	selected := store.selection
	check, cancel := context.WithTimeout(ctx, 450*time.Millisecond)
	defer cancel()
	if store.applied.done == nil || store.applied.done != p.done || store.digest != store.applied.digest || !s.matchesSelectors(check, p, selected) {
		out["picked"] = ""
		out["stalePolicy"] = true
		return out, nil
	}
	if plan := selected.plan; plan.Type == "subnet" && validTag(plan.Tag) && p.target != nil {
		raw, e := p.call(check, http.MethodGet, "/proxies/"+url.PathEscape(plan.Tag), nil)
		var row struct {
			Now   string
			State *struct {
				Name  string
				Rule  int
				Until int64
			} `json:"infin_subnet"`
		}
		if e == nil && json.Unmarshal(raw, &row) == nil && row.State != nil && row.Now == row.State.Name && slices.Contains(plan.Outbounds, row.State.Name) && s.core.current() == p {
			out["networkChoice"] = row.State.Name
			out["networkRule"] = row.State.Rule
		}
	} else if e := nativeSmartEngine(p, out); e != nil {
		e.mu.Lock()
		now := time.Now()
		e.expireControls(now)
		out["picked"], out["smartActive"] = e.pin, true
		out["recent"], out["last"] = e.recentUsage(now)
		e.mu.Unlock()
	}
	if final := selected.final; final.Tag != "" && out["finalTag"] == final.Tag && s.core.current() == p {
		switch final.Type {
		case "subnet", "selector":
			if final.Type == "subnet" && selected.plan.Tag == final.Tag && selected.plan.Type == "subnet" {
				if name, ok := out["networkChoice"].(string); ok {
					out["finalChoice"] = name
				}
			} else if validTag(final.Tag) && p.target != nil {
				// Never export a controller-supplied name that isn't a member
				// of the applied file. Use the same short poll deadline.
				raw, err := p.call(check, http.MethodGet, "/proxies/"+url.PathEscape(final.Tag), nil)
				var row struct {
					Now   string
					State *struct{ Name string } `json:"infin_subnet"`
				}
				if err == nil && json.Unmarshal(raw, &row) == nil && slices.Contains(final.Outbounds, row.Now) && s.core.current() == p &&
					(final.Type != "subnet" || row.State != nil && row.State.Name == row.Now) {
					out["finalChoice"] = row.Now
				}
			}
		case "smart":
			if p.target != nil && p.pool != nil {
				for _, e := range p.pool.engines {
					if e.plan.Type != "smart" || e.plan.Tag != final.Tag || !slices.Equal(e.plan.Outbounds, final.Outbounds) {
						continue
					}
					e.mu.Lock()
					now := time.Now()
					e.expireControls(now)
					if e.pin != "" {
						out["finalChoice"] = e.pin
					} else if name, _ := e.recentUsage(now); name != "" {
						out["finalRecent"] = name
					}
					e.mu.Unlock()
					break
				}
			}
		}
	}
	return out, nil
}

// PUT /api/select may change a parent or child without saving the profile.
// Read only the selected path. Never load all proxy rows for a timer poll.
func (s *server) matchesSelectors(ctx context.Context, p *process, selected nativeSelection) bool {
	if !selected.valid {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	for _, step := range selected.path {
		if step.choice == "" || !validTag(step.group) || p.target == nil {
			return false
		}
		raw, err := p.call(ctx, http.MethodGet, "/proxies/"+url.PathEscape(step.group), nil)
		var selection struct{ Now string }
		if err != nil || json.Unmarshal(raw, &selection) != nil || selection.Now != step.choice {
			return false
		}
	}
	return s.core.current() == p
}

// A successful live selector change is followed by an encrypted autosave.
// Transfer the binding only if all other runtime data is identical and the
// very same process acknowledges the changed path. Never trust a UI flag.
func (s *server) nativeCanRebind(ctx context.Context, path string, rec *nativeRecord, pid int) bool {
	p := s.core.current()
	if p == nil || p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid != pid || rec == nil || rec.Runtime == nil || s.native.applied.done != p.done {
		return false
	}
	old, err := loadNative(path)
	if err != nil || !s.native.applied.matches(old, p) || old.Runtime == nil || old.Mode != rec.Mode || old.System != rec.System {
		return false
	}
	a, b := arr(old.Runtime.Config["outbounds"]), arr(rec.Runtime.Config["outbounds"])
	if len(a) != len(b) {
		return false
	}
	compare := rec.Runtime.selection()
	for i, v := range a {
		n := asMap(v)
		if n["type"] != "selector" || n["infin_subnet"] != nil {
			continue
		}
		other := asMap(b[i])
		before, _ := n["default"].(string)
		after, _ := other["default"].(string)
		if before == after {
			continue
		}
		name, _ := n["tag"].(string)
		if !validTag(name) || after == "" || !slices.Contains(arr(n["outbounds"]), any(after)) || len(compare.path) >= 128 {
			return false
		}
		n["default"] = after
		compare.path = append(compare.path, nativeStep{name, after})
	}
	if !reflect.DeepEqual(old.Runtime, rec.Runtime) || !s.matchesSelectors(ctx, p, compare) {
		return false
	}
	rec.binding.done = p.done
	return true
}

func (s *server) nativeAppliedPID(ctx context.Context, rec *nativeRecord) int {
	p := s.core.current()
	if !s.native.applied.matches(rec, p) || p.cmd == nil || p.cmd.Process == nil || !s.matchesSelectors(ctx, p, rec.Runtime.selection()) {
		return 0
	}
	return p.cmd.Process.Pid
}

func (s *server) studioSharing() bool { return s.native.share.running(s.core) }

func (s *server) serveNative(w http.ResponseWriter, r *http.Request, action string) {
	if action == "GET /api/desktop/app-update" || action == "POST /api/desktop/app-update" {
		s.serveAppUpdate(w, r)
		return
	}
	if action == "GET /api/desktop/tun-service" || action == "POST /api/desktop/tun-service" {
		s.serveTunService(w, r)
		return
	}
	if action == "GET /api/desktop/share" || action == "POST /api/desktop/share" {
		s.serveStudioShare(w, r)
		return
	}
	if action == "GET /api/desktop/health" {
		reply(w, 200, s.core.linkStatus())
		return
	}
	path, err := nativePath()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	var update struct {
		Record  json.RawMessage
		LivePID int
	}
	var live struct {
		OperationID                json.RawMessage
		StartStopped               bool
		HotOnly                    bool
		Record                     json.RawMessage
		ExpectedPID                int
		AllowTun, AllowSystemProxy bool
	}
	var request nativeAction
	switch action {
	case "POST /api/desktop/state":
		if !decode(w, r, &update) {
			return
		}
		if len(update.Record) == 0 {
			fail(w, 400, "缺少 record 字段")
			return
		}
	case "POST /api/desktop/apply":
		if !decode(w, r, &live) {
			return
		}
		if (live.StartStopped && (live.ExpectedPID != 0 || live.HotOnly)) || (!live.StartStopped && live.ExpectedPID <= 0) || len(live.Record) == 0 {
			fail(w, 400, "需要完整桌面配置和有效的运行中内核进程编号")
			return
		}
		if len(live.OperationID) != 0 {
			var finish func()
			r, finish = s.beginStart(w, r, live.OperationID)
			if r == nil {
				return
			}
			defer finish()
		}
	case "POST /api/desktop/action":
		if !decode(w, r, &request) {
			return
		}
	case "GET /api/desktop/state", "GET /api/desktop/summary":
	default:
		fail(w, 404, "接口不存在")
		return
	}
	if !s.native.mu.lock(r.Context()) {
		fail(w, 422, errStartCancelled.Error())
		return
	}
	defer s.native.mu.Unlock()
	response := result{"ok": true}
	switch action {
	case "GET /api/desktop/summary":
		response, err = s.nativeSummary(r.Context(), path)
	case "GET /api/desktop/state":
		var rec *nativeRecord
		rec, err = loadNative(path)
		response["record"] = rec
		if pid := s.nativeAppliedPID(r.Context(), rec); pid > 0 {
			response["appliedPid"] = pid
		}
	case "POST /api/desktop/state":
		var binding nativeBinding
		if string(update.Record) == "null" {
			if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
				err = errNativeCache
			}
		} else {
			rec, e := parseNative(update.Record)
			if e != nil {
				fail(w, 400, e.Error())
				return
			}
			var temp string
			temp, err = stageNative(path, rec)
			if err == nil {
				defer os.Remove(temp)
				if update.LivePID > 0 && s.nativeCanRebind(r.Context(), path, rec, update.LivePID) {
					binding = rec.binding
				}
				err = commitNative(temp, path)
			}
		}
		if err == nil {
			s.native.applied = binding
		}
		s.native.file, s.native.summary = nil, nil
	case "POST /api/desktop/apply":
		rec, e := parseNative(live.Record)
		if e != nil || rec.Runtime == nil {
			fail(w, 400, errNativeData.Error())
			return
		}
		prev := s.core.current()
		if live.StartStopped && prev != nil || !live.StartStopped && (prev == nil || prev.cmd == nil || prev.cmd.Process == nil || prev.cmd.Process.Pid != live.ExpectedPID) {
			fail(w, 409, errCoreChanged.Error())
			return
		}
		var temp string
		temp, err = stageNative(path, rec)
		if err == nil {
			defer os.Remove(temp)
			req := nativeAction{startStopped: live.StartStopped, HotOnly: live.HotOnly, AllowTun: live.AllowTun, AllowSystemProxy: live.AllowSystemProxy}
			err = rec.startChecked(r.Context(), s.core, req, live.ExpectedPID, func() error { return commitNative(temp, path) })
			if err == nil {
				s.native.applied = rec.binding
				s.native.file, s.native.summary = nil, nil
				response = s.status()
			} else if restored := s.core.current(); prev != nil && restored != nil && restored.target == prev.target && s.native.applied.done == prev.done {
				// A rollback restarts the original target with a fresh process.
				s.native.applied.done = restored.done
			}
		}
	case "POST /api/desktop/action":
		var rec *nativeRecord
		rec, err = loadNative(path)
		if err == nil {
			err = s.nativeAction(r.Context(), path, rec, request)
			if err == nil {
				s.native.applied = rec.binding
			}
		}
		s.native.file, s.native.summary = nil, nil
	}
	if err != nil {
		if errors.Is(err, errCoreChanged) {
			fail(w, 409, err.Error())
			return
		}
		fail(w, 422, err.Error())
		return
	}
	reply(w, 200, response)
}

func (rec *nativeRecord) changeMode(mode int) error {
	if mode < 0 || mode > 2 {
		return errors.New("出站模式无效")
	}
	if len(rec.Routes) != 3 || rec.Routes[mode] == nil {
		return errors.New("此模式缺少可用路由，请在配置页检查节点和规则并保存")
	}
	if rec.Runtime == nil && mode == 2 {
		rec.Runtime, rec.DirectRuntime = rec.DirectRuntime, nil
	}
	if rec.Runtime == nil || mode != 2 && len(rec.summary()["nodes"].([]string)) == 0 {
		return errors.New("请先在订阅页导入并启用节点")
	}
	route := rec.Routes[mode]
	final, _ := route["final"].(string)
	if final == "" || restricted(route) || mode == 1 && final != "PROXY" || mode == 2 && final != "DIRECT" {
		return errNativeData
	}
	// Native/tray switches may be requested without a live editor. Keep the
	// resolver plan paired with its route and the saved snapshots reusable.
	smart := asMap(rec.Model["policy"])["smartDNS"] == true
	dns, hasDNS := route["infin_mode_dns"]
	if hasDNS != smart || hasDNS && len(asMap(dns)) == 0 {
		return errNativeData
	}
	if mode != 0 {
		// Non-rule modes may sniff or intercept DNS, but never apply
		// arbitrary routing rules, ports or redirects.
		for _, rule := range arr(route["rules"]) {
			if asMap(rule)["action"] != "sniff" && !nativeDNSIntercept(asMap(rule)) {
				return errNativeData
			}
		}
	}
	if hasDNS {
		route = maps.Clone(route)
		delete(route, "infin_mode_dns")
		rec.Runtime.Config["dns"] = dns
	}
	rec.Runtime.Config["route"] = route
	rec.Mode = mode
	rec.Model["mode"] = mode
	return nil
}

func nativeDNSIntercept(rule map[string]any) bool {
	ports := arr(rule["port"])
	return len(rule) == 2 && rule["action"] == "hijack-dns" && len(ports) == 1 && ports[0] == json.Number("53")
}

// A cached launch must not silently run an older TUN configuration when
// the editor already promises DNS interception.
func (rec *nativeRecord) checkSmartDNS() error {
	if asMap(rec.Model["policy"])["smartDNS"] != true {
		return nil
	}
	cfg := rec.Runtime.Config
	route := asMap(cfg["route"])
	if route["infin_smart_dns"] != true || len(arr(asMap(cfg["dns"])["servers"])) == 0 {
		return errors.New("智能 DNS 与运行方案不一致，请从概览重新应用配置")
	}
	for _, raw := range arr(cfg["inbounds"]) {
		ib := asMap(raw)
		if ib["type"] == "tun" && (ib["dns_mode"] != "hijack" || ib["tag"] != "infin-tun-web" ||
			!slices.ContainsFunc(arr(route["rules"]), func(v any) bool { return nativeDNSIntercept(asMap(v)) })) {
			return errors.New("智能 DNS 接管配置不完整，请从概览重新应用 TUN 设置")
		}
	}
	return nil
}

func (s *server) nativeAction(ctx context.Context, path string, rec *nativeRecord, req nativeAction) error {
	if req.Action != "start" && req.Action != "select" && req.Action != "reset" && req.Action != "system" && req.Action != "mode" {
		return errors.New("不支持的桌面操作")
	}
	if rec == nil || rec.Runtime == nil && req.Action != "mode" {
		return errors.New("请先在配置页解锁并保存可用配置")
	}
	summary := rec.summary()
	if summary["ready"] != true && req.Action != "mode" {
		return errors.New("请先在订阅页导入并启用节点")
	}
	c := s.core
	p := c.current()
	var apply func() error
	var undo func() error
	switch req.Action {
	case "start":
		if p != nil {
			return errors.New("内核已在运行")
		}
		req.startStopped = true
		return rec.start(ctx, c, req)
	case "select", "reset":
		if req.ExpectedPID != 0 && (p == nil || p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid != req.ExpectedPID) {
			return errCoreChanged
		}
		if req.Action == "select" && (req.Node == "" || len(req.Node) > 512 || strings.ContainsAny(req.Node, "\x00\r\n") || !slices.Contains(summary["nodes"].([]string), req.Node)) {
			return errors.New("请选择有效节点")
		}
		group := summary["smartGroup"].(string)
		if req.Group != nil && *req.Group != group || req.Action == "reset" && (group == "" || req.Group == nil || req.Node != "") {
			return errors.New("所选策略组已变化，请刷新后重试")
		}
		if s.native.applied.matches(rec, p) {
			rec.binding.done = p.done
		}
		strategy := summary["strategy"]
		if strategy == "smart" && p != nil {
			action := "pin"
			if req.Action == "reset" {
				action = "reset"
			} else if !slices.Contains(summary["smartMembers"].([]string), req.Node) {
				return errors.New("此节点不属于当前 Smart 组，请前往策略组页切换")
			}
			if !s.native.applied.matches(rec, p) || nativeSmartEngine(p, summary) == nil || !s.matchesSelectors(ctx, p, rec.Runtime.selection()) || p.pool.smartControl(ctx, group, action, req.Node, 0) != nil {
				return errors.New("当前 Smart 组未生效，请在策略组页重新应用配置")
			}
			return nil
		}
		if strategy == "smart" {
			return errors.New("请先启动 Smart，再临时固定节点")
		}
		if strategy != "" {
			return errors.New("当前策略自动选择节点，请在策略组页调整")
		}
		sel := rec.selector()
		if !slices.Contains(arr(sel["outbounds"]), any(req.Node)) {
			return errors.New("请在策略组页选择此节点")
		}
		prev, _ := sel["default"].(string)
		sel["default"] = req.Node
		rec.Model["picked"], rec.Model["auto"], rec.Model["dynamic"] = req.Node, false, ""
		if prev == "AUTO" {
			sel["outbounds"] = slices.DeleteFunc(arr(sel["outbounds"]), func(v any) bool { return v == "AUTO" })
			rec.Runtime.Config["outbounds"] = slices.DeleteFunc(arr(rec.Runtime.Config["outbounds"]), func(v any) bool { return asMap(v)["tag"] == "AUTO" })
		}
		if p != nil {
			change := func(node string) error {
				b, _ := json.Marshal(map[string]string{"name": node})
				if _, err := p.call(ctx, http.MethodPut, "/proxies/PROXY", b); err != nil {
					return errors.New("切换失败，请在策略组页核对当前运行的策略")
				}
				return nil
			}
			apply = func() error { return change(req.Node) }
			undo = func() error { return change(prev) }
		}
	case "mode":
		if req.Mode == nil {
			return errors.New("请选择出站模式")
		}
		if err := rec.changeMode(*req.Mode); err != nil {
			return err
		}
	case "system":
		if req.Enable == nil {
			return errors.New("请明确选择是否启用系统代理")
		}
		enable := *req.Enable
		if enable && !req.AllowSystemProxy {
			return errors.New("请明确确认修改系统代理")
		}
		var mixed map[string]any
		for _, raw := range arr(rec.Runtime.Config["inbounds"]) {
			in := asMap(raw)
			if in["type"] == "mixed" {
				if mixed != nil {
					return errNativeData
				}
				mixed = in
			} else if in["set_system_proxy"] == true {
				return errNativeData
			}
		}
		if mixed == nil {
			return errors.New("没有可用的本机混合入站，请检查网络设置")
		}
		if enable {
			mixed["set_system_proxy"] = true
		} else {
			delete(mixed, "set_system_proxy")
		}
		rec.System = enable
		rec.Model["system"] = enable
	}
	if p != nil && (req.Action == "mode" || req.Action == "system") {
		apply = func() error { return rec.start(ctx, c, req) }
		undo = func() error {
			old, err := loadNative(path)
			if err != nil || old == nil || old.Runtime == nil {
				return errNativeCache
			}
			// Never silently re-enable a proxy that the user turned off.
			if old.System && !rec.System {
				c.stop(false)
				return errNativeCache
			}
			return old.start(context.Background(), c, req)
		}
	}
	temp, err := stageNative(path, rec)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	if apply != nil {
		if c.current() != p {
			return errors.New("内核运行状态已变化，请重新操作")
		}
		if err = apply(); err != nil {
			return err
		}
	}
	if err = commitNative(temp, path); err != nil {
		if undo != nil && undo() != nil {
			return errors.New("配置保存和运行回退均未完成，请检查内核及系统代理")
		}
		return err
	}
	return nil
}

func (rec *nativeRecord) start(ctx context.Context, c *console, req nativeAction) error {
	return rec.startChecked(ctx, c, req, 0, nil)
}

func (rec *nativeRecord) startChecked(ctx context.Context, c *console, req nativeAction, expectedPID int, commit func() error) error {
	if err := rec.checkSmartDNS(); err != nil {
		return err
	}
	// prepare modifies the configuration in place. Only pass it a deep copy
	// without any consent flags from disk, using fresh caller permissions.
	encoded, err := json.Marshal(rec.Runtime)
	if err != nil {
		return errNativeData
	}
	defer clear(encoded)
	d := json.NewDecoder(bytes.NewReader(encoded))
	d.UseNumber()
	d.DisallowUnknownFields()
	var in configRequest
	if d.Decode(&in) != nil {
		return errNativeData
	}
	in.startStopped = req.startStopped
	in.HotOnly = req.HotOnly
	in.AllowTun = req.AllowTun
	in.AllowSystemProxy = req.AllowSystemProxy
	for _, raw := range arr(in.Config["inbounds"]) {
		ib := asMap(raw)
		if ib["type"] == "tun" && !in.AllowTun {
			return errors.New("请明确确认 TUN 权限")
		}
		if ib["set_system_proxy"] == true && !in.AllowSystemProxy {
			return errors.New("请明确确认修改系统代理")
		}
	}
	if err := c.applyIfCurrent(ctx, in, true, expectedPID, commit); err != nil {
		return err
	}
	// prepare assigns a fresh control secret to this particular launch.
	// Don't bind an unrelated core that raced with the return from apply.
	api := asMap(asMap(in.Config["experimental"])["clash_api"])
	if p := c.current(); p != nil && p.secret != "" && p.secret == api["secret"] {
		rec.binding.done = p.done
	}
	return nil
}

//go:build !infin_router

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type probeControl struct {
	mu   sync.Mutex
	jobs map[string]context.CancelFunc
	used int
}

const maxProbeNodes = 4

// Delay streams share one per-server node budget, including separate stopped
// jobs with independent temporary cores. Legacy jobs and transfers remain
// exclusive. A cancelled job owns its slots until its child process exits.
func (pc *probeControl) reserve(req probeRequest, cancel context.CancelFunc) (release func()) {
	weight := maxProbeNodes
	if req.Stream {
		weight = len(req.Names)
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if pc.used+weight > maxProbeNodes || pc.jobs[req.ID] != nil {
		return nil
	}
	if pc.jobs == nil {
		pc.jobs = make(map[string]context.CancelFunc)
	}
	pc.used += weight
	pc.jobs[req.ID] = cancel
	return func() {
		pc.mu.Lock()
		delete(pc.jobs, req.ID)
		pc.used -= weight
		pc.mu.Unlock()
	}
}

func (pc *probeControl) stop(id string) bool {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if id == "" || pc.jobs[id] == nil {
		return false
	}
	pc.jobs[id]()
	return true
}

func (r probeRequest) validate() error {
	if r.Stream && (r.Kind != "delay" || r.ID == "") {
		return errProbeNodes
	}
	// An applied group's settings are authoritative. Direct comparisons
	// always use the original fixed destination with a separate confirmation.
	if t := r.Target; t != nil && (r.Kind != "delay" || r.Group != "" || r.Direct || !t.valid() || *t == (smartProbeOptions{})) {
		return errProbeNodes
	}
	if r.Group != "" && (r.Kind != "delay" || r.Direct || r.PID <= 0) {
		return errProbeNodes
	}
	if r.ID != "" && !connectionID.MatchString(r.ID) {
		return errProbeNodes
	}
	if r.Direct {
		if len(r.Names) != 1 || r.Names[0] != "DIRECT" || r.Nodes != nil || r.PID != 0 || r.Kind == "udp" {
			return errProbeNodes
		}
	}
	if r.PID < 0 || r.PID != 0 && r.Nodes != nil {
		return errProbeNodes
	}
	if r.Kind == "bandwidth" || r.Kind == "upload" {
		if len(r.Names) != 1 {
			return errProbeNodes
		}
		_, err := r.transferSpec.normalize()
		return err
	}
	if r.transferSpec != (transferSpec{}) || r.Kind != "delay" && r.Kind != "udp" || len(r.Names) < 1 || len(r.Names) > maxProbeNodes {
		return errProbeNodes
	}
	return nil
}
func nodeKey(nodes any) [32]byte {
	data, _ := json.Marshal(nodes)
	defer clear(data)
	return sha256.Sum256(data)
}

// All interactive measurements, including the two legacy single-node
// endpoints, discard a result if the underlying route changed mid-request.
// Notifications catch quick A -> B -> A transitions; polling is the fallback.
type probeScope struct {
	ctx      context.Context
	cancel   context.CancelFunc
	network  *networkWatch
	key      string
	started  time.Time
	switched atomic.Bool
	done     chan struct{}
}

func beginProbeScope(parent context.Context) *probeScope {
	ctx, cancel := context.WithCancel(parent)
	s := &probeScope{ctx: ctx, cancel: cancel, network: watchNetwork(), started: time.Now(), done: make(chan struct{})}
	s.key = observeNetwork().Key
	go func() {
		defer close(s.done)
		timer := time.NewTicker(time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.network.wake:
			case <-timer.C:
			}
			if s.network.changed() || observeNetwork().Key != s.key {
				s.switched.Store(true)
				s.cancel()
				return
			}
		}
	}()
	return s
}

func (s *probeScope) close() {
	s.cancel()
	<-s.done
	s.network.close()
}

func (s *probeScope) staleReason(c *console, p *process) string {
	if p != nil && c.current() != p {
		return "内核已切换，本次结果已丢弃"
	}
	if s.switched.Load() || s.key != observeNetwork().Key || s.network.changed() {
		return "网络已经改变，本次结果已丢弃"
	}
	return ""
}

func (s *probeScope) stale(w http.ResponseWriter, c *console, p *process) bool {
	if message := s.staleReason(c, p); message != "" {
		fail(w, 409, message)
		return true
	}
	return false
}

// A live group can select only its already approved settings.
func (p *pool) probeGroup(group string, names []string) (GroupPlan, bool) {
	if group == "" {
		return GroupPlan{}, true
	}
	for _, e := range p.engines {
		if e.plan.Tag != group || e.plan.Type != "smart" {
			continue
		}
		for _, name := range names {
			if !slices.Contains(e.plan.Outbounds, name) {
				return GroupPlan{}, false
			}
		}
		return e.plan, true
	}
	return GroupPlan{}, false
}

func (s *server) serveProbe(w http.ResponseWriter, r *http.Request) {
	var req probeRequest
	if !decode(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if !s.probeMu.TryRLock() {
		fail(w, 429, "已有测速正在进行，请稍后重试")
		return
	}
	defer s.probeMu.RUnlock()
	parent, cancel := context.WithCancel(r.Context())
	defer cancel()
	release := s.probeCtrl.reserve(req, cancel)
	if release == nil {
		fail(w, 429, "已有测速正在进行，请稍后重试")
		return
	}
	defer release()
	scope := beginProbeScope(parent)
	defer scope.close()
	ctx := scope.ctx
	if req.Network != "" && req.Network != scope.key {
		fail(w, 409, "网络已经改变，请重新测速")
		return
	}
	var active *process
	var rows []result
	var err error
	var sourceChanged func() bool
	stale := func() string {
		if sourceChanged != nil && sourceChanged() {
			return "订阅已更新，本次结果已丢弃"
		}
		return scope.staleReason(s.core, active)
	}
	var stream *probeStream
	measure := func(c context.Context, p *pool) {
		if !req.Stream {
			rows = p.probeRows(c, req)
			return
		}
		stream = &probeStream{w: w, key: scope.key}
		rows = stream.run(c, p, req, stale, cancel)
	}
	switch {
	case req.Direct:
		// Only user-confirmed comparisons, fixed public destinations only. Bypass
		// environment proxy variables. OS-level tunnels may still carry this.
		p := newPool()
		defer p.cancel()
		measure(ctx, p)
	case req.PID != 0:
		active = s.core.current()
		if active == nil || active.pool == nil || active.cmd == nil || active.cmd.Process == nil || active.cmd.Process.Pid != req.PID {
			fail(w, 409, "内核已切换，请刷新")
			return
		}
		for i, name := range req.Names {
			if active.pool.users[name] == "" || slices.Contains(req.Names[:i], name) {
				fail(w, 400, errProbeNodes.Error())
				return
			}
		}
		if _, ok := active.pool.probeGroup(req.Group, req.Names); !ok {
			fail(w, 400, errProbeNodes.Error())
			return
		}
		measure(ctx, active.pool)
	default:
		nodes, e := s.probeInputs(req)
		if e != nil {
			fail(w, 400, e.Error())
			return
		}
		if s.core.core == "" || s.core.version == "" {
			fail(w, 409, "未找到可用的 sing-box 测速内核")
			return
		}
		if req.Nodes == nil {
			prior := nodeKey(nodes)
			sourceChanged = func() bool {
				now, e := s.probeInputs(req)
				return e != nil || nodeKey(now) != prior
			}
		}
		err = s.core.isolatedProbe(ctx, nodes, measure)
	}
	// Never append an HTTP error or a second status line to a committed
	// stream. Workspaces accept the previews only after a successful done.
	reject := func(status int, message string) {
		if stream != nil && stream.committed {
			_ = stream.write(result{"ok": false, "error": message})
		} else {
			fail(w, status, message)
		}
	}
	if stream != nil && stream.invalid != "" {
		reject(409, stream.invalid)
		return
	}
	if reason := stale(); reason != "" {
		reject(409, reason)
		return
	}
	if err != nil || ctx.Err() != nil {
		message := "测速已取消或超时"
		if errors.Is(err, errProbeStart) {
			message = errProbeStart.Error()
		}
		reject(502, message)
		return
	}
	if stream != nil {
		_ = stream.write(result{"ok": true, "network": scope.key, "phase": "done", "results": rows})
		return
	}
	for i, row := range rows {
		if active != nil && req.Kind == "bandwidth" {
			active.pool.recordProbeSpeed(req.Names[i], row, scope.started)
		}
		stampMeasurement(row, scope.key)
	}
	reply(w, 200, result{"ok": true, "results": rows, "network": scope.key})
}

func stampMeasurement(row result, key string) {
	row["measuredAt"] = time.Now().UnixMilli()
	row["network"] = key
}
func (p *pool) probeBatch(ctx context.Context, kind string, names []string) []result {
	return p.probeRows(ctx, probeRequest{Kind: kind, Names: names})
}
func (p *pool) probeRows(ctx context.Context, req probeRequest) []result {
	return p.probeRowsProgress(ctx, req, nil)
}

func (p *pool) probeRowsProgress(ctx context.Context, req probeRequest, emit func(string, result)) []result {
	plan, valid := p.probeGroup(req.Group, req.Names)
	if !valid {
		return nil
	}
	if req.Target != nil {
		// A local copy keeps the same target resolution and Smart feedback
		// checks as a group measurement, without changing a running plan.
		plan = GroupPlan{Type: "smart", SmartProbe: &smartProbeConfig{smartProbeOptions: *req.Target}}
	}
	rows := make([]result, len(req.Names))
	var wg sync.WaitGroup
	for i, name := range req.Names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			row := result{"name": name}
			switch req.Kind {
			case "udp":
				status, ms := p.probeUDP(ctx, name)
				row["udp"] = status
				if ms > 0 {
					row["udpMs"] = ms
				}
			case "delay":
				var d nodeDelay
				var err error
				var first func(nodeDelay)
				if emit != nil {
					first = func(sample nodeDelay) {
						firstRow := result{"name": name, "measuredAt": time.Now().UnixMilli()}
						sample.writeTo(firstRow)
						row["measuredAt"] = firstRow["measuredAt"]
						emit("first", firstRow)
					}
				}
				if req.Direct {
					timeout, stop := context.WithTimeout(ctx, 6*time.Second)
					defer stop()
					var ok bool
					_, d, ok = p.checkProbeTargetProgress(timeout, "", nil, true, publicDial, defaultProbeURL, first)
					if !ok {
						err = errProbe
					}
				} else {
					d, err = p.measureGroupNodeProgress(ctx, name, nil, plan, first)
				}
				if err == nil {
					d.writeTo(row)
				} else {
					row["error"] = "节点延迟测试未通过"
					if d.failure != "" {
						row["failure"] = d.failure
					}
				}
			case "bandwidth", "upload":
				var direct probeDial
				if req.Direct {
					direct = publicDial
				}
				metrics, err := p.transfer(ctx, name, req.Kind == "upload", req.transferSpec, nil, direct)
				if err != nil {
					if errors.Is(err, errThrottled) {
						row["error"] = errThrottled.Error()
					} else {
						row["error"] = errTransfer.Error()
					}
				} else {
					for k, v := range metrics {
						row[k] = v
					}
				}
			}
			rows[i] = row
			if emit != nil {
				emit("result", row)
			}
		}()
	}
	wg.Wait()
	return rows
}

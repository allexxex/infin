//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
	"weak"
)

// Only aggregate byte counts and UTC buckets leave memory, explicitly opted
// in. There is no host, policy, node, DNS record, device or process identity.
type trafficHour struct {
	Time int64 `json:"hour"`
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}
type usageData struct {
	Days int           `json:"days"`
	Rows []trafficHour `json:"rows"`
}
type usageLedger struct {
	mu     sync.Mutex
	path   string
	state  usageData
	last   trafficHour
	source weak.Pointer[process]
	failed bool
}

func usageDays(d int) bool { return d == 0 || d == 1 || d == 7 || d == 30 || d == 90 }
func (m *usageLedger) trim(now time.Time) {
	if m.state.Days == 0 {
		m.state.Rows = nil
		return
	}
	cutoff := now.Unix()/3600 - int64(m.state.Days*24) + 1
	keep := m.state.Rows[:0]
	for _, h := range m.state.Rows {
		if h.Time >= cutoff && h.Time <= now.Unix()/3600 && h.Up >= 0 && h.Down >= 0 {
			keep = append(keep, h)
		}
	}
	m.state.Rows = keep
}
func (m *usageLedger) init(ctx context.Context, c *console, dir string) {
	if !filepath.IsAbs(dir) {
		return
	}
	m.path = filepath.Join(dir, "infin", "usage-v1.json")
	if info, err := os.Lstat(m.path); err == nil {
		var d usageData
		if info.Mode().IsRegular() && info.Size() <= 512<<10 {
			b, err := os.ReadFile(m.path)
			if err == nil && json.Unmarshal(b, &d) == nil && usageDays(d.Days) && len(d.Rows) <= 90*24 {
				m.state = d
				m.trim(time.Now())
			} else {
				m.failed = true
			}
		} else {
			m.failed = true
		}
	}
	c.onStopping = m.capture
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				m.capture(c.current())
			}
		}
	}()
}
func (m *usageLedger) store() error {
	if m.path == "" {
		return errors.New("此运行环境不支持持久统计")
	}
	if m.state.Days == 0 {
		if err := os.Remove(m.path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	dir := filepath.Dir(m.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	b, err := json.Marshal(m.state)
	if err != nil {
		return err
	}
	name, err := stageConfig(dir, b)
	if err != nil {
		return err
	}
	defer os.Remove(name)
	return os.Rename(name, m.path)
}
func readUsage(p *process) (trafficHour, bool) {
	if p == nil {
		return trafficHour{}, true
	}
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	var v struct{ UploadTotal, DownloadTotal int64 }
	path := "/connections"
	if p.hot.enabled {
		path = "/infin/total"
	}
	b, err := p.call(ctx, "GET", path, nil)
	if err != nil || json.Unmarshal(b, &v) != nil || v.UploadTotal < 0 || v.DownloadTotal < 0 {
		return trafficHour{}, false
	}
	return trafficHour{Up: v.UploadTotal, Down: v.DownloadTotal}, true
}
func (m *usageLedger) count(now time.Time, p *process, value trafficHour) bool {
	if m.state.Days == 0 {
		return false
	}
	before := len(m.state.Rows)
	m.trim(now)
	if p == nil {
		return before != len(m.state.Rows)
	}
	// A ledger must not keep an exited core, flow history or node credentials alive.
	if m.source != weak.Make(p) {
		m.last = trafficHour{}
		m.source = weak.Make(p)
	}
	up, down := max(0, value.Up-m.last.Up), max(0, value.Down-m.last.Down)
	m.last = value
	if up == 0 && down == 0 {
		return before != len(m.state.Rows)
	}
	ts := now.Unix() / 3600
	for i := range m.state.Rows {
		h := &m.state.Rows[i]
		if h.Time == ts {
			h.Up += up
			h.Down += down
			return true
		}
	}
	m.state.Rows = append(m.state.Rows, trafficHour{ts, up, down})
	sort.Slice(m.state.Rows, func(i, j int) bool { return m.state.Rows[i].Time < m.state.Rows[j].Time })
	return true
}
func (m *usageLedger) capture(p *process) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.Days == 0 {
		return
	}
	if current, ok := readUsage(p); ok {
		if m.count(time.Now(), p, current) || m.failed {
			m.failed = m.store() != nil
		}
	}
}
func (s *server) serveUsage(w http.ResponseWriter, r *http.Request) {
	var change struct {
		Days  *int
		Clear bool
	}
	m := &s.usage
	if r.Method == "POST" {
		if !decode(w, r, &change) {
			return
		}
		if change.Days == nil || !usageDays(*change.Days) {
			fail(w, 400, "请选择有效的统计周期")
			return
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p := s.core.current()
	sample, ok := readUsage(p)
	if change.Days != nil {
		if !ok && *change.Days > 0 {
			fail(w, 409, "请先确认内核运行状态")
			return
		}
		old, base, source := m.state, m.last, m.source
		m.state.Rows = append([]trafficHour{}, old.Rows...)
		if change.Clear || old.Days == 0 || *change.Days == 0 {
			m.state.Rows = nil
			m.source = weak.Make(p)
			m.last = sample
		} else {
			m.count(time.Now(), p, sample)
		}
		m.state.Days = *change.Days
		m.trim(time.Now())
		if err := m.store(); err != nil {
			m.state, m.last, m.source = old, base, source
			m.failed = true
			fail(w, 409, "无法写入流量统计，设置保持不变")
			return
		}
		m.failed = false
	} else if ok && m.count(time.Now(), p, sample) {
		m.failed = m.store() != nil
	}
	reply(w, 200, result{"days": m.state.Days, "rows": m.state.Rows, "live": sample, "available": m.path != "", "error": m.failed, "reading": ok, "exact": p != nil && p.hot.enabled})
}

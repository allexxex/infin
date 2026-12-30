//go:build !infin_router

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// The HTTP handler exclusively owns the writer. Each node produces at most
// two events; buffer them all so flushing a first result or checking the
// network cannot delay the second HEAD or consume its timing budget.
type probeStream struct {
	w         http.ResponseWriter
	key       string
	committed bool
	invalid   string
}

func (s *probeStream) write(line result) error {
	if !s.committed {
		s.w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		s.committed = true
	}
	return json.NewEncoder(s.w).Encode(line)
}

func (s *probeStream) run(ctx context.Context, p *pool, req probeRequest, stale func() string, cancel context.CancelFunc) []result {
	events := make(chan result, 2*len(req.Names))
	var rows []result
	go func() {
		defer close(events)
		rows = p.probeRowsProgress(ctx, req, func(phase string, row result) {
			if row["measuredAt"] == nil {
				row["measuredAt"] = time.Now().UnixMilli()
			}
			row["network"] = s.key
			events <- result{"ok": true, "phase": phase, "network": s.key, "result": row}
		})
	}()
	controller := http.NewResponseController(s.w)
	for line := range events {
		if ctx.Err() != nil {
			continue
		}
		if s.invalid = stale(); s.invalid != "" || s.write(line) != nil || controller.Flush() != nil {
			cancel()
		}
	}
	return rows
}

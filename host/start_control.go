package main

import (
	"context"
	"errors"
	"sync"
)

// An operation waiting for the previous desktop write or core change must
// still be cancellable. The zero value is ready for use.
type operationGate struct {
	once sync.Once
	held chan struct{}
}

func (g *operationGate) lock(ctx context.Context) bool {
	g.once.Do(func() { g.held = make(chan struct{}, 1) })
	select {
	case g.held <- struct{}{}:
		if ctx.Err() == nil {
			return true
		}
		g.Unlock()
	case <-ctx.Done():
	}
	return false
}

func (g *operationGate) Lock() { g.lock(context.Background()) }

func (g *operationGate) Unlock() { <-g.held }

var errStartCancelled = errors.New("已取消启动")

type startKey struct{}

// Only operations with a client-supplied ID join this control. A cancellation
// never targets an unrelated start, a running core, or a rollback.
type startControl struct {
	mu     sync.Mutex
	id     string
	stage  string
	cancel context.CancelFunc
}

func (s *startControl) begin(parent context.Context, id string) (context.Context, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id != "" {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.WithValue(parent, startKey{}, s))
	s.id, s.stage, s.cancel = id, "queued", cancel
	return ctx, func() {
		s.mu.Lock()
		s.id, s.stage, s.cancel = "", "", nil
		s.mu.Unlock()
		cancel()
	}
}

func (s *startControl) currentStage() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stage
}

func (s *startControl) abort(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" || s.id != id || s.cancel == nil {
		return false
	}
	s.stage = "cancelling"
	s.cancel()
	s.cancel = nil
	return true
}

// Entering the commit phase and accepting a cancel are mutually exclusive.
// Once the commit wins, its actual outcome is returned to the caller.
func startStage(ctx context.Context, stage string) bool {
	if s, _ := ctx.Value(startKey{}).(*startControl); s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if stage != "restoring" && ctx.Err() != nil {
			return false
		}
		s.stage = stage
		if stage == "saving" || stage == "restoring" {
			s.cancel = nil
		}
	}
	return ctx.Err() == nil
}

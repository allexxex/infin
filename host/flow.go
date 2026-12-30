package main

import (
	"crypto/subtle"

	"regexp"
	"strings"
	"sync"
	"time"
)

// Only the private SOCKS relay in the matching core appends a flow UUID.
// Normal sing-box builds use the unmodified account, with no claimed node.
var flowUUID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

func authenticateFlow(raw, password []byte, user, pass string) (string, bool) {
	u, id, found := strings.Cut(string(raw), ":")
	ok := subtle.ConstantTimeCompare([]byte(u), []byte(user)) & subtle.ConstantTimeCompare(password, []byte(pass))
	if ok != 1 || found && (!strings.HasPrefix(user, "infin-flow-") || !flowUUID.MatchString(id)) {
		return "", false
	}
	return id, true
}

type flowStep struct {
	Node     string `json:"node"`
	State    string `json:"state"`
	Offset   int64  `json:"offsetUs"`
	Time     int64  `json:"elapsedUs,omitempty"`
	Parallel bool   `json:"parallel,omitempty"`
}
type flowEvidence struct {
	QuietMS     int64      `json:"quietMs,omitempty"`
	LateReplyMS int64      `json:"lateReplyMs,omitempty"`
	Group       string     `json:"group"`
	Type        string     `json:"type"`
	Winner      string     `json:"winner,omitempty"`
	DNSMode     string     `json:"dnsMode,omitempty"`
	Started     time.Time  `json:"started"`
	Attempts    []flowStep `json:"attempts"`
	Multiple    bool       `json:"multiple,omitempty"`
	Skipped     int        `json:"skipped,omitempty"`
}
type flowRecord struct {
	mu sync.Mutex
	flowEvidence
	udpTarget string
}
type flowBook struct {
	mu    sync.Mutex
	byID  map[string]*flowRecord
	order []string
}

func (b *flowBook) start(id string, e *engine) *flowRecord {
	if id == "" || e == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.byID == nil {
		b.byID = make(map[string]*flowRecord)
	}
	if row := b.byID[id]; row != nil {
		return row
	}
	if len(b.byID) >= 4096 {
		delete(b.byID, b.order[0])
		b.order[0] = ""
		b.order = b.order[1:]
	}
	row := &flowRecord{flowEvidence: flowEvidence{Group: e.plan.Tag, Type: e.plan.Type, Started: time.Now()}}
	b.byID[id] = row
	b.order = append(b.order, id)
	return row
}
func (b *flowBook) snapshot(id string) (flowEvidence, bool) {
	b.mu.Lock()
	x := b.byID[id]
	b.mu.Unlock()
	if x == nil {
		return flowEvidence{}, false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	v := x.flowEvidence
	v.Attempts = append([]flowStep{}, v.Attempts...)
	return v, true
}
func (b *flowBook) clear(keep map[string]bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	order := make([]string, 0, len(keep))
	for _, id := range b.order {
		if keep[id] {
			order = append(order, id)
		} else {
			delete(b.byID, id)
		}
	}
	b.order = order
}
func (x *flowRecord) silence(elapsed time.Duration, answered bool) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if answered {
		if x.QuietMS != 0 {
			x.LateReplyMS = elapsed.Milliseconds()
		}
	} else {
		x.QuietMS = elapsed.Milliseconds()
	}
}
func (x *flowRecord) step(node, state string, parallel bool) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	t := time.Since(x.Started).Microseconds()
	if state == "winner" || state == "forwarded" {
		if !x.Multiple {
			x.Winner = node
			x.DNSMode = ""
		}
	}
	if state != "dial" {
		for i := len(x.Attempts) - 1; i >= 0; i-- {
			a := &x.Attempts[i]
			if a.Node == node && (a.State == "dial" || a.State == "forwarded" && (state == "no-reply" || state == "answered")) {
				a.State = state
				a.Time = t - a.Offset
				return
			}
		}
	}
	if len(x.Attempts) >= 24 {
		x.Attempts = append(x.Attempts[:0], x.Attempts[1:]...)
		x.Skipped++
	}
	x.Attempts = append(x.Attempts, flowStep{Node: node, State: state, Offset: t, Parallel: parallel})
}
func (x *flowRecord) udp(key string) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.udpTarget == "" {
		x.udpTarget = key
	}
	if x.udpTarget != key {
		x.Multiple = true
		x.Winner = ""
		x.DNSMode = ""
	}
}

// Attach only what the successful relay handoff proves. Do not keep a host,
// resolve it again, or infer a resolver from the current routing policy.
func (x *flowRecord) sentTo(node, mode string) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.Multiple && x.Winner == node {
		x.DNSMode = mode
	}
}

func (x *flowRecord) finish() {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for i := range x.Attempts {
		s := &x.Attempts[i]
		if s.State == "dial" {
			s.State = "cancelled"
			s.Time = time.Since(x.Started).Microseconds() - s.Offset
		}
	}
}

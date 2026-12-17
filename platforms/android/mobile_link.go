// Only the paired Activity can publish link snapshots. Do not persist them,
// include them in API replies or give them to a share/import handler.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"
)

type mobileFeed struct {
	mu     sync.Mutex
	seq    uint64
	frame  []byte
	active map[chan struct{}]struct{}
}

var androidLinks mobileFeed

func (m *mobileFeed) update(seq uint64, data json.RawMessage) {
	// JSON decoded from the private scanner may contain embedded whitespace
	// but one line on the child pipe must always correspond to one update.
	var line bytes.Buffer
	if len(data) == 0 || len(data) > 3000 || data[0] != '{' || json.Compact(&line, data) != nil {
		line.Reset()
		line.WriteString("{}")
	}
	line.WriteByte('\n')
	m.mu.Lock()
	defer m.mu.Unlock()
	if seq <= m.seq {
		return
	}
	m.seq, m.frame = seq, line.Bytes()
	for wake := range m.active {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (m *mobileFeed) snapshot() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.frame) == 0 {
		return []byte("{}\n")
	}
	return m.frame
}

func (m *mobileFeed) detach(wake chan struct{}) {
	m.mu.Lock()
	delete(m.active, wake)
	m.mu.Unlock()
}

// Only the long-lived app core has its configuration on disk. Isolated
// probes, version checks and validation keep their existing stdin protocols.
func (m *mobileFeed) start(cmd *exec.Cmd, done <-chan struct{}) error {
	if cmd.Stdin != nil || done == nil {
		return errors.New("network notification channel unavailable")
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()
	wake := make(chan struct{}, 1)
	m.mu.Lock()
	if m.active == nil {
		m.active = make(map[chan struct{}]struct{})
	}
	m.active[wake] = struct{}{}
	m.mu.Unlock()
	cmd.Stdin = r
	cmd.Env = append(cmd.Environ(), "INFIN_ANDROID_LINK=1")
	// Always send a bounded initial snapshot before launching: there is no
	// window during which the first connection falls back to a guessed NIC.
	if _, err = w.Write(m.snapshot()); err == nil {
		err = cmd.Start()
	}
	if err != nil {
		m.detach(wake)
		w.Close()
		return err
	}
	go func() {
		defer w.Close()
		defer m.detach(wake)
		for {
			select {
			case <-done:
				return
			case <-wake:
				_ = w.SetWriteDeadline(time.Now().Add(3 * time.Second))
				if _, err := w.Write(m.snapshot()); err != nil {
					return
				}
			}
		}
	}()
	return nil
}

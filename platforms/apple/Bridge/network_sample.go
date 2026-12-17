// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// Used by measurement invalidation and policy evaluation. The UI receives
// only a short generation, never MACs or IP addresses. Enumeration can be
// unavailable inside a restricted mobile extension.
type networkSample struct {
	Key        string
	Interfaces []string
}

var routeIdentity = func() []string { return nil }
var mobileNetwork atomic.Uint64

func observeNetwork() networkSample {
	entries, _ := net.Interfaces()
	var ids, labels []string
	if n := mobileNetwork.Load(); n > 0 {
		ids = append(ids, fmt.Sprintf("mobile:%d", n))
	}
	for _, nic := range entries {
		if nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := nic.Addrs()
		if err != nil {
			continue
		}
		inUse := false
		for _, a := range addrs {
			ip, _, err := net.ParseCIDR(a.String())
			if err != nil || !ip.IsGlobalUnicast() {
				continue
			}
			ids = append(ids, fmt.Sprintf("%d/%s/%s", nic.Index, nic.Name, a.String()))
			inUse = true
		}
		if inUse {
			labels = append(labels, nic.Name)
		}
	}
	if len(ids) == 0 {
		return networkSample{}
	}
	ids = append(ids, routeIdentity()...)
	sort.Strings(ids)
	digest := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	return networkSample{hex.EncodeToString(digest[:6]), labels}
}

// Keep the stable network identity separate from transient changes. A rapid
// A -> B -> A handoff can finish before either periodic sample and still
// invalidate in-flight measurements. Platforms without an event source
// continue to use the normal network snapshot and mobile counter.
// Android and Apple already deliver network changes through their native
// bridges. Wake the same watchers used by the desktop route monitors. The
// previous subscription can retire after a new one is already installed.
var mobileWake atomic.Pointer[func()]
var subscribeNetworkChanges = func(changed func()) func() {
	mobileWake.Store(&changed)
	return func() { mobileWake.CompareAndSwap(&changed, nil) }
}

func signalMobileNetwork() {
	if wake := mobileWake.Load(); wake != nil {
		(*wake)()
	}
}

var networkWatches networkWatchSet

type networkWatchSet struct {
	mu      sync.Mutex
	current *networkSource
}

type networkSource struct {
	revision  atomic.Uint64
	listeners atomic.Pointer[[]*networkWatch]
	stop      func()
}

type networkWatch struct {
	set    *networkWatchSet
	source *networkSource
	start  uint64
	wake   chan struct{}
	once   sync.Once
}

// OS callbacks must never wait for an observer, cancellation or a Go lock.
// Unsubscribing publishes a fresh immutable list. A callback still holding
// the old list may notify a retired channel, which is never closed or reused.
func (s *networkSource) signal() {
	s.revision.Add(1)
	if list := s.listeners.Load(); list != nil {
		for _, w := range *list {
			select {
			case w.wake <- struct{}{}:
			default:
			}
		}
	}
}

func watchNetwork() *networkWatch {
	return networkWatches.open(subscribeNetworkChanges)
}

func (set *networkWatchSet) open(start func(func()) func()) *networkWatch {
	set.mu.Lock()
	defer set.mu.Unlock()
	s := set.current
	if s == nil {
		s = &networkSource{}
		set.current = s
		s.stop = start(s.signal)
	}
	w := &networkWatch{set: set, source: s, wake: make(chan struct{}, 1)}
	next := []*networkWatch{w}
	if list := s.listeners.Load(); list != nil {
		next = append(next, (*list)...)
	}
	s.listeners.Store(&next)
	w.start = s.revision.Load()
	return w
}
func (w *networkWatch) changed() bool { return w.source.revision.Load() != w.start }

func (w *networkWatch) close() {
	w.once.Do(func() {
		set, s := w.set, w.source
		set.mu.Lock()
		current := *s.listeners.Load()
		next := make([]*networkWatch, 0, len(current)-1)
		for _, item := range current {
			if item != w {
				next = append(next, item)
			}
		}
		s.listeners.Store(&next)
		if len(next) == 0 {
			set.current = nil
		}
		set.mu.Unlock()
		// Some platforms wait for any active native callback here.
		if len(next) == 0 && s.stop != nil {
			s.stop()
		}
	})
}

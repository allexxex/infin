package tunnel

import (
	"context"
	"crypto/subtle"
	"crypto/x509"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
)

// The VPN path has no node/URL/configuration parser on its message channel.
// Only the same app instance that started this provider knows the in-memory
// session ID. A fresh provider never accepts a previous session's indices.
var activeMeasures atomic.Pointer[providerMeasures]
var measureKey = regexp.MustCompile("^[0-9a-f]{32}$")

const (
	measureStale    = `{"status":"stale"}`
	measureInvalid  = `{"status":"invalid"}`
	measureChanged  = `{"status":"networkChanged"}`
	measureCanceled = `{"status":"canceled"}`
)

type providerEdge struct {
	dial    probeDial
	tcpOnly bool
}
type providerMeasures struct {
	mu                   sync.Mutex
	wg                   sync.WaitGroup
	key                  string
	relay                *pool
	edges                map[int]providerEdge
	closed, online, busy bool
	last                 int64
	batch                *providerBatch
}
type providerBatch struct {
	ctx             context.Context
	stop            context.CancelFunc
	spec            measureRequest
	network         string
	next, remaining int
	seen            uint64
	changed         bool
}

// original is the configuration already validated by prepare, before any
// private accounting detours were attached. The actual dialer always comes
// from the running box, never from a reconstructed or default outbound.
func bindMeasures(key, original string, manager adapter.OutboundManager, relay *pool) *providerMeasures {
	var config struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if !measureKey.MatchString(key) || manager == nil || len(original) > 192<<10 ||
		json.Unmarshal([]byte(original), &config) != nil {
		return nil
	}
	a := &providerMeasures{key: key, relay: relay, edges: map[int]providerEdge{}}
	for i, node := range config.Outbounds {
		tag := "edge-" + strconv.Itoa(i)
		if i >= 64 || node["tag"] != tag {
			break
		}
		if !applePolicyNode(node, tag, true) {
			continue
		}
		out, ok := manager.Outbound(tag)
		kind := node["type"]
		// A Smart front turns the final node into a private SOCKS ingress.
		// Use that bound path, never dial the original node separately.
		if relay != nil && relay.chains[tag] != nil {
			kind = "socks"
		}
		if ok && out != nil && out.Tag() == tag && out.Type() == kind {
			a.edges[i] = providerEdge{fixedMeasureDial(out), tcpOnlyPeer(node)}
		}
	}
	return a
}

func (a *providerMeasures) networkChanged(online bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.online = online
	if b := a.batch; b != nil {
		b.changed = true
		b.stop()
	}
}

func (a *providerMeasures) close() {
	a.mu.Lock()
	a.closed = true
	if a.batch != nil {
		a.batch.stop()
	}
	a.mu.Unlock()
	// No new calls can get past closed. Drain the current dial before
	// CloseService disposes of the manager to which it belongs.
	a.wg.Wait()
}

// MeasureActive handles only m1:<session>:<batch>:cancel or
// m1:<session>:<batch>:<ordinal>:<edge>:<action>:<MiB>:<streams>.
func MeasureActive(message string) string {
	if a := activeMeasures.Load(); a != nil {
		return a.handle(message, nil)
	}
	return measureStale
}

func (a *providerMeasures) handle(message string, roots *x509.CertPool) string {
	if len(message) > 112 {
		return measureInvalid
	}
	fields := strings.Split(message, ":")
	if (len(fields) != 4 && len(fields) != 8) || fields[0] != "m1" ||
		subtle.ConstantTimeCompare([]byte(fields[1]), []byte(a.key)) != 1 {
		return measureStale
	}
	id, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != fields[2] {
		return measureInvalid
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || id < a.last {
		return measureStale
	}
	if len(fields) == 4 {
		if fields[3] != "cancel" {
			return measureInvalid
		}
		if a.batch != nil {
			a.batch.stop()
		}
		// Remember cancellation even if the worker has not started item 0.
		a.last, a.batch = id, nil
		return measureCanceled
	}
	var n [4]int
	for j, pos := range []int{3, 4, 6, 7} {
		v, err := strconv.ParseUint(fields[pos], 10, 7)
		if err != nil || strconv.FormatUint(v, 10) != fields[pos] {
			return measureInvalid
		}
		n[j] = int(v)
	}
	ordinal, index := n[0], n[1]
	r := measureRequest{Action: fields[5], MiB: n[2], Streams: n[3]}
	edge, ok := a.edges[index]
	if ordinal >= 64 || index >= 64 || !ok || !r.validBudget() {
		return measureInvalid
	}
	if !a.online {
		return measureChanged
	}
	if a.busy {
		return `{"status":"busy"}`
	}
	before := observeNetwork().Key
	if id > a.last && ordinal == 0 {
		if a.batch != nil {
			a.batch.stop()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		a.last, a.batch = id, &providerBatch{ctx: ctx, stop: cancel, spec: r, network: before, remaining: 256}
	}
	b := a.batch
	if b == nil || id != a.last {
		return measureStale
	}
	if b.changed || b.network != before {
		b.changed = true
		b.stop()
		return measureChanged
	}
	if b.ctx.Err() != nil {
		return measureCanceled
	}
	if b.next != ordinal || b.seen&(1<<index) != 0 || b.spec.Action != r.Action ||
		b.spec.MiB != r.MiB || b.spec.Streams != r.Streams {
		return measureInvalid
	}
	if r.MiB > b.remaining {
		return `{"status":"limit"}`
	}
	b.remaining -= r.MiB
	b.seen |= 1 << index
	b.next++
	if edge.tcpOnly && r.Action == "udp" {
		return `{"status":"unsupported"}`
	}
	a.busy = true
	a.wg.Add(1)
	a.mu.Unlock()

	started := time.Now()
	sample := runMeasure(b.ctx, r, func(context.Context, map[string]any) (probeDial, func(), error) {
		// runMeasure owns its connections; the provider owns the outbound.
		return edge.dial, func() {}, nil
	}, roots)
	response := finishMeasure(sample, before, started)

	a.mu.Lock()
	a.busy = false
	a.wg.Done()
	if b.changed || response == measureChanged {
		b.changed = true
		b.stop()
		return measureChanged
	}
	if a.closed || b.ctx.Err() != nil || a.batch != b {
		return measureCanceled
	}
	// Only successful downloads on this provider's own running outbound
	// can inform Smart. Offline previews and uploads have no scoring path.
	if a.relay != nil && r.Action == "download" && sample["status"] == "ok" {
		a.relay.recordProbeSpeed("edge-"+strconv.Itoa(index), sample, started)
	}
	return response
}

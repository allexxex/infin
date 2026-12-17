package tunnel

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The containing app can test an individual, previously parsed outbound
// while the VPN is off. No app listener, provider, tunnel or running pool
// is touched. A session owns its cancellation and a fixed payload budget.
type measureSession struct {
	id      int64
	ctx     context.Context
	stop    context.CancelFunc
	running bool
	count   int
	budget  int64
}

var measures struct {
	sync.Mutex
	next   int64
	active *measureSession
}

func BeginMeasure() int64 {
	measures.Lock()
	defer measures.Unlock()
	if a := measures.active; a != nil && a.ctx.Err() == nil {
		return 0
	}
	measures.next++
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	measures.active = &measureSession{id: measures.next, ctx: ctx, stop: cancel, budget: 256 << 20}
	return measures.next
}

func EndMeasure(session int64) {
	measures.Lock()
	defer measures.Unlock()
	if a := measures.active; a != nil && a.id == session {
		a.stop()
		measures.active = nil
	}
}

type measureRequest struct {
	Action        string         `json:"action"`
	Node          map[string]any `json:"node"`
	MiB           int            `json:"mib"`
	Streams       int            `json:"streams"`
	CompareDirect bool           `json:"compareDirect"`
}

func measureSafe(v any, depth int) bool {
	if depth > 10 {
		return false
	}
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			if !measureSafe(x, depth+1) {
				return false
			}
		}
	case map[string]any:
		for k, x := range t {
			if strings.HasSuffix(k, "_path") || strings.HasSuffix(k, "_paths") || k == "key_log_file" || k == "certificate_provider" || k == "plugin" || k == "detour" || k == "domain_resolver" || k == "bind_interface" || k == "routing_mark" || k == "protect_path" || k == "network_namespace" {
				return false
			}
			// An inline encrypted SSH key may need its own password. Only the
			// local parser supplies it. Provider requests still contain no node.
			if k == "private_key_passphrase" {
				s, ok := x.(string)
				if depth != 0 || t["type"] != "ssh" || !ok || s == "" ||
					len(arr(t["host_key"])) == 0 || len(arr(t["private_key"])) < 3 {
					return false
				}
			}
			if !measureSafe(x, depth+1) {
				return false
			}
		}
	}
	return true
}

var noMeasureTag = regexp.MustCompile("[\\x00-\\x1f\\x7f]")

func parseMeasure(input string) (measureRequest, bool) {
	var r measureRequest
	if len(input) > 96<<10 {
		return r, false
	}
	d := json.NewDecoder(strings.NewReader(input))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || d.Decode(new(any)) != io.EOF {
		return r, false
	}
	if !r.validBudget() {
		return r, false
	}
	if r.CompareDirect {
		return r, r.Node == nil
	}
	n := r.Node
	tag, ok := n["tag"].(string)
	if !ok || tag == "" || len(tag) > 640 || noMeasureTag.MatchString(tag) || !appleNode(n, tag) || !measureSafe(n, 0) {
		return r, false
	}
	if n["type"] != "wireguard" {
		server, ok := n["server"].(string)
		if !ok || server == "" || len(server) > 512 || strings.ContainsAny(server, "/\\ \t\r\n@") {
			return r, false
		}
	}
	n["tag"] = "measure"
	return r, true
}

func (r measureRequest) validBudget() bool {
	switch r.Action {
	case "delay", "udp":
		return r.MiB == 0 && r.Streams == 0 && !(r.Action == "udp" && r.CompareDirect)
	case "download", "upload":
		return r.MiB >= 1 && r.MiB <= 64 && r.Streams >= 1 && r.Streams <= 8
	default:
		return false
	}
}

type measureOpen func(context.Context, map[string]any) (probeDial, func(), error)

func doMeasure(session int64, request string, open measureOpen, roots *x509.CertPool) string {
	const canceled = `{"status":"canceled"}`
	r, ok := parseMeasure(request)
	if !ok {
		return `{"status":"invalid"}`
	}
	measures.Lock()
	a := measures.active
	if a == nil || a.id != session || a.ctx.Err() != nil {
		measures.Unlock()
		return canceled
	}
	if a.running {
		measures.Unlock()
		return `{"status":"busy"}`
	}
	if a.count >= 1025 || a.budget < int64(r.MiB)<<20 {
		measures.Unlock()
		return `{"status":"limit"}`
	}
	a.running = true
	a.count++
	a.budget -= int64(r.MiB) << 20
	measures.Unlock()
	defer func() { measures.Lock(); a.running = false; measures.Unlock() }()
	before := observeNetwork().Key
	started := time.Now()
	ctx, stop := context.WithTimeout(a.ctx, 25*time.Second)
	defer stop()
	result := runMeasure(ctx, r, open, roots)
	if a.ctx.Err() != nil {
		return canceled
	}
	return finishMeasure(result, before, started)
}

func finishMeasure(result result, before string, started time.Time) string {
	if observeNetwork().Key != before {
		return `{"status":"networkChanged"}`
	}
	result["durationMs"] = max(1, time.Since(started).Milliseconds())
	result["time"] = time.Now().UnixMilli()
	if before != "" {
		result["network"] = before
	}
	data, err := json.Marshal(result)
	if err != nil || len(data) > 2048 {
		return `{"status":"failed"}`
	}
	return string(data)
}

// net/http may detach DialContext from the request, and RoundTrip can return
// before an outstanding dial has unwound. The owner of an embedded box must
// wait for those calls and close only this measurement's connections.
type measureConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *measureConn) Close() (err error) {
	c.once.Do(func() {
		c.release()
		err = c.Conn.Close()
	})
	return
}

func ownMeasureDials(parent context.Context, dial probeDial) (probeDial, func()) {
	ctx, cancel := context.WithCancel(parent)
	var mu sync.Mutex
	var pending sync.WaitGroup
	var owned []*measureConn
	open := func(request context.Context, network, address string) (net.Conn, error) {
		mu.Lock()
		if err := ctx.Err(); err != nil {
			mu.Unlock()
			return nil, err
		}
		pending.Add(1)
		mu.Unlock()
		defer pending.Done()
		// Keep transport tracing and its own cancellation as well as the
		// batch's cancellation. The dialer may return after either event.
		// runMeasure always supplies the action's deadline. Forward it
		// even when the transport detached the original request timeout.
		deadline, _ := ctx.Deadline()
		child, stop := context.WithDeadline(request, deadline)
		unlink := context.AfterFunc(ctx, stop)
		c, err := dial(child, network, address)
		if err != nil || c == nil {
			unlink()
			stop()
			if c != nil {
				_ = c.Close()
			}
			if err == nil {
				err = net.ErrClosed
			}
			return nil, err
		}
		conn := &measureConn{Conn: c, release: func() { unlink(); stop() }}
		mu.Lock()
		if ctx.Err() != nil || child.Err() != nil {
			mu.Unlock()
			_ = conn.Close()
			return nil, context.Canceled
		}
		owned = append(owned, conn)
		mu.Unlock()
		return conn, nil
	}
	return open, func() {
		mu.Lock()
		cancel()
		list := owned
		mu.Unlock()
		for _, conn := range list {
			_ = conn.Close()
		}
		pending.Wait()
	}
}

func runMeasure(parent context.Context, r measureRequest, open measureOpen, roots *x509.CertPool) result {
	failure := func(status string) result { return result{"status": status} }
	duration := 24 * time.Second
	if r.Action == "delay" {
		duration = 8 * time.Second
	}
	if r.Action == "udp" {
		n := r.Node
		if tcpOnlyPeer(n) {
			return failure("unsupported")
		}
		duration = 5 * time.Second
	}
	ctx, stop := context.WithTimeout(parent, duration)
	defer stop()
	var dial probeDial
	if r.CompareDirect {
		dial = (&net.Dialer{}).DialContext
	} else {
		d, close, err := open(ctx, r.Node)
		if err != nil || d == nil || close == nil {
			return failure("setup")
		}
		defer close()
		dial = d
	}
	dial, drain := ownMeasureDials(ctx, dial)
	defer drain()
	switch r.Action {
	case "udp":
		start := time.Now()
		c, err := dial(ctx, "udp", "1.1.1.1:53")
		if err != nil {
			return failure("setup")
		}
		defer c.Close()
		halt := context.AfterFunc(ctx, func() { c.Close() })
		defer halt()
		until, _ := ctx.Deadline()
		c.SetDeadline(until)
		query, q, id := udpQuery()
		if n, e := c.Write(query); e != nil || n != len(query) {
			return failure("setup")
		}
		var b [4096]byte
		for ctx.Err() == nil {
			n, err := c.Read(b[:])
			if err != nil {
				break
			}
			if udpAnswer(b[:n], nil, q, id) {
				return result{"status": "ok", "delay": max(1, time.Since(start).Milliseconds())}
			}
		}
		return failure("timeout")
	case "delay":
		p := newPool()
		defer p.cancel()
		_, ds, ok := p.checkResponse(ctx, "", roots, true, dial)
		if !ok {
			if ctx.Err() != nil {
				return failure("timeout")
			}
			return failure("failed")
		}
		if ds.timing != nil {
			ds.timing.Direct = r.CompareDirect
		}
		row := result{"status": "ok"}
		ds.writeTo(row)
		return row
	case "upload", "download":
		p := newPool()
		defer p.cancel()
		row, err := p.transfer(ctx, "", r.Action == "upload", transferSpec{Bytes: int64(r.MiB) << 20, Streams: r.Streams}, roots, dial)
		if err != nil {
			if errors.Is(err, errThrottled) {
				return failure("throttled")
			}
			if ctx.Err() != nil {
				return failure("timeout")
			}
			return failure("incomplete")
		}
		row["status"] = "ok"
		return row
	}
	return failure("invalid")
}

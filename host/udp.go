package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"
)

// One SOCKS association can serve many destinations. Only the association
// reader mutates the map. Timers retire a single destination generation.
// No old payload is stored, replayed, or transferred to a different exit.
type datagramFlow struct {
	trace                    *flowRecord
	control                  net.Conn
	data                     *net.UDPConn
	mu                       sync.Mutex
	closed                   bool
	waiting                  *time.Timer
	sent, reported, activity time.Time
	p                        *pool
	e                        *engine
	site, node               string
	pendingDNS               string
}

func (f *datagramFlow) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retire(false)
}
func (f *datagramFlow) reclaim(now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Reclaim idle sessions under pressure, never a pending request or a
	// one-way stream that is still receiving packets.
	if !f.closed && f.waiting == nil && !f.activity.IsZero() && now.Sub(f.activity) >= 30*time.Second {
		f.retire(false)
	}
	return f.closed
}
func (f *datagramFlow) retire(failed bool) {
	if f.closed {
		return
	}
	f.closed = true
	if f.waiting != nil {
		f.waiting.Stop()
		f.waiting = nil
	}
	if failed && f.p.ctx.Err() == nil {
		f.trace.step(f.node, "no-reply", false)
		f.e.observe("udp", f.site, f.node, 0, false, time.Now(), f.sent)
	}
	f.data.Close()
	f.control.Close()
}

// False means this generation was already retired and the packet has never
// been submitted. An attempted write consumes the packet even on error.
func (f *datagramFlow) send(b []byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.activity = time.Now()
	if f.waiting == nil {
		f.sent = f.activity
		var timer *time.Timer
		timer = time.AfterFunc(3*time.Second, func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.waiting == timer && !f.closed {
				f.retire(true)
			}
		})
		f.waiting = timer
	}
	f.data.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := f.data.Write(b); err != nil {
		f.retire(true)
	} else if f.pendingDNS != "" {
		f.trace.sentTo(f.node, f.pendingDNS)
		f.pendingDNS = ""
	}
	return true
}
func (f *datagramFlow) read(sock *net.UDPConn, client *net.UDPAddr) {
	packet := make([]byte, 65535)
	for {
		n, err := f.data.Read(packet)
		if err != nil {
			f.mu.Lock()
			f.retire(f.waiting != nil)
			f.mu.Unlock()
			return
		}
		if n < 7 || !bytes.Equal(packet[:3], []byte{0, 0, 0}) {
			continue
		}
		f.mu.Lock()
		if f.closed {
			f.mu.Unlock()
			return
		}
		f.activity = time.Now()
		if f.waiting != nil {
			f.waiting.Stop()
			f.waiting = nil
			now := time.Now()
			if f.p.ctx.Err() == nil && now.Sub(f.reported) >= time.Second {
				f.trace.step(f.node, "answered", false)
				f.e.observe("udp", f.site, f.node, now.Sub(f.sent), true, now, f.sent)
				f.reported = now
			}
		}
		f.mu.Unlock()
		if _, err := sock.WriteToUDP(packet[:n], client); err != nil {
			f.close()
			return
		}
	}
}

func (p *pool) packet(c net.Conn, e *engine) {
	p.packetFlow(c, e, nil)
}
func (p *pool) packetFlow(c net.Conn, e *engine, trace *flowRecord) {
	defer trace.finish()
	// Immutable per-pool restriction. Reject before creating or reusing any mapping.
	if e.exit != nil {
		c.Write([]byte{5, 2, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	local := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
	sock, err := net.ListenUDP("udp4", local)
	if err != nil {
		return
	}
	defer sock.Close()
	port := sock.LocalAddr().(*net.UDPAddr).Port
	if _, err = c.Write(binary.BigEndian.AppendUint16([]byte{5, 0, 0, 1, 127, 0, 0, 1}, uint16(port))); err != nil {
		return
	}
	go func() { io.Copy(io.Discard, c); sock.Close() }()
	flows := map[string]*datagramFlow{}
	defer func() {
		for _, f := range flows {
			f.close()
		}
	}()
	var peer *net.UDPAddr
	buf := make([]byte, 65535)
	for {
		n, from, err := sock.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if !from.IP.IsLoopback() || n < 7 || !bytes.Equal(buf[:3], []byte{0, 0, 0}) {
			continue
		}
		if peer != nil && peer.AddrPort() != from.AddrPort() {
			continue
		}
		dst, host, err := readDest(bytes.NewReader(buf[3:n]))
		if err != nil {
			continue
		}
		peer = from
		k := string(dst)
		if f := flows[k]; f != nil {
			if f.send(buf[:n]) {
				continue
			}
			delete(flows, k)
		}
		if len(flows) >= 128 {
			now := time.Now()
			for key, f := range flows {
				if f.reclaim(now) {
					delete(flows, key)
				}
			}
			if len(flows) >= 128 {
				continue
			}
		}
		if !p.beforeUse(e) {
			continue
		}
		trace.udp(k)
		site := e.siteKey(host)
		for _, node := range e.order("udp", site) {
			if p.ctx.Err() != nil {
				return
			}
			trace.step(node, "dial", false)
			started := time.Now()
			ctrl, b, err := p.dial(p.ctx, node, 3, []byte{1, 0, 0, 0, 0, 0, 0})
			if err != nil {
				trace.step(node, "failed", false)
				if p.ctx.Err() == nil {
					e.observe("udp", site, node, 0, false, time.Now(), started)
				}
				continue
			}
			if len(b) < 3 {
				trace.step(node, "failed", false)
				ctrl.Close()
				continue
			}
			upstream, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: local.IP, Port: int(binary.BigEndian.Uint16(b[len(b)-2:]))})
			if err != nil {
				ctrl.Close()
				trace.step(node, "failed", false)
				e.observe("udp", site, node, 0, false, time.Now(), started)
				continue
			}
			trace.step(node, "forwarded", false)
			f := &datagramFlow{trace: trace, control: ctrl, data: upstream, p: p, e: e, site: site, node: node}
			if trace != nil {
				f.pendingDNS = p.relayDNSMode(node, host, false)
			}
			flows[k] = f
			f.send(buf[:n])
			go f.read(sock, peer)
			break
		}
	}
}

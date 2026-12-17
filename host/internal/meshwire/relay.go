// SPDX-License-Identifier: GPL-3.0-or-later
package meshwire

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

type flow struct {
	address netip.AddrPort
	id      uint32
	seen    time.Time
}

type relay struct {
	link    atomic.Pointer[stream]
	mu      sync.Mutex
	next    uint32
	byID    map[uint32]*flow
	byAddr  map[netip.AddrPort]*flow
	newPeer limit
}

// A retransmission can cross a TLS reconnect. Retain a short-lived mapping
// so WireGuard can also resume on the previous endpoint without rekeying.
func (r *relay) lookup(addr netip.AddrPort, now time.Time) uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.byAddr[addr]; p != nil && now.Sub(p.seen) <= idle {
		p.seen = now
		return p.id
	}
	if !r.newPeer.allow(now, 10, 32) {
		return 0
	}
	for id, p := range r.byID {
		if now.Sub(p.seen) > idle {
			delete(r.byID, id)
			delete(r.byAddr, p.address)
		}
	}
	if len(r.byID) >= maxFlows {
		return 0
	}
	for r.next++; r.next == 0 || r.byID[r.next] != nil; r.next++ {
	}
	f := &flow{address: addr, id: r.next, seen: now}
	r.byID[f.id] = f
	r.byAddr[addr] = f
	return f.id
}

func (r *relay) receive(ctx context.Context, udp *net.UDPConn) error {
	var buf [maxPacket + 1]byte
	var packets limit
	for ctx.Err() == nil {
		n, peer, err := udp.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			// Windows can report remote ICMP errors even on an unconnected socket.
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e, ok := err.(net.Error); ok && e.Timeout() {
				continue
			}
			if !retryRead(ctx, err) {
				return err
			}
			continue
		}
		s := r.link.Load()
		if s == nil || !peer.IsValid() || peer.Port() == 0 || !wirePacket(buf[:n]) {
			continue
		}
		now := time.Now()
		if !packets.allow(now, 64000, 8192) {
			continue
		}
		id := r.lookup(peer, now)
		if id != 0 {
			_ = s.write(id, buf[:n])
		}
	}
	return ctx.Err()
}

func retryRead(ctx context.Context, err error) bool {
	if op, ok := err.(*net.OpError); ok && op.Op == "read" && !errors.Is(err, net.ErrClosed) {
		select {
		case <-time.After(time.Millisecond * 50):
			return true
		case <-ctx.Done():
		}
	}
	return false
}

func (r *relay) serveConn(ctx context.Context, c *Credentials, raw net.Conn, udp *net.UDPConn, ready func()) {
	defer raw.Close()
	off := context.AfterFunc(ctx, func() { raw.Close() })
	defer off()
	conn, err := c.authenticate(ctx, raw)
	ready()
	if err != nil || ctx.Err() != nil {
		return
	}
	conn.SetWriteDeadline(time.Now().Add(AuthTimeout))
	if _, err := conn.Write([]byte{1}); err != nil {
		return
	}
	s := &stream{socket: conn}
	prior := r.link.Swap(s)
	if prior != nil {
		prior.socket.NetConn().Close()
	}
	defer r.link.CompareAndSwap(s, nil)
	s.pump(ctx, func(id uint32, packet []byte) error {
		r.mu.Lock()
		p := r.byID[id]
		usable := p != nil && time.Since(p.seen) <= idle
		r.mu.Unlock()
		if usable && r.link.Load() == s {
			udp.SetWriteDeadline(time.Now().Add(time.Second))
			// A failing or vanished NAT mapping is isolated to this device.
			_, _ = udp.WriteToUDPAddrPort(packet, p.address)
		}
		return nil
	})
}

// Serve owns both listeners until cancelled. No UDP response can be sent
// unless a local WireGuard helper first authenticated to this relay and the
// target IP:port previously sent an inbound WireGuard datagram.
func Serve(parent context.Context, c *Credentials, listener net.Listener, udp *net.UDPConn) error {
	r := relay{byID: make(map[uint32]*flow), byAddr: make(map[netip.AddrPort]*flow)}
	ctx, cancel := context.WithCancel(parent)
	var all sync.WaitGroup
	closeAll := func() { cancel(); listener.Close(); udp.Close() }
	off := context.AfterFunc(ctx, closeAll)
	defer func() { closeAll(); off(); all.Wait() }()
	all.Go(func() { defer cancel(); r.receive(ctx, udp) })
	pending := make(chan struct{}, 12)
	var b limit
	for {
		client, err := listener.Accept()
		if err != nil {
			if parent.Err() != nil {
				return parent.Err()
			}
			return err
		}
		if !b.allow(time.Now(), 6, 18) {
			client.Close()
			continue
		}
		select {
		case pending <- struct{}{}:
			all.Go(func() { r.serveConn(ctx, c, client, udp, func() { <-pending }) })
		default:
			client.Close()
		}
	}
}

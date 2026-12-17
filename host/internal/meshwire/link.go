// SPDX-License-Identifier: GPL-3.0-or-later
package meshwire

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// Never accept arbitrary-length traffic or destination addresses from either
// side. The client flow identifier is allocated exclusively by the relay.
const (
	maxPacket = 1536 // WG MTU 1340, including room for padding and authentication
	idle      = 180 * time.Second
	maxFlows  = 128
	heartbeat = 10 * time.Second
)

var errFrame = errors.New("invalid datagram frame")

func wirePacket(p []byte) bool {
	if len(p) < 4 || len(p) > maxPacket {
		return false
	}
	switch binary.LittleEndian.Uint32(p) {
	case 1:
		return len(p) == 148
	case 2:
		return len(p) == 92
	case 3:
		return len(p) == 64
	case 4:
		return len(p) >= 32
	}
	return false
}

type stream struct {
	socket *tls.Conn
	lock   sync.Mutex
}

func (s *stream) write(id uint32, p []byte) error {
	if (id == 0 && len(p) != 0) || (id != 0 && !wirePacket(p)) {
		return errFrame
	}
	var frame [6 + maxPacket]byte
	binary.BigEndian.PutUint32(frame[:4], id)
	binary.BigEndian.PutUint16(frame[4:6], uint16(len(p)))
	copy(frame[6:], p)
	s.lock.Lock()
	defer s.lock.Unlock()
	s.socket.SetWriteDeadline(time.Now().Add(heartbeat))
	_, err := s.socket.Write(frame[:6+len(p)])
	if err != nil {
		s.socket.NetConn().Close()
	}
	return err
}

func (s *stream) pump(parent context.Context, deliver func(uint32, []byte) error) error {
	// Cancellation must also unblock a full write queue immediately.
	interrupt := context.AfterFunc(parent, func() { s.socket.NetConn().Close() })
	defer interrupt()
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer s.socket.NetConn().Close()
		tick := time.NewTicker(heartbeat)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if s.write(0, nil) != nil {
					return
				}
			}
		}
	}()
	defer func() { cancel(); s.socket.NetConn().Close(); <-done }()
	var packet [maxPacket]byte
	var header [6]byte
	for {
		s.socket.SetReadDeadline(time.Now().Add(heartbeat * 3))
		if _, err := io.ReadFull(s.socket, header[:]); err != nil {
			return err
		}
		id := binary.BigEndian.Uint32(header[:])
		n := int(binary.BigEndian.Uint16(header[4:]))
		if id == 0 && n == 0 {
			continue
		}
		if n > maxPacket || n < 4 || id == 0 {
			return errFrame
		}
		p := packet[:n]
		if _, err := io.ReadFull(s.socket, p); err != nil {
			return err
		}
		if !wirePacket(p) {
			return errFrame
		}
		if err := deliver(id, p); err != nil {
			return err
		}
	}
}

// A token bucket is always used by a single reader goroutine.
type limit struct {
	tokens float64
	at     time.Time
}

func (l *limit) allow(now time.Time, rate, cap float64) bool {
	l.tokens = min(cap, l.tokens+now.Sub(l.at).Seconds()*rate)
	l.at = now
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}

// bridge opens only connected sockets to the explicitly bound WG helper. It
// cannot be instructed to open a new outbound connection to any other address.
func bridge(ctx context.Context, link *stream, local *net.UDPAddr, count func(bool, int)) error {
	type channel struct {
		sock *net.UDPConn
		seen time.Time
	}
	peers := map[uint32]*channel{}
	var readers sync.WaitGroup
	defer func() {
		for _, p := range peers {
			p.sock.Close()
		}
		readers.Wait()
	}()
	var budget limit
	return link.pump(ctx, func(id uint32, packet []byte) error {
		now := time.Now()
		peer := peers[id]
		if peer == nil {
			if !budget.allow(now, 12, 48) {
				return nil
			}
			for i, old := range peers {
				if now.Sub(old.seen) > idle {
					old.sock.Close()
					delete(peers, i)
				}
			}
			if len(peers) >= maxFlows {
				return nil
			}
			conn, err := net.DialUDP("udp4", nil, local)
			if err != nil {
				return err
			}
			peer = &channel{sock: conn}
			peers[id] = peer
			readers.Go(func() {
				var buf [maxPacket + 1]byte
				for {
					n, _, err := conn.ReadFromUDP(buf[:])
					if err != nil {
						return
					}
					if !wirePacket(buf[:n]) {
						continue
					}
					if link.write(id, buf[:n]) != nil {
						return
					}
					count(false, n)
				}
			})
		}
		peer.seen = now
		if _, err := peer.sock.Write(packet); err != nil {
			return err
		}
		count(true, len(packet))
		return nil
	})
}

// Run keeps an authenticated outbound link alive for one gateway launch.
// Invalid credentials or identity fail closed. Network failures back off.
func (inv Invitation) Run(ctx context.Context, local *net.UDPAddr, online func(bool), count func(bool, int)) error {
	if local == nil || !local.IP.IsLoopback() || local.IP.To4() == nil || local.Port < 1024 || local.Port > 65535 {
		return ErrCode
	}
	retry := time.Second
	for ctx.Err() == nil {
		s, err := inv.connect(ctx)
		if errors.Is(err, ErrIdentity) || errors.Is(err, ErrDenied) {
			return err
		}
		if err == nil {
			since := time.Now()
			online(true)
			err = bridge(ctx, &stream{socket: s}, local, count)
			online(false)
			if errors.Is(err, errFrame) {
				return err
			}
			if time.Since(since) > heartbeat {
				retry = time.Second
			}
		} else if ctx.Err() == nil {
			online(false)
		}
		timer := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		retry = min(30*time.Second, retry*2)
	}
	return ctx.Err()
}

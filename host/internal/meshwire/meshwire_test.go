// SPDX-License-Identifier: GPL-3.0-or-later
package meshwire

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func suite(t *testing.T) (Invitation, *Credentials, context.CancelFunc, <-chan error) {
	t.Helper()
	var seed [64]byte
	rand.Read(seed[:])
	c, err := NewCredentials(seed[:])
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: tcp.Addr().(*net.TCPAddr).Port})
	if err != nil {
		tcp.Close()
		t.Fatal(err)
	}
	code, err := c.Invitation(udp.LocalAddr().(*net.UDPAddr).AddrPort())
	if err != nil {
		t.Fatal(err)
	}
	inv, err := Parse(code)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { defer close(done); done <- Serve(ctx, c, tcp, udp) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("stuck relay")
		}
	})
	return inv, c, cancel, done
}

func TestInvitationAuthorization(t *testing.T) {
	inv, c, _, _ := suite(t)
	code, _ := c.Invitation(inv.Address)
	for _, bad := range []string{"", code + "x", strings.Repeat("a", 200), strings.Replace(code, "infin1:", "", 1), strings.Replace(code, inv.Address.String(), "0.0.0.0:51821", 1), strings.Replace(code, inv.Address.String(), "127.0.0.1:22", 1)} {
		if _, err := Parse(bad); err == nil {
			t.Fatal("accepted invalid invitation")
		}
	}
	wrong := inv
	wrong.pin[1] ^= 1
	if _, e := wrong.connect(t.Context()); !errors.Is(e, ErrIdentity) {
		t.Fatalf("TLS pin: %v", e)
	}
	wrong = inv
	wrong.auth[2] ^= 1
	if _, e := wrong.connect(t.Context()); !errors.Is(e, ErrDenied) {
		t.Fatalf("wrong invitation: %v", e)
	}
	s, err := inv.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer s.NetConn().Close()
	first, err := proof(s, inv.auth)
	if err != nil {
		t.Fatal(err)
	}
	next, err := inv.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer next.NetConn().Close()
	second, err := proof(next, inv.auth)
	if err != nil || bytes.Equal(first, second) {
		t.Fatal("proof reused across TLS sessions")
	}
	if e := inv.Run(t.Context(), &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 51820}, nil, nil); !errors.Is(e, ErrCode) {
		t.Fatal("arbitrary destination")
	}
}
func TestDatagramBoundary(t *testing.T) {
	inv, _, _, _ := suite(t)
	s, err := inv.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer s.NetConn().Close()
	sock, e := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(inv.Address))
	if e != nil {
		t.Fatal(e)
	}
	defer sock.Close()
	s.SetReadDeadline(time.Now().Add(1800 * time.Millisecond))
	// Unknown traffic cannot enter the relay, including truncated and oversized packets.
	for _, bad := range [][]byte{[]byte("unrelated"), {1, 0, 0, 0}, make([]byte, 1810)} {
		_, _ = sock.Write(bad)
	}
	init := make([]byte, 148)
	init[0] = 1
	sock.Write(init)
	var packet [154]byte
	if _, err = io.ReadFull(s, packet[:]); err != nil || !bytes.Equal(packet[6:], init) {
		t.Fatal("unexpected forwarded frame")
	}
	id := binary.BigEndian.Uint32(packet[:4])
	if id == 0 {
		t.Fatal("missing channel")
	}
	returnPath := stream{socket: s}
	reply := make([]byte, 92)
	reply[0] = 2
	if returnPath.write(id+1, reply) != nil {
		t.Fatal("unknown mapping frame")
	}
	reply[5] = 11
	if returnPath.write(id, reply) != nil {
		t.Fatal("mapped frame")
	}
	sock.SetReadDeadline(time.Now().Add(time.Second))
	n, err := sock.Read(packet[:])
	if err != nil || !bytes.Equal(packet[:n], reply) {
		t.Fatal("incorrect reply mapping")
	}
	_, _ = s.Write([]byte{0, 0, 0, 1, 255, 255})
	var b [1]byte
	s.SetReadDeadline(time.Now().Add(time.Second))
	if _, e = s.Read(b[:]); e == nil || errors.Is(e, os.ErrDeadlineExceeded) {
		t.Fatal("malformed frame did not terminate tunnel")
	}
}
func TestFlowLimits(t *testing.T) {
	r := relay{byID: map[uint32]*flow{}, byAddr: map[netip.AddrPort]*flow{}}
	now := time.Now()
	addr := netip.MustParseAddr("127.0.0.1")
	first := netip.AddrPortFrom(addr, 3200)
	seq := r.lookup(first, now)
	if seq == 0 || r.lookup(first, now) != seq {
		t.Fatal("unstable ID")
	}
	for i := 1; i < 32; i++ {
		if r.lookup(netip.AddrPortFrom(addr, uint16(3200+i)), now) == 0 {
			t.Fatal("unexpected throttle")
		}
	}
	if r.lookup(netip.AddrPortFrom(addr, 5800), now) != 0 {
		t.Fatal("no burst limit")
	}
	for i := 32; i < maxFlows; i++ {
		now = now.Add(time.Second)
		if r.lookup(netip.AddrPortFrom(addr, uint16(3200+i)), now) == 0 {
			t.Fatal("throttle")
		}
	}
	if r.lookup(netip.AddrPortFrom(addr, 5801), now) != 0 {
		t.Fatal("flow limit")
	}
	if id := r.lookup(first, now.Add(idle+time.Second)); id == seq || id == 0 || len(r.byID) != 1 {
		t.Fatal("stale flow reused")
	}
}
func TestStopWhileAuthenticating(t *testing.T) {
	inv, _, stop, done := suite(t)
	conn, e := net.DialTimeout("tcp4", inv.Address.String(), time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	conn.Write([]byte{22})
	stop()
	select {
	case e := <-done:
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("close: %v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("auth leaked after stop")
	}
}

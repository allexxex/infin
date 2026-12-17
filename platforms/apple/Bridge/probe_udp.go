// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"net"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Independent UDP reachability. Only a matching DNS response for a fixed
// public example name is proof. SOCKS negotiation and an echoed query are not.
// This test neither consumes user DNS names nor influences Smart's site score.
func udpQuery() ([]byte, dnsmessage.Question, uint16) {
	var id [2]byte
	rand.Read(id[:])
	tx := binary.BigEndian.Uint16(id[:])
	question := dnsmessage.Question{Name: dnsmessage.MustNewName("example.com."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	msg := dnsmessage.Message{Header: dnsmessage.Header{ID: tx, RecursionDesired: true}, Questions: []dnsmessage.Question{question}}
	wire, _ := msg.Pack()
	return wire, question, tx
}

func udpAnswer(packet, prefix []byte, question dnsmessage.Question, id uint16) bool {
	if !bytes.HasPrefix(packet, prefix) {
		return false
	}
	var p dnsmessage.Parser
	header, err := p.Start(packet[len(prefix):])
	if err != nil || header.ID != id || !header.Response || header.OpCode != 0 || header.Truncated || header.RCode != dnsmessage.RCodeSuccess {
		return false
	}
	q, err := p.Question()
	if err != nil || q != question {
		return false
	}
	if _, err = p.Question(); err != dnsmessage.ErrSectionDone {
		return false
	}
	_, err = p.Answer()
	return err == nil
}
func (p *pool) probeUDP(ctx context.Context, name string) (string, int) {
	if p.users[name] == "" || p.noUDP[name] {
		return "unsupported", 0
	}
	active, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	start := time.Now()
	control, b, err := p.dial(active, name, 3, []byte{1, 0, 0, 0, 0, 0, 0})
	if err != nil {
		return "setup", 0
	}
	defer control.Close()
	if len(b) < 3 {
		return "setup", 0
	}
	// Always send to the private loopback relay. Never follow an address
	// provided by a remote SOCKS server or fall back to direct UDP.
	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(b[len(b)-2:]))}
	if addr.Port == 0 {
		return "setup", 0
	}
	socket, err := net.DialUDP("udp4", nil, addr)
	if err != nil {
		return "setup", 0
	}
	defer socket.Close()
	halt := context.AfterFunc(active, func() { socket.Close() })
	defer halt()
	deadline, _ := active.Deadline()
	socket.SetDeadline(deadline)
	dst, _ := encodeDest("1.1.1.1:53")
	hdr := append([]byte{0, 0, 0}, dst...)
	query, q, id := udpQuery()
	if _, err := socket.Write(append(hdr, query...)); err != nil {
		return "setup", 0
	}
	var buf [4096]byte
	for active.Err() == nil {
		n, err := socket.Read(buf[:])
		if err != nil {
			break
		}
		if udpAnswer(buf[:n], hdr, q, id) {
			return "ok", max(1, int(time.Since(start).Milliseconds()))
		}
	}
	return "timeout", 0
}

// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"
)

// One authenticated association may carry several destinations. A packet is
// written exactly once. The next association can demote a silent upstream.
type datagramFlow struct {
	control net.Conn
	data    *net.UDPConn
}

func (f *datagramFlow) close() { f.data.Close(); f.control.Close() }
func (p *pool) packet(c net.Conn, e *engine) {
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
			f.data.Write(buf[:n])
			continue
		}
		if len(flows) >= 128 {
			continue
		}
		site := service(host)
		for _, node := range e.order("udp", site) {
			if p.ctx.Err() != nil {
				return
			}
			start := time.Now()
			ctrl, b, err := p.dial(p.ctx, node, 3, []byte{1, 0, 0, 0, 0, 0, 0})
			if err != nil {
				e.record("udp", site, node, 0, false)
				continue
			}
			if len(b) < 3 {
				ctrl.Close()
				continue
			}
			// Always pin the egress to this process's own loopback relay.
			upstream, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: local.IP, Port: int(binary.BigEndian.Uint16(b[len(b)-2:]))})
			if err != nil {
				ctrl.Close()
				e.record("udp", site, node, 0, false)
				continue
			}
			f := &datagramFlow{ctrl, upstream}
			flows[k] = f
			go func(node, site string, client *net.UDPAddr) {
				var once sync.Once
				timer := time.AfterFunc(3*time.Second, func() {
					once.Do(func() {
						if p.ctx.Err() == nil {
							e.record("udp", site, node, 0, false)
						}
					})
				})
				defer timer.Stop()
				packet := make([]byte, 65535)
				for {
					n, err := upstream.Read(packet)
					if err != nil {
						return
					}
					if n < 7 || !bytes.Equal(packet[:3], []byte{0, 0, 0}) {
						continue
					}
					once.Do(func() { e.record("udp", site, node, time.Since(start), true) })
					if _, err = sock.WriteToUDP(packet[:n], client); err != nil {
						return
					}
				}
			}(node, site, peer)
			upstream.Write(buf[:n])
			break
		}
	}
}

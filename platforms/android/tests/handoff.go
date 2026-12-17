// SPDX-License-Identifier: GPL-3.0-or-later
//go:build ignore

// QA-only helper for a disposable Android x86_64 QEMU guest. Build explicitly
// with GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build handoff.go.
// Refuses to run without Android QEMU and an existing VPN route. The only
// SOCKS responders are in this process. No proxying or public DNS occurs.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var targets = []string{"192.0.2.22", "2001:db8:ff::123"}

const port = 18080

func match(b []byte) bool {
	if len(b) < 7 {
		return false
	}
	n := 4
	if b[0] == 4 {
		n = 16
	} else if b[0] != 1 {
		return false
	}
	if len(b) < n+3 || binary.BigEndian.Uint16(b[1+n:]) != port {
		return false
	}
	for _, ip := range targets {
		if net.IP(b[1 : n+1]).Equal(net.ParseIP(ip)) {
			return true
		}
	}
	return false
}
func read(c io.Reader, n int) []byte {
	b := make([]byte, n)
	if _, e := io.ReadFull(c, b); e != nil {
		return nil
	}
	return b
}
func serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(12 * time.Minute))
	h := read(c, 2)
	if len(h) != 2 || h[0] != 5 {
		return
	}
	if !bytes.Contains(read(c, int(h[1])), []byte{0}) {
		return
	}
	c.Write([]byte{5, 0})
	req := read(c, 4)
	if len(req) != 4 || req[0] != 5 {
		return
	}
	n := 4
	if req[3] == 4 {
		n = 16
	} else if req[3] != 1 {
		return
	}
	address := append([]byte{req[3]}, read(c, n+2)...)
	reply := []byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 1}
	switch req[1] {
	case 1:
		if !match(address) {
			return
		}
		tcp.Add(1)
		if _, err := c.Write(reply); err != nil {
			return
		}
		if shutdownCheck {
			marker := read(c, 16)
			label := strings.TrimSpace(string(marker))
			switch label {
			case "vpn4", "vpn6", "mixed", "direct-control":
			default:
				return
			}
			defer func() { done <- label }()
			c.Write(marker)
		}
		io.Copy(c, c)
	case 3:
		sock, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			return
		}
		defer sock.Close()
		binary.BigEndian.PutUint16(reply[8:], uint16(sock.LocalAddr().(*net.UDPAddr).Port))
		if _, err := c.Write(reply); err != nil {
			return
		}
		go func() { io.Copy(io.Discard, c); sock.Close() }()
		sock.SetDeadline(time.Now().Add(12 * time.Minute))
		buf := make([]byte, 1520)
		for {
			n, a, e := sock.ReadFromUDP(buf)
			if e != nil {
				return
			}
			if n > 3 && buf[0] == 0 && buf[1] == 0 && buf[2] == 0 && match(buf[3:n]) && a.IP.IsLoopback() {
				udp.Add(1)
				sock.WriteToUDP(buf[:n], a)
			}
		}
	}
}

var tcp, udp atomic.Int64

func guestOutput(args ...string) string {
	b, e := exec.Command(args[0], args[1:]...).Output()
	if e != nil {
		return "-"
	}
	return strings.TrimSpace(string(b))
}
func route(family string, ip string) bool {
	return strings.Contains(" "+guestOutput("/system/bin/ip", family, "route", "get", ip)+" ", " dev tun0 ")
}

type probe struct {
	network, ip string
	c           net.Conn
}

func through(localPort string, ip string) (net.Conn, error) {
	c, err := net.DialTimeout("tcp4", "127.0.0.1:"+localPort, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	bad := func() (net.Conn, error) { c.Close(); return nil, fmt.Errorf("handshake") }
	c.Write([]byte{5, 1, 0})
	if !bytes.Equal(read(c, 2), []byte{5, 0}) {
		return bad()
	}
	addr := net.ParseIP(ip)
	prefix := []byte{5, 1, 0, 1}
	a := addr.To4()
	if a == nil {
		a = addr.To16()
		prefix[3] = 4
	}
	c.Write(binary.BigEndian.AppendUint16(append(prefix, a...), port))
	h := read(c, 4)
	if len(h) != 4 || h[0] != 5 || h[1] != 0 {
		return bad()
	}
	l := 4
	if h[3] == 4 {
		l = 16
	} else if h[3] != 1 {
		return bad()
	}
	if len(read(c, l+2)) != l+2 {
		return bad()
	}
	return c, nil
}
func (p *probe) reset() {
	if p.c != nil {
		p.c.Close()
		p.c = nil
	}
}
func (p *probe) round(seq int, kind string) string {
	name := p.network
	renewed := p.c == nil
	if renewed {
		var c net.Conn
		var e error
		switch name {
		case "loop":
			c, e = through("43851", p.ip)
		case "mixed":
			c, e = through("2080", p.ip)
		default:
			c, e = net.DialTimeout(name, net.JoinHostPort(p.ip, strconv.Itoa(port)), 6*time.Second)
		}
		if e != nil {
			return "DIAL"
		}
		p.c = c
	}
	p.c.SetDeadline(time.Now().Add(6 * time.Second))
	data := bytes.Repeat([]byte(fmt.Sprintf("infin-%s-%s-%d-", kind, name, seq)), 18)
	if n, e := p.c.Write(data); e != nil || n != len(data) {
		p.reset()
		return "SEND"
	}
	if got := read(p.c, len(data)); !bytes.Equal(got, data) {
		p.reset()
		return "RECV"
	}
	if renewed && seq != 1 && kind == "held" {
		return "NEW"
	}
	return "OK"
}
func main() {
	if guestOutput("/system/bin/getprop", "ro.product.brand") != "QEMU" || !route("-4", targets[0]) || !route("-6", targets[1]) {
		fmt.Println("ABORT guest brand or test route mismatch")
		os.Exit(2)
	}
	max := 1
	shutdownCheck = len(os.Args) == 2 && os.Args[1] == "shutdown"
	requireChange := len(os.Args) == 3 && os.Args[2] == "switch"
	if len(os.Args) > 2 && !requireChange {
		fmt.Println("usage: handoff [rounds [switch] | shutdown]")
		os.Exit(2)
	}
	if !shutdownCheck && len(os.Args) > 1 {
		max, _ = strconv.Atoi(os.Args[1])
		if max < 1 || max > 110 {
			os.Exit(2)
		}
	}
	for _, p := range []string{"43851", "43852"} {
		l, err := net.Listen("tcp4", "127.0.0.1:"+p)
		if err != nil {
			panic(err)
		}
		defer l.Close()
		go func() {
			for {
				c, e := l.Accept()
				if e != nil {
					return
				}
				go serve(c)
			}
		}()
	}
	if shutdownCheck {
		watchClosure()
		return
	}
	fmt.Println("v4/tcp, v4/udp, v6/tcp, v6/udp, local mixed TCP, local fixture TCP; held socket and fresh socket per round")
	var tests []*probe
	for i, family := range []int{4, 6} {
		for _, proto := range []string{"tcp", "udp"} {
			p := &probe{network: proto + strconv.Itoa(family), ip: targets[i]}
			tests = append(tests, p)
			defer p.reset()
		}
	}
	for _, name := range []string{"mixed", "loop"} {
		p := &probe{network: name, ip: targets[0]}
		tests = append(tests, p)
		defer p.reset()
	}
	start := time.Now()
	failed := false
	up, down, cycles := false, false, 0
	for i := 1; i <= max; i++ {
		carrier := guestOutput("/system/bin/cat", "/sys/class/net/eth0/carrier")
		oper := guestOutput("/system/bin/cat", "/sys/class/net/eth0/operstate")
		if carrier == "0" && up {
			down = true
		}
		if carrier == "1" {
			if down {
				cycles++
				down = false
			}
			up = true
		}
		has4 := route("-4", targets[0])
		has6 := route("-6", targets[1])
		var held, fresh [6]string
		var wg sync.WaitGroup
		for j, p := range tests {
			ok := has4
			if j == 2 || j == 3 {
				ok = has6
			} else if j > 3 {
				ok = true
			}
			if !ok {
				held[j] = "NO_TUN"
				fresh[j] = "NO_TUN"
				p.reset()
				continue
			}
			wg.Add(1)
			go func(j int, p *probe) {
				defer wg.Done()
				held[j] = p.round(i, "held")
				q := &probe{network: p.network, ip: p.ip}
				defer q.reset()
				fresh[j] = q.round(i, "fresh")
			}(j, p)
		}
		wg.Wait()
		for j, v := range held {
			if v != "OK" || fresh[j] != "OK" {
				failed = true
			}
		}
		fmt.Printf("t=%.2f round=%d carrier=%s oper=%s held=%s fresh=%s tcp=%d udp=%d\n", time.Since(start).Seconds(), i, carrier, oper, strings.Join(held[:], ","), strings.Join(fresh[:], ","), tcp.Load(), udp.Load())

		if i < max {
			time.Sleep(3 * time.Second)
		}
	}
	fmt.Println("observed up/down/up cycles", cycles)
	if requireChange && (cycles == 0 || down) {
		fmt.Println("MISSING LINK TRANSITION")
		failed = true
	}
	if failed || tcp.Load() < 4 || udp.Load() < 4 {
		fmt.Println("INCOMPLETE")
		os.Exit(1)
	}
	fmt.Println("PASS")
}

var shutdownCheck bool
var done = make(chan string, 8)

func connected(name, ip string) net.Conn {
	var c net.Conn
	var e error
	switch name {
	case "mixed":
		c, e = through("2080", ip)
	case "direct-control":
		c, e = through("43851", ip)
	default:
		c, e = net.DialTimeout("tcp", net.JoinHostPort(ip, "18080"), time.Second*8)
	}
	if e != nil {
		panic(e)
	}
	c.SetDeadline(time.Now().Add(time.Second * 8))
	data := []byte(fmt.Sprintf("%-16s", name))
	if _, e := c.Write(data); e != nil || !bytes.Equal(read(c, 16), data) {
		panic("missing initial marker")
	}
	c.SetDeadline(time.Time{})
	fmt.Println("OPEN", name)
	return c
}
func watchClosure() {
	for _, name := range []string{"vpn4", "vpn6", "mixed", "direct-control"} {
		ip := targets[0]
		if name == "vpn6" {
			ip = targets[1]
		}
		c := connected(name, ip)
		defer c.Close()
	}
	start := time.Now()
	fmt.Println("READY", time.Now().UTC().Format(time.RFC3339))
	closed := map[string]bool{}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	hasTunnel := true
	for {
		select {
		case label := <-done:
			if closed[label] || label == "direct-control" {
				panic("unrelated socket closed")
			}
			closed[label] = true
			fmt.Printf("t=%.2f CLOSED %s\n", time.Since(start).Seconds(), label)
		case <-ticker.C:
			_, e := os.Stat("/sys/class/net/tun0/ifindex")
			if e != nil && hasTunnel {
				hasTunnel = false
				fmt.Printf("t=%.2f TUN_GONE\n", time.Since(start).Seconds())
			}
			if !hasTunnel && closed["vpn4"] && closed["vpn6"] && closed["mixed"] {
				fmt.Println("PASS")
				return
			}
			if time.Since(start) > 250*time.Second {
				fmt.Println("INCOMPLETE")
				os.Exit(1)
			}
		}
	}
}

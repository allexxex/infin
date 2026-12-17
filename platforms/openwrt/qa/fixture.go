//go:build linux

// The QA binary lives on a read-only test medium and never ships in the IPK.
// Compiled with the offline Linux peer and route-control code in
// host/testdata/dualnet/init.go. No guest traffic can leave the QEMU hubs.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	nl "github.com/sagernet/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/unix"
)

const here = "/tmp/infin-qa"

func ensure(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}
func checkFactory() {
	ensure(string(mustRead(here+"/fixture-id")) == marker, "missing test image")
	ensure(string(mustRead("/infin-handoff-fixture")) == marker, "missing guest guard")
	ensure(strings.Contains(string(mustRead("/etc/openwrt_release")), "24.10.5"), "unexpected fixture OS")
	ensure(strings.TrimSpace(string(mustRead("/sys/class/net/eth0/address"))) == "52:54:00:ab:96:00", "unexpected test LAN")
}

func startFabric() {
	// eth0 and eth1 remain dedicated to the stock LAN and WAN in this guest.
	// Each pair (eth2/3 and eth4/5) sits on a different unconnected QEMU hub.
	for i := 2; i < 6; i++ {
		l := link(fmt.Sprintf("eth%d", i))
		ensure(l.Attrs().HardwareAddr.String() == fmt.Sprintf("52:54:00:ab:96:0%d", i), "unexpected test adapter")
	}
	r, w, e := os.Pipe()
	check(e)
	a, b, e := os.Pipe()
	check(e)
	cmd := exec.Command(here+"/fixture", "peer")
	cmd.ExtraFiles = []*os.File{r, b}
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWNET, Pdeathsig: syscall.SIGKILL}
	cmd.Stderr = os.Stderr
	check(cmd.Start())
	defer func() { w.Close(); cmd.Wait() }()
	r.Close()
	b.Close()
	for i := 0; i < 2; i++ {
		left := link(fmt.Sprintf("eth%d", 2+2*i))
		right := link(fmt.Sprintf("eth%d", 3+2*i))
		check(nl.LinkSetDown(left))
		check(nl.LinkSetDown(right))
		check(nl.LinkSetName(right, peerName(i)))
		check(nl.LinkSetNsPid(link(peerName(i)), cmd.Process.Pid))
		check(nl.LinkSetName(left, devName(i)))
		l := link(devName(i))
		addr(l, pathIP(i, 10)+"/24")
		addr(l, path6(i, 10)+"/64")
		check(nl.LinkSetUp(l))
	}
	_, e = w.Write([]byte{1})
	check(e)
	var ready [1]byte
	_, e = io.ReadFull(a, ready[:])
	check(e)
	a.Close()
	// These isolated test links intentionally have no OpenWrt firewall zone.
	// Pin only their direct IPv6 neighbors instead of changing the firewall
	// to admit multicast Neighbor Discovery. Routing is still dynamic.
	ns, e := netns.GetFromPid(cmd.Process.Pid)
	check(e)
	h, e := nl.NewHandleAt(ns, unix.NETLINK_ROUTE)
	check(e)
	for i := 0; i < 2; i++ {
		local := link(devName(i))
		remote, e := h.LinkByName(peerName(i))
		check(e)
		check(nl.NeighSet(&nl.Neigh{LinkIndex: local.Attrs().Index, Family: unix.AF_INET6, State: nl.NUD_PERMANENT, IP: net.ParseIP(path6(i, 1)), HardwareAddr: remote.Attrs().HardwareAddr}))
		check(h.NeighSet(&nl.Neigh{LinkIndex: remote.Attrs().Index, Family: unix.AF_INET6, State: nl.NUD_PERMANENT, IP: net.ParseIP(path6(i, 10)), HardwareAddr: local.Attrs().HardwareAddr}))
	}
	h.Close()
	ns.Close()
	check(change(0))
	check(change(2))
	ln, e := net.Listen("unix", "/run/simulated-handoff")
	check(e)
	defer ln.Close()
	check(os.Chmod("/run/simulated-handoff", 0600))
	go serveControl(ln)
	for i := 0; i < 2; i++ {
		ep, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", 18081+i))
		check(e)
		defer ep.Close()
		go upstream(ep, byte('A'+i))
	}
	stop6 := startDevice(6)
	defer stop6()
	stop7 := startDevice(7)
	defer stop7()
	waitDevice("6")
	waitDevice("7")
	check(os.WriteFile(here+"/ready", []byte("ready"), 0600))
	for {
		if _, e := os.Stat(here + "/stop"); e == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func exact(c io.Reader, n int) ([]byte, error) {
	b := make([]byte, n)
	_, e := io.ReadFull(c, b)
	return b, e
}

func skipAddress(c io.Reader, typ byte) error {
	size := map[byte]int{1: 4, 4: 16}[typ]
	if typ == 3 {
		l, e := exact(c, 1)
		if e != nil {
			return e
		}
		size = int(l[0])
	}
	if size == 0 {
		return errors.New("unexpected socks address")
	}
	_, e := exact(c, size+2)
	return e
}

// Local-only deterministic SOCKS responders. Never dial a requested target.
// Each endpoint identifies itself before echoing the synthetic payload.
func upstream(l net.Listener, mark byte) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		go func() {
			defer c.Close()
			c.SetDeadline(time.Now().Add(20 * time.Second))
			hello, e := exact(c, 2)
			if e != nil || hello[0] != 5 {
				return
			}
			if _, e = exact(c, int(hello[1])); e != nil {
				return
			}
			c.Write([]byte{5, 0})
			header, e := exact(c, 4)
			if e != nil || header[0] != 5 || header[1] != 1 {
				return
			}
			out := mark
			switch header[3] {
			case 1:
				addr, err := exact(c, 6)
				if err != nil {
					return
				}
				if bytes.Equal(addr[:4], []byte{127, 0, 0, 1}) && binary.BigEndian.Uint16(addr[4:]) == 18083 {
					// A nested SOCKS request must traverse this particular hop
					// before reaching the synthetic exit. There is no real listener.
					c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
					hello, err := exact(c, 2)
					if err != nil || hello[0] != 5 {
						return
					}
					if _, err = exact(c, int(hello[1])); err != nil {
						return
					}
					c.Write([]byte{5, 0})
					dst, err := exact(c, 10)
					if err != nil || !bytes.Equal(dst[:8], []byte{5, 1, 0, 1, 203, 0, 113, 17}) || binary.BigEndian.Uint16(dst[8:]) != 6443 {
						return
					}
					out = mark + ('a' - 'A')
				}
			case 3:
				length, err := exact(c, 1)
				if err != nil {
					return
				}
				raw, err := exact(c, int(length[0])+2)
				if err == nil && mark == 'A' && string(raw[:len(raw)-2]) == "cp.cloudflare.com" && binary.BigEndian.Uint16(raw[len(raw)-2:]) == 443 {
					check(os.WriteFile(here+"/probe-target", []byte("checked"), 0600))
				}
				// No certificate or answer is provided. This probe must fail.
				return
			default:
				if skipAddress(c, header[3]) != nil {
					return
				}
			}
			c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
			data, e := exact(c, 8)
			if e != nil {
				return
			}
			c.Write(append([]byte{out}, data...))
		}()
	}
}
func testRequest(addr string, expected byte, port int, credentials, service bool) {
	c, e := net.DialTimeout("tcp4", addr, 3*time.Second)
	check(e)
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	method := byte(0)
	if credentials {
		method = 2
	}
	_, e = c.Write([]byte{5, 1, method})
	check(e)
	reply, e := exact(c, 2)
	check(e)
	ensure(reply[0] == 5 && reply[1] == method, "SOCKS negotiation failed")
	if credentials {
		secret := mustRead(here + "/lan-auth")
		auth := append([]byte{1, 5}, []byte("infin")...)
		auth = append(auth, byte(len(secret)))
		_, e = c.Write(append(auth, secret...))
		check(e)
		r, e := exact(c, 2)
		check(e)
		ensure(r[1] == 0, "SOCKS authentication")
	}
	if expected == '-' {
		c.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	}
	dst := []byte{5, 1, 0, 1, 203, 0, 113, 17}
	if service {
		dst = []byte{5, 1, 0, 1, 192, 168, 1, 202}
	}
	b := binary.BigEndian.AppendUint16(dst, uint16(port))
	_, e = c.Write(b)
	check(e)
	r, e := exact(c, 4)
	if e != nil || r[1] != 0 {
		if expected != '-' && e != nil {
			panic("SOCKS request timeout or closed")
		}
		if expected != '-' {
			panic(fmt.Sprintf("SOCKS refusal code %d", r[1]))
		}
		return
	}
	check(skipAddress(c, r[3]))
	body := []byte{0, 1, 2, 3, 4, 5, 6, byte(port)}
	_, e = c.Write(body)
	if e != nil {
		ensure(expected == '-', "SOCKS send failed")
		return
	}
	data, e := exact(c, 9)
	if expected == '-' {
		ensure(e != nil, "blocked request unexpectedly succeeded")
		return
	}
	check(e)
	ensure(data[0] == expected && bytes.Equal(data[1:], body), "wrong exit or changed payload")
}

// Opening SOCKS happens before endpoint setup. The authenticated monitor
// binds only once the core has started all components. Only this read-only
// readiness check may be retried. Each actual test sends one request.
func awaitDeviceCore(ctx context.Context, address, secret string) {
	ready, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client := &http.Client{
		Timeout:       time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	polls := time.NewTicker(25 * time.Millisecond)
	defer polls.Stop()
	for {
		select {
		case <-ready.Done():
			panic("client startup controller timeout")
		case <-polls.C:
			query, err := http.NewRequestWithContext(ready, http.MethodGet, "http://"+address+"/version", nil)
			check(err)
			query.Header.Set("Authorization", "Bearer "+secret)
			res, err := client.Do(query)
			if err != nil {
				continue
			}
			var body struct{ Version string }
			err = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body)
			res.Body.Close()
			ensure(res.StatusCode == http.StatusOK && err == nil && body.Version == "sing-box 1.14.9", "unexpected client startup response")
			return
		}
	}
}

func checkWire(no string, want byte, port int, service bool) {
	// Use only the two files created by the gateway CLI in this guest.
	file := here + "/device" + no + ".conf"
	st, e := os.Lstat(file)
	check(e)
	ensure(st.Mode().IsRegular() && st.Mode().Perm() == 0600, "unsafe client file")
	kv := map[string]string{}
	for _, row := range strings.Split(string(mustRead(file)), "\n") {
		if k, v, ok := strings.Cut(row, " = "); ok {
			kv[k] = v
		}
	}
	ensure(kv["Endpoint"] == "192.168.1.1:48422" && len(kv["PrivateKey"]) == 44 && len(kv["PublicKey"]) == 44, "client format")
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	check(e)
	proxy := listener.Addr().String()
	type obj = map[string]any
	allowed := "0.0.0.0/0"
	if service {
		allowed = "192.168.1.202/32"
	}
	ensure(kv["AllowedIPs"] == allowed, "profile route scope")
	peer := obj{"address": "192.168.1.1", "port": 48422, "public_key": kv["PublicKey"], "allowed_ips": []string{allowed}}
	cfg := obj{"log": obj{"disabled": true}, "inbounds": []obj{{"type": "socks", "listen": "127.0.0.1", "listen_port": listener.Addr().(*net.TCPAddr).Port}}, "endpoints": []obj{{"type": "wireguard", "tag": "infin", "address": []string{kv["Address"]}, "private_key": kv["PrivateKey"], "peers": []obj{peer}}}, "route": obj{"final": "infin"}}
	monitor, e := net.Listen("tcp4", "127.0.0.1:0")
	check(e)
	controller := monitor.Addr().String()
	secret := rand.Text()
	cfg["experimental"] = obj{"clash_api": obj{"external_controller": controller, "secret": secret, "access_control_allow_origin": []string{"https://infin.invalid"}}}
	data, e := json.Marshal(cfg)
	monitor.Close()
	check(e)
	listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sing-box", "run", "-c", "stdin")
	cmd.Stdin = bytes.NewReader(data)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	check(cmd.Start())
	defer func() { cancel(); cmd.Wait() }()
	awaitDeviceCore(ctx, controller, secret)
	testRequest(proxy, want, port, false, service)
}

func startDevice(i int) func() {
	no := strconv.Itoa(i)
	name := "eth" + no
	dev := link(name)
	ensure(dev.Attrs().HardwareAddr.String() == "52:54:00:ab:96:0"+no, "unexpected device MAC")
	r, w, e := os.Pipe()
	check(e)
	child := exec.Command(here+"/fixture", "device", no)
	child.ExtraFiles = []*os.File{r}
	child.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWNET, Pdeathsig: syscall.SIGKILL}
	child.Stderr = os.Stderr
	check(child.Start())
	r.Close()
	check(nl.LinkSetDown(dev))
	check(nl.LinkSetNsPid(dev, child.Process.Pid))
	_, e = w.Write([]byte{1})
	check(e)
	w.Close()
	return func() { child.Process.Kill(); child.Wait() }
}

func serveDevice(no string) {
	_, e := exact(os.NewFile(3, "ready"), 1)
	check(e)
	name := "eth" + no
	check(nl.LinkSetUp(link("lo")))
	card := link(name)
	ensure(card.Attrs().HardwareAddr.String() == "52:54:00:ab:96:0"+no, "unexpected guest")
	check(nl.LinkSetUp(card))
	// A private DHCP hook only records the address offered by the guest.
	// It never updates routes, DNS or the resolver files.
	cmd := exec.Command("/sbin/udhcpc", "-f", "-q", "-n", "-t", "6", "-T", "2", "-i", name, "-s", here+"/lease.sh")
	check(cmd.Run())
	got := strings.TrimSpace(string(mustRead(here + "/" + name + ".lease")))
	expected := map[string]string{"6": "192.168.1.201", "7": "192.168.1.202"}[no]
	ensure(got == expected, "wrong DHCP reservation")
	addr(card, got+"/24")
	check(nl.RouteReplace(&nl.Route{LinkIndex: card.Attrs().Index, Gw: net.ParseIP("192.168.1.1")}))
	if no == "7" {
		// Both destination ports are live on the second private client. Only
		// the selected service must be reachable by the first WireGuard peer.
		for _, port := range []int{443, 8443} {
			ln, e := net.Listen("tcp4", fmt.Sprintf("192.168.1.202:%d", port))
			check(e)
			defer ln.Close()
			go func() {
				for {
					c, e := ln.Accept()
					if e != nil {
						return
					}
					c.SetDeadline(time.Now().Add(3 * time.Second))
					data, e := exact(c, 8)
					if e == nil {
						c.Write(append([]byte{'S'}, data...))
					}
					c.Close()
				}
			}()
		}
	}
	l, e := net.Listen("unix", here+"/socket"+no)
	check(e)
	defer l.Close()
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		func() {
			defer c.Close()
			c.SetDeadline(time.Now().Add(14 * time.Second))
			q, e := exact(c, 3)
			check(e)
			if q[0] == 'L' {
				testRequest("192.168.1.1:2080", q[1], 443, true, false)
			} else {
				port := 443
				if q[2] == 'X' {
					port = 8443
				}
				checkWire(no, q[1], port, q[0] == 'S')
			}
			_, e = c.Write([]byte{1})
			check(e)
		}()
	}
}

func waitDevice(no string) {
	start := time.Now()
	for {
		if _, e := os.Stat(here + "/socket" + no); e == nil {
			return
		}
		ensure(time.Since(start) < 22*time.Second, "guest DHCP or device setup failed")
		time.Sleep(100 * time.Millisecond)
	}
}
func main() {
	defer func() {
		if v := recover(); v != nil {
			fmt.Fprintln(os.Stderr, "fixture:", v)
			os.Exit(1)
		}
	}()
	ensure(os.Geteuid() == 0 && filepath.Clean(os.Args[0]) == here+"/fixture", "test medium only")
	ensure(strings.TrimSpace(string(mustRead("/sys/class/dmi/id/product_name"))) == "OpenWrtQA", "wrong virtual machine")
	ensure(len(os.Args) >= 2, "command")
	if os.Args[1] == "peer" {
		peer()
		return
	}
	if os.Args[1] == "device" {
		serveDevice(os.Args[2])
		return
	}
	checkFactory()
	switch os.Args[1] {
	case "serve":
		startFabric()
	case "move":
		op, e := strconv.Atoi(os.Args[2])
		check(e)
		ensure(op == 0 || op == 1 || op == 4, "test route only")
		c, e := net.Dial("unix", "/run/simulated-handoff")
		check(e)
		defer c.Close()
		_, e = c.Write([]byte{byte(op)})
		check(e)
		result, e := exact(c, 1)
		check(e)
		ensure(result[0] == byte(op), "path change failed")
	case "dns":
		want, e := strconv.Atoi(os.Args[2])
		check(e)
		assertDNS(want)
	case "subnet":
		testRequest("127.0.0.1:2080", os.Args[2][0], 5443, false, false)
	case "chain":
		testRequest("127.0.0.1:2080", os.Args[2][0], 6443, false, false)
	case "local":
		testRequest("127.0.0.1:2080", os.Args[2][0], 443, false, false)
	case "test":
		ensure(len(os.Args) == 4 && len(os.Args[3]) == 3, "test arguments")
		no := os.Args[2]
		ensure(no == "6" || no == "7", "test device")
		c, e := net.Dial("unix", here+"/socket"+no)
		check(e)
		defer c.Close()
		c.SetDeadline(time.Now().Add(16 * time.Second))
		_, e = c.Write([]byte(os.Args[3]))
		check(e)
		got, e := exact(c, 1)
		check(e)
		ensure(got[0] == 1, "client probe")
	default:
		panic("unknown operation")
	}
}

// Ask the running router package over its local SOCKS UDP listener. Port
// 53 is deliberately not served by the synthetic peer. Only the profile's
// DNS route can produce a valid reply from resolver one or two.
func routerDNS(qtype dnsmessage.Type) int {
	c, e := net.DialTimeout("tcp4", "127.0.0.1:2080", time.Second)
	if e != nil {
		return -1
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	_, e = c.Write([]byte{5, 1, 0})
	if e != nil {
		return -2
	}
	hello, e := exact(c, 2)
	if e != nil || !bytes.Equal(hello, []byte{5, 0}) {
		return -3
	}
	_, e = c.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	if e != nil {
		return -4
	}
	b, e := exact(c, 10)
	if e != nil || !bytes.Equal(b[:4], []byte{5, 0, 0, 1}) {
		return -5
	}
	u, e := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(binary.BigEndian.Uint16(b[8:]))})
	if e != nil {
		return -6
	}
	defer u.Close()
	u.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	q := dnsmessage.Message{Header: dnsmessage.Header{ID: uint16(time.Now().UnixNano()), RecursionDesired: true}, Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName("gateway.infin.invalid."), Type: qtype, Class: dnsmessage.ClassINET}}}
	data, e := q.Pack()
	check(e)
	prefix := []byte{0, 0, 0, 1, 192, 0, 2, 53, 0, 53}
	_, e = u.Write(append(prefix, data...))
	if e != nil {
		return -7
	}
	reply := make([]byte, 4096)
	n, e := u.Read(reply)
	if e != nil {
		return -8
	}
	if n < 10 || !bytes.Equal(reply[:10], prefix) {
		return -9
	}
	var answer dnsmessage.Message
	if answer.Unpack(reply[10:n]) != nil || !answer.Response || answer.ID != q.ID || len(answer.Answers) != 1 || answer.Answers[0].Header.Type != qtype {
		return -10
	}
	switch value := answer.Answers[0].Body.(type) {
	case *dnsmessage.AResource:
		if bytes.Equal(value.A[:3], []byte{203, 0, 113}) {
			return int(value.A[3])
		}
	case *dnsmessage.AAAAResource:
		if bytes.Equal(value.AAAA[:15], []byte{0x20, 1, 0x0d, 0xb8, 0, 0x23, 0, 0, 0, 0, 0, 0, 0, 0, 0}) {
			return int(value.AAAA[15])
		}
	}
	return -11
}
func assertDNS(want int) {
	for _, qtype := range []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA} {
		start := time.Now()
		for {
			got := routerDNS(qtype)
			if got == want {
				break
			}
			ensure(time.Since(start) < 6*time.Second, fmt.Sprintf("DNS type %d wanted %d got %d", qtype, want, got))
			time.Sleep(120 * time.Millisecond)
		}
	}
}

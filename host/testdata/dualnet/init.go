//go:build linux

// Temporary PID 1 for an isolated, diskless, no-NIC QEMU guest. This file
// builds against sing-box's pinned netlink dependencies, not the console.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	nl "github.com/sagernet/netlink"
	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/unix"
)

const (
	marker  = "infin.handoff=isolated-v1"
	target4 = "192.0.2.53"
	target6 = "2001:db8:51::53"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func link(name string) nl.Link { l, e := nl.LinkByName(name); check(e); return l }
func addr(l nl.Link, address string) {
	a, e := nl.ParseAddr(address)
	check(e)
	if a.IP.To4() == nil {
		a.Flags = unix.IFA_F_NODAD
	}
	check(nl.AddrAdd(l, a))
}
func devName(i int) string      { return fmt.Sprintf("dummy%d", i) }
func peerName(i int) string     { return fmt.Sprintf("peer%d", i) }
func pathIP(i, host int) string { return fmt.Sprintf("192.168.%d.%d", i+43, host) }
func path6(i, host int) string  { return fmt.Sprintf("fd75:%d::%d", i+43, host) }
func via(i int, v6, alt bool) *nl.Route {
	gw := pathIP(i, 1)
	if alt {
		gw = pathIP(i, 254)
	}
	if v6 {
		gw = path6(i, 1)
	}
	return &nl.Route{LinkIndex: link(devName(i)).Attrs().Index, Gw: net.ParseIP(gw)}
}
func splitRoutes(i int, v6, remove bool) error {
	parts := []string{"0.0.0.0/1", "128.0.0.0/1"}
	if v6 {
		parts = []string{"::/1", "8000::/1"}
	}
	for _, mask := range parts {
		r := via(i, v6, false)
		_, r.Dst, _ = net.ParseCIDR(mask)
		if remove {
			if err := nl.RouteDel(r); err != nil && !errors.Is(err, unix.ESRCH) {
				return err
			}
		} else if err := nl.RouteReplace(r); err != nil {
			return err
		}
	}
	return nil
}

var ethernetTest nl.Link

// Only PID 1 mutates the two synthetic links and their routes. The control
// socket accepts one byte, no external interfaces, addresses or commands.
func change(action byte) error {
	switch action {
	case 0, 1:
		return nl.RouteReplace(via(int(action), false, false))
	case 2, 3:
		return nl.RouteReplace(via(int(action-2), true, false))
	case 4:
		return nl.RouteReplace(via(0, false, true))
	case 5:
		return splitRoutes(1, false, false)
	case 6:
		return splitRoutes(1, false, true)
	case 7:
		return splitRoutes(1, true, false)
	case 8:
		return splitRoutes(1, true, true)
	case 9, 10, 11:
		a := nl.QdiscAttrs{LinkIndex: link(devName(0)).Attrs().Index, Handle: nl.MakeHandle(1, 0), Parent: nl.HANDLE_ROOT}
		cfg := nl.NetemQdiscAttrs{Limit: 250}
		if action == 9 {
			cfg.Latency = 50000
		}
		if action == 10 {
			cfg.Loss = 100
		}
		q := nl.NewNetem(a, cfg)
		if action == 11 {
			return nl.QdiscDel(q)
		}
		return nl.QdiscReplace(q)
	case 14:
		// An extra virtual Ethernet pair is created solely in the no-NIC guest.
		// The selector tests use a local SOCKS server, never this dummy next hop.
		if os.Getpid() != 1 || ethernetTest != nil {
			return unix.EPERM
		}
		v := &nl.Veth{LinkAttrs: nl.LinkAttrs{Name: "ethTest0"}, PeerName: "peerTest0"}
		if e := nl.LinkAdd(v); e != nil {
			return e
		}
		ethernetTest = link("ethTest0")
		addr(ethernetTest, "192.168.45.10/24")
		if e := nl.LinkSetUp(link("peerTest0")); e != nil {
			return e
		}
		if e := nl.LinkSetUp(ethernetTest); e != nil {
			return e
		}
		return nl.RouteReplace(&nl.Route{LinkIndex: ethernetTest.Attrs().Index, Gw: net.ParseIP("192.168.45.1")})
	case 15:
		if os.Getpid() != 1 || ethernetTest == nil {
			return unix.EPERM
		}
		if e := nl.RouteReplace(via(0, false, false)); e != nil {
			return e
		}
		if e := nl.LinkDel(ethernetTest); e != nil {
			return e
		}
		ethernetTest = nil
		return nil

	case 16, 17:
		// Keep dummy0 UP and its source address present, but revoke the direct
		// path to its SOCKS peer with an explicit, more specific routing rule.
		// Never expose this operation in the OpenWrt fixture.
		if os.Getpid() != 1 {
			return unix.EPERM
		}
		_, dst, err := net.ParseCIDR(pathIP(0, 1) + "/32")
		if err != nil {
			return err
		}
		route := &nl.Route{Dst: dst, Type: unix.RTN_BLACKHOLE}
		if action == 16 {
			if err := nl.RouteReplace(route); err != nil {
				return err
			}
			return nl.RouteReplace(via(1, false, false))
		}
		if err := nl.RouteDel(route); err != nil && !errors.Is(err, unix.ESRCH) {
			return err
		}
		return nl.RouteReplace(via(0, false, false))
	case 18, 19:
		// Removing the synthetic source address also withdraws its on-link route.
		if os.Getpid() != 1 {
			return unix.EPERM
		}
		first := link(devName(0))
		ip, err := nl.ParseAddr(pathIP(0, 10) + "/24")
		if err != nil {
			return err
		}
		if action == 18 {
			if err := nl.AddrDel(first, ip); err != nil {
				return err
			}
			return nl.RouteReplace(via(1, false, false))
		}
		if err := nl.AddrAdd(first, ip); err != nil && !errors.Is(err, unix.EEXIST) {
			return err
		}
		return nl.RouteReplace(via(0, false, false))
	case 12, 13:
		return nl.RouteDel(via(0, action == 13, false))
	}
	return unix.EINVAL
}

func serveControl(ln net.Listener) {
	for {
		c, e := ln.Accept()
		if e != nil {
			return
		}
		c.SetDeadline(time.Now().Add(2 * time.Second))
		var b [1]byte
		if _, e = io.ReadFull(c, b[:]); e == nil {
			if err := change(b[0]); err == nil {
				c.Write(b[:])
			} else {
				fmt.Println("route operation failed", b[0], err)
			}
		}
		c.Close()
	}
}

// All peers live in another network namespace in the same private VM. These
// responders never dial, forward, sniff or resolve the target supplied by a test.
func pathMark(ip net.IP) byte {
	for i := 0; i <= 1; i++ {
		if ip.Equal(net.ParseIP(pathIP(i, 10))) || ip.Equal(net.ParseIP(path6(i, 10))) {
			return byte('A' + i)
		}
	}
	return '?'
}
func respondDNS(c *net.UDPConn, id byte) {
	var buf [2048]byte
	for {
		n, from, e := c.ReadFromUDP(buf[:])
		if e != nil {
			return
		}
		var m dnsmessage.Message
		if m.Unpack(buf[:n]) != nil || m.Response || len(m.Questions) != 1 {
			continue
		}
		q := m.Questions[0]
		if !strings.HasSuffix(q.Name.String(), ".infin.invalid.") {
			continue
		}
		last := 10*id + (pathMark(from.IP) - 'A')
		m.Response = true
		m.RecursionAvailable = true
		m.Authoritative = true
		m.Additionals = nil
		rr := dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: dnsmessage.ClassINET, TTL: 180}}
		switch q.Type {
		case dnsmessage.TypeA:
			rr.Body = &dnsmessage.AResource{A: [4]byte{203, 0, 113, last}}
		case dnsmessage.TypeAAAA:
			rr.Body = &dnsmessage.AAAAResource{AAAA: [16]byte{0x20, 1, 0xd, 0xb8, 0, 0x23, 15: last}}
		default:
			continue
		}
		m.Answers = []dnsmessage.Resource{rr}
		if p, e := m.Pack(); e == nil {
			c.WriteToUDP(p, from)
		}
	}
}
func echoUDP(c *net.UDPConn) {
	var buf [1501]byte
	for {
		n, from, e := c.ReadFromUDP(buf[1:])
		if e != nil {
			return
		}
		buf[0] = pathMark(from.IP)
		c.WriteToUDP(buf[:n+1], from)
	}
}
func echoTCP(l net.Listener) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		go func() {
			defer c.Close()
			c.SetDeadline(time.Now().Add(25 * time.Second))
			if _, e := c.Write([]byte{pathMark(c.RemoteAddr().(*net.TCPAddr).IP)}); e != nil {
				return
			}
			io.Copy(c, c)
		}()
	}
}

// Local-only SOCKS responders on the two connected prefixes. Bind each to
// its own link and verify the caller came over that prefix. A one-byte
// challenge is answered with an exit marker. No destination is dialed.
func subnetResponder(l net.Listener, source net.IP, mark byte) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		go func() {
			defer c.Close()
			if !c.RemoteAddr().(*net.TCPAddr).IP.Equal(source) {
				return
			}
			c.SetDeadline(time.Now().Add(45 * time.Second))
			read := func(n int) []byte {
				b := make([]byte, n)
				_, e := io.ReadFull(c, b)
				if e != nil {
					return nil
				}
				return b
			}
			hello := read(2)
			if len(hello) != 2 || hello[0] != 5 || len(read(int(hello[1]))) == 0 {
				return
			}
			if _, e := c.Write([]byte{5, 0}); e != nil {
				return
			}
			req := read(10)
			if len(req) != 10 || req[0] != 5 || req[1] != 1 || req[3] != 1 || !net.IP(req[4:8]).Equal(net.ParseIP(target4)) || req[8] != 1 || req[9] != 187 {
				return
			}
			if _, e := c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); e != nil {
				return
			}
			for {
				b := read(1)
				if len(b) != 1 || b[0] != 1 {
					return
				}
				if _, e := c.Write([]byte{mark}); e != nil {
					return
				}
			}
		}()
	}
}

func peer() {
	in := os.NewFile(3, "ready")
	out := os.NewFile(4, "started")
	var b [1]byte
	_, e := io.ReadFull(in, b[:])
	check(e)
	if b[0] != 1 {
		return
	}
	check(nl.LinkSetUp(link("lo")))
	addr(link("lo"), target4+"/32")
	addr(link("lo"), target6+"/128")
	for i := 0; i < 2; i++ {
		l := link(peerName(i))
		addr(l, pathIP(i, 1)+"/24")
		addr(l, pathIP(i, 254)+"/24")
		addr(l, path6(i, 1)+"/64")
		check(nl.LinkSetUp(l))
	}
	for i := 0; i < 2; i++ {
		l, e := net.Listen("tcp4", pathIP(i, 1)+":18080")
		check(e)
		go subnetResponder(l, net.ParseIP(pathIP(i, 10)), byte('b'-i))
		l6, e := net.Listen("tcp6", net.JoinHostPort(path6(i, 1), "18080"))
		check(e)
		go subnetResponder(l6, net.ParseIP(path6(i, 10)), byte('b'-i))
	}
	for _, host := range []string{target4, target6} {
		tcp, e := net.Listen("tcp", net.JoinHostPort(host, "443"))
		check(e)
		go echoTCP(tcp)
		for _, port := range []int{443, 5051, 5052} {
			u, e := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(host), Port: port})
			check(e)
			if port == 443 {
				go echoUDP(u)
			} else {
				go respondDNS(u, byte(port-5050))
			}
		}
	}
	_, e = out.Write(b[:])
	check(e)
	in.Read(b[:])
}
func makeLinks() func() {
	for _, name := range []string{"veth", "sch_netem"} {
		code, e := os.ReadFile("/" + name + ".ko")
		check(e)
		check(unix.InitModule(code, ""))
	}
	ifs, e := net.Interfaces()
	check(e)
	if len(ifs) != 1 || ifs[0].Name != "lo" {
		panic("external NIC not allowed")
	}
	check(nl.LinkSetUp(link("lo")))
	addr(link("lo"), "192.0.2.1/32")
	r1, w1, e := os.Pipe()
	check(e)
	r2, w2, e := os.Pipe()
	check(e)
	p := exec.Command("/init", "peer")
	p.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWNET}
	p.Stdout, p.Stderr = os.Stdout, os.Stderr
	p.ExtraFiles = []*os.File{r1, w2}
	check(p.Start())
	r1.Close()
	w2.Close()
	for i := 0; i < 2; i++ {
		v := &nl.Veth{LinkAttrs: nl.LinkAttrs{Name: devName(i)}, PeerName: peerName(i)}
		check(nl.LinkAdd(v))
		check(nl.LinkSetNsPid(link(peerName(i)), p.Process.Pid))
		l := link(devName(i))
		addr(l, pathIP(i, 10)+"/24")
		addr(l, path6(i, 10)+"/64")
		check(nl.LinkSetUp(l))
	}
	_, e = w1.Write([]byte{1})
	check(e)
	var b [1]byte
	_, e = io.ReadFull(r2, b[:])
	check(e)
	r2.Close()
	check(change(0))
	check(change(2))
	ln, e := net.Listen("unix", "/run/simulated-handoff")
	check(e)
	check(os.Chmod("/run/simulated-handoff", 0600))
	go serveControl(ln)
	return func() { ln.Close(); w1.Close(); p.Wait() }
}

// Only synthetic counters or test locations leave the VM. Never serialize
// complete test output, exception details, client profiles or core logs.
func safeDiagnostic(line string) bool {
	for _, needle := range []string{
		"subnet ", "IPv6 remained usable", "12 cycles:", "route ", "gateway ", "netem delay ", "stale resolver discarded", "isolated measurement cancelled",
		"Smart samples cleared", "live TCP preserved", "virtual duration=", "same hostname on two interfaces",
		"both upstreams received", "Smart via mapped hostname", "new route, unchanged interfaces",
		"TCP 600 KiB exact", "TCP statistics sent=", "silent A, same socket", "late reply ",
	} {
		if strings.Contains(line, "_test.go:") && strings.Contains(line, ": "+needle) {
			return true
		}
	}
	return false
}
func runTests() {
	stop := makeLinks()
	defer stop()
	fmt.Println("guest dual veth + netns ready; no external NIC")
	for _, kv := range [][2]string{{"PATH", "/bin"}, {"HOME", "/"}, {"INFIN_TEST_CORE", "/bin/sing-box"}, {"INFIN_TEST_EXTENDED", "/bin/sing-box"}, {"INFIN_TEST_DUALNET", "isolated-qemu"}, {"INFIN_TEST_VETH", "v1"}, {"GOMAXPROCS", "2"}} {
		check(os.Setenv(kv[0], kv[1]))
	}
	// Only explicitly selected, offline tests. The runner must find these
	// tests; a successful process with zero selected tests cannot pass.
	cases := []string{
		"TestNetworkWatchLifecycle", "TestNetworkWatchConcurrent", "TestLinuxPathRouteFilter", "TestLinuxPathAddressFilter",
		"TestVethSubnetRoutes", "TestVethSubnetContinuity", "TestVethSubnetOverride",
		"TestVethSubnetEthernet", "TestVethSubnetInvalid", "TestVethSubnetUnderlay",
		"TestVethSubnetWithdrawn", "TestVethSubnetIPv6",
		"TestVethPaths", "TestVethNetem", "TestVethDNSByGateway", "TestVethShortRoundtrip",
		"TestVethLiveProbe", "TestVethSmartHandoff", "TestVethNoticeScope", "TestVethGatewayStream",
		"TestVethOfflineRecovery", "TestVethWatcherRelease",
		"TestHandoffDuringMeasure", "TestBusinessDNSRulesAndFakeIP", "TestIsolatedDNSPlanes",
		"TestSmartLossGuest", "TestNativeTCPInfo", "TestWeakLateTCP", "TestWeakUDP", "TestLongNetworkScenarios",
		"TestProfileResolverRace", "TestProfileDialRules", "TestVisibleHTTPRules", "TestQUICLocalTelemetry",
		"TestPairedGateway", "TestGatewayLiveIsolation", "TestGatewayExpiryInHelper", "TestGatewayDatagramPolicy",
		"TestGatewayRevocationSurvivesHandoff", "TestGatewayGrantValidation", "TestGatewayAdminOnly",
		"TestGatewayNetworkReconfirmation", "TestGatewayFailClosed", "TestGatewayConcurrentConfirm",
		"TestGatewayOneService", "TestGatewayMissingExitIsIsolated",
		"TestProbeControllerPrivate", "TestProbeReadyHandshake", "TestProbeReadyCancellation",
		"TestIsolatedProbeRealCore", "TestIsolatedProbeFailureAndCancel",
		"TestGatewayLegacyUpgrade", "TestGatewayExpiryClockCheck",
		"TestRealSmartBridge", "TestBrowserPreconnect", "TestUDPTrace",
		"TestLegacyProbeInvalidation", "TestProbeGenerationSpeed", "TestBridge", "TestSmartSlashAndCancel",
	}
	suite := "^(" + strings.Join(cases, "|") + ")$"
	test := exec.Command("/bin/integration", "-test.run", suite, "-test.v", "-test.timeout=320s")
	stdout, e := test.StdoutPipe()
	check(e)
	test.Stderr = test.Stdout
	check(test.Start())
	read := bufio.NewScanner(stdout)
	required := make(map[string]bool, len(cases))
	for _, key := range cases {
		required[key] = false
	}

	// A failed assertion may include an entire config, URL or key. Only
	// retain the source basename/line to find its assertion. Never forward
	// an unreviewed failure message over the guest serial channel.
	testLine := regexp.MustCompile(`^\s*([A-Za-z0-9_]+_test\.go:[1-9][0-9]{0,6}): `)
	lastLine := ""
	passed, skips := 0, 0
	for read.Scan() {
		ln := read.Text()
		if strings.HasPrefix(ln, "=== RUN ") {
			lastLine = ""
		}
		if match := testLine.FindStringSubmatch(ln); match != nil {
			lastLine = match[1]
		}
		if strings.HasPrefix(ln, "--- FAIL: ") && lastLine != "" {
			fmt.Println("QA INFO assertion", lastLine)
		}
		if strings.HasPrefix(ln, "--- PASS: ") {
			passed++
			if key := strings.Fields(ln)[2]; key != "" {
				if _, ok := required[key]; ok {
					required[key] = true
				}
			}
			fmt.Println(ln)
		} else if strings.Contains(ln, "--- SKIP: ") {
			skips++
			fmt.Println(ln)
		} else if strings.Contains(ln, "--- FAIL: ") || strings.Contains(ln, "panic:") || safeDiagnostic(ln) || strings.Contains(ln, "smart recovered 8192 B") {
			if strings.Contains(ln, "panic:") {
				ln = "panic: guest test failed"
			}
			if len(ln) > 500 {
				ln = ln[:500] + "..."
			}
			fmt.Println(ln)
		}
	}
	check(read.Err())
	if err := test.Wait(); err != nil {
		fmt.Println("QA FAIL", err)
		return
	}
	for key, ok := range required {
		if !ok {
			fmt.Println("QA MISSING", key)
			return
		}
	}
	if skips > 0 {
		fmt.Println("QA SKIPPED", skips)
		return
	}
	if passed != len(cases) {
		fmt.Println("QA FAIL count", passed)
		return
	}
	fmt.Println("QA PASS", passed)
}

func main() {
	if string(mustRead("/infin-handoff-fixture")) != marker {
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "peer" && os.Getppid() == 1 {
		peer()
		return
	}
	if os.Getpid() != 1 || os.Args[0] != "/init" {
		return
	}
	check(unix.Mount("proc", "/proc", "proc", 0, ""))
	if !strings.Contains(string(mustRead("/proc/cmdline")), marker) {
		return
	}
	defer unix.Reboot(unix.LINUX_REBOOT_CMD_POWER_OFF)
	defer func() {
		if v := recover(); v != nil {
			fmt.Println("QA INIT FAIL", v)
		}
	}()
	check(unix.Mount("sysfs", "/sys", "sysfs", 0, ""))
	check(unix.Mount("devtmpfs", "/dev", "devtmpfs", 0, ""))
	runTests()
}
func mustRead(path string) []byte { v, _ := os.ReadFile(path); return v }

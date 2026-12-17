//go:build linux && !android

package main

import (
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func init() { subscribeNetworkChanges = watchLinuxPaths }

// Listen to kernel routing notifications, never to packet traffic. The
// foreground console may be unprivileged. If this socket is unavailable,
// the existing route snapshot and timer still work.
func watchLinuxPaths(changed func()) func() {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return nil
	}
	groups := uint32(unix.RTMGRP_IPV4_ROUTE | unix.RTMGRP_IPV6_ROUTE | unix.RTMGRP_LINK | unix.RTMGRP_IPV4_IFADDR | unix.RTMGRP_IPV6_IFADDR)
	if unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: groups}) != nil {
		unix.Close(fd)
		return nil
	}
	f := os.NewFile(uintptr(fd), "infin-route-events")
	raw, err := f.SyscallConn()
	if err != nil {
		f.Close()
		return nil
	}
	state := linuxPathState{eligible: linuxPathLink}
	state.refresh()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer f.Close()
		b := make([]byte, 32768)
		for {
			var n int
			var sender unix.Sockaddr
			var readErr error
			err := raw.Read(func(s uintptr) bool {
				for {
					n, sender, readErr = unix.Recvfrom(int(s), b, unix.MSG_DONTWAIT|unix.MSG_TRUNC)
					if readErr != unix.EINTR {
						break
					}
				}
				return readErr != unix.EAGAIN
			})
			if err != nil {
				return
			}
			if readErr == unix.ENOBUFS || n > len(b) {
				// A missed notification makes the current sample unsafe to retain.
				changed()
				state.refresh()
				continue
			}
			if readErr != nil {
				return
			}
			if peer, ok := sender.(*unix.SockaddrNetlink); !ok || peer.Pid != 0 {
				continue
			}
			if state.apply(b[:n]) {
				changed()
			}
		}
	}()
	return func() { f.Close(); <-done }
}

// Ignore the loopback device, local VPNs, TUN/TAP and point-to-point
// interfaces. Normal periodic polling remains available for these links.
func linuxPathLink(index int) bool {
	iface, err := net.InterfaceByIndex(index)
	if err != nil || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
		return false
	}
	name := iface.Name
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return false
	}
	_, err = os.Stat("/sys/class/net/" + name + "/tun_flags")
	return os.IsNotExist(err)
}

// A repeated DHCP/RA update with identical route data is not a handoff.
// Keep the previous paths, since a fresh syscall alone can miss A -> B -> A.
type linuxDefaultKey struct {
	family, prefix uint8
	high           bool
	metric         uint32
}
type linuxDefaultPath struct {
	index           int
	gateway, source netip.Addr
}
type linuxPathAddr struct {
	index  int
	addr   netip.Addr
	prefix uint8
}
type linuxPathState struct {
	routes    map[linuxDefaultKey]linuxDefaultPath
	addresses map[linuxPathAddr]bool
	eligible  func(int) bool
}

func (s *linuxPathState) refresh() {
	s.routes = make(map[linuxDefaultKey]linuxDefaultPath)
	s.addresses = make(map[linuxPathAddr]bool)
	for _, kind := range []int{unix.RTM_GETROUTE, unix.RTM_GETADDR} {
		if data, err := syscall.NetlinkRIB(kind, unix.AF_UNSPEC); err == nil {
			s.apply(data)
		}
	}
}

func (s *linuxPathState) apply(data []byte) bool {
	events, err := syscall.ParseNetlinkMessage(data)
	if err != nil {
		return false
	}
	changed := false
	for i := range events {
		m := &events[i]
		switch m.Header.Type {
		case unix.RTM_NEWROUTE, unix.RTM_DELROUTE:
			if s.route(m) {
				changed = true
			}
		case unix.RTM_NEWADDR, unix.RTM_DELADDR:
			if s.address(m) {
				changed = true
			}
		case unix.RTM_NEWLINK, unix.RTM_DELLINK:
			d := m.Data
			if len(d) >= unix.SizeofIfInfomsg && (binary.NativeEndian.Uint32(d[12:])&(unix.IFF_UP|unix.IFF_LOWER_UP) != 0 || m.Header.Type == unix.RTM_DELLINK) && s.active(int(binary.NativeEndian.Uint32(d[4:]))) {
				changed = true
			}
		}
	}
	return changed
}
func (s *linuxPathState) active(index int) bool {
	for _, path := range s.routes {
		if path.index == index {
			return true
		}
	}
	return false
}

func (s *linuxPathState) route(m *syscall.NetlinkMessage) bool {
	d := m.Data
	// Match only the main table's default and paired /1 routes. A process
	// adding a host route for a peer or a diagnostic must not reset Smart.
	if len(d) < unix.SizeofRtMsg || d[0] != unix.AF_INET && d[0] != unix.AF_INET6 || d[1] > 1 || d[2] != 0 || d[7] != unix.RTN_UNICAST {
		return false
	}
	attrs, err := syscall.ParseNetlinkRouteAttr(m)
	if err != nil {
		return false
	}
	table := uint32(d[4])
	k := linuxDefaultKey{family: d[0], prefix: d[1]}
	var path linuxDefaultPath
	for _, a := range attrs {
		b := a.Value
		if len(b) < 4 {
			continue
		}
		switch a.Attr.Type {
		case unix.RTA_TABLE:
			table = binary.NativeEndian.Uint32(b)
		case unix.RTA_OIF:
			path.index = int(binary.NativeEndian.Uint32(b))
		case unix.RTA_DST:
			k.high = b[0]&128 != 0
		case unix.RTA_GATEWAY:
			path.gateway, _ = netip.AddrFromSlice(b)
		case unix.RTA_PREFSRC:
			path.source, _ = netip.AddrFromSlice(b)
		case unix.RTA_PRIORITY:
			k.metric = binary.NativeEndian.Uint32(b)
		}
	}
	if table != unix.RT_TABLE_MAIN || path.index <= 0 {
		return false
	}
	old, present := s.routes[k]
	if m.Header.Type == unix.RTM_DELROUTE {
		if !present || old.index != path.index || path.gateway.IsValid() && old.gateway != path.gateway {
			return false
		}
		delete(s.routes, k)
		if !s.active(old.index) {
			for a := range s.addresses {
				if a.index == old.index {
					delete(s.addresses, a)
				}
			}
		}
		return true
	}
	if present && old == path || !s.eligible(path.index) {
		return false
	}
	if !present && len(s.routes) >= 256 {
		return false
	}
	s.routes[k] = path
	return true
}
func (s *linuxPathState) address(m *syscall.NetlinkMessage) bool {
	d := m.Data
	if len(d) < unix.SizeofIfAddrmsg || d[0] != unix.AF_INET && d[0] != unix.AF_INET6 || d[3] != unix.RT_SCOPE_UNIVERSE {
		return false
	}
	index := int(binary.NativeEndian.Uint32(d[4:]))
	if !s.active(index) {
		return false
	}
	attrs, err := syscall.ParseNetlinkRouteAttr(m)
	if err != nil {
		return false
	}
	var ip netip.Addr
	for _, a := range attrs {
		if a.Attr.Type == unix.IFA_LOCAL || a.Attr.Type == unix.IFA_ADDRESS {
			ip, _ = netip.AddrFromSlice(a.Value)
			if a.Attr.Type == unix.IFA_LOCAL {
				break
			}
		}
	}
	if !ip.IsGlobalUnicast() {
		return false
	}
	k := linuxPathAddr{index, ip, d[1]}
	add := m.Header.Type == unix.RTM_NEWADDR
	if add == s.addresses[k] {
		return false
	}
	if !add {
		delete(s.addresses, k)
	} else if len(s.addresses) < 1024 {
		s.addresses[k] = true
	} else {
		return false
	}
	return true
}

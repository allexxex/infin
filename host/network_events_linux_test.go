//go:build linux && !android

package main

import (
	"encoding/binary"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// Feed only local, in-memory records to the parser. The normal test runner
// never writes to a routing socket and needs no elevated privileges.
func localPathAttr(dst []byte, kind uint16, value []byte) []byte {
	n := uint16(len(value) + 4)
	dst = binary.NativeEndian.AppendUint16(dst, n)
	dst = binary.NativeEndian.AppendUint16(dst, kind)
	dst = append(dst, value...)
	for len(dst)&3 != 0 {
		dst = append(dst, 0)
	}
	return dst
}
func TestLinuxPathRouteFilter(t *testing.T) {
	s := linuxPathState{routes: map[linuxDefaultKey]linuxDefaultPath{}, addresses: map[linuxPathAddr]bool{}, eligible: func(i int) bool { return i == 7 || i == 8 }}
	send := func(op uint16, prefix, table, via byte, index uint32) bool {
		d := make([]byte, unix.SizeofRtMsg)
		d[0], d[1], d[4], d[7] = unix.AF_INET, prefix, table, unix.RTN_UNICAST
		d = localPathAttr(d, unix.RTA_OIF, binary.NativeEndian.AppendUint32(nil, index))
		d = localPathAttr(d, unix.RTA_GATEWAY, []byte{192, 0, 2, via})
		return s.route(&syscall.NetlinkMessage{Header: syscall.NlMsghdr{Type: op}, Data: d})
	}
	const add = unix.RTM_NEWROUTE
	const del = unix.RTM_DELROUTE
	const main = unix.RT_TABLE_MAIN
	if send(add, 32, main, 1, 7) || send(add, 0, unix.RT_TABLE_LOCAL, 1, 7) || send(add, 0, main, 1, 77) {
		t.Fatal("host route, alternate table or tunnel changed the access path")
	}
	if !send(add, 0, main, 1, 7) || send(add, 0, main, 1, 7) {
		t.Fatal("default route renewal was not deduplicated")
	}
	if !send(add, 0, main, 2, 7) || !send(add, 0, main, 2, 8) {
		t.Fatal("gateway or interface change missed")
	}
	if send(del, 0, main, 2, 7) || !send(del, 0, main, 2, 8) {
		t.Fatal("stale removal erased a replacement path")
	}
	if !send(add, 1, main, 1, 7) || !send(del, 1, main, 1, 7) {
		t.Fatal("split routes not observed")
	}
	if s.route(&syscall.NetlinkMessage{Header: syscall.NlMsghdr{Type: add}, Data: []byte{unix.AF_INET}}) || s.apply([]byte{0, 1, 2}) {
		t.Fatal("truncated record treated as a route")
	}
}
func TestLinuxPathAddressFilter(t *testing.T) {
	s := linuxPathState{routes: map[linuxDefaultKey]linuxDefaultPath{{family: unix.AF_INET}: {index: 8}}, addresses: map[linuxPathAddr]bool{}}
	send := func(op uint16, index uint32, ip []byte) bool {
		d := make([]byte, unix.SizeofIfAddrmsg)
		d[0], d[1], d[3] = unix.AF_INET, 24, unix.RT_SCOPE_UNIVERSE
		binary.NativeEndian.PutUint32(d[4:], index)
		d = localPathAttr(d, unix.IFA_LOCAL, ip)
		return s.address(&syscall.NetlinkMessage{Header: syscall.NlMsghdr{Type: op}, Data: d})
	}
	const add = unix.RTM_NEWADDR
	const del = unix.RTM_DELADDR
	ip := []byte{192, 0, 2, 9}
	if send(add, 7, ip) || send(add, 8, []byte{127, 0, 0, 1}) || send(add, 8, []byte{169, 254, 0, 1}) {
		t.Fatal("unused, local or link-local address generated an event")
	}
	if !send(add, 8, ip) || send(add, 8, ip) || !send(del, 8, ip) || send(del, 8, ip) {
		t.Fatal("active address changes were not distinguished from renewal")
	}
}

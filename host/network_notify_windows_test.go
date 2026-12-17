package main

import (
	"golang.org/x/sys/windows"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Exercise the foreign-function callbacks without adding/removing real
// Windows addresses or changing the user's live routing table.
func TestWinNetworkCallbacks(t *testing.T) {
	var key winRoutePrefix
	if unsafe.Offsetof(key.Bits) != 40 || unsafe.Offsetof(key.Destination) != 12 || unsafe.Sizeof(key.Destination) != 28 {
		t.Fatal("IP Helper layout")
	}
	id := winWatchID.Add(1)
	events := make(chan struct{}, 1)
	winWatchers.Store(id, func() {
		select {
		case events <- struct{}{}:
		default:
		}
	})
	defer winWatchers.Delete(id)
	check := func(label string, want bool) {
		t.Helper()
		got := false
		select {
		case <-events:
			got = true
		default:
		}
		if got != want {
			t.Fatalf("event %s %v", label, got)
		}
	}
	for _, tc := range []struct {
		family uint16
		bits   uint8
		kind   uint32
		want   bool
	}{
		{windows.AF_INET, 0, 0, true}, {windows.AF_INET6, 0, 1, true}, {windows.AF_INET, 1, 2, true},
		{windows.AF_INET, 32, 1, false}, {windows.AF_INET6, 64, 2, false}, {0, 0, 1, false}, {windows.AF_INET, 0, 3, false},
	} {
		key.Destination.Family = tc.family
		key.Bits = tc.bits
		syscall.SyscallN(winRouteCallback(), id, uintptr(unsafe.Pointer(&key)), uintptr(tc.kind))
		runtime.KeepAlive(&key)
		check("forward", tc.want)
	}
	syscall.SyscallN(winRouteCallback(), id, 0, 3)
	check("initial", false)
	var addr windows.MibUnicastIpAddressRow
	ip := (*windows.RawSockaddrInet4)(unsafe.Pointer(&addr.Address))
	ip.Family = windows.AF_INET
	ip.Addr = [4]byte{127, 0, 0, 1}
	syscall.SyscallN(winAddressCallback(), id, uintptr(unsafe.Pointer(&addr)), 1)
	check("loopback", false)
	ip.Addr = [4]byte{192, 0, 2, 2}
	syscall.SyscallN(winAddressCallback(), id, uintptr(unsafe.Pointer(&addr)), 0)
	check("lease", false)
	syscall.SyscallN(winAddressCallback(), id, uintptr(unsafe.Pointer(&addr)), 1)
	check("IPv4", true)
	addr.Address = windows.RawSockaddrInet6{Family: windows.AF_INET6, Addr: [16]byte{0x20, 1, 0xd, 0xb8, 0, 0, 0, 1}}
	syscall.SyscallN(winAddressCallback(), id, uintptr(unsafe.Pointer(&addr)), 2)
	runtime.KeepAlive(&addr)
	check("IPv6", true)
	winWatchers.Delete(id)
	winSignalNetwork(id)
	check("cancelled", false)
}
func TestWinNetworkRegistration(t *testing.T) {
	for _, api := range []struct {
		proc *windows.LazyProc
		fn   uintptr
	}{
		{winNotifyRoute, winRouteCallback()}, {winNotifyAddress, winAddressCallback()},
	} {
		h := winRegisterNotice(api.proc, api.fn, winWatchID.Add(1), true)
		if h == 0 {
			t.Fatal("IP helper registration failed")
		}
		if err := windows.CancelMibChangeNotify2(h); err != nil {
			t.Fatal(err)
		}
	}
	for range 5 {
		started := make(chan struct{})
		changed := sync.OnceFunc(func() { close(started) })
		stop := watchWindowsRoutes(changed)
		if stop == nil {
			t.Fatal("missing notification listener")
		}
		id := winWatchID.Load()
		winSignalNetwork(id)
		select {
		case <-started:
		case <-time.After(time.Second):
			stop()
			t.Fatal("lost notification")
		}
		var group sync.WaitGroup
		for range 16 {
			group.Go(func() {
				for range 200 {
					winSignalNetwork(id)
				}
			})
		}
		group.Go(stop)
		group.Wait()
		stop()
		if _, ok := winWatchers.Load(id); ok {
			t.Fatal("registration survived cancellation")
		}
	}
}

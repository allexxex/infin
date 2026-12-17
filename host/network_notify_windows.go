package main

import (
	"net/netip"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The destination key is the only part of MIB_IPFORWARD_ROW2 used here.
// Its remaining statistics need not be populated on a delete notification.
// Never retain a pointer to the row owned by the Windows IP Helper API.
type winRoutePrefix struct {
	LUID        uint64
	Index       uint32
	Destination windows.RawSockaddrInet6 // SOCKADDR_INET union, 28 bytes
	Bits        uint8
}

var (
	winWatchID       atomic.Uintptr
	winWatchers      sync.Map
	winIPHelper      = windows.NewLazySystemDLL("iphlpapi.dll")
	winNotifyRoute   = winIPHelper.NewProc("NotifyRouteChange2")
	winNotifyAddress = winIPHelper.NewProc("NotifyUnicastIpAddressChange")
	// Go callback trampolines cannot be freed. Allocate just two for the
	// whole process, using an integer cookie rather than retaining Go pointers
	// in Windows or capturing an individual measurement session.
	winRouteCallback   = sync.OnceValue(func() uintptr { return windows.NewCallback(winRouteNotice) })
	winAddressCallback = sync.OnceValue(func() uintptr { return windows.NewCallback(winAddressNotice) })
)

func winRouteNotice(id uintptr, r *winRoutePrefix, kind uint32) uintptr {
	if r != nil && kind <= 2 && r.Bits <= 1 && (r.Destination.Family == windows.AF_INET || r.Destination.Family == windows.AF_INET6) {
		winSignalNetwork(id)
	}
	return 0
}
func winAddressNotice(id uintptr, r *windows.MibUnicastIpAddressRow, kind uint32) uintptr {
	// Ignore lifetime, DAD and metric refreshes on unchanged addresses.
	if r == nil || (kind != 1 && kind != 2) {
		return 0
	}
	var a netip.Addr
	switch r.Address.Family {
	case windows.AF_INET:
		a = netip.AddrFrom4((*windows.RawSockaddrInet4)(unsafe.Pointer(&r.Address)).Addr)
	case windows.AF_INET6:
		a = netip.AddrFrom16(r.Address.Addr).Unmap()
	}
	if a.IsGlobalUnicast() {
		winSignalNetwork(id)
	}
	return 0
}
func winSignalNetwork(id uintptr) {
	// networkSource.signal publishes an atomic generation before returning
	// from the callback. It never waits for a subscriber or cancellation.
	if notify, ok := winWatchers.Load(id); ok {
		notify.(func())()
	}
}
func init() { subscribeNetworkChanges = watchWindowsRoutes }

func winRegisterNotice(proc *windows.LazyProc, callback, id uintptr, initial bool) windows.Handle {
	if proc.Find() != nil {
		return 0
	}
	var handle windows.Handle
	var flag uintptr
	if initial {
		flag = 1
	}
	status, _, _ := proc.Call(windows.AF_UNSPEC, callback, id, flag, uintptr(unsafe.Pointer(&handle)))
	if status != 0 {
		return 0
	}
	return handle
}

func watchWindowsRoutes(changed func()) func() {
	id := winWatchID.Add(1)
	winWatchers.Store(id, changed)
	route := winRegisterNotice(winNotifyRoute, winRouteCallback(), id, false)
	address := winRegisterNotice(winNotifyAddress, winAddressCallback(), id, false)
	if route == 0 && address == 0 {
		winWatchers.Delete(id)
		return nil
	}
	return sync.OnceFunc(func() {
		winWatchers.Delete(id)
		// Always run cancellation outside the OS callback. No callback waits
		// on the shared subscriptions or on the policy/measurement mutexes.
		if route != 0 {
			_ = windows.CancelMibChangeNotify2(route)
		}
		if address != 0 {
			_ = windows.CancelMibChangeNotify2(address)
		}
	})
}

package main

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Query OS routing decisions, without sending packets or changing the route.
func init() {
	routeIdentity = func() []string {
		var routes []string
		for family, target := range []windows.Sockaddr{
			&windows.SockaddrInet4{Addr: [4]byte{192, 0, 2, 1}},
			&windows.SockaddrInet4{Addr: [4]byte{1, 1, 1, 1}},
			&windows.SockaddrInet6{Addr: [16]byte{0x20, 1, 0x0d, 0xb8}},
		} {
			var id uint32
			if windows.GetBestInterfaceEx(target, &id) == nil {
				routes = append(routes, fmt.Sprintf("best%d=%d", family, id))
			}
		}
		size := uint32(16384)
		for size > 0 && size <= 4<<20 {
			data := make([]byte, size)
			first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&data[0]))
			err := windows.GetAdaptersAddresses(syscall.AF_UNSPEC, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_DNS_SERVER|windows.GAA_FLAG_INCLUDE_GATEWAYS, 0, first, &size)
			if err == windows.ERROR_BUFFER_OVERFLOW && size > uint32(len(data)) {
				continue
			}
			if err != nil {
				break
			}
			for a := first; a != nil; a = a.Next {
				if a.OperStatus != windows.IfOperStatusUp {
					continue
				}
				for g := a.FirstGatewayAddress; g != nil; g = g.Next {
					if ip := g.Address.IP(); ip != nil {
						routes = append(routes, fmt.Sprintf("gateway%d=%s", a.IfIndex, ip))
					}
				}
			}
			break
		}
		return routes
	}
}

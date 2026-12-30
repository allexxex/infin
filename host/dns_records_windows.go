//go:build windows && !infin_router

package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"

	"golang.org/x/sys/windows"
)

// GetAddrInfoW(AF_INET6) can report WSANO_DATA on an IPv4-only network
// even when Windows DNS returned the expected AAAA record. Ask the default
// Windows DNS client for the record itself. Never select a particular adapter
// or server here, since doing so could conceal a system DNS bypass.
func lookupLeakRecords(ctx context.Context, family, name string) ([]netip.Addr, error) {
	var qtype uint16
	switch family {
	case "ip4":
		qtype = windows.DNS_TYPE_A
	case "ip6":
		qtype = windows.DNS_TYPE_AAAA
	default:
		return nil, errors.New("unsupported DNS record family")
	}
	return runDNSRecordQuery(ctx, func() ([]netip.Addr, error) {
		var head *windows.DNSRecord
		err := windows.DnsQuery(name, qtype, 0, nil, &head, nil)
		if head != nil {
			defer windows.DnsRecordListFree(head, 1) // DnsFreeRecordList
		}
		switch err {
		case nil:
			return leakRecordAddresses(name, qtype, head), nil
		case windows.DNS_INFO_NO_RECORDS:
			return nil, nil // No data for this type. Do not claim a result.
		case windows.DNS_ERROR_RCODE_NAME_ERROR:
			return nil, &net.DNSError{Err: err.Error(), Name: name, IsNotFound: true}
		default:
			return nil, err
		}
	})
}

func leakRecordAddresses(name string, qtype uint16, head *windows.DNSRecord) []netip.Addr {
	size := uint16(4)
	if qtype == windows.DNS_TYPE_AAAA {
		size = 16
	}
	name = strings.TrimSuffix(name, ".")
	var addrs []netip.Addr
	for r := head; r != nil; r = r.Next {
		if r.Dw&3 != windows.DnsSectionAnswer || r.Type != qtype || r.Length != size || r.Name == nil {
			continue
		}
		if !strings.EqualFold(strings.TrimSuffix(windows.UTF16PtrToString(r.Name), "."), name) {
			continue
		}
		ip, _ := netip.AddrFromSlice(r.Data[:size])
		addrs = append(addrs, ip)
	}
	return addrs
}

// DnsQuery_W is synchronous. Keep the diagnostic deadline even if the DNS
// client stalls, and bound the number of calls that can outlive that deadline.
var dnsRecordSlots = make(chan struct{}, 8)

func runDNSRecordQuery(ctx context.Context, query func() ([]netip.Addr, error)) ([]netip.Addr, error) {
	select {
	case dnsRecordSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		<-dnsRecordSlots
		return nil, err
	}
	type answer struct {
		ips []netip.Addr
		err error
	}
	done := make(chan answer, 1)
	go func() {
		defer func() { <-dnsRecordSlots }()
		ips, err := query()
		done <- answer{ips, err}
	}()
	select {
	case r := <-done:
		return r.ips, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

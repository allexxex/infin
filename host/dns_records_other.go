//go:build !windows && !infin_router

package main

import (
	"context"
	"net"
	"net/netip"
)

func lookupLeakRecords(ctx context.Context, family, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, family, name)
}

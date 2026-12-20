//go:build darwin && !ios

package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os/exec"
	"time"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
	"infin.local/console/internal/mactun"
)

func macSplitRoutes(index int) (mactun.SplitRoutes, error) {
	var found mactun.SplitRoutes
	rib, err := route.FetchRIB(unix.AF_UNSPEC, route.RIBTypeRoute, 0)
	if err != nil {
		return found, err
	}
	rows, err := route.ParseRIB(route.RIBTypeRoute, rib)
	if err != nil {
		return found, err
	}
	for _, row := range rows {
		r, ok := row.(*route.RouteMessage)
		if !ok || r.Index != index || r.Flags&unix.RTF_UP == 0 || r.Flags&unix.RTF_GATEWAY == 0 || r.Flags&(unix.RTF_IFSCOPE|unix.RTF_REJECT|unix.RTF_BLACKHOLE) != 0 || len(r.Addrs) <= unix.RTAX_NETMASK {
			continue
		}
		switch dst := r.Addrs[unix.RTAX_DST].(type) {
		case *route.Inet4Addr:
			mask, ok := r.Addrs[unix.RTAX_NETMASK].(*route.Inet4Addr)
			gw, hasGateway := r.Addrs[unix.RTAX_GATEWAY].(*route.Inet4Addr)
			if !ok || !hasGateway {
				continue
			}
			ones, _ := net.IPMask(mask.IP[:]).Size()
			found.Record(netip.PrefixFrom(netip.AddrFrom4(dst.IP), ones), netip.AddrFrom4(gw.IP))
		case *route.Inet6Addr:
			mask, ok := r.Addrs[unix.RTAX_NETMASK].(*route.Inet6Addr)
			gw, hasGateway := r.Addrs[unix.RTAX_GATEWAY].(*route.Inet6Addr)
			if !ok || !hasGateway {
				continue
			}
			ones, _ := net.IPMask(mask.IP[:]).Size()
			found.Record(netip.PrefixFrom(netip.AddrFrom16(dst.IP), ones), netip.AddrFrom16(gw.IP))
		}
	}
	return found, nil
}
func verifyMacRoutes(ctx context.Context, name string, dual bool) error {
	for i := 0; i < 6; i++ {
		if ctx.Err() != nil {
			return errStartCancelled
		}
		if nic, err := net.InterfaceByName(name); err == nil && nic.Flags&net.FlagUp != 0 {
			routes, err := macSplitRoutes(nic.Index)
			if err == nil && routes.Ready(dual) {
				return nil
			}
			// Some Darwin releases encode shortened masks differently. Ask
			// the local kernel for each actual network. No packets are sent.
			if i == 5 && macRouteLookups(ctx, name, dual) {
				return nil
			}
		}
		if i != 5 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	return errors.New("Mac TUN 分段网关路由不完整，请从菜单栏修复本机 TUN 服务或检查 VPN 冲突，原连接未切换")
}

func macRouteLookups(parent context.Context, name string, dual bool) bool {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	for _, prefix := range mactun.RoutePrefixes(dual) {
		family, gateway := "-net", mactun.IPv4Peer
		if prefix.Addr().Is6() {
			family, gateway = "-inet6", mactun.IPv6Peer
		}
		cmd := exec.CommandContext(ctx, "/sbin/route", "-n", "get", family, prefix.String())
		cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
		out, err := cmd.Output()
		if err != nil || !mactun.RouteUses(string(out), name) || !mactun.HasGateway(string(out), gateway) {
			return false
		}
	}
	return true
}

// A tunnel lookup alone cannot prove the selected physical interface can
// route the core's own sockets. Inspect the same scoped routing decision
// before and after acquiring utun, without opening an internet connection.
func macEgress(ctx context.Context, iface string) bool {
	if !mactun.Ethernet(iface) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/sbin/route", "-n", "get", "-inet", "-ifscope", iface, "192.0.2.1")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	out, err := cmd.Output()
	return err == nil && mactun.PhysicalRoute(string(out), iface)
}

func verifyMacPath(ctx context.Context, c *console, name string, dual bool, iface string, hadRoute bool) error {
	if err := verifyMacRoutes(ctx, name, dual); err != nil {
		return err
	}
	if iface == "" {
		return nil
	}
	if macEgress(ctx, iface) {
		c.event("Mac TUN R7 · 虚拟网卡分段路由和原网卡出口查表均通过")
		return nil
	}
	if ctx.Err() != nil {
		return errStartCancelled
	}
	if hadRoute {
		return errors.New("Mac TUN 接管后原网卡的出口路由丢失，已放弃切换")
	}
	c.event("Mac TUN R7 · 启用前后均未确认原网卡出口，分段路由已核对")
	return nil
}

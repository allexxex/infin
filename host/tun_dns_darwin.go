//go:build darwin && !ios

package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"infin.local/console/internal/mactun"
)

func macResolvers(parent context.Context) string {
	ctx, stop := context.WithTimeout(parent, 750*time.Millisecond)
	defer stop()
	cmd := exec.CommandContext(ctx, "/usr/sbin/scutil", "--dns")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func configureMacRuntime(config map[string]any) string {
	mactun.ConfigureRuntime(config)
	if !mactun.ProbeEnabled(config) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	settings := macResolvers(ctx)
	if !mactun.CaptureDNS(config) {
		mactun.PreserveResolvers(config, mactun.PrimaryResolvers(settings))
	}
	link := macUplink(ctx, settings)
	if bound, physicalDNS := link.Apply(config); bound > 0 || physicalDNS {
		return link.Name
	}
	return ""
}

// Query the original /0, not an arbitrary remote address that might already
// match a split route during a checked restart. Read-only, no probe packets.
func macUplink(ctx context.Context, settings string) mactun.Uplink {
	cmd := exec.CommandContext(ctx, "/sbin/route", "-n", "get", "-inet", "default")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	out, err := cmd.Output()
	if err != nil {
		return mactun.Uplink{}
	}
	name := mactun.DefaultLink(string(out))
	if name == "" {
		return mactun.Uplink{}
	}
	card, err := net.InterfaceByName(name)
	if err != nil || card.Flags&net.FlagUp == 0 || card.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
		return mactun.Uplink{}
	}
	addresses, err := card.Addrs()
	if err != nil {
		return mactun.Uplink{}
	}
	for _, item := range addresses {
		network, e := netip.ParsePrefix(item.String())
		if e != nil {
			continue
		}
		link := mactun.Uplink{Name: name, Source: network.Addr()}
		if link.Valid() {
			link.Resolvers = mactun.LinkResolvers(settings, name)
			return link
		}
	}
	return mactun.Uplink{}
}

func macDNSReadiness(c *console, t *target, activate, probe bool) func(context.Context) error {
	return func(ctx context.Context) error {
		if !probe {
			if activate {
				return errors.New("缺少 TUN 内核 DNS 自检配置，未接管系统解析")
			}
			return nil
		}
		name := t.tunAdapter.Name()
		iface, err := net.InterfaceByName(name)
		if err != nil || !mactun.ValidName(name) {
			return errors.New("Mac 虚拟网卡在 DNS 检查前已断开")
		}
		d := net.Dialer{Timeout: time.Second, Control: func(_, _ string, raw syscall.RawConn) error {
			var bindErr error
			if err := raw.Control(func(fd uintptr) {
				bindErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_BOUND_IF, iface.Index)
			}); err != nil {
				return err
			}
			return bindErr
		}}
		conn, err := d.DialContext(ctx, "udp4", mactun.Gateway+":53")
		if err != nil {
			return errors.New("Mac 无法经本次虚拟网卡连接 TUN DNS，请检查路由冲突")
		}
		defer conn.Close()
		if err := mactun.VerifyDNS(ctx, conn); err != nil {
			return err
		}
		c.event("Mac TUN 已通过虚拟网卡 DNS 问答自检")
		if t.tunDNSLease == nil {
			c.event("系统 DNS 保持原设置。如网页提示找不到 IP，请关闭 TUN 后在网络设置中开启「接管系统 DNS」")
			return nil
		}
		if activate {
			lease, err := net.FileConn(t.tunDNSLease)
			if err != nil {
				return errors.New("无法连接 Mac DNS 服务，请修复本机 TUN 服务")
			}
			defer lease.Close()
			var reply [1]byte
			if lease.SetDeadline(time.Now().Add(2*time.Second)) != nil {
				return errors.New("Mac DNS 服务连接不可用")
			}
			if _, err = lease.Write([]byte{1}); err == nil {
				n, e := lease.Read(reply[:])
				if e != nil || n != 1 || reply[0] != '1' {
					err = errors.New("没有收到系统 DNS 确认")
				}
			}
			if err != nil {
				return errors.New("虚拟网卡自检通过，但本机服务未能启用临时 DNS。请在菜单栏 ∞ → TUN 服务中修复服务")
			}
			activate = false
		}
		for i := 0; i < 10; i++ {
			if ctx.Err() != nil {
				return errStartCancelled
			}
			if mactun.ResolverPublished(macResolvers(ctx)) {
				c.event("macOS 已列出本次 TUN 的临时 DNS")
				return nil
			}
			time.Sleep(160 * time.Millisecond)
		}
		return errors.New("虚拟网卡 DNS 自检通过，但 macOS 未列出临时解析器。已取消切换，请检查其他 VPN 或 DNS 描述文件")
	}
}

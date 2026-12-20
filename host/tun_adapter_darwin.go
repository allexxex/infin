//go:build darwin && !ios

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"infin.local/console/internal/mactun"
)

// Filled by prepare-kit.cjs for each CPU. No executable path, subscription,
// shell command or DNS setting is supplied by the web workspace.
var macAdapterImage []byte

func init() {
	acquireTunAdapter = acquireMacAdapter
	configureDesktopTun = configureMacRuntime
}

func acquireMacAdapter(ctx context.Context, c *console, t *target, config map[string]any) error {
	if os.Geteuid() == 0 {
		return nil
	}
	if !c.enhanced || !c.tunBridge || len(macAdapterImage) == 0 {
		return errors.New("当前内核没有 Mac TUN 授权接口，请在内核管理中选择「本次使用随附增强内核」")
	}
	spec, err := mactun.Desktop(arr(config["inbounds"]))
	if err != nil {
		return err
	}
	dns := mactun.CaptureDNS(config)
	if t.tunEgress != "" {
		c.event("Mac TUN R7 · 已选择原上网接口，源地址由系统选择")
	} else {
		c.event("Mac TUN R7 · 沿用内核或自定义接口选择")
	}
	if id, _ := asMap(config["dns"])["final"].(string); strings.HasPrefix(id, "infin-uplink-") {
		c.event("Mac TUN R7 · 默认解析沿用原网卡 DNS")
	}
	t.tunLog = mactun.NewDiagnostics(c.event)
	t.tunProfile = fmt.Sprint(spec, dns)
	t.tunReady = macDNSReadiness(c, t, dns, mactun.ProbeEnabled(config))
	// Keep the original descriptor available for rollback. A checked restart
	// with the same addresses needs neither a second adapter nor authorization.
	if p := c.current(); p != nil && p.tun {
		if p.tunAdapter == nil || p.tunProfile != t.tunProfile {
			return errors.New("请先关闭 TUN，再更改接管系统 DNS、MTU 或 IPv6 设置并重新开启")
		}
		raw, err := p.tunAdapter.SyscallConn()
		if err != nil {
			return errCoreChanged
		}
		if raw.Control(func(fd uintptr) {
			copyFD, e := unix.FcntlInt(fd, unix.F_DUPFD_CLOEXEC, 3)
			if e == nil {
				t.tunAdapter = os.NewFile(uintptr(copyFD), p.tunAdapter.Name())
			}
		}) != nil || t.tunAdapter == nil {
			return errCoreChanged
		}
		if dns {
			if p.tunDNSLease == nil {
				return errCoreChanged
			}
			lease, err := p.tunDNSLease.SyscallConn()
			if err != nil || lease.Control(func(fd uintptr) {
				if peer, e := unix.FcntlInt(fd, unix.F_DUPFD_CLOEXEC, 3); e == nil {
					t.tunDNSLease = os.NewFile(uintptr(peer), "infin-dns")
				}
			}) != nil || t.tunDNSLease == nil {
				return errCoreChanged
			}
			t.tunReady = macDNSReadiness(c, t, false, mactun.ProbeEnabled(config))
		}
		return nil
	}
	hadRoute := macEgress(ctx, t.tunEgress)
	mode := c.macTunMode.Load()
	if localMacServiceInstalled() {
		mode = macTunRegistered
	}
	switch mode {
	case macTunNotInstalled:
		return errors.New("请在菜单栏 ∞ → TUN 服务安装本机服务，或手动选择临时授权")
	case macTunPending:
		return errors.New("Mac TUN 服务尚未获准。请从菜单栏 ∞ → TUN 服务打开系统设置并允许后台运行")
	case macTunRegistered:
		c.event("正在通过 macOS TUN 服务请求网卡")
		t.tunAdapter, err = requestMacService(ctx, spec, t, dns)
		if err == nil {
			err = verifyMacPath(ctx, c, t.tunAdapter.Name(), spec.IPv6, t.tunEgress, hadRoute)
		}
		if err != nil {
			c.event(err.Error())
		} else {
			c.event("Mac TUN 服务已交接网卡，已核对路由，使用 gVisor 转发")
		}
		return err
	case macTunTemporary:
		// Explicitly selected in the native menu for this session.
		if dns {
			return errors.New("接管系统 DNS 需要菜单栏 ∞ → TUN 服务中的本机服务，请先安装或修复服务")
		}
	default:
		return errors.New("尚未确认 Mac TUN 服务状态，请检查菜单栏 ∞ → TUN 服务")
	}
	if !startStage(ctx, "authorizingMacTun") {
		return errStartCancelled
	}
	c.event("正在请求 macOS 授权创建临时 TUN 网卡")
	t.tunAdapter, err = requestMacAdapter(ctx, spec)
	if err == nil {
		err = verifyMacPath(ctx, c, t.tunAdapter.Name(), spec.IPv6, t.tunEgress, hadRoute)
	}
	if err != nil {
		c.event(err.Error())
	} else if !startStage(ctx, "starting") {
		return errStartCancelled
	} else {
		c.event("Mac TUN 临时授权已交接网卡，已核对路由，使用 gVisor 转发")
	}
	return err
}

const macAuthorize = `on run argv
 try
  do shell script (item 1 of argv) with administrator privileges
  return "ok"
 on error number -128
  return "cancel"
 end try
end run`

// Hash the private copy, never execute bytes from a user-writable path as
// administrator. All interpolated arguments are generated digits or hex.
// This is a single operation with no persistent privileged installation.
const macAdapterCommand = `set -eu
umask 077
cd /
work=$(/usr/bin/mktemp -d /private/var/run/infin-utun.XXXXXXXX)
trap '/bin/rm -f "$work/adapter"; /bin/rmdir "$work"' EXIT
/bin/dd if=%s/adapter of="$work/adapter" bs=1048576 count=16 2>/dev/null
sum=$(/usr/bin/env -i PATH=/usr/bin:/bin /usr/bin/shasum -a 256 "$work/adapter")
[ "${sum%%%% *}" = "%x" ] || exit 1
/bin/chmod 500 "$work/adapter"
/usr/bin/env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin "$work/adapter" %s/control %d %d %d %s`

func requestMacAdapter(parent context.Context, spec mactun.Spec) (*os.File, error) {
	const unavailable = "无法准备 Mac TUN 授权，请检查临时目录权限或重新构建应用"
	dir, err := os.MkdirTemp("/private/tmp", "infin-utun-")
	if err != nil {
		return nil, errors.New(unavailable)
	}
	defer os.Remove(dir)
	if !regexp.MustCompile(`^/private/tmp/infin-utun-[0-9]+$`).MatchString(dir) {
		return nil, errors.New(unavailable)
	}
	binary := filepath.Join(dir, "adapter")
	if os.WriteFile(binary, macAdapterImage, 0600) != nil {
		return nil, errors.New(unavailable)
	}
	defer os.Remove(binary)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "control"), Net: "unix"})
	if err != nil {
		return nil, errors.New(unavailable)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(parent, 42*time.Second)
	defer cancel()
	command := fmt.Sprintf(macAdapterCommand, dir, sha256.Sum256(macAdapterImage), dir, os.Getuid(), os.Getpid(), spec.MTU, spec.Family())
	prompt := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", macAuthorize, command)
	prompt.WaitDelay = time.Second
	result := make(chan string, 1)
	go func() {
		output, err := prompt.Output()
		if err != nil {
			result <- "failed"
		} else {
			result <- string(output)
		}
		listener.Close()
	}()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	conn, err := listener.AcceptUnix()
	if err != nil {
		if parent.Err() != nil {
			return nil, errStartCancelled
		}
		if ctx.Err() != nil {
			return nil, errors.New("Mac TUN 授权超时，请重新打开开关并确认系统提示")
		}
		if <-result == "cancel\n" {
			return nil, errors.New("已取消 macOS 授权，原连接保持不变")
		}
		return nil, errors.New("macOS 未完成 TUN 授权，请用管理员账户确认系统提示，或检查本机开发工具")
	}
	defer conn.Close()
	stopIO := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopIO()
	fail := errors.New("Mac TUN 授权通信未完成，已放弃切换")
	if !mactun.Peer(conn, 0, 0) {
		return nil, fail
	}
	if _, err = conn.Write([]byte{1}); err != nil {
		return nil, fail
	}
	return receiveMacAdapter(parent, ctx, conn, result, fail)
}

// Both paths return the same single descriptor. A registered service must
// never fall through to a second, unexpected administrator prompt.
func receiveMacAdapter(parent, ctx context.Context, conn *net.UnixConn, result <-chan string, fail error) (*os.File, error) {
	var buf [32]byte
	rights := make([]byte, unix.CmsgSpace(4))
	n, oob, flags, _, err := conn.ReadMsgUnix(buf[:], rights)
	if err != nil {
		if parent.Err() != nil {
			return nil, errStartCancelled
		}
		return nil, fail
	}
	var descriptors []int
	messages, err := unix.ParseSocketControlMessage(rights[:oob])
	if err != nil {
		return nil, fail
	}
	for _, msg := range messages {
		fds, _ := unix.ParseUnixRights(&msg)
		descriptors = append(descriptors, fds...)
	}
	defer func() {
		for _, fd := range descriptors {
			unix.Close(fd)
		}
	}()
	switch string(buf[:n]) {
	case "denied":
		return nil, errors.New("Mac TUN 服务未识别此版本或当前用户。请在原账户中选择菜单栏 ∞ → TUN 服务 → 修复本机 TUN 服务")
	case "adapter":
		return nil, errors.New("macOS 无法创建 utun 网卡，请检查系统网络权限和其他 VPN")
	case "address":
		return nil, errors.New("Mac TUN 的本机地址配置失败，请检查虚拟网卡地址冲突")
	case "ipv6":
		return nil, errors.New("Mac TUN 的 IPv6 地址设置失败，请先关闭接管 IPv6 再试")
	case "route", "route6":
		return nil, errors.New("Mac TUN 路由添加失败，请检查是否有其他 VPN 正在接管网络。未替换已有路由")
	case "ready":
	default:
		return nil, fail
	}
	if flags&unix.MSG_CTRUNC != 0 || len(descriptors) != 1 {
		return nil, fail
	}
	fd := descriptors[0]
	unix.CloseOnExec(fd)
	name, err := mactun.Interface(fd)
	if err != nil || !mactun.ValidName(name) {
		return nil, fail
	}
	if parent.Err() != nil {
		return nil, errStartCancelled
	}
	if result != nil {
		select {
		case resultText := <-result:
			if resultText != "ok\n" {
				return nil, fail
			}
		case <-ctx.Done():
			return nil, fail
		}
	}
	descriptors = nil
	return os.NewFile(uintptr(fd), name), nil
}

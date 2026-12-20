//go:build darwin && !ios

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"regexp"
	"time"

	"infin.local/console/internal/mactun"
)

const macServiceSocket = "/private/var/run/local.infin.menu.tun.sock"
const localMacSocket = "/private/var/run/local.infin.menu.tun.local.sock"

func localMacServiceInstalled() bool {
	_, err := os.Lstat("/Library/LaunchDaemons/local.infin.menu.tun.local.plist")
	return err == nil
}

func requestMacService(parent context.Context, spec mactun.Spec, t *target, dns bool) (*os.File, error) {
	fail := errors.New("Mac TUN 服务未响应，请从菜单栏 ∞ 检查后台运行权限。更换应用目录后请重新安装服务")
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	socket := macServiceSocket
	if localMacServiceInstalled() {
		socket = localMacSocket
	}
	raw, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		if parent.Err() != nil {
			return nil, errStartCancelled
		}
		return nil, fail
	}
	conn := raw.(*net.UnixConn)
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if conn.SetDeadline(deadline) != nil || !mactun.Peer(conn, 0, 0) {
		return nil, fail
	}
	payload := spec.ServiceRequest(dns)
	if n, err := conn.Write(payload[:]); err != nil || n != len(payload) {
		return nil, fail
	}
	adapter, err := receiveMacAdapter(parent, ctx, conn, nil, fail)
	if err != nil || !dns {
		return adapter, err
	}
	t.tunDNSLease, err = conn.File()
	if err != nil {
		adapter.Close()
		return nil, fail
	}
	return adapter, nil
}

// Build-time probe. Only a private temporary socket is allowed. The probe
// sends no request and cannot address the privileged service.
func init() {
	if len(os.Args) != 3 || os.Args[1] != "--mac-tun-identity-check" {
		return
	}
	if !regexp.MustCompile(`^/private/tmp/infin-probe-[a-zA-Z0-9]{8}/test$`).MatchString(os.Args[2]) {
		os.Exit(1)
	}
	conn, err := net.DialTimeout("unix", os.Args[2], 3*time.Second)
	if err != nil {
		os.Exit(1)
	}
	_ = conn.SetReadDeadline(time.Now().Add(6 * time.Second))
	var answer [2]byte
	_, err = io.ReadFull(conn, answer[:])
	conn.Close()
	if err != nil || string(answer[:]) != "ok" {
		os.Exit(1)
	}
	os.Exit(0)
}

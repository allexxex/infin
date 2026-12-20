//go:build darwin && !ios

package mactun

import (
	"golang.org/x/sys/unix"
	"net"
)

// The launcher expects uid 0, the helper expects the exact requesting
// process. Filesystem permissions on the socket directory are not enough.
func Peer(c *net.UnixConn, uid, pid int) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	err = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		if err != nil || int(cred.Uid) != uid {
			return
		}
		if pid == 0 {
			ok = true
			return
		}
		other, err := unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
		ok = err == nil && other == pid
	})
	return err == nil && ok
}
func Interface(fd int) (string, error) {
	// SYSPROTO_CONTROL, UTUN_OPT_IFNAME
	return unix.GetsockoptString(fd, 2, 2)
}

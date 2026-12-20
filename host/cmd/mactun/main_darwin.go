//go:build darwin && !ios

// Short-lived, single-request helper. No server socket, configuration file,
// plug-in, proxy credentials or arbitrary route input. The kernel removes
// the utun and its interface routes when the last descriptor is closed.
package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
	"infin.local/console/internal/mactun"
)

func main() {
	if os.Geteuid() != 0 || len(os.Args) != 6 {
		os.Exit(1)
	}
	path := os.Args[1]
	if !regexp.MustCompile(`^/private/tmp/infin-utun-[0-9]+/control$`).MatchString(path) {
		os.Exit(1)
	}
	uid, e1 := strconv.Atoi(os.Args[2])
	pid, e2 := strconv.Atoi(os.Args[3])
	spec, e3 := mactun.Parse(os.Args[4], os.Args[5])
	if e1 != nil || e2 != nil || e3 != nil || uid <= 0 || pid <= 1 {
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		os.Exit(1)
	}
	c := raw.(*net.UnixConn)
	defer c.Close()
	if !mactun.Peer(c, uid, pid) {
		return
	}
	deadline, _ := ctx.Deadline()
	_ = c.SetDeadline(deadline)
	var ack [1]byte
	if _, err = io.ReadFull(c, ack[:]); err != nil || ack[0] != 1 {
		return
	}
	fd, err := unix.Socket(unix.AF_SYSTEM, unix.SOCK_DGRAM, 2)
	if err != nil {
		_, _ = c.Write([]byte("adapter"))
		return
	}
	defer unix.Close(fd)
	unix.CloseOnExec(fd)
	var ctl unix.CtlInfo
	copy(ctl.Name[:], "com.apple.net.utun_control")
	// Unit zero asks XNU to atomically choose an available utun index.
	if unix.IoctlCtlInfo(fd, &ctl) != nil || unix.Connect(fd, &unix.SockaddrCtl{ID: ctl.Id, Unit: 0}) != nil {
		_, _ = c.Write([]byte("adapter"))
		return
	}
	name, err := mactun.Interface(fd)
	if err != nil {
		_, _ = c.Write([]byte("adapter"))
		return
	}
	run := func(program string, args ...string) bool {
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Dir = "/"
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
		output, err := cmd.CombinedOutput()
		return err == nil && !bytes.Contains(output, []byte("File exists")) && !bytes.Contains(output, []byte("not in table"))
	}
	status := spec.Configure(name, run)
	if status != "ready" {
		_, _ = c.Write([]byte(status))
		return
	}
	_, _, _ = c.WriteMsgUnix([]byte("ready"), unix.UnixRights(fd), nil)
}

//go:build !windows && !infin_router

package main

import (
	"golang.org/x/sys/unix"
	"os/exec"
)

func limitScript() bool {
	var info unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_DATA, &info) != nil {
		return false
	}
	if info.Cur > 192<<20 {
		info.Cur = 192 << 20
	}
	if unix.Setrlimit(unix.RLIMIT_DATA, &info) != nil {
		return false
	}
	return true
}
func quietLab(*exec.Cmd) {}

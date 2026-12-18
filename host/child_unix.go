//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

func setupChild(cmd *exec.Cmd)                    {}
func (*console) checkTunPermission(*target) error { return nil }
func signalChild(cmd *exec.Cmd)                   { _ = cmd.Process.Signal(syscall.SIGTERM) }

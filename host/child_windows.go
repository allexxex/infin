//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

var ctrlBreak = syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

func setupChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// CTRL_BREAK is addressed to a new process group consisting only of our child.
func signalChild(cmd *exec.Cmd) { _, _, _ = ctrlBreak.Call(1, uintptr(cmd.Process.Pid)) }

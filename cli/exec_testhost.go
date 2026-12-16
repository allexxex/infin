//go:build !linux

package main

import (
	"os"
	"os/exec"
)

// Used only for testing on a non-Linux build host.
func replaceProcess(path string, args []string) error {
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

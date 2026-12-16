package main

import (
	"os"
	"syscall"
)

// The kernel keeps the PID, signal handling, and exit code of the foreground process.
func replaceProcess(path string, args []string) error {
	return syscall.Exec(path, append([]string{path}, args...), os.Environ())
}

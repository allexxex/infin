//go:build !infin_router

package main

import "context"

// Linux Server has a separate release channel from the desktop applications.
const serverVersion = "0.3.23"

type serverUpdater interface {
	command(string) error
	snapshot() result
	close()
}

// Only the Linux service launcher opts in. Restart after runHost releases
// both the workspace lock and all listening sockets.
var startServerUpdater func(context.Context, *server) (serverUpdater, <-chan func() error)
var restartServer func() error

//go:build darwin && !ios && !infin_router

package main

import (
	"context"
	"fmt"
	"os"
	"time"
)

// Called only by the native menu. This process never starts the control
// server, opens a profile or extracts/executes the downloaded application.
func init() {
	if len(os.Args) < 2 || os.Args[1] != "--mac-app-release" {
		return
	}
	if len(os.Args) > 3 {
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	client := appReleaseClient()
	r, e := queryDesktopRelease(ctx, client, appVersion, false, true)
	cancel()
	client.CloseIdleConnections()
	if e != nil {
		os.Exit(1)
	}
	if len(os.Args) == 3 {
		if r == nil || r.Version != os.Args[2] {
			os.Exit(1)
		}
		if e = r.download(context.Background(), r.Name, nil); e != nil {
			os.Exit(1)
		}
	}
	if r != nil {
		fmt.Println(r.Version)
	}
	os.Exit(0)
}

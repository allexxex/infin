//go:build darwin && !ios && !infin_router

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Called only by the native menu. This process never starts the control
// server, opens a profile or executes the downloaded application.
func init() {
	if len(os.Args) < 2 || os.Args[1] != "--mac-app-release" {
		return
	}
	if len(os.Args) > 3 {
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	client := appReleaseClient()
	r, e := queryPlatform(ctx, client, appVersion, "macos", "")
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
		const app = "infin.app"
		if unpackApp(r.Name, app, app, true) != nil {
			os.Exit(1)
		}
		for k, want := range map[string]string{"CFBundleShortVersionString": r.Version, "CFBundleIdentifier": "local.infin.menu", "CFBundleExecutable": "infin"} {
			value, e := exec.Command("/usr/bin/plutil", "-extract", k, "raw", "-o", "-", app+"/Contents/Info.plist").Output()
			if e != nil || strings.TrimSpace(string(value)) != want {
				os.Exit(1)
			}
		}
		if exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", app).Run() != nil {
			os.Exit(1)
		}
		os.Remove(r.Name)
	}
	if r != nil {
		fmt.Println(r.Version)
	}
	os.Exit(0)
}

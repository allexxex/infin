// Run in host/ after rebuilding ../infin.html.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

func build(target string) error {
	platform, arch, _ := strings.Cut(target, "-")
	if arch == "armv7" {
		arch = "arm"
	}
	name := "infin-console"
	if platform == "windows" {
		name += ".exe"
	}
	out := filepath.Join("../bin", "host-"+target)
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	bin := filepath.Join(out, name)
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags=-s -w", "-p", "4", "-o", bin, ".")
	cmd.Env = append(os.Environ(), "GOOS="+platform, "GOARCH="+arch, "GOARM=7", "GOAMD64=v1", "CGO_ENABLED=0")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	if err := os.Chmod(bin, 0755); err != nil {
		return err
	}
	fmt.Println(bin)
	return nil
}
func main() {
	page, err := os.ReadFile("../infin.html")
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile("infin.html", page, 0644); err != nil {
		panic(err)
	}
	targets := []string{"windows-amd64", "linux-amd64", "linux-arm64", "linux-armv7", "darwin-amd64", "darwin-arm64"}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	failed := make(chan error, len(targets))
	for _, t := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(target string) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := build(target); err != nil {
				failed <- fmt.Errorf("%s: %w", target, err)
			}
		}(t)
	}
	wg.Wait()
	close(failed)
	if len(failed) != 0 {
		for err := range failed {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

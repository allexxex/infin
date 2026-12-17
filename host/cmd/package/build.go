package main

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
)

var linuxArchs = []string{"amd64", "arm64", "armv7"}

func runTool(cmd *exec.Cmd) error {
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func buildLinuxCores(source, out string, offline bool) error {
	src, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	// Use the same upstream revision as prepare-kit.cjs. The overlay checks
	// the exact source hunks it needs and writes outside the input tree.
	for file, want := range map[string]string{
		"go.mod": "a8183e1cd4bdb3e141750f1c0ea51984301e53b2c260310a5ffe1c74a20c16f9",
		"go.sum": "71c6c586c6de5bafcaf025b1b4e3d2088b379a8828355ff03f7501b6645b28f0",
	} {
		raw, err := asset(src, file)
		if err != nil {
			return err
		}
		raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != want {
			return fmt.Errorf("expected sing-box 1.14.9 %s", file)
		}
	}
	overlay := filepath.Join(out, "overlay")
	if err := runTool(exec.Command("node", "../core-extensions/prepare.cjs", src, overlay)); err != nil {
		return err
	}
	const tags = "with_infin,with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_tailscale,with_ccm,with_ocm,with_purego,badlinkname,tfogo_checklinkname0"
	const flags = "-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=1.14.9 -checklinkname=0"
	for _, arch := range linuxArchs {
		cpu := arch
		if cpu == "armv7" {
			cpu = "arm"
		}
		fmt.Println("Building Linux", arch, "enhanced core")
		path := filepath.Join(out, arch, "sing-box")
		cmd := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-overlay", filepath.Join(overlay, "overlay.json"),
			"-tags", tags, "-ldflags", flags, "-o", path, "./cmd/sing-box")
		cmd.Dir = src
		cmd.Env = append(cmd.Environ(), "GOOS=linux", "GOARCH="+cpu, "GOARM=7", "GOAMD64=v1", "GOARM64=v8.0",
			"CGO_ENABLED=0", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=", "GOMAXPROCS=2", "GOMEMLIMIT=460MiB")
		if offline {
			cmd.Env = append(cmd.Env, "GOPROXY=off")
		}
		if err := runTool(cmd); err != nil {
			return fmt.Errorf("%s: %w", arch, err)
		}
	}
	return nil
}

func (o desktopOptions) macDesktop(scratch, dest string) (string, error) {
	raw, err := os.ReadFile("versions.go")
	if err != nil {
		return "", err
	}
	match := regexp.MustCompile("(?m)^const appVersion = \"([0-9]+\\.[0-9]+\\.[0-9]+)\"\\r?$").FindSubmatch(raw)
	if match == nil {
		return "", errors.New("missing application version in host/versions.go")
	}
	version := string(match[1])
	name := "infin-" + version + "-macos-local"
	const script = "../platforms/desktop/macos/prepare-kit.cjs"
	kit := o.macKit
	if kit == "" {
		stage := filepath.Join(scratch, "macos")
		args := []string{script, "--source", o.source, "--version", version, "--output", stage, "--no-archive"}
		if o.offline {
			args = append(args, "--offline")
		}
		if err := runTool(exec.Command("node", args...)); err != nil {
			return "", err
		}
		kit = filepath.Join(stage, name)
	}
	if filepath.Base(kit) != name {
		return "", fmt.Errorf("expected extracted %s directory", name)
	}
	// Check Go module identities in addition to prepare-kit's independent
	// checks of CPU, OS, loader, allowlist, checksums and packaged resources.
	for folder, arch := range map[string]string{"x86_64": "amd64", "arm64": "arm64"} {
		for bin, program := range map[string]string{"sing-box": corePath, "infin-console": consolePath} {
			file := filepath.Join(kit, "payload", folder, bin)
			info, err := buildinfo.ReadFile(file)
			if err != nil {
				return "", err
			}
			if err := checkPayload(info, "darwin", arch, program); err != nil {
				return "", fmt.Errorf("%s: %w", file, err)
			}
		}
	}
	archive := name + ".tar.gz"
	if err := runTool(exec.Command("node", script, "--verify", kit, "--archive", filepath.Join(dest, archive))); err != nil {
		return "", err
	}
	return archive, nil
}

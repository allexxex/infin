package main

import (
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type desktopOptions struct {
	platform, out, bin, windows, source, linuxCores, macKit string
	offline                                                 bool
}

func (o desktopOptions) want(platform string) bool {
	return o.platform == "all" || o.platform == platform
}

func desktop(args []string) error {
	var o desktopOptions
	fs := flag.NewFlagSet("desktop", flag.ContinueOnError)
	fs.StringVar(&o.platform, "platform", "all", "all, windows, linux or macos")
	fs.StringVar(&o.out, "out", "../packages/desktop", "new directory for desktop archives and SHA256SUMS.txt")
	fs.StringVar(&o.bin, "bin", "../bin", "root of host-* and native-windows-amd64 build directories")
	fs.StringVar(&o.windows, "windows-dir", "", "Windows build directory (default <bin>/native-windows-amd64)")
	fs.StringVar(&o.source, "source", os.Getenv("INFIN_SING_BOX_SOURCE"), "trusted, unpacked sing-box 1.14.9 source for Linux and macOS")
	fs.StringVar(&o.linuxCores, "linux-cores", "", "reuse tested <dir>/{amd64,arm64,armv7}/sing-box instead of building Linux cores")
	fs.StringVar(&o.macKit, "macos-kit", "", "reuse the verified infin-<version>-macos-local directory from prepare-kit.cjs")
	fs.BoolVar(&o.offline, "offline", false, "use cached Go modules only when building desktop dependencies")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || !slices.Contains([]string{"windows", "linux", "macos", "all"}, o.platform) || o.bin == "" || o.out == "" {
		return errors.New("usage: go run ./cmd/package desktop --help")
	}
	if o.windows == "" {
		o.windows = filepath.Join(o.bin, "native-windows-amd64")
	}
	if o.source == "" && (o.want("linux") && o.linuxCores == "" || o.want("macos") && o.macKit == "") {
		return errors.New("need --source <sing-box-1.14.9> or tested inputs for the selected platforms (see desktop --help)")
	}
	return o.stage()
}

// Work in a fresh sibling directory. A failed platform must not leave a
// partially valid manifest, overwrite an earlier release or retain stale apps.
func (o desktopOptions) stage() error {
	out, err := filepath.Abs(o.out)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(out); err == nil {
		return fmt.Errorf("destination already exists: choose a new --out directory (%s)", out)
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(out)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	dest, err := os.MkdirTemp(parent, ".infin-pack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dest)
	scratch, err := os.MkdirTemp("", "infin-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	var archives []string
	if o.want("windows") {
		const name = "infin-windows-x64.zip"
		if err := windowsDesktop(o.windows, filepath.Join(dest, name)); err != nil {
			return fmt.Errorf("Windows: %w", err)
		}
		archives = append(archives, name)
	}
	if o.want("linux") {
		if o.linuxCores == "" {
			o.linuxCores = filepath.Join(scratch, "linux")
			if err := buildLinuxCores(o.source, o.linuxCores, o.offline); err != nil {
				return fmt.Errorf("Linux: %w", err)
			}
		}
		for _, arch := range linuxArchs {
			base := "infin-desktop-linux-" + arch
			if err := linuxDesktop(o.bin, o.linuxCores, arch, base, dest); err != nil {
				return fmt.Errorf("Linux %s: %w", arch, err)
			}
			archives = append(archives, base+".tar.gz")
		}
	}
	if o.want("macos") {
		name, err := o.macDesktop(scratch, dest)
		if err != nil {
			return fmt.Errorf("macOS: %w", err)
		}
		archives = append(archives, name)
	}
	slices.Sort(archives)
	var manifest strings.Builder
	for _, name := range archives {
		f, err := os.Open(filepath.Join(dest, name))
		if err != nil {
			return err
		}
		sum := sha256.New()
		size, readErr := io.Copy(sum, f)
		if err := errors.Join(readErr, f.Close()); err != nil {
			return err
		}
		if size == 0 {
			return fmt.Errorf("empty archive %s", name)
		}
		fmt.Fprintf(&manifest, "%x  %s\n", sum.Sum(nil), name)
	}
	const sums = "SHA256SUMS.txt"
	if err := os.WriteFile(filepath.Join(dest, sums), []byte(manifest.String()), 0644); err != nil {
		return err
	}
	if err := os.Rename(dest, out); err != nil {
		return err
	}
	for _, name := range append(archives, sums) {
		fmt.Println(filepath.Join(out, name))
	}
	return nil
}

func archiveFile(path string, files []entry, write func(io.Writer, []entry) error) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	return errors.Join(write(f, files), f.Close())
}

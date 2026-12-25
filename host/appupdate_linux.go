//go:build linux && !infin_router

package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// Only native launchers can enter this mode. No WebView or HTTP handler
// can supply a URL, start an installer or choose a destination path.
func init() {
	if runtime.GOOS == "linux" && len(os.Args) == 2 && (os.Args[1] == "--check-app-update" || os.Args[1] == "--update-app") {
		r, e := platformUpdate(appVersion, "console")
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		if r == nil {
			fmt.Println("已是最新可用的 Linux 控制台。")
			os.Exit(0)
		}
		if os.Args[1] == "--check-app-update" {
			fmt.Println("可更新到 v" + r.Version)
			os.Exit(0)
		}
		if !replaceConsole(r) {
			fmt.Fprintln(os.Stderr, "更新未完成，请检查安装位置、权限或网络。")
			os.Exit(1)
		}
		fmt.Println("已更新至 v" + r.Version + "，下次启动生效。原程序保留在同目录的 .infin-backup-* 中。")
		os.Exit(0)
	}
	if len(os.Args) < 2 || os.Args[1] != "--app-release" {
		return
	}
	platform := "linux"
	if runtime.GOOS == "android" {
		platform = "android"
	}
	if len(os.Args) > 3 {
		os.Exit(2)
	}
	r, err := platformUpdate(appVersion, platform)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(os.Args) == 3 {
		if r == nil || r.Version != os.Args[2] {
			os.Exit(1)
		}
		name := "package.tar.gz"
		if platform == "android" {
			name = "update.apk"
		}
		if err = r.download(context.Background(), name, nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if platform == "linux" {
			if unpackApp(name, "stage", "infin-desktop-linux-"+releaseArch(), false) != nil {
				os.Exit(1)
			}
			os.Remove(name)
		}
	}
	if r != nil {
		fmt.Println(r.Version)
	}
	os.Exit(0)
}

// Keep the currently executing inode available and never touch its profile.
func replaceConsole(r *appRelease) bool {
	exe, e := os.Executable()
	if e != nil || filepath.Base(exe) != "infin-console" {
		return false
	}
	base := filepath.Dir(exe)
	if _, e = os.Stat(filepath.Join(base, "infin-tray.py")); !os.IsNotExist(e) {
		return false
	}
	dir, e := os.MkdirTemp(base, ".infin-backup-")
	if e != nil {
		return false
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dir)
		}
	}()
	pkg := filepath.Join(dir, "console.tar.gz")
	if r.download(context.Background(), pkg, nil) != nil {
		return false
	}
	in, e := os.Open(pkg)
	if e != nil {
		return false
	}
	defer in.Close()
	gz, e := gzip.NewReader(in)
	if e != nil {
		return false
	}
	defer gz.Close()
	tr := tar.NewReader(io.LimitReader(gz, 160<<20))
	tree := appTree{root: dir, prefix: "upgrade", remaining: 150 << 20}
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil || h.Typeflag != tar.TypeReg || (h.Name != "infin-console" && h.Name != "README.md") {
			return false
		}
		if tree.write("upgrade/"+h.Name, h.FileInfo().Mode(), h.Size, tr) != nil {
			return false
		}
	}
	fresh := filepath.Join(dir, "infin-console")
	if st, e := os.Stat(fresh); e != nil || st.Size() == 0 || st.Mode()&0111 == 0 {
		return false
	}
	if os.Link(exe, filepath.Join(dir, "previous")) != nil || os.Rename(fresh, exe) != nil {
		return false
	}
	ok = true
	os.Remove(pkg)
	return true
}

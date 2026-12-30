// Run from the source root. Emit Linux modes explicitly, including on Windows.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"debug/elf"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func bundle(dest, arch, console, core string) {
	for _, file := range []string{console, core} {
		e, err := elf.Open(file)
		must(err)
		if e.Machine != map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[arch] {
			panic("unexpected Linux architecture")
		}
		for _, p := range e.Progs {
			if p.Type == elf.PT_INTERP {
				panic("requires dynamic loader")
			}
		}
		must(e.Close())
	}
	f, err := os.CreateTemp(filepath.Dir(dest), "infin-*.tmp")
	must(err)
	defer os.Remove(f.Name())
	digest := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(f, digest))
	w := tar.NewWriter(gz)
	add := func(name, file string, mode int64) {
		in, err := os.Open(file)
		must(err)
		defer in.Close()
		info, err := in.Stat()
		must(err)
		must(w.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: info.Size(), Typeflag: tar.TypeReg}))
		_, err = io.Copy(w, in)
		must(err)
	}
	add("infin-console", console, 0755)
	add("sing-box", core, 0755)
	for _, name := range []string{"infin-server", "install-user.sh"} {
		file := "platforms/server/" + name
		b, err := os.ReadFile(file)
		must(err)
		if strings.Contains(string(b), "\r") {
			panic("shell scripts require LF")
		}
		add(name, file, 0755)
	}
	add("README.md", "platforms/server/README.md", 0644)
	add("LICENSE", "LICENSE", 0644)
	files, err := filepath.Glob("third-party/*-LICENSE*.txt")
	must(err)
	for _, name := range append(files, "third-party/GPLv3.txt") {
		add(filepath.ToSlash(name), name, 0644)
	}
	must(w.Close())
	must(gz.Close())
	must(f.Close())
	must(os.Rename(f.Name(), dest))
	fmt.Printf("%x  %s\n", digest.Sum(nil), filepath.Base(dest))
}
func main() {
	out := flag.String("out", "packages", "output directory")
	cores := flag.String("cores", "bin/server-core", "directory of amd64/ and arm64/ cores")
	flag.Parse()
	must(os.MkdirAll(*out, 0755))
	page := exec.Command("node", "build.cjs", "--console-only", "host/infin.html")
	page.Stderr = os.Stderr
	must(page.Run())
	for _, arch := range []string{"amd64", "arm64"} {
		bin, err := filepath.Abs("bin/server-" + arch + "/infin-console")
		must(err)
		build := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid=", "-o", bin, ".")
		build.Dir = "host"
		build.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0", "GOAMD64=v1", "GOARM64=v8.0", "GOWORK=off")
		build.Stderr = os.Stderr
		must(build.Run())
		bundle(filepath.Join(*out, "infin-server-linux-"+arch+".tar.gz"), arch, bin, filepath.Join(*cores, arch, "sing-box"))
	}
}

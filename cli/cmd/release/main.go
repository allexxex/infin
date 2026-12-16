package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	must(os.MkdirAll("../packages", 0755))
	var sums bytes.Buffer
	for _, target := range []struct {
		name, arch string
		machine    elf.Machine
	}{
		{"linux-amd64", "amd64", elf.EM_X86_64}, {"linux-arm64", "arm64", elf.EM_AARCH64}, {"linux-armv7", "arm", elf.EM_ARM}} {
		dir := filepath.Join("../bin", target.name)
		must(os.MkdirAll(dir, 0755))
		exe := filepath.Join(dir, "infin")
		cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags=-s -w", "-o", exe, ".")
		cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+target.arch, "GOARM=7", "GOAMD64=v1", "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		must(cmd.Run())
		f, err := elf.Open(exe)
		must(err)
		if f.Machine != target.machine || f.Type != elf.ET_EXEC {
			panic("ELF mismatch")
		}
		for _, prog := range f.Progs {
			if prog.Type == elf.PT_INTERP || prog.Type == elf.PT_DYNAMIC {
				panic("expected a static executable")
			}
		}
		must(f.Close())
		var buffer bytes.Buffer
		gz := gzip.NewWriter(&buffer)
		tarout := tar.NewWriter(gz)
		for _, info := range []struct {
			path string
			mode int64
		}{{exe, 0755}, {"README.md", 0644}} {
			data, err := os.ReadFile(info.path)
			must(err)
			must(tarout.WriteHeader(&tar.Header{Name: filepath.Base(info.path), Mode: info.mode, Size: int64(len(data)), Typeflag: tar.TypeReg}))
			_, err = tarout.Write(data)
			must(err)
		}
		must(tarout.Close())
		must(gz.Close())
		file := "infin-" + target.name + ".tar.gz"
		must(os.WriteFile(filepath.Join("../packages", file), buffer.Bytes(), 0644))
		in, err := gzip.NewReader(bytes.NewReader(buffer.Bytes()))
		must(err)
		tr := tar.NewReader(in)
		hdr, err := tr.Next()
		must(err)
		if hdr.Name != "infin" || hdr.Mode != 0755 {
			panic("archive mode mismatch")
		}
		v, err := io.ReadAll(tr)
		must(err)
		raw, err := os.ReadFile(exe)
		must(err)
		if !bytes.Equal(v, raw) {
			panic("archive contents mismatch")
		}
		must(in.Close())
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(buffer.Bytes()), file)
		fmt.Println(file, target.machine, "static, mode 755", len(raw))
	}
	must(os.WriteFile("../packages/infin-cli-SHA256SUMS.txt", sums.Bytes(), 0644))
}

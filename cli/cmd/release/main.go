package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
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

// An ELF header alone cannot tell an ARMv7 console from an ARMv6 build,
// or a console from a different static binary placed in its directory.
func checkBinary(data []byte, target string, machine elf.Machine, module string) error {
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer f.Close()
	if f.Machine != machine || f.Type != elf.ET_EXEC {
		return fmt.Errorf("ELF target mismatch for %s", target)
	}
	for _, prog := range f.Progs {
		if prog.Type == elf.PT_INTERP || prog.Type == elf.PT_DYNAMIC {
			return fmt.Errorf("expected static executable for %s", target)
		}
	}
	build, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil {
		return err
	}
	settings := map[string]string{}
	for _, v := range build.Settings {
		settings[v.Key] = v.Value
	}
	arch := settings["GOARCH"]
	if arch == "arm" && strings.HasPrefix(settings["GOARM"], "7") {
		arch = "armv7"
	}
	if build.Path != module || settings["GOOS"]+"-"+arch != target || strings.Contains(settings["-tags"], "infin_router") {
		return fmt.Errorf("expected %s for %s, got %s for %s-%s", module, target, build.Path, settings["GOOS"], arch)
	}
	return nil
}

type entry struct {
	name string
	mode int64
	data []byte
}

func archive(files []entry) []byte {
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tarout := tar.NewWriter(gz)
	for _, file := range files {
		must(tarout.WriteHeader(&tar.Header{Name: file.name, Mode: file.mode, Size: int64(len(file.data)), Typeflag: tar.TypeReg}))
		_, err := tarout.Write(file.data)
		must(err)
	}
	must(tarout.Close())
	must(gz.Close())
	in, err := gzip.NewReader(bytes.NewReader(buffer.Bytes()))
	must(err)
	tr := tar.NewReader(in)
	for _, file := range files {
		header, err := tr.Next()
		must(err)
		if header.Name != file.name || header.Mode != file.mode || header.Typeflag != tar.TypeReg {
			panic("archive mode or name mismatch")
		}
		data, err := io.ReadAll(tr)
		must(err)
		if !bytes.Equal(file.data, data) {
			panic("archive contents mismatch")
		}
	}
	if _, err := tr.Next(); err != io.EOF {
		panic("unexpected archive data")
	}
	_, err = io.Copy(io.Discard, in)
	must(err)
	must(in.Close())
	return buffer.Bytes()
}

func packageFiles(cli, console, readme []byte) []entry {
	return []entry{{"infin", 0755, cli}, {"infin-console", 0755, console}, {"README.md", 0644, readme}}
}

func main() {
	must(os.MkdirAll("../packages", 0755))
	guide, err := os.ReadFile("README.md")
	must(err)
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
		raw, err := os.ReadFile(exe)
		must(err)
		must(checkBinary(raw, target.name, target.machine, "infin.local/cli"))
		console, err := os.ReadFile(filepath.Join("../bin", "host-"+target.name, "infin-console"))
		if err != nil {
			panic(fmt.Errorf("build the console first (cd ../host && go run ./cmd/build): %w", err))
		}
		must(checkBinary(console, target.name, target.machine, "infin.local/console"))
		data := archive(packageFiles(raw, console, guide))
		file := "infin-" + target.name + ".tar.gz"
		must(os.WriteFile(filepath.Join("../packages", file), data, 0644))
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), file)
		fmt.Println(file, target.machine, "infin + infin-console, static, mode 755", len(data))
	}
	must(os.WriteFile("../packages/infin-cli-SHA256SUMS.txt", sums.Bytes(), 0644))
}

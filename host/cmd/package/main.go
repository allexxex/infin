// Build from host/ after go run ./cmd/build. Console-only archives omit cores.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/buildinfo"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const destination = "../packages/console"

var targets = []string{"windows-amd64", "linux-amd64", "linux-arm64", "linux-armv7", "darwin-amd64", "darwin-arm64"}

type entry struct {
	name string
	data []byte
	mode os.FileMode
}

// Verify Go binary provenance and target before attaching a platform label.
func checkTarget(executable []byte, target string) error {
	build, err := buildinfo.Read(bytes.NewReader(executable))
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
	if build.Path != "infin.local/console" || settings["GOOS"]+"-"+arch != target {
		return fmt.Errorf("expected infin-console for %s, found %q (%s-%s)", target, build.Path, settings["GOOS"], arch)
	}
	return nil
}

func writeZip(w io.Writer, files []entry) error {
	zw := zip.NewWriter(w)
	for _, file := range files {
		h := &zip.FileHeader{Name: file.name, Method: zip.Deflate, Modified: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}
		h.SetMode(file.mode)
		block, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := block.Write(file.data); err != nil {
			return err
		}
	}
	return zw.Close()
}

func writeTarGz(w io.Writer, files []entry) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, file := range files {
		h := &tar.Header{Name: file.name, Typeflag: tar.TypeReg, Mode: int64(file.mode), Size: int64(len(file.data)), Format: tar.FormatUSTAR}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(file.data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func bundle(target string, guide []byte) (string, []byte, error) {
	binary, extension, pack := "infin-console", ".tar.gz", writeTarGz
	if strings.HasPrefix(target, "windows-") {
		binary += ".exe"
		extension = ".zip"
		pack = writeZip
	}
	exe, err := os.ReadFile(filepath.Join("../bin", "host-"+target, binary))
	if err != nil {
		return "", nil, err
	}
	if err := checkTarget(exe, target); err != nil {
		return "", nil, err
	}
	var buffer bytes.Buffer
	if err := pack(&buffer, []entry{{binary, exe, 0755}, {"README.md", guide, 0644}}); err != nil {
		return "", nil, err
	}
	return "infin-console-" + target + extension, buffer.Bytes(), nil
}

func publish(name string, data []byte) error {
	file, err := os.CreateTemp(destination, ".infin-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Chmod(file.Name(), 0644); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(destination, name))
}

func run() error {
	guide, err := os.ReadFile("README.md")
	if err != nil {
		return err
	}
	var sums bytes.Buffer
	type product struct {
		name string
		data []byte
	}
	var all []product
	for _, target := range targets {
		name, data, err := bundle(target, guide)
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
		all = append(all, product{name, data})
	}
	if err := os.MkdirAll(destination, 0755); err != nil {
		return err
	}
	for _, p := range all {
		if err := publish(p.name, p.data); err != nil {
			return err
		}
		fmt.Println(filepath.Join(destination, p.name))
	}
	if err := publish("SHA256SUMS.txt", sums.Bytes()); err != nil {
		return err
	}
	fmt.Println(filepath.Join(destination, "SHA256SUMS.txt"))
	return nil
}

func execute(args []string) error {
	if len(args) == 0 {
		return run()
	}
	if args[0] == "desktop" {
		return desktop(args[1:])
	}
	return errors.New("usage: go run ./cmd/package [desktop --help]")
}

func main() {
	if err := execute(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

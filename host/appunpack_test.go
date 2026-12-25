//go:build !windows && !infin_router

package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateUnpackGuards(t *testing.T) {
	for _, name := range []string{"other/b", "infin.app/../../escape", "infin.app/foo/../x", "infin.app//etc/test", "infin.app/Contents/link"} {
		root := t.TempDir()
		tree := appTree{root: root, prefix: "infin.app", remaining: 100}
		mode := os.FileMode(0644)
		if filepath.Base(name) == "link" {
			mode |= os.ModeSymlink
		}
		if tree.write(name, mode, 3, bytes.NewReader([]byte("bad"))) == nil {
			t.Fatal(name)
		}
	}
	root := t.TempDir()
	file := filepath.Join(root, "bad.zip")
	f, _ := os.Create(file)
	w := zip.NewWriter(f)
	s, _ := w.Create("infin.app/Contents/bad")
	s.Write([]byte("x"))
	w.Close()
	f.Close()
	stage := filepath.Join(root, "stage")
	if unpackApp(file, stage, "infin.app", true) == nil {
		t.Fatal("incomplete bundle")
	}
	if _, e := os.Stat(stage); !os.IsNotExist(e) {
		t.Fatal("partial app")
	}
}
func TestUpdateReleasedArchives(t *testing.T) {
	dir := os.Getenv("INFIN_UPDATE_FIXTURES")
	if dir == "" {
		t.Skip("provide release fixtures")
	}
	if e := unpackApp(filepath.Join(dir, "mac.zip"), filepath.Join(t.TempDir(), "infin.app"), "infin.app", true); e != nil {
		t.Fatal(e)
	}
	if e := unpackApp(filepath.Join(dir, "linux.tar.gz"), filepath.Join(t.TempDir(), "stage"), "infin-desktop-linux-amd64", false); e != nil {
		t.Fatal(e)
	}
}

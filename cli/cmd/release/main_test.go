package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"io"
	"testing"
)

func TestLinuxBundle(t *testing.T) {
	payload := archive(packageFiles([]byte("native"), []byte("runtime"), []byte("guide")))
	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for _, expected := range []struct {
		name    string
		mode    int64
		content string
	}{
		{"infin", 0755, "native"}, {"infin-console", 0755, "runtime"}, {"README.md", 0644, "guide"},
	} {
		h, err := tr.Next()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(tr)
		if err != nil || h.Name != expected.name || h.Mode != expected.mode || string(raw) != expected.content {
			t.Fatalf("unexpected entry %s (%#o), payload %q", h.Name, h.Mode, raw)
		}
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatal("unexpected archive entry")
	}
	if err := checkBinary([]byte("not an executable"), "linux-amd64", elf.EM_X86_64, "infin.local/console"); err == nil {
		t.Fatal("invalid console accepted")
	}
}

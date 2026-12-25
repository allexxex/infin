//go:build !windows && !infin_router

package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Extract only regular files into a new private directory. Never expand
// links, devices, metadata paths, duplicate entries or a second bundle.
type appTree struct {
	root, prefix string
	remaining    int64
	entries      int
}

func (t *appTree) write(name string, mode os.FileMode, size int64, in io.Reader) error {
	t.entries++
	if t.entries > 4096 || !strings.HasPrefix(name, t.prefix+"/") || strings.ContainsAny(name, "\\:\x00") {
		return errAppRelease
	}
	part := strings.TrimPrefix(name, t.prefix+"/")
	if mode.IsDir() {
		part = strings.TrimSuffix(part, "/")
		if part == "" {
			return nil
		}
	}
	if !filepath.IsLocal(part) || filepath.Clean(part) != part || size < 0 || size > t.remaining {
		return errAppRelease
	}
	dest := filepath.Join(t.root, part)
	if mode.IsDir() {
		return os.MkdirAll(dest, 0755)
	}
	if !mode.IsRegular() {
		return errAppRelease
	}
	t.remaining -= size
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	perm := os.FileMode(0644)
	if mode&0111 != 0 {
		perm = 0755
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, size+1))
	closed := out.Close()
	if err != nil || closed != nil || n != size {
		return errAppDigest
	}
	return nil
}

func unpackApp(archive, stage, prefix string, mac bool) error {
	if err := os.Mkdir(stage, 0700); err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(stage)
		}
	}()
	t := appTree{root: stage, prefix: prefix, remaining: 512 << 20}
	if mac {
		z, e := zip.OpenReader(archive)
		if e != nil {
			return e
		}
		defer z.Close()
		for _, f := range z.File {
			s, e := f.Open()
			if e != nil {
				return e
			}
			e = t.write(f.Name, f.Mode(), int64(f.UncompressedSize64), s)
			s.Close()
			if e != nil {
				return e
			}
		}
	} else {
		f, e := os.Open(archive)
		if e != nil {
			return e
		}
		defer f.Close()
		gz, e := gzip.NewReader(f)
		if e != nil {
			return e
		}
		defer gz.Close()
		tr := tar.NewReader(io.LimitReader(gz, 530<<20))
		for {
			h, e := tr.Next()
			if e == io.EOF {
				break
			}
			if e != nil {
				return e
			}
			if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
				return errAppRelease
			}
			if e = t.write(h.Name, h.FileInfo().Mode(), h.Size, tr); e != nil {
				return e
			}
		}
	}
	required := []string{"infin", "infin-console", "sing-box", "infin-tray.py"}
	if mac {
		required = []string{"Contents/MacOS/infin", "Contents/Helpers/infin-console", "Contents/Helpers/infin-tun"}
	}
	for _, name := range required {
		st, e := os.Stat(filepath.Join(stage, name))
		if e != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Mode()&0111 == 0 {
			return errAppRelease
		}
	}
	success = true
	return nil
}

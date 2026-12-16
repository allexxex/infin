package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type managedStub func(*http.Request) (*http.Response, error)

func (f managedStub) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestManagedArchives(t *testing.T) {
	for _, zipped := range []bool{true, false} {
		for _, mode := range []string{"normal", "traversal", "duplicate", "symlink"} {
			f, err := os.CreateTemp(t.TempDir(), "fixture")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			want := "sing-box-1.14.9-linux-amd64/sing-box"
			name := want
			if mode == "traversal" {
				name = "../" + want
			}
			n := 1
			if mode == "duplicate" {
				n = 2
			}
			if zipped {
				w := zip.NewWriter(f)
				for i := 0; i < n; i++ {
					h := &zip.FileHeader{Name: name}
					if mode == "symlink" {
						h.SetMode(os.ModeSymlink | 0777)
					}
					x, e := w.CreateHeader(h)
					if e != nil {
						t.Fatal(e)
					}
					x.Write([]byte("test"))
				}
				w.Close()
			} else {
				g := gzip.NewWriter(f)
				w := tar.NewWriter(g)
				for i := 0; i < n; i++ {
					h := &tar.Header{Name: name, Mode: 0700, Size: 4}
					if mode == "symlink" {
						h.Typeflag = tar.TypeSymlink
						h.Linkname = "elsewhere"
						h.Size = 0
					}
					if err = w.WriteHeader(h); err != nil {
						t.Fatal(err)
					}
					if h.Size > 0 {
						w.Write([]byte("test"))
					}
				}
				w.Close()
				g.Close()
			}
			s, _ := f.Stat()
			var out bytes.Buffer
			err = managedExtract(f, s.Size(), zipped, want, &out)
			if (err == nil) != (mode == "normal") || err == nil && out.String() != "test" {
				t.Fatalf("%v %s: %v", zipped, mode, err)
			}
		}
	}
}

func TestManagedPolicy(t *testing.T) {
	from, _ := http.NewRequest("GET", managedRelease+"1.14.9/test", nil)
	for _, host := range []string{"https://release-assets.githubusercontent.com", "https://github.com", "http://objects.githubusercontent.com", "https://objects.githubusercontent.com.bad.invalid", "https://objects.githubusercontent.com:444", "https://a@objects.githubusercontent.com"} {
		req, _ := http.NewRequest("GET", host, nil)
		if (managedRedirect(req, []*http.Request{from}) == nil) != (host == "https://release-assets.githubusercontent.com") {
			t.Fatal(host)
		}
	}
	for _, v := range []string{"1.15.0", "1.14.9-beta", "1.14.09", "../1.14.9", "1.14.2+build"} {
		if managedPatch(v) >= 0 {
			t.Fatal(v)
		}
	}
	if managedPatch("1.14.10") <= managedPatch("1.14.9") {
		t.Fatal("patch order")
	}
	root := filepath.Join(t.TempDir(), "cores")
	if p, _, e := managedRun(root, false, false, nil); e != nil || p != "" {
		t.Fatal(p, e)
	}
	if _, e := os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("startup wrote data")
	}
}

func TestManagedUpdate(t *testing.T) {
	target, ext, exe, err := managedTarget()
	if err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	stage := func(v string) managedRef {
		dir := filepath.Join(root, v)
		if e := os.Mkdir(dir, 0700); e != nil {
			t.Fatal(e)
		}
		b := []byte("old synthetic")
		if e := os.WriteFile(filepath.Join(dir, exe), b, 0600); e != nil {
			t.Fatal(e)
		}
		return managedRef{v, fmt.Sprintf("%x", sha256.Sum256(b))}
	}
	old := stage("1.14.8")
	if e := managedWrite(root, managedPointer{Current: old}); e != nil {
		t.Fatal(e)
	}
	name := "sing-box-1.14.9-" + target + ext
	data := []byte("unverified package")
	asset := managedAsset{name, managedRelease + "1.14.9/" + name, "sha256:" + strings.Repeat("0", 64), int64(len(data))}
	requests := 0
	client := &http.Client{Transport: managedStub(func(r *http.Request) (*http.Response, error) {
		requests++
		var body []byte
		switch r.URL.String() {
		case managedLatest:
			body, _ = json.Marshal(managedMetadata{Tag: "v1.14.9", Assets: []managedAsset{asset}})
		case managedRelease + "1.14.9/" + name:
			body = data
		default:
			t.Fatal("unexpected URL")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}, nil
	})}
	oldPath := filepath.Join(root, old.Version, exe)
	lock := filepath.Join(root, ".updating")
	if err = os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	if p, _, e := managedRun(root, true, false, client); e == nil || p != oldPath || requests != 0 {
		t.Fatal("active lock", p, e)
	}
	earlier := time.Now().Add(-time.Hour)
	if err = os.Chtimes(lock, earlier, earlier); err != nil {
		t.Fatal(err)
	}
	if p, _, e := managedRun(root, true, false, client); e == nil || p != oldPath || requests != 2 {
		t.Fatal("bad digest", p, e)
	}
	asset.URL = "https://example.invalid/archive"
	if p, _, e := managedRun(root, true, false, client); e == nil || p != oldPath || requests != 3 {
		t.Fatal("unexpected host", p, e)
	}
	asset.URL = managedRelease + "1.14.9/" + name
	if p, _, e := managedRun(root, false, true, nil); e == nil || p != oldPath {
		t.Fatal("unexpected rollback", p, e)
	}
	if p, _, e := managedRun(root, false, false, nil); e != nil || p != oldPath {
		t.Fatal("read only", p, e)
	}
	if archive := os.Getenv("INFIN_TEST_OFFICIAL_ARCHIVE"); archive != "" {
		data, err = os.ReadFile(archive)
		if err != nil {
			t.Fatal(err)
		}
		asset.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(data))
		asset.Size = int64(len(data))
		path, _, e := managedRun(root, true, false, client)
		if e != nil || path != filepath.Join(root, "1.14.9", exe) {
			t.Fatal("install", path, e)
		}
		var pointer managedPointer
		b, _ := os.ReadFile(filepath.Join(root, "current.json"))
		if json.Unmarshal(b, &pointer) != nil || pointer.Previous != old {
			t.Fatal("history")
		}
		newer := stage("1.14.10")
		if e = managedWrite(root, managedPointer{newer, pointer.Current}); e != nil {
			t.Fatal(e)
		}
		before := requests
		if _, _, e = managedRun(root, true, false, client); e != nil || requests != before+1 {
			t.Fatal("downgrade", e)
		}
		if p, _, e := managedRun(root, false, true, nil); e != nil || p != path {
			t.Fatal("rollback", p, e)
		}
		if p, _, e := managedRun(root, false, true, nil); e == nil || p != path {
			t.Fatal("bad binary rollback", p, e)
		}
	}
}

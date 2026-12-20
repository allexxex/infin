//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type appReleaseFixture struct {
	meta          appReleaseMetadata
	manifest, pkg []byte
	seen          []string
}

type appTestStream func([]byte) (int, error)

func (s appTestStream) Read(p []byte) (int, error) { return s(p) }

func TestAppReleaseDownloadTimers(t *testing.T) {
	for _, mode := range []string{"slow", "stalled", "cancel", "limit"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := releaseFixture(false)
				client := f.client(t)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				rel, err := queryAppRelease(ctx, client, "0.3.5", false)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), rel.Name)
				client.Transport = managedStub(func(req *http.Request) (*http.Response, error) {
					remaining := f.pkg
					stream := appTestStream(func(dst []byte) (int, error) {
						if len(remaining) == 0 {
							return 0, io.EOF
						}
						if len(remaining) != len(f.pkg) && (mode == "stalled" || mode == "cancel") {
							<-req.Context().Done()
							return 0, req.Context().Err()
						}
						select {
						case <-req.Context().Done():
							return 0, req.Context().Err()
						case <-time.After(30 * time.Second):
						}
						chunk := 1024
						if mode == "limit" {
							chunk = 1
						}
						n := copy(dst, remaining[:min(chunk, len(remaining))])
						remaining = remaining[n:]
						return n, nil
					})
					return &http.Response{StatusCode: 200, ContentLength: rel.Size, Body: io.NopCloser(stream)}, nil
				})
				start := time.Now()
				if mode == "cancel" {
					time.AfterFunc(31*time.Second, cancel)
				}
				err = rel.downloadWith(ctx, client, path, nil)
				elapsed := time.Since(start)
				switch mode {
				case "slow":
					if err != nil || elapsed <= 8*time.Minute {
						t.Fatalf("slow transfer interrupted at %v: %v", elapsed, err)
					}
					return
				case "stalled":
					if err != errAppStalled || elapsed != 30*time.Second+90*time.Second {
						t.Fatalf("idle timer failed at %v: %v", elapsed, err)
					}
				case "cancel":
					if !errors.Is(err, context.Canceled) || elapsed != 31*time.Second {
						t.Fatalf("cancellation delayed until %v: %v", elapsed, err)
					}
				case "limit":
					if err == nil || elapsed != 4*time.Hour {
						t.Fatalf("absolute limit failed at %v: %v", elapsed, err)
					}
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("partial download retained")
				}
			})
		})
	}
}

func releaseFixture(msi bool) *appReleaseFixture {
	name := appPackageName("0.10.2", msi)
	pkg := bytes.Repeat([]byte("offline package data\n"), 3000)
	manifest := fmt.Appendf(nil, "%x  %s\r\n", sha256.Sum256(pkg), name)
	asset := func(n string, b []byte) appReleaseAsset {
		return appReleaseAsset{managedAsset{
			Name: n, URL: appDownloadURL + "0.10.2/" + n, Size: int64(len(b)),
			Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(b)),
		}, "uploaded", 0}
	}
	return &appReleaseFixture{
		meta:     appReleaseMetadata{Tag: "v0.10.2", Assets: []appReleaseAsset{asset(name, pkg), asset(appSumsName, manifest)}},
		manifest: manifest, pkg: pkg,
	}
}

func (f *appReleaseFixture) client(t *testing.T) *http.Client {
	c := appReleaseClient()
	c.Transport = managedStub(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
			t.Fatal("unexpected request credentials")
		}
		url := r.URL.String()
		f.seen = append(f.seen, url)
		var data []byte
		switch url {
		case appLatestURL:
			data, _ = json.Marshal(f.meta)
		case appDownloadURL + "0.10.2/" + appSumsName:
			data = f.manifest
		case appDownloadURL + "0.10.2/" + appPackageName("0.10.2", false), appDownloadURL + "0.10.2/" + appPackageName("0.10.2", true), appDownloadURL + "0.10.2/infin-0.10.2-macos-universal.zip":
			data = f.pkg
		default:
			t.Fatal("unexpected release URL")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: -1}, nil
	})
	return c
}

func TestCombinedDesktopUpdate(t *testing.T) {
	f := releaseFixture(false)
	if r, e := queryDesktopRelease(t.Context(), f.client(t), "0.3.13", false, true); e != nil || r != nil {
		t.Fatal("Mac offered Windows download")
	}
	win := f.meta.Assets[0]
	msi := releaseFixture(true).meta.Assets[0]
	mac := win
	mac.Name = "infin-0.10.2-macos-universal.zip"
	mac.URL = appDownloadURL + "0.10.2/" + mac.Name
	f.manifest = fmt.Appendf(f.manifest, "%x  %s\n%x  %s\n", sha256.Sum256(f.pkg), msi.Name, sha256.Sum256(f.pkg), mac.Name)
	f.meta.Assets[1].Size = int64(len(f.manifest))
	f.meta.Assets[1].Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(f.manifest))
	f.meta.Assets = append(f.meta.Assets, mac, msi)
	for i, a := range []appReleaseAsset{win, msi, mac} {
		r, err := queryDesktopRelease(t.Context(), f.client(t), "0.3.13", i == 1, i == 2)
		if err != nil || r == nil || r.Name != a.Name {
			t.Fatal(i, err)
		}
		if err = r.downloadWith(t.Context(), f.client(t), filepath.Join(t.TempDir(), r.Name), nil); err != nil {
			t.Fatal(err)
		}
	}
	f.pkg[0] ^= 1
	r, err := queryDesktopRelease(t.Context(), f.client(t), "0.3.13", false, true)
	if err != nil || r == nil || r.downloadWith(t.Context(), f.client(t), filepath.Join(t.TempDir(), r.Name), nil) != errAppDigest {
		t.Fatal("Mac digest mismatch not rejected")
	}
}

func TestAppReleaseVersionAndAssetSelection(t *testing.T) {
	for _, pair := range [][2]string{{"1.0.0", "0.99.99"}, {"0.10.0", "0.9.9"}, {"0.3.10", "0.3.9"}} {
		if !newerAppVersion(pair[0], pair[1]) || newerAppVersion(pair[1], pair[0]) {
			t.Fatal(pair)
		}
	}
	for _, bad := range []string{"v1.0.0", "1.0", "0.4.00", "1.2.3-pre", "10.0.0.1", "99999999.9.9", " 1.2.3", "0.3.5"} {
		if newerAppVersion(bad, "0.3.5") {
			t.Fatal(bad)
		}
	}
	for _, msi := range []bool{false, true} {
		f := releaseFixture(msi)
		client := f.client(t)
		r, err := queryAppRelease(t.Context(), client, "0.9.99", msi)
		if err != nil || r == nil || r.Version != "0.10.2" || r.MSI != msi || r.Name != appPackageName(r.Version, msi) || len(f.seen) != 2 {
			t.Fatalf("unexpected release %+v, %v", r, err)
		}
		path := filepath.Join(t.TempDir(), r.Name)
		var size int64
		if err := r.downloadWith(t.Context(), client, path, func(n int64) {
			if n <= size || n > r.Size {
				t.Fatal(n)
			}
			size = n
		}); err != nil {
			t.Fatal(err)
		}
		if size != r.Size || len(f.seen) != 3 {
			t.Fatal("missing download")
		}
		if err := r.downloadWith(t.Context(), client, path, nil); !errors.Is(err, errAppFile) {
			t.Fatal("overwrote existing file")
		}
		if b, err := os.ReadFile(path); err != nil || !bytes.Equal(f.pkg, b) {
			t.Fatal("file contents changed")
		}
	}
	for _, skip := range []string{"same", "older", "draft", "prerelease", "other platform"} {
		f := releaseFixture(false)
		switch skip {
		case "same":
			f.meta.Tag = "v0.3.5"
		case "older":
			f.meta.Tag = "v0.2.11"
		case "draft":
			f.meta.Draft = true
		case "prerelease":
			f.meta.Prerelease = true
		case "other platform":
			f.meta.Assets[0].Name = "infin-0.10.2-linux-amd64.tar.gz"
		}
		if r, err := queryAppRelease(t.Context(), f.client(t), "0.3.5", false); r != nil || err != nil || len(f.seen) != 1 {
			t.Fatal(skip)
		}
	}
}

func TestAppReleaseRejectsInvalidMetadataAndManifest(t *testing.T) {
	for _, test := range []string{"tag", "asset URL", "manifest URL", "package digest", "size", "duplicate asset", "missing sums", "not uploaded", "bad sums", "mismatch", "duplicate hash"} {
		t.Run(test, func(t *testing.T) {
			f := releaseFixture(false)
			a := f.meta.Assets
			switch test {
			case "tag":
				f.meta.Tag = "0.10.2"
			case "asset URL":
				a[0].URL += "?secret=private"
			case "manifest URL":
				a[1].URL = "https://example.invalid/private"
			case "package digest":
				a[0].Digest = "sha256:bad"
			case "size":
				a[0].Size = appMaxPackage + 1
			case "duplicate asset":
				f.meta.Assets = append(a, a[0])
			case "missing sums":
				f.meta.Assets = a[:1]
			case "not uploaded":
				a[0].State = "starter"
			case "bad sums":
				f.manifest[0] ^= 1
			case "mismatch":
				a[0].Digest = "sha256:" + strings.Repeat("0", 64)
			case "duplicate hash":
				f.manifest = append(f.manifest, f.manifest...)
				a[1].Size = int64(len(f.manifest))
				a[1].Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(f.manifest))
			}
			if r, err := queryAppRelease(t.Context(), f.client(t), "0.3.5", false); err == nil || r != nil || strings.Contains(err.Error(), "private") {
				t.Fatal("accepted invalid release or exposed URL")
			}
		})
	}
}

func TestAppReleasePartialDownloadCleanup(t *testing.T) {
	for _, test := range []string{"cancel", "truncate", "oversize", "corrupt", "redirect", "error"} {
		t.Run(test, func(t *testing.T) {
			f := releaseFixture(false)
			c := f.client(t)
			r, err := queryAppRelease(t.Context(), c, "0.3.5", false)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch test {
			case "truncate":
				f.pkg = f.pkg[:len(f.pkg)-1]
			case "oversize":
				f.pkg = append(f.pkg, 'x')
			case "corrupt":
				f.pkg[1] ^= 1
			case "error":
				c.Transport = managedStub(func(*http.Request) (*http.Response, error) { return nil, errors.New("private") })
			case "redirect":
				c.Transport = managedStub(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != "github.com" {
						t.Fatal("visited unsafe redirect")
					}
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://example.invalid/private"}}, Body: http.NoBody}, nil
				})
			}
			path := filepath.Join(t.TempDir(), r.Name)
			err = r.downloadWith(ctx, c, path, func(n int64) {
				if test == "cancel" {
					cancel()
				}
			})
			if err == nil || strings.Contains(err.Error(), "private") || test == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal("invalid download or cancellation")
			}
			if _, e := os.Stat(path); !os.IsNotExist(e) {
				t.Fatal("left partial file")
			}
		})
	}
}

func TestAppReleaseRetryAndRedirectBoundaries(t *testing.T) {
	c := appReleaseClient()
	calls := 0
	c.Transport = managedStub(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			if r.URL.String() != appAssetsURL+"451" || r.Header.Get("Accept") != "application/octet-stream" {
				t.Fatal("unexpected asset API endpoint")
			}
			return nil, context.DeadlineExceeded
		}
		if calls == 2 {
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{
				"Location": {"https://release-assets.githubusercontent.com/archive?temporary=private"},
			}, Body: http.NoBody}, nil
		}
		if r.URL.Host != "release-assets.githubusercontent.com" || r.Header.Get("Referer") != "" {
			t.Fatal("unexpected CDN request")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("payload")), ContentLength: 7}, nil
	})
	var dst bytes.Buffer
	err := readAppRelease(t.Context(), c, appDownloadURL+"0.10.2/"+appSumsName, 451, 7, &dst)
	if err != nil || dst.String() != "payload" || calls != 3 {
		t.Fatal("failed to fetch after transient timeout")
	}
	calls = 1
	if err = readAppRelease(t.Context(), c, appLatestURL, 0, 512<<10, io.Discard); err == nil || calls != 2 || strings.Contains(err.Error(), "private") {
		t.Fatal("accepted metadata redirect or exposed a signed URL")
	}
	calls = 0
	c.Transport = managedStub(func(r *http.Request) (*http.Response, error) {
		calls++
		return nil, context.DeadlineExceeded
	})
	if err = readAppRelease(t.Context(), c, appLatestURL, 0, 512<<10, io.Discard); err == nil || calls != 2 {
		t.Fatal("retry not bounded")
	}
}

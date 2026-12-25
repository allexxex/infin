//go:build !infin_router

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestPlatformReleaseSelection(t *testing.T) {
	const apk = "infin-android-arm64-v8a-preview.apk"
	item := func(tag, name string) appReleaseMetadata {
		return appReleaseMetadata{Tag: tag, Assets: []appReleaseAsset{{managedAsset: managedAsset{Name: name}}}}
	}
	list := []appReleaseMetadata{item("android-v0.3.17", apk), item("v0.3.16", apk), item("ios-v9.0.0", apk), item("android-v0.3.20", apk), item("android-v0.3.21", apk), item("android-v0.3.30", "unrelated")}
	list[3].Draft = true
	list[4].Prerelease = true
	m, v, err := selectPlatformRelease(list, "0.3.16", "android", "arm64")
	if err != nil || v != "0.3.17" || m != &list[0] {
		t.Fatal("independent Android channel")
	}
	for _, current := range []string{"0.3.17", "0.4.0"} {
		if m, _, e := selectPlatformRelease(list, current, "android", "arm64"); m != nil || e != nil {
			t.Fatal("downgrade")
		}
	}
	list = append(list, item("v0.10.0", apk), item("linux-v0.11.0", "infin-desktop-linux-amd64.tar.gz"))
	if _, v, _ := selectPlatformRelease(list, "0.3.17", "android", "arm64"); v != "0.10.0" {
		t.Fatal("multi-platform")
	}
	if _, v, _ := selectPlatformRelease(list, "0.3.16", "linux", "amd64"); v != "0.11.0" {
		t.Fatal("linux")
	}
	if _, v, _ := selectPlatformRelease(list, "0.3.16", "linux", "armv7"); v != "0.3.16" {
		t.Fatal("wrong ABI")
	}
}
func TestPlatformVerifiedDownload(t *testing.T) {
	const tag = "android-v0.3.18"
	name := platformPackage("android", "arm64", "0.3.18")
	body := []byte("test apk")
	sums := []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(body), name))
	asset := func(n string, b []byte) appReleaseAsset {
		return appReleaseAsset{managedAsset{n, assetRoot + tag + "/" + n, fmt.Sprintf("sha256:%x", sha256.Sum256(b)), int64(len(b))}, "uploaded", 0}
	}
	m := appReleaseMetadata{Tag: tag, Assets: []appReleaseAsset{asset(name, body), asset(appSumsName, sums)}}
	client := appReleaseClient()
	client.Transport = managedStub(func(req *http.Request) (*http.Response, error) {
		var data []byte
		switch req.URL.String() {
		case platformFeedURL:
			data, _ = json.Marshal([]appReleaseMetadata{m})
		case assetRoot + tag + "/" + appSumsName:
			data = sums
		case assetRoot + tag + "/" + name:
			data = body
		default:
			t.Fatalf("unexpected request")
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data))}, nil
	})
	load := func() (*appRelease, error) { return queryPlatform(t.Context(), client, "0.3.17", "android", "arm64") }
	r, e := load()
	if e != nil || r == nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "update.apk")
	if e = r.downloadWith(t.Context(), client, path, nil); e != nil {
		t.Fatal(e)
	}
	body[0] ^= 1
	if e = r.downloadWith(t.Context(), client, path+".bad", nil); e != errAppDigest {
		t.Fatal(e)
	}
	if _, e = os.Stat(path + ".bad"); !os.IsNotExist(e) {
		t.Fatal("partial file")
	}
	sums[0] ^= 1
	if _, e = load(); e != errAppDigest {
		t.Fatal("tampered manifest")
	}
	m.Assets[0].URL = "https://example.invalid/file"
	if _, e = load(); e != errAppRelease {
		t.Fatal("invalid URL")
	}
	r.Name = "../update.apk"
	if r.validPackage() {
		t.Fatal("unexpected file")
	}
}

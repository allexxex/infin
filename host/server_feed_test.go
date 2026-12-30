//go:build !infin_router

package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestServerFeedSelection(t *testing.T) {
	const asset = "infin-server-linux-amd64.tar.gz"
	if platformPackage("server", "armv7", "0.3.23") != "" || platformPackage("server", "arm64", "0.3.23") != "infin-server-linux-arm64.tar.gz" {
		t.Fatal("architecture guard")
	}
	names := []string{"v9.0.0", "linux-v4.0.0", "server-v0.3.23", "server-v0.3.24", "server-v0.3.25", "server-v0.3.26", "server-v0.3.27-test"}
	var feed []appReleaseMetadata
	for _, tag := range names {
		feed = append(feed, appReleaseMetadata{Tag: tag, Assets: []appReleaseAsset{{managedAsset: managedAsset{Name: asset}}}})
	}
	feed[3].Draft = true
	feed[4].Prerelease = true
	feed[5].Assets[0].Name = "infin-server-linux-arm64.tar.gz"
	got, v, e := selectPlatformRelease(feed, "0.3.22", "server", "amd64")
	if e != nil || got != &feed[2] || v != "0.3.23" {
		t.Fatal("wrong release channel")
	}
	if got, _, e = selectPlatformRelease(feed, "0.3.23", "server", "amd64"); got != nil || e != nil {
		t.Fatal("same release or downgrade")
	}
}

// Opt in to a read-only check of published assets. Do not execute the download.
func TestServerPublishedFeed(t *testing.T) {
	version := os.Getenv("INFIN_PUBLIC_SERVER_VERSION")
	if version == "" {
		t.Skip("set INFIN_PUBLIC_SERVER_VERSION for GitHub integration")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	client := appReleaseClient()
	defer client.CloseIdleConnections()
	for _, arch := range []string{"amd64", "arm64"} {
		r, err := queryPlatform(ctx, client, "0.3.21", "server", arch)
		if err != nil || r == nil || r.Version != version {
			t.Fatalf("%s release: %v, expected %s", arch, err, version)
		}
		file := filepath.Join(t.TempDir(), r.Name)
		if err = r.downloadWith(ctx, client, file, nil); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(file)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != r.SHA256 {
			t.Fatal("download")
		}
		t.Logf("verified %s %s %s", r.Version, arch, r.SHA256)
	}
}

//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const platformFeedURL = "https://api.github.com/repos/allexxex/infin/releases?per_page=30"
const assetRoot = "https://github.com/allexxex/infin/releases/download/"

func releaseArch() string {
	switch runtime.GOARCH {
	case "arm":
		return "armv7"
	case "arm64", "amd64":
		return runtime.GOARCH
	}
	return ""
}

// The caller selects a compiled-in target, never a URL or a filename.
func platformPackage(platform, arch, version string) string {
	if !previewVersion.MatchString(version) {
		return ""
	}
	if platform == "macos" {
		return desktopPackageName(version, false, true)
	}
	if arch != "amd64" && arch != "armv7" && arch != "arm64" {
		return ""
	}
	switch platform {
	case "server":
		if arch == "amd64" || arch == "arm64" {
			return "infin-server-linux-" + arch + ".tar.gz"
		}
	case "android":
		abi := map[string]string{"armv7": "armeabi-v7a", "amd64": "x86_64", "arm64": "arm64-v8a"}[arch]
		return "infin-android-" + abi + "-preview.apk"
	case "linux":
		return "infin-desktop-linux-" + arch + ".tar.gz"
	case "console":
		return "infin-console-linux-" + arch + ".tar.gz"
	}
	return ""
}

func matchingTag(tag, platform, v string) bool {
	if platform == "server" {
		return tag == "server-v"+v
	}
	if platform == "console" {
		platform = "linux"
	}
	return tag == "v"+v || tag == platform+"-v"+v
}

func (r *appRelease) validPackage() bool {
	if r.platform == "" {
		return r.tag == "" && r.Name == desktopPackageName(r.Version, r.MSI, r.macOS)
	}
	return r.Name != "" && matchingTag(r.tag, r.platform, r.Version) && r.Name == platformPackage(r.platform, r.arch, r.Version)
}
func (r *appRelease) packageURL() string {
	if r.platform == "" {
		return appDownloadURL + r.Version + "/" + r.Name
	}
	return assetRoot + r.tag + "/" + r.Name
}

// GitHub Latest intentionally tracks desktop releases. Mobile and router
// releases may have separate tags. Prefer the platform tag on equal versions.
func selectPlatformRelease(list []appReleaseMetadata, current, platform, arch string) (*appReleaseMetadata, string, error) {
	if platformPackage(platform, arch, current) == "" {
		return nil, "", errAppRelease
	}
	best := current
	var chosen *appReleaseMetadata
	for i := range list {
		m := &list[i]
		if m.Draft || m.Prerelease {
			continue
		}
		v := strings.TrimPrefix(m.Tag, "v")
		if _, version, ok := strings.Cut(m.Tag, "-v"); ok {
			v = version
		}
		if !matchingTag(m.Tag, platform, v) || !newerAppVersion(v, current) {
			continue
		}
		if !newerAppVersion(v, best) && !(best == v && chosen != nil && chosen.Tag == "v"+v && m.Tag != "v"+v) {
			continue
		}
		name := platformPackage(platform, arch, v)
		for _, a := range m.Assets {
			if a.Name == name {
				chosen = m
				best = v
				break
			}
		}
	}
	return chosen, best, nil
}

func queryPlatform(ctx context.Context, c *http.Client, current, platform, arch string) (*appRelease, error) {
	var data bytes.Buffer
	if err := readAppRelease(ctx, c, platformFeedURL, 0, 4<<20, &data); err != nil {
		return nil, err
	}
	var list []appReleaseMetadata
	if json.Unmarshal(data.Bytes(), &list) != nil || len(list) == 0 {
		return nil, errAppRelease
	}
	m, v, err := selectPlatformRelease(list, current, platform, arch)
	if err != nil || m == nil {
		return nil, err
	}
	name := platformPackage(platform, arch, v)
	p, err := m.asset(v, name, appMaxPackage)
	if err != nil || p == nil {
		return nil, errAppRelease
	}
	sums, err := m.asset(v, appSumsName, 256<<10)
	if err != nil || sums == nil {
		return nil, errAppRelease
	}
	data.Reset()
	if err := readAppRelease(ctx, c, sums.URL, sums.ID, sums.Size, &data); err != nil {
		return nil, err
	}
	digest := strings.TrimPrefix(p.Digest, "sha256:")
	if sums.Digest != fmt.Sprintf("sha256:%x", sha256.Sum256(data.Bytes())) || !appManifestMatches(data.Bytes(), name, digest) {
		return nil, errAppDigest
	}
	return &appRelease{Version: v, Name: name, Size: p.Size, SHA256: digest, assetID: p.ID, tag: m.Tag, platform: platform, arch: arch}, nil
}

func platformUpdate(current, platform string) (*appRelease, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	client := appReleaseClient()
	defer client.CloseIdleConnections()
	return queryPlatform(ctx, client, current, platform, releaseArch())
}

// Only a terminal-attached Linux console checks automatically. Daemons,
// profile validators and embedded desktop/mobile hosts remain offline here.
func checkTerminalUpdate() {
	if runtime.GOOS != "linux" || os.Getenv("INFIN_NO_APP_CHECK") == "1" {
		return
	}
	if st, e := os.Stderr.Stat(); e != nil || st.Mode()&os.ModeCharDevice == 0 {
		return
	}
	root, e := os.UserCacheDir()
	if e != nil {
		return
	}
	stamp := filepath.Join(root, "infin", "console-last-check")
	if st, e := os.Stat(stamp); e == nil && time.Since(st.ModTime()) >= 0 && time.Since(st.ModTime()) < 24*time.Hour {
		return
	}
	r, e := platformUpdate(appVersion, "console")
	if e != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(stamp), 0700) == nil {
		if f, e := os.CreateTemp(filepath.Dir(stamp), ".checked-"); e == nil {
			f.Close()
			defer os.Remove(f.Name())
			os.Rename(f.Name(), stamp)
		}
	}
	if r != nil {
		fmt.Fprintf(os.Stderr, "infin-console v%s 可用，退出后运行 ./infin-console --update-app 安装。\n", r.Version)
	}
}

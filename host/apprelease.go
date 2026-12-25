//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	appLatestURL     = "https://api.github.com/repos/allexxex/infin/releases/latest"
	appAssetsURL     = "https://api.github.com/repos/allexxex/infin/releases/assets/"
	appDownloadURL   = "https://github.com/allexxex/infin/releases/download/v"
	appSumsName      = "SHA256SUMS.txt"
	appMaxPackage    = 256 << 20
	appDownloadLimit = 4 * time.Hour
	appDownloadIdle  = 90 * time.Second
)

var (
	errAppRelease = errors.New("GitHub 发布信息不完整或不符合预期，请稍后重试。")
	errAppDigest  = errors.New("更新包与 GitHub 发布摘要或 SHA-256 清单不符，已取消更新。")
	errAppNetwork = errors.New("无法读取 GitHub 更新，请检查网络或代理设置后重试。")
	errAppFile    = errors.New("无法保存更新包，请检查磁盘空间和目录权限。")
	errAppStalled = errors.New("更新包下载已连续 90 秒没有进展，请检查网络或代理设置后重试。")
)

// Only the host constructs an update descriptor, never the renderer.
// Name is an asset basename, not a filesystem path or display title.
type appRelease struct {
	Version             string
	Name                string
	Size                int64
	SHA256              string
	MSI                 bool
	macOS               bool
	assetID             int64
	tag, platform, arch string
}

func newerAppVersion(candidate, current string) bool {
	if !previewVersion.MatchString(candidate) || !previewVersion.MatchString(current) {
		return false
	}
	a, b := strings.Split(candidate, "."), strings.Split(current, ".")
	for i := range a {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

func appPackageName(version string, msi bool) string {
	stem := "infin-" + version + "-windows-x64"
	if msi {
		return stem + ".msi"
	}
	return stem + "-portable.zip"
}

func desktopPackageName(version string, msi, macOS bool) string {
	if macOS {
		return "infin-" + version + "-macos-universal.zip"
	}
	return appPackageName(version, msi)
}

func appReleaseClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                  appReleaseProxy,
			DialContext:            (&net.Dialer{Timeout: 12 * time.Second}).DialContext,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    12 * time.Second,
			ResponseHeaderTimeout:  12 * time.Second,
			MaxResponseHeaderBytes: 128 << 10,
			DisableCompression:     true,
			ForceAttemptHTTP2:      true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// Never follow metadata redirects or forward a signed URL.
			req.Header.Del("Referer")
			if len(via) > 0 && len(via) <= 3 && strings.HasPrefix(via[0].URL.String(), appAssetsURL) {
				u := req.URL
				if u.Scheme == "https" && u.Host == "release-assets.githubusercontent.com" && u.User == nil && u.Opaque == "" && u.Fragment == "" {
					return nil
				}
			}
			return managedRedirect(req, via)
		},
	}
}

// Network and filesystem errors can contain local paths or signed redirect
// URLs. Only report fixed messages or the HTTP status to the desktop.
func appReleaseFailure(ctx context.Context, err error) error {
	if context.Cause(ctx) == errAppStalled {
		return errAppStalled
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || os.IsTimeout(err) {
		return errors.New("GitHub 更新请求超时，请稍后重试。")
	}
	return errAppNetwork
}

func readAppRelease(ctx context.Context, client *http.Client, url string, assetID, limit int64, out io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errAppRelease
	}
	req.Header.Set("User-Agent", "infin-app-updater")
	metadata := url == appLatestURL || url == platformFeedURL
	req.Header.Set("Accept-Encoding", "identity")
	if metadata {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	// Reuse the API connection used to read release metadata when possible.
	// The only variable in this endpoint is an integer, never an input URL.
	first := req
	if assetID > 0 && !metadata {
		first, err = http.NewRequestWithContext(ctx, http.MethodGet, appAssetsURL+strconv.FormatInt(assetID, 10), nil)
		if err != nil {
			return errAppRelease
		}
		first.Header = req.Header.Clone()
		first.Header.Set("Accept", "application/octet-stream")
	}
	res, err := client.Do(first)
	// A single retry is safe before any response body is written, e.g. when
	// switching networks. Never retry a rejected redirect, TLS certificate,
	// HTTP status or invalid digest, and retain the original deadline.
	var netErr net.Error
	if err != nil && ctx.Err() == nil && (errors.Is(err, io.EOF) || errors.As(err, &netErr) && netErr.Timeout()) {
		res, err = client.Do(req.Clone(ctx))
	}
	if err != nil {
		return appReleaseFailure(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusForbidden && res.Header.Get("X-RateLimit-Remaining") == "0" {
			return errors.New("GitHub 请求次数已达上限，请稍后重试。")
		}
		return fmt.Errorf("GitHub 返回状态码 %d，请稍后重试。", res.StatusCode)
	}
	asset := !metadata
	if res.ContentLength > limit || asset && res.ContentLength >= 0 && res.ContentLength != limit {
		return errAppRelease
	}
	n, err := io.Copy(out, io.LimitReader(res.Body, limit+1))
	if err == errAppFile || err == errAppDigest {
		return err
	}
	if err != nil || ctx.Err() != nil {
		return appReleaseFailure(ctx, err)
	}
	if n > limit || asset && n != limit {
		return errAppDigest
	}
	return nil
}

type appReleaseAsset struct {
	managedAsset
	State string
	ID    int64
}

type appReleaseMetadata struct {
	Tag        string `json:"tag_name"`
	Draft      bool
	Prerelease bool
	Assets     []appReleaseAsset
}

func (meta appReleaseMetadata) asset(version, name string, maxSize int64) (*appReleaseAsset, error) {
	if !previewVersion.MatchString(version) || !(meta.Tag == "v"+version || strings.HasSuffix(meta.Tag, "-v"+version)) {
		return nil, errAppRelease
	}
	var found *appReleaseAsset
	for i := range meta.Assets {
		a := &meta.Assets[i]
		if a.Name != name {
			continue
		}
		if found != nil || a.State != "uploaded" || a.Size <= 0 || a.Size > maxSize ||
			a.URL != assetRoot+meta.Tag+"/"+name || !strings.HasPrefix(a.Digest, "sha256:") ||
			!managedHash.MatchString(strings.TrimPrefix(a.Digest, "sha256:")) {
			return nil, errAppRelease
		}
		found = a
	}
	return found, nil
}

func appManifestMatches(content []byte, name, digest string) bool {
	found := false
	for _, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 || !managedHash.MatchString(fields[0]) {
			return false
		}
		if strings.TrimPrefix(fields[1], "*") == name {
			if found || fields[0] != digest {
				return false
			}
			found = true
		}
	}
	return found
}

func checkAppRelease(ctx context.Context, current string, msi bool) (*appRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	client := appReleaseClient()
	defer client.CloseIdleConnections()
	return queryAppRelease(ctx, client, current, msi)
}

func queryAppRelease(ctx context.Context, client *http.Client, current string, msi bool) (*appRelease, error) {
	return queryDesktopRelease(ctx, client, current, msi, false)
}

func queryDesktopRelease(ctx context.Context, client *http.Client, current string, msi, macOS bool) (*appRelease, error) {
	var data bytes.Buffer
	if err := readAppRelease(ctx, client, appLatestURL, 0, 512<<10, &data); err != nil {
		return nil, err
	}
	var meta appReleaseMetadata
	if json.Unmarshal(data.Bytes(), &meta) != nil || !previewVersion.MatchString(current) {
		return nil, errAppRelease
	}
	if meta.Draft || meta.Prerelease {
		return nil, nil
	}
	v, ok := strings.CutPrefix(meta.Tag, "v")
	if !ok || !previewVersion.MatchString(v) {
		return nil, errAppRelease
	}
	if !newerAppVersion(v, current) {
		return nil, nil
	}
	name := desktopPackageName(v, msi, macOS)
	pkg, err := meta.asset(v, name, appMaxPackage)
	if err != nil || pkg == nil {
		// A newer release for a different platform is not an app update.
		return nil, err
	}
	sums, err := meta.asset(v, appSumsName, 256<<10)
	if err != nil || sums == nil {
		return nil, errAppRelease
	}
	data.Reset()
	if err := readAppRelease(ctx, client, sums.URL, sums.ID, sums.Size, &data); err != nil {
		return nil, err
	}
	digest := strings.TrimPrefix(pkg.Digest, "sha256:")
	if sums.Digest != fmt.Sprintf("sha256:%x", sha256.Sum256(data.Bytes())) || !appManifestMatches(data.Bytes(), name, digest) {
		return nil, errAppDigest
	}
	return &appRelease{Version: v, Name: name, Size: pkg.Size, SHA256: digest, MSI: msi, macOS: macOS, assetID: pkg.ID}, nil
}

type appDownloadWriter struct {
	file     *os.File
	size     int64
	written  int64
	progress func(int64)
}

func (w *appDownloadWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.size-w.written {
		return 0, errAppDigest
	}
	n, err := w.file.Write(p)
	if err != nil {
		return n, errAppFile
	}
	w.written += int64(n)
	if w.progress != nil {
		w.progress(w.written)
	}
	return n, nil
}

func (r *appRelease) download(ctx context.Context, dest string, progress func(int64)) error {
	client := appReleaseClient()
	defer client.CloseIdleConnections()
	return r.downloadWith(ctx, client, dest, progress)
}

func (r *appRelease) downloadWith(ctx context.Context, client *http.Client, dest string, progress func(int64)) error {
	if r == nil || !previewVersion.MatchString(r.Version) || !r.validPackage() ||
		r.Size <= 0 || r.Size > appMaxPackage || !managedHash.MatchString(r.SHA256) {
		return errAppRelease
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errAppFile
	}
	keep := false
	defer func() {
		if !keep {
			f.Close()
			os.Remove(dest)
		}
	}()
	// Let slow links keep transferring while data arrives. Cancel the request
	// itself on a stall so that even a blocked response-body read wakes up.
	ctx, cancel := context.WithTimeout(ctx, appDownloadLimit)
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	idle := time.AfterFunc(appDownloadIdle, func() { stop(errAppStalled) })
	defer idle.Stop()
	binaryHash := sha256.New()
	writer := &appDownloadWriter{file: f, size: r.Size, progress: func(n int64) {
		idle.Reset(appDownloadIdle)
		if progress != nil {
			progress(n)
		}
	}}
	if err := readAppRelease(ctx, client, r.packageURL(), r.assetID, r.Size, io.MultiWriter(writer, binaryHash)); err != nil {
		return err
	}
	if hex.EncodeToString(binaryHash.Sum(nil)) != r.SHA256 {
		return errAppDigest
	}
	if f.Sync() != nil || f.Close() != nil {
		return errAppFile
	}
	if ctx.Err() != nil {
		return appReleaseFailure(ctx, ctx.Err())
	}
	keep = true
	return nil
}

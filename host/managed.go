package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Only the CLI can request a change. The normal startup path is read-only.
const (
	managedLatest     = "https://api.github.com/repos/SagerNet/sing-box/releases/latest"
	managedRelease    = "https://github.com/SagerNet/sing-box/releases/download/v"
	managedMaxArchive = 64 << 20
	managedMaxBinary  = 160 << 20
)

var (
	managedVersion = regexp.MustCompile(`^1\.14\.(0|[1-9][0-9]{0,7})$`)
	managedHash    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	managedTags    = regexp.MustCompile(`(?m)^Tags: ([^\r\n]+)`)
	badPackage     = errors.New("内核压缩包校验失败")
)

type managedAsset struct {
	Name   string
	URL    string `json:"browser_download_url"`
	Digest string
	Size   int64
}
type managedMetadata struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []managedAsset
}
type managedRef struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}
type managedPointer struct {
	Current  managedRef `json:"current"`
	Previous managedRef `json:"previous"`
}

func managedTarget() (string, string, string, error) {
	osName, arch := runtime.GOOS, runtime.GOARCH
	if osName == "linux" && arch == "arm" {
		if b, ok := debug.ReadBuildInfo(); ok {
			for _, v := range b.Settings {
				if v.Key == "GOARM" && strings.Split(v.Value, ",")[0] == "7" {
					arch = "armv7"
				}
			}
		}
	}
	target := osName + "-" + arch
	switch target {
	case "windows-amd64", "windows-arm64":
		return target, ".zip", "sing-box.exe", nil
	case "linux-amd64", "linux-arm64", "linux-armv7", "darwin-amd64", "darwin-arm64":
		return target, ".tar.gz", "sing-box", nil
	}
	return "", "", "", errors.New("当前平台暂无适配的受管内核")
}

func managedRedirect(req *http.Request, via []*http.Request) error {
	u := req.URL
	if len(via) > 0 && len(via) <= 3 && via[0].URL.Host == "github.com" && u.Scheme == "https" && u.User == nil && u.Opaque == "" && u.Fragment == "" {
		switch u.Host {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
			return nil
		}
	}
	return errors.New("已拒绝非官方的下载重定向")
}

func managedFetch(client *http.Client, url string, out io.Writer, limit int64) (int64, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, badPackage
	}
	req.Header.Set("User-Agent", "infin-core-manager")
	req.Header.Set("Accept-Encoding", "identity")
	res, err := client.Do(req)
	if err != nil {
		return 0, errors.New("GitHub 请求失败，请检查网络后重试")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("GitHub 返回状态码 %d", res.StatusCode)
	}
	if res.ContentLength > limit {
		return 0, badPackage
	}
	n, err := io.Copy(out, io.LimitReader(res.Body, limit+1))
	if err != nil || n > limit {
		return 0, badPackage
	}
	return n, nil
}

func managedPatch(v string) int {
	if !managedVersion.MatchString(v) {
		return -1
	}
	n, _ := strconv.Atoi(v[5:])
	return n
}

func managedSelect(meta managedMetadata, target, extension string) (string, managedAsset, error) {
	v := strings.TrimPrefix(meta.Tag, "v")
	if meta.Tag != "v"+v || managedPatch(v) < 0 || meta.Draft || meta.Prerelease {
		return "", managedAsset{}, errors.New("最新正式版不在支持的 1.14.x 范围内")
	}
	name := "sing-box-" + v + "-" + target + extension
	var found managedAsset
	for _, a := range meta.Assets {
		if a.Name != name {
			continue
		}
		if found.Name != "" || a.URL != managedRelease+v+"/"+name || a.Size < 1 || a.Size > managedMaxArchive ||
			!strings.HasPrefix(a.Digest, "sha256:") || !managedHash.MatchString(strings.TrimPrefix(a.Digest, "sha256:")) {
			return "", managedAsset{}, badPackage
		}
		found = a
	}
	if found.Name == "" {
		return "", managedAsset{}, errors.New("未找到官方平台安装包")
	}
	return v, found, nil
}

// Archive names are only compared. They never become filesystem destinations.
func managedExtract(f *os.File, size int64, zipped bool, want string, out io.Writer) error {
	found := false
	take := func(r io.Reader, length int64, regular bool) error {
		if found || !regular || length < 1 || length > managedMaxBinary {
			return badPackage
		}
		n, err := io.Copy(out, io.LimitReader(r, length+1))
		if err != nil || n != length {
			return badPackage
		}
		found = true
		return nil
	}
	if zipped {
		z, err := zip.NewReader(f, size)
		if err != nil {
			return badPackage
		}
		for _, entry := range z.File {
			if entry.Name != want {
				continue
			}
			r, err := entry.Open()
			if err != nil {
				return badPackage
			}
			err = take(r, int64(entry.UncompressedSize64), entry.Mode().IsRegular())
			r.Close()
			if err != nil {
				return err
			}
		}
	} else {
		gz, err := gzip.NewReader(io.NewSectionReader(f, 0, size))
		if err != nil {
			return badPackage
		}
		defer gz.Close()
		expanded := &io.LimitedReader{R: gz, N: managedMaxBinary + (16 << 20)}
		tr := tar.NewReader(expanded)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return badPackage
			}
			if h.Name == want {
				if err = take(tr, h.Size, h.Typeflag == tar.TypeReg && h.FileInfo().Mode().IsRegular()); err != nil {
					return err
				}
			}
		}
		if _, err = io.Copy(io.Discard, expanded); err != nil || expanded.N <= 0 {
			return badPackage
		}
	}
	if !found {
		return badPackage
	}
	return nil
}

func managedProbe(path, version string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.Dir = filepath.Dir(path)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	v, tags := coreVersion.FindSubmatch(out), managedTags.FindSubmatch(out)
	if err == nil && len(v) == 2 && string(v[1]) == version && len(tags) == 2 {
		for _, tag := range strings.Split(string(tags[1]), ",") {
			if strings.TrimSpace(tag) == "with_clash_api" {
				return nil
			}
		}
	}
	return errors.New("内核版本或 Clash API 能力校验失败")
}

func managedFile(root, exe string, ref managedRef) (string, error) {
	if managedPatch(ref.Version) < 0 || !managedHash.MatchString(ref.SHA256) {
		return "", badPackage
	}
	dir := filepath.Join(root, ref.Version)
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return "", badPackage
	}
	path := filepath.Join(dir, exe)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > managedMaxBinary {
		return "", badPackage
	}
	f, err := os.Open(path)
	if err != nil {
		return "", badPackage
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(f, managedMaxBinary+1))
	if err != nil || n != st.Size() || hex.EncodeToString(sum.Sum(nil)) != ref.SHA256 {
		return "", badPackage
	}
	return path, nil
}

func managedInstall(client *http.Client, root, exe, extension, v string, a managedAsset) (managedRef, error) {
	var ref managedRef
	stage, err := os.MkdirTemp(root, ".stage-")
	if err != nil {
		return ref, err
	}
	defer os.RemoveAll(stage)
	archive, err := os.CreateTemp(stage, "download-")
	if err != nil {
		return ref, err
	}
	defer archive.Close()
	h := sha256.New()
	n, err := managedFetch(client, a.URL, io.MultiWriter(h, archive), a.Size)
	if err != nil {
		return ref, err
	}
	if n != a.Size || "sha256:"+hex.EncodeToString(h.Sum(nil)) != a.Digest {
		return ref, badPackage
	}

	path := filepath.Join(stage, exe)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return ref, err
	}
	h.Reset()
	err = managedExtract(archive, n, extension == ".zip", strings.TrimSuffix(a.Name, extension)+"/"+exe, io.MultiWriter(file, h))
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return ref, err
	}
	if closeErr != nil {
		return ref, closeErr
	}
	if err = archive.Close(); err != nil {
		return ref, err
	}
	if err = os.Remove(archive.Name()); err != nil {
		return ref, err
	}
	if err = managedProbe(path, v); err != nil {
		return ref, err
	}
	ref = managedRef{v, hex.EncodeToString(h.Sum(nil))}
	dest := filepath.Join(root, v)
	if _, err = os.Lstat(dest); os.IsNotExist(err) {
		if err = os.Rename(stage, dest); err != nil {
			return ref, err
		}
	}
	// Reuse a prior installation only when its contents match the verified archive.
	_, err = managedFile(root, exe, ref)
	return ref, err
}

func managedWrite(root string, p managedPointer) error {
	f, err := os.CreateTemp(root, ".pointer-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(root, "current.json"))
}

func managedCore(update, rollback bool) (string, string, error) {
	base, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(base) {
		return "", "", errors.New("无法定位用户配置目录")
	}
	return managedRun(filepath.Join(base, "infin", "cores"), update, rollback, &http.Client{Timeout: 90 * time.Second, CheckRedirect: managedRedirect})
}

func managedRun(root string, update, rollback bool, client *http.Client) (path, detail string, err error) {
	defer func() {
		if err != nil {
			if path != "" {
				detail = "受管内核操作失败，继续使用已校验版本"
			} else {
				detail = "受管内核操作失败，未切换版本"
			}
		}
	}()
	if !filepath.IsAbs(root) || update && rollback {
		return "", "", errors.New("无效的内核管理参数")
	}
	target, extension, exe, err := managedTarget()
	if err != nil {
		return "", "", err
	}
	if update {
		if err = os.MkdirAll(root, 0700); err != nil {
			return
		}
	}
	st, e := os.Lstat(root)
	if os.IsNotExist(e) && !update && !rollback {
		return "", "", nil
	}
	if e != nil || !st.IsDir() {
		return "", "", errors.New("受管内核目录不可用")
	}
	var p managedPointer
	pointer := filepath.Join(root, "current.json")
	if st, e = os.Lstat(pointer); e == nil {
		if !st.Mode().IsRegular() || st.Size() > 4096 {
			return "", "", badPackage
		}
		data, e := os.ReadFile(pointer)
		if e != nil || json.Unmarshal(data, &p) != nil {
			return "", "", badPackage
		}
		path, err = managedFile(root, exe, p.Current)
		if err != nil {
			path, _ = managedFile(root, exe, p.Previous)
			return path, "", errors.New("当前受管版本完整性校验失败")
		}
		detail = "使用受管内核 " + p.Current.Version
	} else if !os.IsNotExist(e) {
		return "", "", e
	}
	if !update && !rollback {
		return
	}
	lock := filepath.Join(root, ".updating")
	// Power loss may leave the empty lock directory behind. Each HTTP request
	// is capped at 90 seconds. Never reclaim a fresh lock or follow a symlink.
	if old, e := os.Lstat(lock); e == nil && old.IsDir() && time.Since(old.ModTime()) > 15*time.Minute {
		_ = os.Remove(lock)
	}
	if e = os.Mkdir(lock, 0700); e != nil {
		return path, "", errors.New("内核更新忙，稍后重试")
	}
	defer os.Remove(lock)
	// The pointer may have changed while reading and verifying the old binary.
	now, e := os.Lstat(pointer)
	if (st == nil && !os.IsNotExist(e)) || (st != nil && (e != nil || !os.SameFile(st, now))) {
		return path, "", errors.New("内核版本已变更，请重试")
	}

	next := p.Previous
	if rollback {
		if next.Version == "" {
			return path, "", errors.New("没有可回滚的受管版本")
		}
	} else {
		var b bytes.Buffer
		if _, e = managedFetch(client, managedLatest, &b, 4<<20); e != nil {
			return path, "", e
		}
		var meta managedMetadata
		if json.Unmarshal(b.Bytes(), &meta) != nil {
			return path, "", badPackage
		}
		v, a, e := managedSelect(meta, target, extension)
		if e != nil {
			return path, "", e
		}
		if managedPatch(v) <= managedPatch(p.Current.Version) {
			return path, "已保留受管内核 " + p.Current.Version + "，没有更高的兼容版本", nil
		}
		next, e = managedInstall(client, root, exe, extension, v, a)
		if e != nil {
			return path, "", e
		}
	}
	selected, e := managedFile(root, exe, next)
	if e != nil {
		return path, "", e
	}
	if rollback {
		if e = managedProbe(selected, next.Version); e != nil {
			return path, "", e
		}
	}
	if e = managedWrite(root, managedPointer{next, p.Current}); e != nil {
		return path, "", e
	}
	return selected, "已切换至受管内核 " + next.Version, nil
}

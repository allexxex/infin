//go:build windows && !infin_router

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// Same trusted script as the native desktop's rollback command. A local
// delivery is immutable: in-place replacement would invalidate its receipt.
const previewScriptSHA = "6498cd132a51aec32188ba5375439e53aca3232838786c2abbc8f736bb06ed7b"

func isAppPreview(root string) bool {
	return strings.EqualFold(filepath.Base(root), "infin") &&
		strings.EqualFold(filepath.Base(filepath.Dir(root)), "infin-Windows-"+appVersion)
}

func appDigest(file *os.File) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// Never allow the renderer to choose either the script or the executable.
// Re-check after shutdown and hold both input files open through the handoff.
func withPreviewTools(root, version string, run func(target, shell, script string) error) error {
	if !isAppPreview(root) || !newerAppVersion(version, appVersion) {
		return errAppLayout
	}
	parent := filepath.Dir(filepath.Dir(root))
	target := filepath.Join(parent, "infin-Windows-"+version)
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return errors.New("新版试用目录已存在或不可用，已保留现有文件")
	}
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return errAppLayout
	}
	shell := filepath.Join(base, "PowerShell", "7", "pwsh.exe")
	script := filepath.Join(parent, "infin-本地试用", "Use-InfinPreview.ps1")
	for _, path := range []string{root, parent, filepath.Dir(script), filepath.Dir(shell)} {
		d, err := lockAppPath(path, true)
		if err != nil {
			return errors.New("无法核验试用目录或 PowerShell 7，请检查本机安装")
		}
		defer d.Close()
	}
	ps, err := lockAppPath(shell, false)
	if err != nil {
		return errors.New("本机试用版更新需要系统 Program Files 下的 PowerShell 7")
	}
	defer ps.Close()
	bad := errors.New("本机试用版切换脚本不存在或校验失败")
	f, err := lockAppPath(script, false)
	if err != nil {
		return bad
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() > 65536 {
		return bad
	}
	if digest, err := appDigest(f); err != nil || digest != previewScriptSHA {
		return bad
	}
	if run == nil {
		return nil
	}
	return run(target, shell, script)
}

func checkPreviewUpdate(root, version string) error {
	return withPreviewTools(root, version, nil)
}

// Build a complete sibling delivery before exposing the new version.
// MoveFileEx without REPLACE_EXISTING cannot clobber a concurrent delivery.
func createPreviewDelivery(ctx context.Context, target, archive, version, want string) error {
	if !previewVersion.MatchString(version) || filepath.Base(target) != "infin-Windows-"+version {
		return errAppLayout
	}
	input, err := lockAppPath(archive, false)
	if err != nil {
		return err
	}
	defer input.Close()
	st, err := input.Stat()
	if err != nil || st.Size() <= 0 || st.Size() > appMaxPackage {
		return errAppLayout
	}
	temp, err := os.MkdirTemp(filepath.Dir(target), ".infin-preview-*")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(temp)
		}
	}()
	name := appPackageName(version, false)
	zipPath := filepath.Join(temp, name)
	h := sha256.New()
	if err := writeAppFile(ctx, zipPath, io.TeeReader(input, h), st.Size()); err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", h.Sum(nil))
	if !strings.EqualFold(digest, want) {
		return errors.New("试用版更新包校验失败")
	}
	stage := filepath.Join(temp, "infin")
	if err := os.Mkdir(stage, 0700); err != nil {
		return err
	}
	if err := unpackAppZIP(ctx, zipPath, stage, version); err != nil {
		return err
	}
	var manifest strings.Builder
	fmt.Fprintf(&manifest, "%s  %s\n", digest, name)
	for _, filename := range appZIPFiles {
		f, err := lockAppPath(filepath.Join(stage, filename), false)
		if err != nil {
			return err
		}
		sum, err := appDigest(f)
		f.Close()
		if err != nil {
			return err
		}
		fmt.Fprintf(&manifest, "%s  infin/%s\n", sum, filename)
	}
	if err = writeAppFile(ctx, filepath.Join(temp, "SHA256SUMS.txt"), strings.NewReader(manifest.String()), int64(manifest.Len())); err != nil {
		return err
	}
	from, err := windows.UTF16PtrFromString(temp)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return err
	}
	published = true
	return nil
}

func installPreviewUpdate(ctx context.Context, root, archive, version, sha256Hex string) error {
	return withPreviewTools(root, version, func(target, shell, script string) error {
		if err := createPreviewDelivery(ctx, target, archive, version, sha256Hex); err != nil {
			return err
		}
		release, err := lockAppPath(target, true)
		if err != nil {
			return err
		}
		defer release.Close()
		// Pin the just-published archive and manifest while the local script
		// compares every unpacked file against the independently verified ZIP.
		for _, name := range []string{appPackageName(version, false), "SHA256SUMS.txt"} {
			f, err := lockAppPath(filepath.Join(target, name), false)
			if err != nil {
				return err
			}
			defer f.Close()
			if name != "SHA256SUMS.txt" {
				if digest, err := appDigest(f); err != nil || !strings.EqualFold(digest, sha256Hex) {
					return errAppLayout
				}
			}
		}
		// Once started the script owns the transactional shortcut switch.
		// Do not interrupt it between updating the link and its receipt.
		cmd := exec.Command(shell, "-NoProfile", "-NonInteractive", "-File", script, "-Version", version)
		cmd.Dir = filepath.Dir(filepath.Dir(target))
		cmd.Env = append(os.Environ(), "PSModulePath="+filepath.Join(filepath.Dir(shell), "Modules"))
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		if err := cmd.Run(); err != nil {
			return errors.New("新版已解压，试用版快捷方式切换失败，请检查本机试用目录")
		}
		return nil
	})
}

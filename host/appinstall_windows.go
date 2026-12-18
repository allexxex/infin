//go:build windows && !infin_router

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const updateHelperName = "infin-updater.exe"

var (
	errAppHandoff  = errors.New("更新助手未能就绪，已保留当前版本。请检查磁盘空间和目录权限。")
	errAppBackup   = errors.New("无法备份本机加密配置，已取消更新。")
	updateWorkName = regexp.MustCompile("^pending-[0-9]+$")
)

func appUpdateDir() (string, error) {
	state, err := nativePath()
	if err != nil {
		return "", err
	}
	base := filepath.Join(filepath.Dir(filepath.Dir(state)), "updates")
	if os.MkdirAll(base, 0700) != nil {
		return "", errAppFile
	}
	h, err := lockAppPath(base, true)
	if err != nil {
		return "", err
	}
	h.Close()
	return base, nil
}
func appUsesMSI(root string) bool {
	if !strings.EqualFold(root, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "infin")) {
		return false
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, "Software\\infin\\Installer", registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	defer k.Close()
	id, _, err := k.GetStringValue("Client")
	return err == nil && len(id) == 38 && strings.HasPrefix(id, "{") && strings.HasSuffix(id, "}")
}

func appProcess(pid int) (windows.Handle, string, error) {
	if pid <= 0 {
		return 0, "", errAppHandoff
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return 0, "", errAppHandoff
	}
	var buf [32768]uint16
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		windows.CloseHandle(h)
		return 0, "", errAppHandoff
	}
	return h, windows.UTF16ToString(buf[:n]), nil
}

func desktopAppRoot() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", errAppHandoff
	}
	root := filepath.Dir(filepath.Dir(exe))
	if !strings.EqualFold(exe, filepath.Join(root, "app", "infin-console.exe")) {
		return "", errAppHandoff
	}
	h, path, err := appProcess(os.Getppid())
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	if !strings.EqualFold(path, filepath.Join(root, "infin.exe")) {
		return "", errAppHandoff
	}
	return root, nil
}

// Never traverse a directory from preferences, a network response or a UI
// parameter. Only discard the files created inside our own private work dir.
func removeUpdateWork(work string) {
	if !updateWorkName.MatchString(filepath.Base(work)) {
		return
	}
	guard, err := lockAppPath(work, true)
	if err != nil {
		return
	}
	items, _ := os.ReadDir(work)
	for _, it := range items {
		file := it.Name()
		if it.IsDir() || it.Type()&os.ModeSymlink != 0 {
			continue
		}
		if file == updateHelperName || strings.HasPrefix(file, "infin-") && (strings.HasSuffix(file, "-windows-x64.msi") || strings.HasSuffix(file, "-windows-x64-portable.zip")) {
			_ = os.Remove(filepath.Join(work, file))
		}
	}
	guard.Close()
	_ = os.Remove(work)
}
func cleanupUpdateHelpers(dir string) {
	items, _ := os.ReadDir(dir)
	for _, it := range items {
		if !it.IsDir() || !updateWorkName.MatchString(it.Name()) {
			continue
		}
		if info, err := it.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			removeUpdateWork(filepath.Join(dir, it.Name()))
		}
	}
}

func checkedAppPackage(work string, rel *appRelease) (*os.File, error) {
	if rel == nil || !newerAppVersion(rel.Version, appVersion) || rel.Name != appPackageName(rel.Version, rel.MSI) ||
		rel.Size <= 0 || rel.Size > appMaxPackage || !managedHash.MatchString(rel.SHA256) {
		return nil, errAppDigest
	}
	f, err := lockAppPath(filepath.Join(work, rel.Name), false)
	if err != nil {
		return nil, errAppDigest
	}
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(f, rel.Size+1))
	if err != nil || n != rel.Size || hex.EncodeToString(sum.Sum(nil)) != rel.SHA256 {
		f.Close()
		return nil, errAppDigest
	}
	return f, nil
}

func preflightAppUpdate(ctx context.Context, root, work string, rel *appRelease) error {
	pkg, err := checkedAppPackage(work, rel)
	if err != nil {
		return err
	}
	defer pkg.Close()
	if appUsesMSI(root) != rel.MSI {
		return errAppLayout
	}
	if rel.MSI {
		return checkAppMSI(pkg.Name(), rel.Version)
	}
	if isAppPreview(root) {
		if checkPreviewUpdate(root, rel.Version) != nil {
			return errors.New("请检查本地试用版的切换脚本、目标目录和 PowerShell 7。")
		}
	} else {
		for _, name := range appZIPFiles {
			f, err := lockAppPath(filepath.Join(root, name), false)
			if err != nil {
				return errors.New("当前程序目录不完整或文件被占用，请完整解压免安装包。")
			}
			f.Close()
		}
	}
	base := root
	if isAppPreview(root) {
		base = filepath.Dir(filepath.Dir(root))
	}
	stage, err := os.MkdirTemp(base, ".infin-check-")
	if err != nil {
		return errAppFile
	}
	defer os.RemoveAll(stage)
	if unpackAppZIP(ctx, pkg.Name(), stage, rel.Version) != nil {
		return errors.New("更新包的版本或内容校验失败，请检查可用空间并重新下载。")
	}
	return nil
}

// Keep the original DPAPI bytes in the same account. Never export a decoded
// workspace and never replace state.bin (including on application rollback).
func backupAppState(dir string) error {
	path, err := nativePath()
	if err != nil {
		return errAppBackup
	}
	f, err := lockAppPath(path, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errAppBackup
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 || st.Size() > nativeLimit+(64<<10) {
		return errAppBackup
	}
	temp, err := os.CreateTemp(dir, "state-*.tmp")
	if err != nil {
		return errAppBackup
	}
	defer os.Remove(temp.Name())
	n, err := io.Copy(temp, f)
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err != nil || closeErr != nil || n != st.Size() {
		return errAppBackup
	}
	if commitNative(temp.Name(), filepath.Join(dir, "before-update.bin")) != nil {
		return errAppBackup
	}
	return nil
}

// A private child of the current console inherits the verified release over
// stdin. There are no user-provided install paths, URLs, scripts or commands.
type appHandoff struct {
	DesktopPID int
	Release    appRelease
}

func launchUpdateHelper(ctx context.Context, work string, rel *appRelease, exited func()) error {
	if _, err := desktopAppRoot(); err != nil {
		return errAppHandoff
	}
	exe, err := os.Executable()
	if err != nil {
		return errAppHandoff
	}
	source, err := lockAppPath(exe, false)
	if err != nil {
		return errAppHandoff
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil || info.Size() > 100<<20 {
		return errAppHandoff
	}
	path := filepath.Join(work, updateHelperName)
	if err = writeAppFile(ctx, path, source, info.Size()); err != nil {
		return errAppHandoff
	}
	defer os.Remove(path)
	if _, err = source.Seek(0, io.SeekStart); err != nil {
		return errAppHandoff
	}
	digest := sha256.New()
	if _, err = io.Copy(digest, source); err != nil {
		return errAppHandoff
	}
	held, err := lockAppPath(path, false)
	if err != nil {
		return errAppHandoff
	}
	defer held.Close()
	if actual, e := appDigest(held); e != nil || actual != hex.EncodeToString(digest.Sum(nil)) {
		return errAppHandoff
	}
	cmd := exec.Command(path, "--finish-app-update")
	cmd.Dir = work
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return errAppHandoff
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errAppHandoff
	}
	defer stdout.Close()
	if cmd.Start() != nil {
		return errAppHandoff
	}
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(io.LimitReader(stdout, 32)).ReadString('\n')
		ready <- strings.TrimSpace(line)
	}()
	if json.NewEncoder(stdin).Encode(appHandoff{os.Getppid(), *rel}) == nil {
		select {
		case line := <-ready:
			if line == "ready" && ctx.Err() == nil {
				if _, err = io.WriteString(stdin, "commit\n"); err == nil {
					go func() { _ = cmd.Wait(); exited() }()
					return nil
				}
			}
		case <-ctx.Done():
		case <-time.After(12 * time.Second):
		}
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return errAppHandoff
}

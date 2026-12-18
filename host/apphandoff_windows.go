//go:build windows && !infin_router

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// A helper only accepts the exact running installation, derived from the
// live parent process. In particular stdin cannot nominate a destination.
func finishAppUpdate() error {
	exe, err := os.Executable()
	if err != nil || filepath.Base(exe) != updateHelperName || windows.GetCurrentProcessToken().IsElevated() {
		return errAppHandoff
	}
	dir, err := appUpdateDir()
	work := filepath.Dir(exe)
	if err != nil || !strings.EqualFold(filepath.Dir(work), dir) || !updateWorkName.MatchString(filepath.Base(work)) {
		return errAppHandoff
	}
	old, oldPath, err := appProcess(os.Getppid())
	if err != nil {
		return err
	}
	defer windows.CloseHandle(old)
	root := filepath.Dir(filepath.Dir(oldPath))
	if !strings.EqualFold(oldPath, filepath.Join(root, "app", "infin-console.exe")) {
		return errAppHandoff
	}
	input := bufio.NewReader(io.LimitReader(os.Stdin, 4096))
	line, err := input.ReadBytes('\n')
	var action appHandoff
	if err != nil || json.Unmarshal(line, &action) != nil {
		return errAppHandoff
	}
	desktop, main, err := appProcess(action.DesktopPID)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(desktop)
	if !strings.EqualFold(main, filepath.Join(root, "infin.exe")) {
		return errAppHandoff
	}
	version, err := appFileVersion(main)
	if err != nil || version != appVersion || action.Release.MSI != appUsesMSI(root) {
		return errAppHandoff
	}
	pkg, err := checkedAppPackage(work, &action.Release)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		pkg.Close()
		if committed {
			removeUpdateWork(work)
		}
	}()
	if action.Release.MSI && checkAppMSI(pkg.Name(), action.Release.Version) != nil {
		return errAppMSI
	}
	if !action.Release.MSI && isAppPreview(root) && checkPreviewUpdate(root, action.Release.Version) != nil {
		return errAppLayout
	}
	if _, err = fmt.Fprintln(os.Stdout, "ready"); err != nil {
		return errAppHandoff
	}
	response, err := input.ReadString('\n')
	if err != nil || response != "commit\n" {
		return errAppHandoff
	}
	committed = true

	// The native client closes the core, restores the user's system proxy and
	// releases its single-instance mutex. A timeout never forces either process.
	for _, h := range []windows.Handle{desktop, old} {
		status, err := windows.WaitForSingleObject(h, 35000)
		if err != nil || status != windows.WAIT_OBJECT_0 {
			updateNotice("等待当前程序退出超时，没有替换文件。请正常退出后重试。")
			return errAppHandoff
		}
	}
	if err = applyAppPackage(root, pkg.Name(), &action.Release); err != nil {
		if errors.Is(err, errAppRestart) {
			updateNotice(err.Error())
			return err
		}
		if errors.Is(err, errAppRestore) {
			updateNotice("旧版未能完整恢复。请保留程序目录中的 .infin-backup 文件夹，并使用完整免安装包修复。加密配置仍在本机。")
			return err
		}
		updateNotice("未完成更新。配置和订阅已保留，请检查本机磁盘空间和目录权限，或从 GitHub 下载完整安装包。")
		if current, e := appFileVersion(main); e == nil && current == appVersion {
			_ = startUpdatedApp(root)
		}
		return err
	}
	return nil
}

func updateNotice(message string) {
	msg, _ := windows.UTF16PtrFromString(message)
	title, _ := windows.UTF16PtrFromString("infin · 应用更新")
	_, _ = windows.MessageBox(0, msg, title, windows.MB_OK|windows.MB_ICONWARNING|windows.MB_SETFOREGROUND)
}

// The old program stays usable up to this point. No files under the account's
// settings, browser data, profiles or managed core directory are replaced.
func applyAppPackage(root, archive string, r *appRelease) error {
	if r.MSI {
		if err := installAppMSI(archive); err != nil {
			return err
		}
		if got, err := appFileVersion(filepath.Join(root, "infin.exe")); err != nil || got != r.Version {
			return errAppLayout
		}
		return startUpdatedApp(root)
	}
	if isAppPreview(root) {
		return installPreviewUpdate(context.Background(), root, archive, r.Version, r.SHA256)
	}
	stage, err := os.MkdirTemp(root, ".infin-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = unpackAppZIP(context.Background(), archive, stage, r.Version); err != nil {
		return err
	}
	backup, err := os.MkdirTemp(root, ".infin-backup-"+appVersion+"-")
	if err != nil {
		return err
	}
	if err = swapAppFiles(root, stage, backup); err != nil {
		if !errors.Is(err, errAppRestore) {
			_ = os.RemoveAll(backup)
		}
		return err
	}
	if err = startUpdatedApp(root); err != nil {
		if restoreAppFiles(root, backup) != nil {
			return errAppRestore
		}
		return err
	}
	return nil
}
func startUpdatedApp(root string) error {
	cmd := exec.Command(filepath.Join(root, "infin.exe"))
	cmd.Dir = root
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
		return errors.New("更新后客户端提前退出")
	case <-time.After(4 * time.Second):
		return nil
	}
}

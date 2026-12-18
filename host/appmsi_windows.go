//go:build windows && !infin_router

package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const appUpgradeCode = "{2CE57D05-4B76-47D1-837A-3BA028B23B59}"

var (
	appMSI         = windows.NewLazySystemDLL("msi.dll")
	openMSI        = appMSI.NewProc("MsiOpenDatabaseW")
	openMSIView    = appMSI.NewProc("MsiDatabaseOpenViewW")
	executeMSIView = appMSI.NewProc("MsiViewExecute")
	fetchMSIRow    = appMSI.NewProc("MsiViewFetch")
	readMSIValue   = appMSI.NewProc("MsiRecordGetStringW")
	closeMSI       = appMSI.NewProc("MsiCloseHandle")
	errAppMSI      = errors.New("Windows 安装包与 infin 的产品标识或版本不符。")
	errAppRestart  = errors.New("Windows 安装程序要求重启电脑。请重启后重新打开 infin。")
)

// Inspect the database read-only, without executing any installer actions.
// The MSI must be from the same per-user product family as the running app.
func checkAppMSI(path, version string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return errAppMSI
	}
	var db, view uint32
	if code, _, _ := openMSI.Call(uintptr(unsafe.Pointer(file)), 0, uintptr(unsafe.Pointer(&db))); code != 0 {
		return errAppMSI
	}
	defer closeMSI.Call(uintptr(db))
	sql, _ := windows.UTF16PtrFromString("SELECT `Property`, `Value` FROM `Property`")
	if code, _, _ := openMSIView.Call(uintptr(db), uintptr(unsafe.Pointer(sql)), uintptr(unsafe.Pointer(&view))); code != 0 {
		return errAppMSI
	}
	defer closeMSI.Call(uintptr(view))
	if code, _, _ := executeMSIView.Call(uintptr(view), 0); code != 0 {
		return errAppMSI
	}
	wanted := map[string]string{"UpgradeCode": appUpgradeCode, "ProductName": "infin", "ProductVersion": version + ".0", "Manufacturer": "infin"}
	for i := 0; i < 1024 && len(wanted) > 0; i++ {
		var row uint32
		if code, _, _ := fetchMSIRow.Call(uintptr(view), uintptr(unsafe.Pointer(&row))); code != 0 {
			return errAppMSI
		}
		read := func(col uintptr) string {
			var b [256]uint16
			n := uint32(len(b))
			if code, _, _ := readMSIValue.Call(uintptr(row), col, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))); code != 0 {
				return ""
			}
			return windows.UTF16ToString(b[:])
		}
		name := read(1)
		if expected, ok := wanted[name]; ok && strings.EqualFold(read(2), expected) {
			delete(wanted, name)
		}
		closeMSI.Call(uintptr(row))
	}
	if len(wanted) > 0 {
		return errAppMSI
	}
	return nil
}

func installAppMSI(path string) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return errAppMSI
	}
	cmd := exec.Command(filepath.Join(system, "msiexec.exe"), "/i", path, "/passive", "/norestart")
	cmd.Dir = system
	if err := cmd.Run(); err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 3010 {
			return errAppRestart
		}
		return errors.New("Windows 安装程序没有完成更新，请关闭占用的文件后重试。")
	}
	return nil
}

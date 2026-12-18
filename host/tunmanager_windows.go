//go:build windows && !infin_router

package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SHELLEXECUTEINFOW. The path, verb and owner SID are derived locally.
// There is no endpoint for running arbitrary commands or choosing a path.
type tunShellExecuteInfo struct {
	size, mask            uint32
	hwnd                  windows.Handle
	verb, file, args, dir *uint16
	show                  int32
	instance              windows.Handle
	ids                   uintptr
	class                 *uint16
	key                   windows.Handle
	hotkey                uint32
	icon, process         windows.Handle
}

var runTunSetup = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func elevateTunSetup(action string) error {
	if action != "install" && action != "uninstall" {
		return errors.New("无效的服务操作")
	}
	exe, err := os.Executable()
	if err != nil {
		return errors.New("无法确定程序路径")
	}
	helper := filepath.Join(filepath.Dir(exe), tunServiceFile)
	// Keep the portable app directory from being renamed during UAC.
	parent, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return errors.New("无法确定服务目录")
	}
	dir, err := windows.CreateFile(parent, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return errors.New("无法锁定服务目录，请检查程序路径")
	}
	defer windows.CloseHandle(dir)
	image, err := verifiedTunImage(helper, tunServiceHash)
	if err != nil {
		return err
	}
	defer image.Close()
	sid, err := tunOwner()
	if err != nil {
		return errors.New("无法确定 Windows 账户")
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return errors.New("无法确定 Windows 目录")
	}
	const noCloseProcess = 0x40
	const noAsync = 0x100
	const noUI = 0x400
	info := tunShellExecuteInfo{mask: noCloseProcess | noAsync | noUI, show: windows.SW_HIDE}
	info.size = uint32(unsafe.Sizeof(info))
	info.file, _ = windows.UTF16PtrFromString(helper)
	info.verb, _ = windows.UTF16PtrFromString("runas")
	info.dir, _ = windows.UTF16PtrFromString(system)
	info.args, _ = windows.UTF16PtrFromString("--" + action + " " + sid)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if e := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); e == nil || e == windows.Errno(1) {
		defer windows.CoUninitialize()
	}
	ok, _, err := runTunSetup.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.process == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errors.New("已取消管理员授权，未更改 TUN 服务")
		}
		return errors.New("无法请求管理员授权，请检查 Windows 账户和应用权限")
	}
	defer windows.CloseHandle(info.process)
	if status, err := windows.WaitForSingleObject(info.process, 60000); err != nil || status != windows.WAIT_OBJECT_0 {
		return errors.New("等待服务操作超时，请稍后刷新状态")
	}
	var code uint32
	if windows.GetExitCodeProcess(info.process, &code) != nil || code != 0 {
		return errors.New("未完成服务操作，请检查管理员权限、服务归属和安装文件")
	}
	return nil
}

func (s *server) serveTunService(w http.ResponseWriter, r *http.Request) {
	c := s.core
	if r.Method == http.MethodPost {
		var req struct{ Action string }
		if !decode(w, r, &req) {
			return
		}
		if req.Action != "install" && req.Action != "uninstall" {
			fail(w, 400, "无效的服务操作")
			return
		}
		if !c.op.lock(r.Context()) {
			return
		}
		active := c.current()
		canChange := !c.closed && (active == nil || !active.tun) && c.tunChanging.CompareAndSwap(false, true)
		c.op.Unlock()
		if !canChange {
			fail(w, 409, "请先关闭 TUN 或等待上一次服务操作完成")
			return
		}
		defer c.tunChanging.Store(false)
		before, err := c.tunStatus()
		if err != nil {
			fail(w, 409, "无法检查服务归属，请核对当前 Windows 账户权限")
			return
		}
		if before.Foreign {
			fail(w, 409, before.Detail)
			return
		}
		if req.Action == "install" && !before.Supported {
			fail(w, 409, "请先切换到随附的增强内核")
			return
		}
		if req.Action == "uninstall" && !before.Installed {
			reply(w, 200, before)
			return
		}
		if r.Context().Err() != nil {
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(145 * time.Second))
		if err = elevateTunSetup(req.Action); err != nil {
			fail(w, 409, err.Error())
			return
		}
	}
	status, err := c.tunStatus()
	if err != nil {
		fail(w, 503, "无法读取 TUN 服务状态，请确认当前 Windows 账户有权访问")
		return
	}
	reply(w, 200, status)
}

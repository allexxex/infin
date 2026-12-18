//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	tunServiceName    = "InfinTun"
	tunServiceFile    = "infin-tun-service.exe"
	tunServiceVersion = "1.0.0"
	tunServiceHash    = "534937F2B610C856DC9F29207DC3318694B83EB186BA41A1B27DBEC02AFD681B"
)

type tunStatus struct {
	OK        bool   `json:"ok"`
	Installed bool   `json:"installed"`
	Ready     bool   `json:"ready"`
	Elevated  bool   `json:"elevated"`
	Supported bool   `json:"supported"`
	Version   string `json:"version"`
	Detail    string `json:"detail"`
	Foreign   bool   `json:"foreign,omitempty"`
}

func tunOwner() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

// Keep the verified image open without write/delete sharing until the UAC
// child exits. Reject path redirection and refuse to execute from a UNC path.
func verifiedTunImage(path, expected string) (*os.File, error) {
	bad := errors.New("请使用完整的本机 infin 安装包，TUN 服务文件校验失败")
	if len(filepath.VolumeName(path)) != 2 || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, bad
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, bad
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, bad
	}
	f := os.NewFile(uintptr(h), path)
	keep := false
	defer func() {
		if !keep {
			f.Close()
		}
	}()
	var final [32768]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &final[0], uint32(len(final)), 0)
	if err != nil || n >= uint32(len(final)) || !strings.EqualFold(windows.UTF16ToString(final[:n]), "\\\\?\\"+path) {
		return nil, bad
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return nil, bad
	}
	sum := sha256.New()
	if _, err = io.Copy(sum, f); err != nil || !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), expected) {
		return nil, bad
	}
	keep = true
	return f, nil
}

func (c *console) tunStatus() (tunStatus, error) {
	state := tunStatus{OK: true, Elevated: windows.GetCurrentProcessToken().IsElevated(), Supported: c.tunBridge}
	owner, err := tunOwner()
	if err != nil {
		return state, err
	}
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return state, err
	}
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return state, err
	}
	defer windows.CloseServiceHandle(scm)
	n, _ := windows.UTF16PtrFromString(tunServiceName)
	h, err := windows.OpenService(scm, n, windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	state.Installed = true
	service := mgr.Service{Name: tunServiceName, Handle: h}
	defer service.Close()
	config, err := service.Config()
	if err != nil {
		return state, err
	}
	path := filepath.Join(base, "InfinTun", tunServiceFile)
	if !strings.EqualFold(config.BinaryPathName, windows.ComposeCommandLine([]string{path, "--service", owner})) || config.ServiceType != windows.SERVICE_WIN32_OWN_PROCESS || !strings.EqualFold(config.ServiceStartName, "LocalSystem") {
		state.Detail = "同名服务不属于当前账户或安装路径不匹配，未修改。"
		state.Foreign = true
		return state, nil
	}
	f, err := verifiedTunImage(path, tunServiceHash)
	if err != nil {
		state.Detail = "服务版本不匹配或文件不完整，请修复服务。"
		return state, nil
	}
	f.Close()
	state.Version = tunServiceVersion
	status, err := service.Query()
	if err != nil {
		return state, err
	}
	state.Ready = status.State == svc.Running && status.ProcessId != 0
	if !state.Ready {
		state.Detail = "TUN 服务未运行，请在网络设置中修复。"
	}
	return state, nil
}

func (c *console) checkTunPermission(t *target) error {
	if c.tunChanging.Load() {
		return errors.New("TUN 服务操作进行中，请稍后重试")
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		return nil
	}
	if !c.tunBridge {
		return errors.New("当前内核不支持 TUN 服务，请切换到随附的增强内核")
	}
	if t.strictTun {
		return errors.New("严格路由需要管理员权限，请关闭严格路由或以管理员身份运行 infin")
	}
	state, err := c.tunStatus()
	if err != nil {
		return errors.New("无法读取 TUN 服务状态，请检查当前 Windows 账户权限")
	}
	if !state.Ready {
		if state.Detail != "" {
			return errors.New(state.Detail)
		}
		return errors.New("请在网络设置中安装 TUN 服务")
	}
	t.tunService = true
	return nil
}

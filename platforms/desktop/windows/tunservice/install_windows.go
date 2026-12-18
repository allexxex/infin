//go:build windows

package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName        = "InfinTun"
	managedFile        = "infin-tun-service.exe"
	managedReceipt     = "infin-tun.sha256"
	managedDisplay     = "infin TUN Service"
	managedDescription = "infin Windows 虚拟网卡服务，仅在用户开启 TUN 时接管路由。"
	// Explicit, protected descriptors on the directory AND each file. A
	// portable copy may be user-writable, but its installed copy never is.
	installSD = "O:BAG:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FRFX;;;AU)"
)

var errNotOurs = errors.New("服务或目录的身份校验失败，未覆盖原有文件")

func canonicalInstallSID(id string) *windows.SID {
	if !strings.HasPrefix(id, "S-1-5-21-") && !strings.HasPrefix(id, "S-1-12-1-") {
		return nil
	}
	sid, err := windows.StringToSid(id)
	if err != nil || sid.String() != id || strings.Count(id, "-") != 7 {
		return nil
	}
	return sid
}

func installUser(id string) bool {
	sid := canonicalInstallSID(id)
	if sid == nil {
		return false
	}
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err == nil && u.User.Sid.Equals(sid) {
		return true
	}
	// A standard user can supply a different administrator's credentials
	// at the UAC prompt. Never grant a group access to the packet channel.
	_, _, kind, err := sid.LookupAccount("")
	return err == nil && kind == windows.SidTypeUser
}

func trustedPrincipal(id string) bool {
	switch id {
	case "S-1-5-18", "S-1-5-32-544", // SYSTEM, Administrators
		"S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464": // TrustedInstaller
		return true
	}
	return false
}

func checkFileSD(sd *windows.SECURITY_DESCRIPTOR) error {
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !trustedPrincipal(owner.String()) {
		return errNotOurs
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return errNotOurs
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return errNotOurs
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !trustedPrincipal(sid.String()) && ace.Mask & ^windows.ACCESS_MASK(windows.FILE_GENERIC_READ|windows.FILE_GENERIC_EXECUTE) != 0 {
			return errNotOurs
		}
	}
	return nil
}

// Verify each component from the machine Program Files folder down. Never
// follow a junction or a symlink. Lock out renames while checking the handle.
func checkedPath(path string, dir, protected bool) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	access := uint32(windows.GENERIC_READ)
	share := uint32(windows.FILE_SHARE_READ)
	if dir {
		share |= windows.FILE_SHARE_WRITE
	}
	h, err := windows.CreateFile(p, access, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			windows.CloseHandle(h)
		}
	}()
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil {
		return nil, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		(info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != dir || (!dir && info.NumberOfLinks != 1) {
		return nil, errNotOurs
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || int(n) >= len(buf) || !strings.EqualFold(windows.UTF16ToString(buf), "\\\\?\\"+path) {
		return nil, errNotOurs
	}
	if protected {
		sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return nil, err
		}
		if err = checkFileSD(sd); err != nil {
			return nil, err
		}
	}
	ok = true
	return os.NewFile(uintptr(h), path), nil
}

func bundleReceipt(owner string, r io.Reader) ([]byte, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "InfinTun/v1\n%s\n%x\n", owner, h.Sum(nil)), nil
}

func verifyBundle(dir, owner string) error {
	d, err := checkedPath(dir, true, true)
	if err != nil {
		return err
	}
	defer d.Close()
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(files) != 2 || files[0].Name() != managedFile || files[1].Name() != managedReceipt {
		return errNotOurs
	}
	exe, err := checkedPath(filepath.Join(dir, managedFile), false, true)
	if err != nil {
		return err
	}
	defer exe.Close()
	expected, err := bundleReceipt(owner, exe)
	if err != nil {
		return err
	}
	manifest, err := checkedPath(filepath.Join(dir, managedReceipt), false, true)
	if err != nil {
		return err
	}
	defer manifest.Close()
	actual, err := io.ReadAll(io.LimitReader(manifest, int64(len(expected)+1)))
	if err != nil || !bytes.Equal(expected, actual) {
		return errNotOurs
	}
	return nil
}

// Only used for a fresh private staging directory or an authenticated old
// installation. Never recurse and never follow an unknown extra entry.
func removeBundle(dir string) error {
	for _, name := range []string{managedFile, managedReceipt, ""} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func writePrivate(path string, content io.Reader, sa *windows.SecurityAttributes) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), path)
	_, err = io.Copy(f, content)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func stageBundle(dir, owner string) (result error) {
	// The source is always this running image, never a path from the UI.
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(windows.CurrentProcess(), 0, &buf[0], &size); err != nil {
		return err
	}
	src, err := checkedPath(windows.UTF16ToString(buf), false, false)
	if err != nil {
		return err
	}
	defer src.Close()
	expected, err := bundleReceipt(owner, src)
	if err != nil {
		return err
	}
	if _, err = src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(installSD)
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	if err = windows.CreateDirectory(p, sa); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, removeBundle(dir))
		}
	}()
	if err = writePrivate(filepath.Join(dir, managedFile), src, sa); err != nil {
		return err
	}
	if err = writePrivate(filepath.Join(dir, managedReceipt), bytes.NewReader(expected), sa); err != nil {
		return err
	}
	return verifyBundle(dir, owner)
}

func moveBundle(from, to string) error {
	a, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	// No replacement and no cross-volume copy. The SCM can report Stopped
	// moments before Windows releases its last reference to the old image.
	for n := 0; ; n++ {
		err = windows.MoveFileEx(a, b, windows.MOVEFILE_WRITE_THROUGH)
		if n >= 20 || (err != windows.ERROR_SHARING_VIOLATION && err != windows.ERROR_ACCESS_DENIED) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func managedConfig(c mgr.Config, exe, owner string) bool {
	// Also reject unquoted paths containing spaces. Parsing arguments
	// alone would not prove what SCM will actually execute.
	want := windows.ComposeCommandLine([]string{exe, "--service", owner})
	return strings.EqualFold(c.BinaryPathName, want) &&
		c.ServiceType == windows.SERVICE_WIN32_OWN_PROCESS && strings.EqualFold(c.ServiceStartName, "LocalSystem") &&
		c.DisplayName == managedDisplay && c.Description == managedDescription
}

func servicePermissions(owner string) (*windows.SECURITY_DESCRIPTOR, error) {
	// The owner can query configuration and status, never start/stop,
	// reconfigure or replace the LocalSystem service (SERVICE_ALL_ACCESS).
	return windows.SecurityDescriptorFromString(fmt.Sprintf("O:BAD:(A;;0x%x;;;SY)(A;;0x%x;;;BA)(A;;0x%x;;;%s)",
		windows.SERVICE_ALL_ACCESS, windows.SERVICE_ALL_ACCESS, windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS, owner))
}

func restrictService(s *mgr.Service, owner string) error {
	sd, err := servicePermissions(owner)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if dacl == nil {
		return errNotOurs
	}
	admins, _, err := sd.Owner()
	if err != nil || admins == nil {
		return errNotOurs
	}
	return windows.SetSecurityInfo(s.Handle, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION, admins, nil, dacl, nil)
}

func setServiceStartup(s *mgr.Service, start uint32) error {
	return windows.ChangeServiceConfig(s.Handle, windows.SERVICE_NO_CHANGE, start, windows.SERVICE_NO_CHANGE, nil, nil, nil, nil, nil, nil, nil)
}

type managedControl interface {
	Query() (svc.Status, error)
	Start(...string) error
	Control(svc.Cmd) (svc.Status, error)
}

func runService(s managedControl, running bool) error {
	deadline := time.Now().Add(15 * time.Second)
	requested := false
	for time.Now().Before(deadline) {
		st, err := s.Query()
		if err != nil {
			return err
		}
		switch st.State {
		case svc.Stopped:
			if !running {
				return nil
			}
			if requested {
				return errors.New("TUN 服务未能启动")
			}
			if err = s.Start(); err != nil && err != windows.ERROR_SERVICE_ALREADY_RUNNING {
				return err
			}
			requested = true
		case svc.Running:
			if running {
				return nil
			}
			if !requested {
				if _, err = s.Control(svc.Stop); err != nil && err != windows.ERROR_SERVICE_NOT_ACTIVE {
					return err
				}
				requested = true
			}
		case svc.StartPending, svc.StopPending:
		default:
			return errors.New("TUN 服务状态异常")
		}
		time.Sleep(120 * time.Millisecond)
	}
	return errors.New("等待 TUN 服务状态超时")
}

func manage(action, owner string) (result error) {
	if (action != "install" && action != "uninstall") || !windows.GetCurrentProcessToken().IsElevated() || !installUser(owner) {
		return windows.ERROR_ACCESS_DENIED
	}
	// Serialize UAC requests across sessions. Never wait on a pre-existing
	// kernel object or accept its existence as evidence of an installation.
	name, _ := windows.UTF16PtrFromString("Global\\InfinTun.Install.v1")
	lock, err := windows.CreateMutex(nil, false, name)
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if err != nil {
		return err
	}
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return err
	}
	drive := filepath.VolumeName(base)
	if !filepath.IsAbs(base) || len(drive) != 2 || filepath.Clean(base) != base || strings.Contains(base, "%") {
		return errNotOurs
	}
	root, _ := windows.UTF16PtrFromString(drive + "\\")
	if windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return errNotOurs
	}
	parent, err := checkedPath(base, true, true)
	if err != nil {
		return err
	}
	defer parent.Close()
	dir := filepath.Join(base, serviceName)
	exe := filepath.Join(dir, managedFile)
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	existed := err == nil
	if !existed && !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	var prior mgr.Config
	if existed {
		prior, err = s.Config()
		if err != nil {
			return err
		}
		if !managedConfig(prior, exe, owner) {
			return errNotOurs
		}
	}
	_, err = os.Lstat(dir)
	hasFiles := err == nil
	if hasFiles {
		if err = verifyBundle(dir, owner); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if action == "uninstall" && !existed && !hasFiles {
		return nil
	}
	stage := dir + ".new-" + rand.Text()
	backup := dir + ".previous-" + rand.Text()
	if action == "install" {
		if err = stageBundle(stage, owner); err != nil {
			return err
		}
		defer func() { result = errors.Join(result, removeBundle(stage)) }()
	}
	// No user-provided paths enter the transaction. Swap whole, protected
	// directories on the same volume, retaining the previous verified image
	// until the replacement is listening or removal is committed.
	var wasRunning, backedUp, installed, created, startupChanged, committed bool
	defer func() {
		if committed {
			if backedUp {
				result = errors.Join(result, removeBundle(backup))
			}
			return
		}
		if installed && s != nil {
			result = errors.Join(result, runService(s, false))
			if created {
				result = errors.Join(result, s.Delete())
			}
			if startupChanged {
				result = errors.Join(result, setServiceStartup(s, prior.StartType))
			}
		}
		if installed {
			result = errors.Join(result, moveBundle(dir, stage))
		}
		if backedUp {
			if undo := moveBundle(backup, dir); undo != nil {
				result = errors.Join(result, undo)
				return
			}
		}
		if wasRunning && hasFiles {
			result = errors.Join(result, runService(s, true))
		}
	}()
	if existed {
		st, err := s.Query()
		if err != nil {
			return err
		}
		wasRunning = st.State == svc.Running || st.State == svc.StartPending
		if err = runService(s, false); err != nil {
			return err
		}
	}
	if hasFiles {
		if err = moveBundle(dir, backup); err != nil {
			return err
		}
		backedUp = true
	}
	if action == "uninstall" {
		if existed {
			if err = s.Delete(); err != nil {
				return err
			}
		}
		committed = true
		return nil
	}
	if err = moveBundle(stage, dir); err != nil {
		return err
	}
	installed = true
	if err = verifyBundle(dir, owner); err != nil {
		return err
	}
	if !existed {
		s, err = m.CreateService(serviceName, exe, mgr.Config{
			DisplayName: managedDisplay, Description: managedDescription,
			ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal,
		}, "--service", owner)
		if err != nil {
			return err
		}
		created = true
	} else if prior.StartType != mgr.StartAutomatic {
		if err = setServiceStartup(s, mgr.StartAutomatic); err != nil {
			return err
		}
		startupChanged = true
	}
	if err = restrictService(s, owner); err != nil {
		return err
	}
	if err = runService(s, true); err != nil {
		return err
	}
	committed = true
	return nil
}

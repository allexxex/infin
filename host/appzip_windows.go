//go:build windows && !infin_router

package main

import (
	"archive/zip"
	"context"
	"debug/buildinfo"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The same file set as cmd/package.windowsDesktop. Never enumerate the
// installation directory to decide what to move, replace or back up.
var appZIPFiles = []string{
	"README.txt",
	"notices/Go-additional-LICENSES.txt", "notices/Go-LICENSE.txt",
	"notices/GPLv3.txt", "notices/js-yaml-LICENSE.txt", "notices/json-LICENSE.txt",
	"notices/jsQR-LICENSE.txt", "notices/Lucide-LICENSE.txt", "notices/Manrope-LICENSE.txt",
	"notices/qrcode-LICENSE.txt", "notices/sing-box-LICENSE.txt", "notices/THIRD-PARTY.md",
	"notices/WebView2-LICENSE.txt", "notices/WebView2-NOTICE.txt",
	"notices/x-net-LICENSE.txt", "notices/x-sys-LICENSE.txt",
	"app/WebView2Loader.dll", "app/sing-box.exe", "app/infin-tun-service.exe",
	"app/infin-console.exe", "infin.exe", // commit the launcher last
}

var (
	errAppLayout  = errors.New("更新文件或目录结构异常，请使用完整的 Windows x64 免安装包")
	errAppRestore = errors.New("未能完整恢复旧版，请保留备份并关闭占用文件的程序")
)

// Keep directories pinned during swaps. For inputs (including the local
// preview script) deny modification and deletion until verification and use
// have both finished. A junction anywhere along the path is not a valid root.
func lockAppPath(path string, dir bool) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || len(filepath.VolumeName(path)) != 2 {
		return nil, errAppLayout
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, errAppLayout
	}
	access, share, flags := uint32(windows.GENERIC_READ), uint32(windows.FILE_SHARE_READ), uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if dir {
		access = windows.FILE_READ_ATTRIBUTES
		share |= windows.FILE_SHARE_WRITE
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	h, err := windows.CreateFile(name, access, share, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return nil, err
	}
	var final [32768]uint16
	var info windows.ByHandleFileInformation
	n, err := windows.GetFinalPathNameByHandle(h, &final[0], uint32(len(final)), 0)
	if err != nil || n >= uint32(len(final)) || !strings.EqualFold(windows.UTF16ToString(final[:n]), "\\\\?\\"+path) ||
		windows.GetFileInformationByHandle(h, &info) != nil ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		(info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != dir {
		windows.CloseHandle(h)
		return nil, errAppLayout
	}
	return os.NewFile(uintptr(h), path), nil
}

func appFileLimit(name string) int64 {
	switch name {
	case "app/sing-box.exe":
		return 192 << 20
	case "app/infin-console.exe":
		return 96 << 20
	case "app/infin-tun-service.exe", "infin.exe", "app/WebView2Loader.dll":
		return 32 << 20
	}
	return 2 << 20
}

// Validate the native launcher without executing any part of the package.
func appFileVersion(path string) (string, error) {
	var handle windows.Handle
	n, err := windows.GetFileVersionInfoSize(path, &handle)
	if err != nil || n < 1 || n > 1<<20 {
		return "", errAppLayout
	}
	b := make([]byte, n)
	data := unsafe.Pointer(&b[0])
	var fixed *windows.VS_FIXEDFILEINFO
	var size uint32
	if windows.GetFileVersionInfo(path, 0, n, data) != nil ||
		windows.VerQueryValue(data, "\\", unsafe.Pointer(&fixed), &size) != nil ||
		fixed == nil || uintptr(size) < unsafe.Sizeof(*fixed) || fixed.Signature != 0xfeef04bd ||
		fixed.FileVersionLS&0xffff != 0 {
		return "", errAppLayout
	}
	return fmt.Sprintf("%d.%d.%d", fixed.FileVersionMS>>16, fixed.FileVersionMS&0xffff, fixed.FileVersionLS>>16), nil
}

func verifyAppBinary(path, name, version string) error {
	f, err := lockAppPath(path, false)
	if err != nil {
		return err
	}
	defer f.Close()
	img, err := pe.NewFile(f)
	if err != nil || img.Machine != pe.IMAGE_FILE_MACHINE_AMD64 ||
		img.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 ||
		(img.Characteristics&pe.IMAGE_FILE_DLL != 0) != strings.HasSuffix(name, ".dll") {
		return errAppLayout
	}
	if name == "infin.exe" {
		if actual, err := appFileVersion(path); err != nil || actual != version {
			return errors.New("更新包中的 infin.exe 版本与发布版本不一致")
		}
		return nil
	}
	module := map[string]string{
		"app/infin-console.exe":     "infin.local/console",
		"app/infin-tun-service.exe": "infin.local/tunservice",
		"app/sing-box.exe":          "github.com/sagernet/sing-box/cmd/sing-box",
	}[name]
	if module != "" {
		info, err := buildinfo.Read(f)
		if err != nil || info.Path != module {
			return errAppLayout
		}
	}
	return nil
}

type appCopyReader struct {
	ctx context.Context
	r   io.Reader
}

func (r appCopyReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

func writeAppFile(ctx context.Context, path string, input io.Reader, size int64) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	n, writeErr := io.Copy(f, io.LimitReader(appCopyReader{ctx, input}, size+1))
	if writeErr == nil && n != size {
		writeErr = errAppLayout
	}
	if writeErr == nil {
		writeErr = f.Sync()
	}
	return errors.Join(writeErr, f.Close())
}

// This updater accepts the fixed, non-ZIP64 release layout only. Bound
// central-directory allocation before passing the archive to archive/zip.
func readAppZIP(f *os.File) (map[string]*zip.File, error) {
	info, err := f.Stat()
	var end [22]byte
	if err != nil || info.Size() < int64(len(end)) || info.Size() > appMaxPackage {
		return nil, errAppLayout
	}
	off := info.Size() - int64(len(end))
	le := binary.LittleEndian
	if _, err = f.ReadAt(end[:], off); err != nil || string(end[:4]) != "PK\x05\x06" ||
		le.Uint32(end[4:]) != 0 || int(le.Uint16(end[8:])) != len(appZIPFiles) ||
		int(le.Uint16(end[10:])) != len(appZIPFiles) || le.Uint16(end[20:]) != 0 ||
		le.Uint32(end[12:]) > 64<<10 || int64(le.Uint32(end[12:]))+int64(le.Uint32(end[16:])) != off {
		return nil, errAppLayout
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil || len(z.File) != len(appZIPFiles) {
		return nil, errAppLayout
	}
	files := make(map[string]*zip.File, len(z.File))
	var total uint64
	for _, e := range z.File {
		if !slices.Contains(appZIPFiles, e.Name) || files[e.Name] != nil || !e.Mode().IsRegular() ||
			e.ExternalAttrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || e.Flags&1 != 0 ||
			(e.Method != zip.Deflate && e.Method != zip.Store) || e.UncompressedSize64 == 0 ||
			e.UncompressedSize64 > uint64(appFileLimit(e.Name)) || e.CompressedSize64 > uint64(info.Size()) {
			return nil, errAppLayout
		}
		total += e.UncompressedSize64
		if total > 320<<20 {
			return nil, errAppLayout
		}
		files[e.Name] = e
	}
	return files, nil
}

func prepareAppDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		return errAppLayout
	}
	for _, sub := range []string{"app", "notices"} {
		if err = os.Mkdir(filepath.Join(dir, sub), 0700); err != nil {
			return err
		}
	}
	return nil
}

func unpackAppZIP(ctx context.Context, archive, stage, version string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !previewVersion.MatchString(version) {
		return errAppLayout
	}
	f, err := lockAppPath(archive, false)
	if err != nil {
		return err
	}
	defer f.Close()
	files, err := readAppZIP(f)
	if err != nil {
		return err
	}
	dir, err := lockAppPath(stage, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = prepareAppDir(stage); err != nil {
		return err
	}
	for _, sub := range []string{"app", "notices"} {
		d, err := lockAppPath(filepath.Join(stage, sub), true)
		if err != nil {
			return err
		}
		defer d.Close()
	}
	for _, name := range appZIPFiles {
		e := files[name]
		r, err := e.Open()
		if err != nil {
			return errAppLayout
		}
		path := filepath.Join(stage, name)
		err = writeAppFile(ctx, path, r, int64(e.UncompressedSize64))
		if err = errors.Join(err, r.Close()); err != nil {
			return err
		}
		if strings.HasSuffix(name, ".exe") || strings.HasSuffix(name, ".dll") {
			if err = verifyAppBinary(path, name, version); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

// Only fixed, prevalidated files are replaced. Ensure all backups are on disk
// before the first atomic replacement. A locked target leaves itself intact.
func replaceAppFile(from, to string) error {
	src, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(src, dst, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func restoreAppSubset(root, backup string, names []string) error {
	var failed error
	for _, name := range names {
		if err := replaceAppFile(filepath.Join(backup, name), filepath.Join(root, name)); err != nil {
			failed = errors.Join(errAppRestore, err)
		}
	}
	return failed
}

func swapAppFiles(root, stage, backup string) error {
	return withAppDirs(root, stage, backup, func() error {
		readOnly := make(map[string]bool)
		for _, name := range appZIPFiles {
			f, err := lockAppPath(filepath.Join(root, name), false)
			if err != nil {
				return err
			}
			info, err := f.Stat()
			if err == nil {
				readOnly[name] = info.Mode().Perm()&0200 == 0
				err = writeAppFile(context.Background(), filepath.Join(backup, name), f, info.Size())
			}
			f.Close()
			if err != nil {
				return err
			}
		}
		for i, name := range appZIPFiles {
			target := filepath.Join(root, name)
			restoreCount := i
			// Some Go license files shipped with the read-only attribute.
			// Windows permits moving those files but not overwriting them.
			// Keep the original (including attributes) in the backup.
			if readOnly[name] {
				if err := replaceAppFile(target, filepath.Join(backup, name)); err != nil {
					return errors.Join(err, restoreAppSubset(root, backup, appZIPFiles[:i]))
				}
				restoreCount++
			}
			if err := replaceAppFile(filepath.Join(stage, name), target); err != nil {
				return errors.Join(err, restoreAppSubset(root, backup, appZIPFiles[:restoreCount]))
			}
		}
		return nil
	})
}

func restoreAppFiles(root, backup string) error {
	return withAppDirs(root, backup, "", func() error {
		return restoreAppSubset(root, backup, appZIPFiles)
	})
}

func withAppDirs(root, source, newBackup string, fn func() error) error {
	all := []string{root, source}
	if newBackup != "" {
		all = append(all, newBackup)
	}
	for i, dir := range all {
		for _, prev := range all[:i] {
			if strings.EqualFold(prev, dir) || !strings.EqualFold(filepath.VolumeName(prev), filepath.VolumeName(dir)) {
				return errAppLayout
			}
		}
		d, err := lockAppPath(dir, true)
		if err != nil {
			return err
		}
		defer d.Close()
		if dir == newBackup {
			if err = prepareAppDir(dir); err != nil {
				return err
			}
		}
		for _, sub := range []string{"app", "notices"} {
			h, err := lockAppPath(filepath.Join(dir, sub), true)
			if err != nil {
				return err
			}
			defer h.Close()
		}
		if dir == newBackup {
			continue
		}
		for _, name := range appZIPFiles {
			info, err := os.Lstat(filepath.Join(dir, name))
			// When a newly installed binary has disappeared (for example a
			// quarantine), the complete backup can still repair that path.
			if newBackup == "" && dir == root && errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > appFileLimit(name) {
				return errAppLayout
			}
			if attrs, ok := info.Sys().(*syscall.Win32FileAttributeData); !ok || attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return errAppLayout
			}
		}
	}
	return fn()
}

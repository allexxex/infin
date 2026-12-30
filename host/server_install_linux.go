//go:build linux && !infin_router

package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/elf"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var (
	errServerPackage = errors.New("服务器更新包内容、架构或版本无效，未切换程序")
	errServerInstall = errors.New("服务器更新目录不可用，请检查所有者、权限和磁盘空间")
	errServerPointer = errors.New("服务器版本指针无效，未切换程序")
)

const (
	serverReleases = ".server-releases"
	serverCurrent  = ".server-current"
	serverPrevious = ".server-previous"
)

// Directory flock serializes web/CLI updaters across processes. Do not lock a
// pointer file: its inode is replaced on every successful transaction.
func serverInstallLock(dir string) (*os.File, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil || dir == "" {
		return nil, errServerInstall
	}
	physical, err := filepath.EvalSymlinks(absolute)
	if err != nil || physical != absolute || !serverInstallDir(absolute, false) {
		return nil, errServerInstall
	}
	fd, err := unix.Open(absolute, unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errServerInstall
	}
	f := os.NewFile(uintptr(fd), absolute)
	if unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil {
		f.Close()
		return nil, errors.New("服务器更新目录已锁定，请稍后重试")
	}
	return f, nil
}

func serverInstallDir(dir string, private bool) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir() && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid()) &&
		info.Mode().Perm()&0722 == 0700 && (!private || info.Mode().Perm() == 0700)
}

// Reject links, devices, unexpected owners and executable permission bits
// on control files. O_NONBLOCK also prevents a FIFO from hanging a check.
func serverOpenFile(path string, maxSize int64, program bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSize ||
		info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || info.Sys().(*syscall.Stat_t).Nlink != 1 ||
		info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky|0022) != 0 ||
		(program && info.Mode()&0500 != 0500) || (!program && info.Mode()&0111 != 0) {
		f.Close()
		return nil, errServerInstall
	}
	return f, nil
}

func readServerPointer(installRoot, name string) (string, error) {
	if name != serverCurrent && name != serverPrevious {
		return "", errServerPointer
	}
	f, err := serverOpenFile(filepath.Join(installRoot, name), 32, false)
	if os.IsNotExist(err) {
		if name == serverCurrent {
			return "base", nil
		}
		return "", os.ErrNotExist
	}
	if err != nil {
		return "", errServerPointer
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 33))
	value, lf := strings.CutSuffix(string(data), "\n")
	if err != nil || !lf || (value != "base" && !previewVersion.MatchString(value)) {
		return "", errServerPointer
	}
	return value, nil
}

// The release packager emits these root files and third-party notices.
// Only the two binaries leave the archive. An update never replaces the
// launcher, its settings, installation scripts or user data.
func serverMember(name string) (mode, limit int64) {
	switch name {
	case "infin-console", "sing-box":
		return 0755, managedMaxBinary
	case "infin-server", "install-user.sh":
		return 0755, 1 << 20
	case "README.md", "LICENSE", "third-party/GPLv3.txt",
		"third-party/Go-LICENSE.txt", "third-party/Go-additional-LICENSES.txt",
		"third-party/Lucide-LICENSE.txt", "third-party/Manrope-LICENSE.txt", "third-party/hev-LICENSE.txt",
		"third-party/js-yaml-LICENSE.txt", "third-party/jsQR-LICENSE.txt", "third-party/qrcode-LICENSE.txt",
		"third-party/sing-box-LICENSE.txt", "third-party/x-net-LICENSE.txt", "third-party/x-sys-LICENSE.txt":
		return 0644, 1 << 20
	}
	return 0, 0
}

type serverInstallReader struct {
	ctx context.Context
	io.Reader
}

func (r serverInstallReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func unpackServerPair(ctx context.Context, archive io.Reader, dir string) error {
	raw := bufio.NewReader(archive)
	gz, err := gzip.NewReader(raw)
	if err != nil {
		return errServerPackage
	}
	defer gz.Close()
	gz.Multistream(false)
	const budget = 340 << 20
	lr := &io.LimitedReader{R: serverInstallReader{ctx, gz}, N: budget}
	tr := tar.NewReader(lr)
	seen := make(map[string]bool)
	expected := int64(1024) // the two terminating zero records
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errServerPackage
		}
		mode, limit := serverMember(h.Name)
		if h.Format != tar.FormatUSTAR || h.Typeflag != tar.TypeReg || h.Linkname != "" ||
			seen[h.Name] || h.Size < 1 || h.Size > limit || h.Mode != mode {
			return errServerPackage
		}
		seen[h.Name] = true
		expected += 512 + ((h.Size+511)/512)*512
		if h.Name != "infin-console" && h.Name != "sing-box" {
			continue
		}
		dst, err := os.OpenFile(filepath.Join(dir, h.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
		if err != nil {
			return errServerInstall
		}
		n, err := io.Copy(dst, tr)
		if err == nil {
			err = dst.Sync()
		}
		closed := dst.Close()
		if err != nil || closed != nil || n != h.Size {
			return errServerInstall
		}
	}
	// Require the complete tar footer, gzip checksum and exactly one stream.
	if !seen["infin-console"] || !seen["sing-box"] || budget-lr.N != expected {
		return errServerPackage
	}
	if _, err = io.CopyN(io.Discard, gz, 1); err != io.EOF {
		return errServerPackage
	}
	if _, err = raw.Peek(1); err != io.EOF {
		return errServerPackage
	}
	return ctx.Err()
}

func serverELF(f *os.File) bool {
	e, err := elf.NewFile(f)
	if err != nil {
		return false
	}
	defer e.Close()
	machine := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[runtime.GOARCH]
	if machine == 0 || e.Machine != machine || e.Class != elf.ELFCLASS64 || e.Data != elf.ELFDATA2LSB || e.Type != elf.ET_EXEC {
		return false
	}
	load := false
	for _, p := range e.Progs {
		if p.Type == elf.PT_INTERP {
			return false
		}
		if p.Type == elf.PT_LOAD && p.Flags&elf.PF_X != 0 {
			load = true
		}
	}
	return load
}

type serverVersionOutput struct{ data bytes.Buffer }

func (b *serverVersionOutput) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 16<<10 {
		return 0, errServerPackage
	}
	return b.data.Write(p)
}

func verifyServerVersions(ctx context.Context, dir, version string) error {
	for _, component := range []struct{ name, arg string }{{"infin-console", "--server-version"}, {"sing-box", "version"}} {
		check, cancel := context.WithTimeout(ctx, 15*time.Second)
		cmd := exec.CommandContext(check, filepath.Join(dir, component.name), component.arg)
		cmd.Dir = dir
		cmd.Env = []string{"LANG=C", "GOMAXPROCS=2"}
		cmd.WaitDelay = time.Second
		var out serverVersionOutput
		cmd.Stdout = &out
		err := cmd.Run()
		cancel()
		if err != nil {
			return errServerPackage
		}
		if component.name == "infin-console" {
			if strings.TrimSpace(out.data.String()) != version {
				return errServerPackage
			}
		} else {
			v := coreVersion.FindSubmatch(out.data.Bytes())
			if len(v) != 2 || !managedVersion.Match(v[1]) || !bytes.Contains(out.data.Bytes(), []byte("\ninfin telemetry v1\n")) {
				return errServerPackage
			}
		}
	}
	return ctx.Err()
}

// Bind the version and both files to the original checked extraction. The
// seal detects a partial copy or subsequent corruption before activation.
func serverPairSeal(ctx context.Context, dir, version string) ([]byte, error) {
	h := sha256.New()
	h.Write([]byte(version + "\n"))
	for _, name := range []string{"infin-console", "sing-box"} {
		f, err := serverOpenFile(filepath.Join(dir, name), managedMaxBinary, true)
		if err != nil {
			return nil, errServerInstall
		}
		if !serverELF(f) {
			f.Close()
			return nil, errServerPackage
		}
		sum := sha256.New()
		_, err = io.Copy(sum, serverInstallReader{ctx, f})
		f.Close()
		if err != nil {
			return nil, errServerInstall
		}
		h.Write(sum.Sum(nil))
	}
	return h.Sum(nil), nil
}

func checkedServerPair(ctx context.Context, root, version string) ([]byte, error) {
	dir := root
	if version != "base" {
		releases := filepath.Join(root, serverReleases)
		dir = filepath.Join(releases, version)
		if !previewVersion.MatchString(version) || !serverInstallDir(releases, true) || !serverInstallDir(dir, true) {
			return nil, errServerInstall
		}
	}
	got, err := serverPairSeal(ctx, dir, version)
	if err != nil || version == "base" {
		return got, err
	}
	f, err := serverOpenFile(filepath.Join(dir, ".seal"), sha256.Size, false)
	if err != nil {
		return nil, errServerPackage
	}
	defer f.Close()
	want, err := io.ReadAll(io.LimitReader(f, sha256.Size+1))
	if err != nil || !bytes.Equal(want, got) {
		return nil, errServerPackage
	}
	return got, nil
}

// Called only after the release downloader checks the package SHA-256.
func stageServerUpdate(ctx context.Context, archivePath, installRoot, version string) error {
	if !previewVersion.MatchString(version) {
		return errServerPackage
	}
	lock, err := serverInstallLock(installRoot)
	if err != nil {
		return err
	}
	defer lock.Close()
	releases := filepath.Join(lock.Name(), serverReleases)
	if err = os.Mkdir(releases, 0700); err != nil && !os.IsExist(err) {
		return errServerInstall
	}
	if !serverInstallDir(releases, true) {
		return errServerInstall
	}
	tmp, err := os.MkdirTemp(releases, ".pending-*")
	if err != nil {
		return errServerInstall
	}
	defer os.RemoveAll(tmp)
	archive, err := serverOpenFile(archivePath, appMaxPackage, false)
	if err != nil {
		return errServerInstall
	}
	err = unpackServerPair(ctx, archive, tmp)
	archive.Close()
	if err != nil {
		return err
	}
	seal, err := serverPairSeal(ctx, tmp, version)
	if err != nil {
		return err
	}
	if err = verifyServerVersions(ctx, tmp, version); err != nil {
		return err
	}
	dest := filepath.Join(releases, version)
	if _, err = os.Lstat(dest); err == nil {
		existing, err := checkedServerPair(ctx, lock.Name(), version)
		if err != nil || !bytes.Equal(existing, seal) {
			return errServerPackage
		}
		return nil
	}
	staged, err := stageConfig(tmp, seal)
	if err != nil || os.Rename(staged, filepath.Join(tmp, ".seal")) != nil {
		return errServerInstall
	}
	if !syncServerDirectory(tmp) || ctx.Err() != nil {
		return errServerInstall
	}
	if err = unix.Renameat2(unix.AT_FDCWD, tmp, unix.AT_FDCWD, dest, unix.RENAME_NOREPLACE); err != nil || !syncServerDirectory(releases) {
		return errServerInstall
	}
	return nil
}

func syncServerDirectory(name string) bool {
	dir, err := os.Open(name)
	if err != nil {
		return false
	}
	defer dir.Close()
	return dir.Sync() == nil
}

func activateServerUpdate(installRoot, version string) error {
	if !previewVersion.MatchString(version) {
		return errServerPointer
	}
	lock, err := serverInstallLock(installRoot)
	if err != nil {
		return err
	}
	defer lock.Close()
	root := lock.Name()
	active, err := readServerPointer(root, serverCurrent)
	if err != nil {
		return err
	}
	if active == version {
		return nil
	}
	if active != "base" && !newerAppVersion(version, active) {
		return errServerPointer
	}
	prior, err := readServerPointer(root, serverPrevious)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if _, err = checkedServerPair(context.Background(), root, version); err != nil {
		return err
	}
	// Prepare and sync both files before publishing the rollback target,
	// then switch the one pointer that selects BOTH executables.
	currentFile, err := stageConfig(root, []byte(version+"\n"))
	if err != nil {
		return errServerInstall
	}
	defer os.Remove(currentFile)
	previousFile, err := stageConfig(root, []byte(active+"\n"))
	if err != nil {
		return errServerInstall
	}
	defer os.Remove(previousFile)
	previous := filepath.Join(root, serverPrevious)
	if os.Rename(previousFile, previous) != nil {
		return errServerInstall
	}
	if lock.Sync() != nil || os.Rename(currentFile, filepath.Join(root, serverCurrent)) != nil {
		if prior == "" {
			os.Remove(previous)
		} else if old, e := stageConfig(root, []byte(prior+"\n")); e == nil {
			if os.Rename(old, previous) != nil {
				os.Remove(old)
			}
		}
		return errServerInstall
	}
	_ = lock.Sync()
	return nil
}

func rollbackServerUpdate(installRoot string) error {
	lock, err := serverInstallLock(installRoot)
	if err != nil {
		return err
	}
	defer lock.Close()
	root := lock.Name()
	current, err := readServerPointer(root, serverCurrent)
	if err != nil {
		return err
	}
	previous, err := readServerPointer(root, serverPrevious)
	if err != nil || previous == current {
		return errors.New("没有可回退的服务器版本")
	}
	if _, err = checkedServerPair(context.Background(), root, previous); err != nil {
		return err
	}
	if unix.Renameat2(int(lock.Fd()), serverCurrent, int(lock.Fd()), serverPrevious, unix.RENAME_EXCHANGE) != nil {
		return errServerInstall
	}
	_ = lock.Sync()
	return nil
}

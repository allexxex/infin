//go:build !infin_router

package main

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// Keep the lock on the directory inode, independent of atomic file replacements.
func lockServerDir(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, errors.New("无法创建服务器数据目录")
	}
	fd, err := unix.Open(dir, unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_RDONLY, 0)
	if err != nil {
		return nil, errors.New("无法打开服务器私有目录，请勿使用符号链接")
	}
	f := os.NewFile(uintptr(fd), dir)
	st, err := f.Stat()
	if err != nil || st.Mode().Perm() != 0700 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		f.Close()
		return nil, errors.New("请使用当前用户所有且权限为 0700 的专用服务器目录")
	}
	if unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil {
		f.Close()
		return nil, errors.New("服务器目录正在使用或不支持独占锁")
	}
	return f, nil
}

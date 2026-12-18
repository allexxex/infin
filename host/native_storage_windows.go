//go:build windows && !infin_router

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const nativeLimit = 8 << 20

// Neither the cache nor the applied marker keeps a decrypted record or a
// process alive. done is unique to a single core run, even if a PID is reused.
type nativeBinding struct {
	digest [sha256.Size]byte
	done   <-chan struct{}
}

func (b nativeBinding) matches(rec *nativeRecord, p *process) bool {
	return rec != nil && p != nil && b.done != nil && b.done == p.done && b.digest == rec.binding.digest
}

type nativeDesktop struct {
	updates   *appUpdater
	share     studioShare
	mu        operationGate
	file      os.FileInfo
	summary   result
	selection nativeSelection
	digest    [sha256.Size]byte
	applied   nativeBinding
}

var errNativeCache = errors.New("无法读取或保存本机加密配置，请检查账户和磁盘权限")
var errNativeData = errors.New("本机配置无效，请在配置页重新保存")

func nativePath() (string, error) {
	dir := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(dir) {
		return "", errNativeCache
	}
	return filepath.Join(dir, "infin", "native", "state.bin"), nil
}

// Protect only for the current Windows account. Never fall back to plaintext.
func nativeCrypt(src []byte, protect bool) ([]byte, error) {
	return cryptUserData(src, protect, nativeLimit+(64<<10))
}
func cryptUserData(src []byte, protect bool, limit int) ([]byte, error) {
	if len(src) == 0 || len(src) > limit {
		return nil, errNativeCache
	}
	in := windows.DataBlob{Size: uint32(len(src)), Data: &src[0]}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil || out.Data == nil {
		return nil, errNativeCache
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	data := unsafe.Slice(out.Data, int(out.Size))
	defer clear(data)
	return bytes.Clone(data), nil
}

func loadNative(path string) (*nativeRecord, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errNativeCache
	}
	defer f.Close()
	enc, err := io.ReadAll(io.LimitReader(f, nativeLimit+(64<<10)+1))
	if err != nil {
		return nil, errNativeCache
	}
	plain, err := nativeCrypt(enc, false)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	rec, err := parseNative(plain)
	if err == nil {
		rec.binding.digest = sha256.Sum256(enc)
	}
	return rec, err
}

// Stage only ciphertext. This leaves the old file intact if encoding, disk
// writes, or the live runtime change fails before the atomic replacement.
func stageNative(path string, record *nativeRecord) (string, error) {
	data, err := json.Marshal(record)
	if err != nil || len(data) > nativeLimit {
		return "", errNativeData
	}
	defer clear(data)
	enc, err := nativeCrypt(data, true)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return "", errNativeCache
	}
	f, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return "", errNativeCache
	}
	_, err = f.Write(enc)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		os.Remove(f.Name())
		return "", errNativeCache
	}
	record.binding.digest = sha256.Sum256(enc)
	return f.Name(), nil
}

func commitNative(temp, path string) error {
	from, e1 := windows.UTF16PtrFromString(temp)
	to, e2 := windows.UTF16PtrFromString(path)
	if e1 != nil || e2 != nil || windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH) != nil {
		return errNativeCache
	}
	return nil
}

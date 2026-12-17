//go:build !windows

package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// A local key lives inside the per-user application data directory.
// Deleting or damaging it invalidates cached blobs; never write plaintext.
func protectRules(dir string, data []byte, protect bool) ([]byte, error) {
	path := filepath.Join(dir, ".rule-key")
	var key [32]byte
	defer clear(key[:])
	info, e := os.Lstat(path)
	if protect && os.IsNotExist(e) {
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		_, e = io.ReadFull(rand.Reader, key[:])
		if e == nil {
			_, e = f.Write(key[:])
		}
		closeErr := f.Close()
		if e != nil || closeErr != nil {
			_ = os.Remove(path)
			return nil, errRulesSource
		}
	} else {
		if e != nil || info.Size() != 32 || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return nil, errors.New("规则集本地密钥无效")
		}
		f, e := os.Open(path)
		if e != nil {
			return nil, e
		}
		_, e = io.ReadFull(f, key[:])
		f.Close()
		if e != nil {
			return nil, e
		}
	}
	block, e := aes.NewCipher(key[:])
	if e != nil {
		return nil, e
	}
	box, e := cipher.NewGCM(block)
	if e != nil {
		return nil, e
	}
	n := box.NonceSize()
	if protect {
		iv := make([]byte, n)
		if _, e = io.ReadFull(rand.Reader, iv); e != nil {
			return nil, e
		}
		return box.Seal(iv, iv, data, nil), nil
	}
	if len(data) < n {
		return nil, errRulesSource
	}
	return box.Open(nil, data[:n], data[n:], nil)
}

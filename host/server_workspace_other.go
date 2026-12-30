//go:build !linux && !infin_router

package main

import (
	"errors"
	"os"
)

func lockServerDir(string) (*os.File, error) {
	return nil, errors.New("无头服务仅支持 Linux")
}

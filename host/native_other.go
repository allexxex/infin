//go:build !windows && !infin_router

package main

import (
	"context"
	"net/http"
)

func (s *server) startAppUpdater(context.Context) {}
func finishAppUpdate() error                      { return http.ErrNotSupported }

type nativeDesktop struct{}

func (s *server) studioSharing() bool { return false }

func (s *server) storedProbeNodes(names []string) ([]map[string]any, error) {
	return nil, errProbeNodes
}

func (s *server) serveNative(w http.ResponseWriter, _ *http.Request, _ string) {
	fail(w, 404, "接口不存在")
}

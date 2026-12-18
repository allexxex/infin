//go:build !windows && !infin_router

package main

import (
	"net/http"
	"net/url"
)

func appReleaseProxy(r *http.Request) (*url.URL, error) {
	return http.ProxyFromEnvironment(r)
}

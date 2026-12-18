//go:build windows && !infin_router

package main

import (
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Prefer an explicit process proxy. Go does not consult Windows Internet
// Settings on its own. Read the current user's manual HTTPS proxy for each
// request so a change in infin's own network mode is picked up. No PAC code
// or proxy auto-discovery is needed for these fixed GitHub destinations.
func appReleaseProxy(r *http.Request) (*url.URL, error) {
	if os.Getenv("HTTPS_PROXY") != "" {
		return http.ProxyFromEnvironment(r)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, "Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings", registry.QUERY_VALUE)
	if err != nil {
		return nil, nil
	}
	defer key.Close()
	enabled, _, _ := key.GetIntegerValue("ProxyEnable")
	if enabled == 0 {
		return nil, nil
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil {
		return nil, errAppNetwork
	}
	bypass, _, _ := key.GetStringValue("ProxyOverride")
	return appWindowsProxy(server, bypass, r.URL.Hostname())
}

func appWindowsProxy(server, bypass, host string) (*url.URL, error) {
	for _, pattern := range strings.Split(bypass, ";") {
		if ok, _ := path.Match(strings.ToLower(strings.TrimSpace(pattern)), strings.ToLower(host)); ok {
			return nil, nil
		}
	}
	if strings.Contains(server, "=") {
		var https string
		for _, spec := range strings.Split(server, ";") {
			key, val, _ := strings.Cut(spec, "=")
			if strings.EqualFold(strings.TrimSpace(key), "https") {
				https = val
				break
			}
		}
		if https == "" {
			return nil, nil
		}
		server = https
	}
	server = strings.TrimSpace(server)
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	u, err := url.Parse(server)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return nil, errAppNetwork
	}
	return u, nil
}

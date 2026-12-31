//go:build !infin_router

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
)

// This value identifies the console application. A core update must not change it.
const appVersion = "0.3.30"

var previewVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,6})\.(0|[1-9][0-9]{0,6})\.(0|[1-9][0-9]{0,6})$`)

type switchLog struct {
	Current, Previous managedRef
	VerifiedAt        int64
}

// Receipts are display hints, never executable paths or authorization to change
// versions. The local handoff verifies the archive and all files all over again.
func loadReceipt(file string, dst any) int64 {
	st, err := os.Lstat(file)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
		return 0
	}
	b, err := os.ReadFile(file)
	if err != nil || len(b) > 4096 || json.Unmarshal(b, dst) != nil {
		return 0
	}
	return st.ModTime().UnixMilli()
}

func releaseRecord(c *console, exe, configDir string, now int64) result {
	info := result{"app": appVersion}
	if c.version != "" {
		info["coreReadyAt"] = now
	}
	if configDir != "" && filepath.IsAbs(configDir) {
		var p managedPointer
		when := loadReceipt(filepath.Join(configDir, "infin", "cores", "current.json"), &p)
		if when > 0 && when <= now && managedVersion.MatchString(p.Current.Version) && managedHash.MatchString(p.Current.SHA256) {
			info["managedAt"], info["managedVersion"] = when, p.Current.Version
			if managedVersion.MatchString(p.Previous.Version) && managedHash.MatchString(p.Previous.SHA256) && p.Previous.Version != p.Current.Version {
				info["managedPrevious"] = p.Previous.Version
			}
		}
	}
	app := filepath.Dir(exe)
	dist := filepath.Dir(filepath.Dir(app))
	if filepath.Base(exe) != "infin-console.exe" || filepath.Base(app) != "app" || filepath.Base(filepath.Dir(app)) != "infin" || filepath.Base(dist) != "infin-Windows-"+appVersion {
		return info
	}
	var p switchLog
	when := loadReceipt(filepath.Join(filepath.Dir(dist), "infin-本地试用", "active.json"), &p)
	if when > 0 && p.VerifiedAt > 0 && p.VerifiedAt <= now && p.Current.Version == appVersion && managedHash.MatchString(p.Current.SHA256) {
		info["verifiedAt"] = p.VerifiedAt
		if previewVersion.MatchString(p.Previous.Version) && managedHash.MatchString(p.Previous.SHA256) && p.Previous.Version != appVersion {
			info["previous"] = p.Previous.Version
		}
	}
	return info
}

func installedVersions(c *console) result {
	exe, _ := os.Executable()
	configDir, _ := os.UserConfigDir()
	return releaseRecord(c, exe, configDir, time.Now().UnixMilli())
}

func (s *server) serviceState(state map[string]any) {
	s.gateway.mu.Lock()
	state["gateway"] = s.gateway.live != nil
	s.gateway.mu.Unlock()
	s.lab.mu.Lock()
	state["lab"] = s.lab.active != nil
	s.lab.mu.Unlock()
	state["mesh"] = s.mesh.running()
	state["httpsDebug"] = s.httpsDebug.running()
}

func (s *server) status() result {
	state := s.core.status()
	state["coreArch"] = runtime.GOARCH
	if s.headless != nil {
		record := s.headless.current.Load()
		state["revision"] = record.Revision
		state["serverResume"] = len(record.Runtime) > 0
		state["serverRestoreFailed"] = s.headless.restoreFailed.Load() && state["running"] == false
		state["serverPending"] = record.Pending
		if s.updates != nil {
			state["serverUpdate"] = s.updates.snapshot()
		}
	}
	s.serviceState(state)
	state["versions"] = s.versions
	if s.studioSharing() {
		state["share"] = true
	}
	return state
}

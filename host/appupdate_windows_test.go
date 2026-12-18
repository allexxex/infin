//go:build windows && !infin_router

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func waitAppPhase(t *testing.T, u *appUpdater, phase string) appUpdateView {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		u.mu.Lock()
		v := u.view
		u.mu.Unlock()
		if v.Phase == phase {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %s: %+v", phase, v)
		}
		time.Sleep(time.Millisecond * 5)
	}
}
func TestAppUpdateScheduleAndConsent(t *testing.T) {
	dir := t.TempDir()
	u := newAppUpdater(t.Context(), dir, dir, false)
	var checks, downloads atomic.Int32
	u.check = func(ctx context.Context, current string, msi bool) (*appRelease, error) {
		checks.Add(1)
		return &appRelease{Version: "99.0.1", Size: 42, Name: appPackageName("99.0.1", false)}, nil
	}
	cancelled := make(chan struct{})
	u.fetch = func(ctx context.Context, r *appRelease, dest string, progress func(int64)) error {
		downloads.Add(1)
		progress(18)
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	}
	if !u.view.Automatic {
		t.Fatal("expected automatic check")
	}
	u.mu.Lock()
	u.automatic(time.Now())
	u.mu.Unlock()
	v := waitAppPhase(t, u, "available")
	if downloads.Load() != 0 || checks.Load() != 1 || v.Version != "99.0.1" || v.CheckedAt <= 0 {
		t.Fatal(v)
	}
	u.mu.Lock()
	u.automatic(time.Now().Add(time.Hour * 23))
	u.mu.Unlock()
	if u.view.Phase != "available" {
		t.Fatal("too early")
	}
	if u.action(appUpdateRequest{Action: "download", Version: "99.0.2"}) == nil {
		t.Fatal("stale download")
	}
	u.mu.Lock()
	if err := u.beginDownload(); err != nil {
		t.Fatal(err)
	}
	u.mu.Unlock()
	for start := time.Now(); ; {
		u.mu.Lock()
		n := u.view.Received
		u.mu.Unlock()
		if n == 18 {
			break
		}
		if time.Since(start) > time.Second*4 {
			t.Fatal("no progress")
		}
		time.Sleep(time.Millisecond)
	}
	if u.action(appUpdateRequest{Action: "check"}) == nil {
		t.Fatal("check interrupted download")
	}
	if u.action(appUpdateRequest{Action: "cancel"}) != nil {
		t.Fatal("cancel")
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second * 4):
		t.Fatal("download not cancelled")
	}
	if v := waitAppPhase(t, u, "available"); v.Received != 0 {
		t.Fatal(v)
	}
	off := false
	if err := u.action(appUpdateRequest{Action: "auto", Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	next := newAppUpdater(t.Context(), dir, dir, false)
	if next.view.Automatic || next.view.CheckedAt != v.CheckedAt || next.release != nil {
		t.Fatal("settings did not persist, or trusted persisted release")
	}
	next.check = u.check
	next.mu.Lock()
	next.automatic(time.Now().Add(time.Hour * 25))
	next.mu.Unlock()
	if next.view.Phase != "idle" {
		t.Fatal("automatic check while disabled")
	}
	if err := next.action(appUpdateRequest{Action: "check"}); err != nil {
		t.Fatal(err)
	}
	waitAppPhase(t, next, "available")
	if checks.Load() != 2 || downloads.Load() != 1 {
		t.Fatal(checks.Load(), downloads.Load())
	}
}

func TestAppUpdateRequestScope(t *testing.T) {
	dir := t.TempDir()
	s := newServer("127.0.0.1:1234", &console{})
	s.desktop = true
	u := newAppUpdater(t.Context(), dir, dir, false)
	s.native.updates = u
	u.check = func(context.Context, string, bool) (*appRelease, error) { return nil, nil }
	send := func(data, token string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/desktop/app-update", strings.NewReader(data))
		r.Host = s.host
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}
	if send(`{"action":"check"}`, "wrong") != 401 {
		t.Fatal("unprotected endpoint")
	}
	if send(`{"action":"check","url":"https://example.invalid"}`, s.token) != 400 {
		t.Fatal("arbitrary URL")
	}
	if send(`{"action":"install","expectedPID":0}`, s.token) != 409 {
		t.Fatal("no verified package")
	}
	if send(`{"action":"check"}`, s.token) != 200 {
		t.Fatal("manual check")
	}
	waitAppPhase(t, u, "current")
	s.desktop = false
	if send(`{"action":"check"}`, s.token) != 404 {
		t.Fatal("non-desktop request")
	}
}

func TestAppUpdatePreservesProfile(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	path, err := nativePath()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := appUpdateDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = backupAppState(dir); err != nil {
		t.Fatal("empty first launch", err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	record := nativeRecord{Model: map[string]any{"profiles": []any{map[string]any{"name": "sample", "url": "https://fixture.invalid/sub"}}, "activeStrategy": 1, "policy": map[string]any{"port": 2080}}, Mode: 0}
	file, err := stageNative(path, &record)
	if err != nil {
		t.Fatal(err)
	}
	if err = commitNative(file, path); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(path)
	if err = backupAppState(dir); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "before-update.bin")
	data, err := os.ReadFile(backup)
	live, _ := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, data) || !bytes.Equal(live, data) || bytes.Contains(data, []byte("fixture.invalid")) {
		t.Fatal("plaintext or changed record")
	}
	stored, err := loadNative(backup)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(stored.Model)
	b, _ := json.Marshal(record.Model)
	if !bytes.Equal(a, b) {
		t.Fatal("missing profile details")
	}
}
func TestAppUpdateVerifyAgain(t *testing.T) {
	dir := t.TempDir()
	rel := &appRelease{Version: "99.0.1", Name: appPackageName("99.0.1", false), Size: 3, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("xyz")))}
	path := filepath.Join(dir, rel.Name)
	if err := os.WriteFile(path, []byte("xyz"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := checkedAppPackage(dir, rel)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("xyz"), 0600); err == nil {
		t.Fatal("verified file was writable during install")
	}
	f.Close()
	if err = os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = checkedAppPackage(dir, rel); err == nil {
		t.Fatal("file replaced after download")
	}
	rel.Name = "../file"
	if _, err = checkedAppPackage(dir, rel); err == nil {
		t.Fatal("unexpected package")
	}
}
func TestAppMsiReadOnly(t *testing.T) {
	path := os.Getenv("INFIN_TEST_APP_MSI")
	if path == "" {
		t.Skip("set INFIN_TEST_APP_MSI to an existing MSI")
	}
	version := os.Getenv("INFIN_TEST_MSI_VERSION")
	if err := checkAppMSI(path, version); err != nil {
		t.Fatal(err)
	}
	if checkAppMSI(path, version+".1") == nil {
		t.Fatal("accepted incorrect version")
	}
}

//go:build !infin_router

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersionsDistinctAndUntrusted(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "infin", "cores")
	handoff := filepath.Join(root, "infin-本地试用")
	for _, dir := range []string{cfg, handoff} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(root, "infin-Windows-"+appVersion, "infin", "app", "infin-console.exe")
	pin := strings.Repeat("a", 64)
	if err := managedWrite(cfg, managedPointer{managedRef{"1.14.9", pin}, managedRef{"1.14.8", pin}}); err != nil {
		t.Fatal(err)
	}
	c := &console{version: "1.14.9", enhanced: true}
	receipt := filepath.Join(handoff, "active.json")
	stamp := time.Now().UnixMilli()
	for _, p := range []string{"0.1.10", "../other", "0.2.1.a", "0.1.10/aa", appVersion} {
		b, _ := json.Marshal(switchLog{managedRef{appVersion, pin}, managedRef{p, pin}, stamp})
		if err := os.WriteFile(receipt, b, 0600); err != nil {
			t.Fatal(err)
		}
		data := releaseRecord(c, app, root, stamp+1000)
		if data["app"] != appVersion || data["verifiedAt"] != stamp || data["managedPrevious"] != "1.14.8" || data["managedVersion"] != "1.14.9" || (data["previous"] != nil) != (p == "0.1.10") {
			t.Fatal(data)
		}
		if raw, _ := json.Marshal(data); bytes.Contains(raw, []byte(pin)) || bytes.Contains(raw, []byte("infin-console")) {
			t.Fatal("leaked path or hash")
		}
	}
	if data := releaseRecord(c, "infin-console.exe", root, stamp+1); data["verifiedAt"] != nil {
		t.Fatal(data)
	}
	os.WriteFile(receipt, bytes.Repeat([]byte("x"), 5000), 0600)
	if data := releaseRecord(c, app, root, stamp+1); data["verifiedAt"] != nil {
		t.Fatal(data)
	}
}

func TestInterruptedCoreKeepsPointer(t *testing.T) {
	target, ext, exe, err := managedTarget()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	old := []byte("old")
	ref := managedRef{"1.14.8", fmt.Sprintf("%x", sha256.Sum256(old))}
	parent := filepath.Join(dir, ref.Version)
	if err = os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, exe)
	if err = os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	if err = managedWrite(dir, managedPointer{Current: ref}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"1.14.9", "1.15.0", "1.14.10-beta.1"} {
		name := "sing-box-" + v + "-" + target + ext
		payload := []byte("truncated")
		asset := managedAsset{name, managedRelease + v + "/" + name, "sha256:" + strings.Repeat("b", 64), 20000}
		downloads := 0
		client := &http.Client{Transport: managedStub(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() == managedLatest {
				meta, _ := json.Marshal(managedMetadata{Tag: "v" + v, Assets: []managedAsset{asset}})
				return &http.Response{StatusCode: 200, ContentLength: int64(len(meta)), Body: io.NopCloser(bytes.NewReader(meta))}, nil
			}
			downloads++
			return &http.Response{StatusCode: 200, ContentLength: 20000, Body: io.NopCloser(bytes.NewReader(payload))}, nil
		})}
		if p, _, err := managedRun(dir, true, false, client); err == nil || p != path {
			t.Fatal(v, p, err)
		}
		if (downloads == 1) != (v == "1.14.9") {
			t.Fatal(v, downloads)
		}
		var pointer managedPointer
		if loadReceipt(filepath.Join(dir, "current.json"), &pointer) == 0 || pointer.Current != ref {
			t.Fatal(pointer)
		}
		if files, _ := os.ReadDir(dir); len(files) != 2 {
			t.Fatal("leftover files", files)
		}
	}
}

//go:build windows && !infin_router

package main

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func appTestWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func appTestRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAppZIPRejectStructure(t *testing.T) {
	for _, test := range []string{"../infin.exe", "app/../infin.exe", "app\\infin-console.exe", "INFIN.EXE", "app/con", "/abs", "app/notices.exe", "infin.exe:stream", "copy", "dir", "link", "reparse", "missing", "oversize"} {
		t.Run(test, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "release.zip")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			z := zip.NewWriter(f)
			for i, name := range appZIPFiles {
				entry := &zip.FileHeader{Name: name, Method: zip.Deflate}
				body := "node"
				if i == 0 {
					switch test {
					case "copy":
						entry.Name = appZIPFiles[1]
					case "dir":
						entry.SetMode(os.ModeDir | 0755)
					case "link":
						entry.SetMode(os.ModeSymlink | 0777)
					case "reparse":
						entry.ExternalAttrs = 0x400
					case "missing":
						continue
					case "oversize":
						body = strings.Repeat("X", (2<<20)+1)
					default:
						entry.Name = test
					}
				}
				out, err := z.CreateHeader(entry)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = out.Write([]byte(body)); err != nil {
					t.Fatal(err)
				}
			}
			if err = errors.Join(z.Close(), f.Close()); err != nil {
				t.Fatal(err)
			}
			stage := t.TempDir()
			if err = unpackAppZIP(t.Context(), path, stage, "0.3.5"); !errors.Is(err, errAppLayout) {
				t.Fatalf("expected error, got %v", err)
			}
			if files, err := os.ReadDir(stage); err != nil || len(files) != 0 {
				t.Fatal("must reject unsafe archive before extraction")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := unpackAppZIP(ctx, "", "", "0.3.5"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAppZIPReplaceAndRestore(t *testing.T) {
	for _, locked := range []bool{false, true} {
		dir := t.TempDir()
		root, stage, backup := filepath.Join(dir, "应用"), filepath.Join(dir, "stage"), filepath.Join(dir, "backup")
		for _, name := range appZIPFiles {
			appTestWrite(t, filepath.Join(root, name), "old "+name)
			appTestWrite(t, filepath.Join(stage, name), "new "+name)
		}
		license := filepath.Join(root, "notices", "x-net-LICENSE.txt")
		if err := os.Chmod(license, 0400); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(backup, 0700); err != nil {
			t.Fatal(err)
		}
		user := []string{"profile.yaml", "app/profile.json", "notices/user.txt", "data/subscription.txt"}
		for _, n := range user {
			appTestWrite(t, filepath.Join(root, n), "user "+n)
		}
		check := func(prefix string) {
			t.Helper()
			for _, n := range appZIPFiles {
				if appTestRead(t, filepath.Join(root, n)) != prefix+n {
					t.Fatalf("wrong %s, locked=%v", n, locked)
				}
			}
			for _, n := range user {
				if appTestRead(t, filepath.Join(root, n)) != "user "+n {
					t.Fatalf("modified %s", n)
				}
			}
		}
		if locked {
			// Trigger failure at the last replacement. The complete preceding
			// set has to be restored without touching the locked launcher.
			h, err := lockAppPath(filepath.Join(root, "infin.exe"), false)
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			if err = swapAppFiles(root, stage, backup); err == nil || errors.Is(err, errAppRestore) {
				t.Fatalf("expected failed swap with successful rollback: %v", err)
			}
			if _, err = os.Stat(filepath.Join(stage, appZIPFiles[0])); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failure did not exercise rollback")
			}
		} else {
			if err := swapAppFiles(root, stage, backup); err != nil {
				t.Fatal(err)
			}
			check("new ")
			if err := os.Remove(filepath.Join(root, "infin.exe")); err != nil {
				t.Fatal(err)
			}
			if err := restoreAppFiles(root, backup); err != nil {
				t.Fatal(err)
			}
		}
		check("old ")
		if st, err := os.Stat(license); err != nil || st.Mode().Perm()&0200 != 0 {
			t.Fatal("read-only notice not restored")
		}
	}
}

func TestAppZIPRejectUnsafeStageAndTarget(t *testing.T) {
	tmp := t.TempDir()
	for _, name := range []string{"root", "stage", "backup"} {
		for _, file := range appZIPFiles {
			appTestWrite(t, filepath.Join(tmp, name, file), "existing")
		}
	}
	root, stage, backup := filepath.Join(tmp, "root"), filepath.Join(tmp, "stage"), filepath.Join(tmp, "backup")
	if err := swapAppFiles(root, stage, backup); err == nil {
		t.Fatal("overwrote backup")
	}
	if err := swapAppFiles(root, root, t.TempDir()); err == nil {
		t.Fatal("overwrote source")
	}
	if err := swapAppFiles(root, stage, root); err == nil {
		t.Fatal("overwrote application")
	}
	if err := os.Symlink(root, filepath.Join(tmp, "redirected")); err != nil {
		t.Log("symlinks unavailable")
		return
	}
	if err := swapAppFiles(filepath.Join(tmp, "redirected"), stage, t.TempDir()); err == nil {
		t.Fatal("followed root link")
	}
}

func TestAppZIPPreviewPreflight(t *testing.T) {
	delivery := filepath.Join(t.TempDir(), "交付")
	root := filepath.Join(delivery, "infin-Windows-"+appVersion, "infin")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if !isAppPreview(root) || isAppPreview(delivery) {
		t.Fatal("incorrect preview layout detection")
	}
	script := filepath.Join(delivery, "infin-本地试用", "Use-InfinPreview.ps1")
	appTestWrite(t, script, "# modified")
	const version = "109.2.1"
	if err := checkPreviewUpdate(root, version); err == nil {
		t.Fatal("untrusted script")
	}
	trusted := appTestRead(t, "../platforms/desktop/windows/Use-InfinPreview.ps1")
	appTestWrite(t, script, trusted)
	f, err := lockAppPath(script, false)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := appDigest(f)
	f.Close()
	if err != nil || sum != previewScriptSHA {
		t.Fatal("preview handoff digest differs from the embedded script")
	}
	if pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0); err == nil {
		if _, err = os.Stat(filepath.Join(pf, "PowerShell", "7", "pwsh.exe")); err == nil {
			err = withPreviewTools(root, version, func(target, shell, locked string) error {
				if locked != script || target != filepath.Join(delivery, "infin-Windows-"+version) || !filepath.IsAbs(shell) {
					t.Fatal("unexpected preview paths")
				}
				f, e := os.OpenFile(script, os.O_WRONLY, 0600)
				if e == nil {
					f.Close()
					t.Fatal("script was writable after verification")
				}
				return nil
			})
			if err != nil {
				t.Fatalf("valid handoff preflight failed: %v", err)
			}
		}
	}
	for _, bad := range []string{appVersion, "0.0.1", "../1.2.3", "1.2.3 -Rollback", "2.0.0-beta"} {
		if err := checkPreviewUpdate(root, bad); err == nil {
			t.Fatalf("unacceptable target %q", bad)
		}
	}
	appTestWrite(t, filepath.Join(delivery, "infin-Windows-"+version, "do-not-touch"), "keep")
	if err := checkPreviewUpdate(root, version); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("existing target should stop handoff: %v", err)
	}
}

// Optional end-to-end fixture for the actual release. Never execute the
// installer or the handoff script, and write only below t.TempDir().
func TestAppZIPRealPackage(t *testing.T) {
	archive := os.Getenv("INFIN_TEST_PORTABLE_ZIP")
	if archive == "" {
		t.Skip("set INFIN_TEST_PORTABLE_ZIP to a local portable ZIP")
	}
	version := os.Getenv("INFIN_TEST_ZIP_VERSION")
	if version == "" {
		version = "0.3.5"
	}
	ctx := t.Context()
	dir := t.TempDir()
	zipFile, err := lockAppPath(archive, false)
	if err != nil {
		t.Fatal(err)
	}
	defer zipFile.Close()
	sum, err := appDigest(zipFile)
	if err != nil {
		t.Fatal(err)
	}
	if err = unpackAppZIP(ctx, archive, t.TempDir(), "1.0.1"); err == nil || !strings.Contains(err.Error(), "版本") {
		t.Fatalf("wrong version: %v", err)
	}
	target := filepath.Join(dir, "infin-Windows-"+version)
	if err = createPreviewDelivery(ctx, target, archive, version, strings.Repeat("0", 64)); err == nil {
		t.Fatal("invalid archive digest accepted")
	}
	if err = createPreviewDelivery(ctx, target, archive, version, sum); err != nil {
		t.Fatal(err)
	}
	if err = createPreviewDelivery(ctx, target, archive, version, sum); err == nil {
		t.Fatal("overwrote existing version")
	}
	manifest := appTestRead(t, filepath.Join(target, "SHA256SUMS.txt"))
	if !strings.Contains(manifest, sum+"  "+appPackageName(version, false)) || strings.Count(manifest, "\n") != len(appZIPFiles)+1 {
		t.Fatal("incomplete receipt")
	}
	stage := filepath.Join(target, "infin")
	root, backup := t.TempDir(), t.TempDir()
	for _, name := range appZIPFiles {
		appTestWrite(t, filepath.Join(root, name), "old-"+name)
	}
	appTestWrite(t, filepath.Join(root, "profile.conf"), "preserved")
	if err = swapAppFiles(root, stage, backup); err != nil {
		t.Fatal(err)
	}
	if actual, err := appFileVersion(filepath.Join(root, "infin.exe")); err != nil || actual != version {
		t.Fatalf("unexpected app version %q, %v", actual, err)
	}
	if err = restoreAppFiles(root, backup); err != nil {
		t.Fatal(err)
	}
	if appTestRead(t, filepath.Join(root, "profile.conf")) != "preserved" || appTestRead(t, filepath.Join(root, "infin.exe")) != "old-infin.exe" {
		t.Fatal("incomplete rollback")
	}
}

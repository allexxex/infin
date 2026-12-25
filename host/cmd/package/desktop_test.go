package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"debug/buildinfo"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

func TestDesktopArguments(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("INFIN_SING_BOX_SOURCE", "")
	t.Setenv("INFIN_MENU_DIR", "untrusted-old-menus")
	if err := execute([]string{"desktop", "--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatal(err)
	}
	for _, args := range []string{"destkop", "desktop --unknown", "desktop linux", "desktop --platform darwin", "desktop --platform linux", "desktop --platform macos"} {
		if err := execute(strings.Fields(args)); err == nil || errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%q must fail before opening console files, got %v", args, err)
		}
	}
}

func TestDesktopKeepsExistingReleasesAndDiscardsFailedStages(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "infin-desktop-darwin-arm64.tar.gz")
	if err := os.WriteFile(old, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := desktop([]string{"--platform", "windows", "--out", root}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatal(err)
	}
	if err := desktop([]string{"--platform", "windows", "--windows-dir", root, "--out", filepath.Join(root, "new")}); err == nil {
		t.Fatal("missing desktop accepted")
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 1 || files[0].Name() != filepath.Base(old) {
		t.Fatalf("staged files leaked: %v %v", files, err)
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != "previous" {
		t.Fatal("previous release changed")
	}
}

func TestDesktopAssetsAndNotices(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "empty"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{".", "..", "../outside", "empty"} {
		if _, err := asset(root, file); err == nil {
			t.Fatalf("accepted %q", file)
		}
	}
	t.Chdir("../..")
	if !slices.Contains(commonNotices, "Go-additional-LICENSES.txt") {
		t.Fatal("missing transitive Go licenses")
	}
	for _, name := range slices.Concat(commonNotices, []string{"THIRD-PARTY.md", "GPLv3.txt", "sing-box-LICENSE.txt"}) {
		if _, err := license(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDesktopCoreValidation(t *testing.T) {
	info := &buildinfo.BuildInfo{Path: corePath, Settings: []debug.BuildSetting{
		{Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "arm"}, {Key: "GOARM", Value: "7"},
		{Key: "CGO_ENABLED", Value: "0"}, {Key: "-buildmode", Value: "exe"},
		{Key: "-tags", Value: "with_infin,with_quic,with_clash_api"},
	}}
	if err := checkPayload(info, "linux", "armv7", corePath); err != nil {
		t.Fatal(err)
	}
	if checkPayload(info, "linux", "armv7", consolePath) == nil {
		t.Fatal("accepted core as console")
	}
	for _, tc := range []struct {
		index int
		value string
	}{
		{0, "darwin"}, {1, "arm64"}, {2, "6"}, {3, "1"}, {4, "c-shared"},
		{5, "with_quic,with_clash_api"}, {5, "with_infin_extra,with_quic,with_clash_api"},
		{5, "with_infin,with_clash_api"}, {5, "with_infin,with_quic"},
	} {
		copy := *info
		copy.Settings = slices.Clone(info.Settings)
		copy.Settings[tc.index].Value = tc.value
		if checkPayload(&copy, "linux", "armv7", corePath) == nil {
			t.Errorf("accepted %v", tc)
		}
	}
	if checkWindows([]byte("wrong"), "app/sing-box.exe") == nil || checkLinux([]byte("wrong"), "amd64", consolePath) == nil {
		t.Fatal("accepted corrupt executable")
	}
}

// Verify Windows separately without requiring a Linux or macOS toolchain.
func TestDesktopWindowsArchive(t *testing.T) {
	root := os.Getenv("INFIN_PACKAGE_TEST_WINDOWS")
	if root == "" {
		t.Skip("set INFIN_PACKAGE_TEST_WINDOWS to the portable directory")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir("../..")
	const service = "app/infin-tun-service.exe"
	image, err := asset(root, service)
	if err != nil {
		t.Fatal(err)
	}
	image[len(image)-1] ^= 1
	if err := checkWindows(image, service); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected rejection of a modified service, got %v", err)
	}
	out := filepath.Join(t.TempDir(), "windows")
	if err := desktop([]string{"--platform", "windows", "--windows-dir", root, "--out", out}); err != nil {
		t.Fatal(err)
	}
	const name = "infin-windows-x64.zip"
	data, err := os.ReadFile(filepath.Join(out, name))
	if err != nil {
		t.Fatal(err)
	}
	verifyEntries(t, name, data, 21)
}

// Optional real-binary regression. Build in a private temp directory only.
// Inputs are trusted build outputs. No guest programs are executed.
func TestDesktopRealArchives(t *testing.T) {
	bin, cores, kit := os.Getenv("INFIN_PACKAGE_TEST_BIN"), os.Getenv("INFIN_PACKAGE_TEST_CORES"), os.Getenv("INFIN_PACKAGE_TEST_KIT")
	if bin == "" && cores == "" && kit == "" {
		t.Skip("set INFIN_PACKAGE_TEST_{BIN,CORES,KIT} to run the full packaging test")
	}
	for _, dir := range []string{bin, cores, kit} {
		if !filepath.IsAbs(dir) {
			t.Fatal("all three absolute test paths required")
		}
	}
	t.Chdir("../..")
	t.Setenv("INFIN_MENU_DIR", t.TempDir())
	out := filepath.Join(t.TempDir(), "all")
	if err := desktop([]string{"--offline", "--bin", bin, "--linux-cores", cores, "--macos-kit", kit, "--out", out}); err != nil {
		t.Fatal(err)
	}
	expected := map[string]int{
		"infin-windows-x64.zip": 21, "infin-desktop-linux-amd64.tar.gz": 20,
		"infin-desktop-linux-arm64.tar.gz": 20, "infin-desktop-linux-armv7.tar.gz": 20,
		filepath.Base(kit) + ".tar.gz": 25,
	}
	files, err := os.ReadDir(out)
	if err != nil || len(files) != len(expected)+1 {
		t.Fatalf("wrong archive set: %v %v", files, err)
	}
	var sums strings.Builder
	for _, file := range files {
		if file.Name() == "SHA256SUMS.txt" {
			continue
		}
		n := expected[file.Name()]
		if n == 0 {
			t.Fatalf("unexpected archive %s", file.Name())
		}
		data, err := os.ReadFile(filepath.Join(out, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), file.Name())
		verifyEntries(t, file.Name(), data, n)
	}
	manifest, err := os.ReadFile(filepath.Join(out, "SHA256SUMS.txt"))
	if err != nil || sums.String() != string(manifest) {
		t.Fatal("invalid desktop checksums")
	}
}

func verifyEntries(t *testing.T, name string, data []byte, count int) {
	t.Helper()
	files := map[string]os.FileMode{}
	if strings.HasSuffix(name, ".zip") {
		r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range r.File {
			files[f.Name] = f.Mode()
			if !f.Mode().IsRegular() {
				t.Fatal(f.Name)
			}
		}
		for _, entry := range []string{"infin.exe", "app/infin-console.exe", "app/infin-tun-service.exe", "app/sing-box.exe", "app/WebView2Loader.dll", "notices/THIRD-PARTY.md"} {
			if files[entry] == 0 {
				t.Fatal("missing " + entry)
			}
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		defer gz.Close()
		stream := tar.NewReader(gz)
		prefix := strings.TrimSuffix(name, ".tar.gz") + "/"
		for {
			h, err := stream.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(h.Name, prefix) || h.Typeflag != tar.TypeReg || h.Size == 0 || strings.Contains(h.Name, "..") {
				t.Fatal(h.Name)
			}
			files[strings.TrimPrefix(h.Name, prefix)] = os.FileMode(h.Mode)
		}
		executables := []string{"infin", "infin-tray.py", "infin-console", "sing-box"}
		if strings.Contains(name, "-macos-local") {
			executables = []string{"Build.command", "build.sh", "payload/arm64/infin-console", "payload/x86_64/infin-console", "payload/arm64/sing-box", "payload/x86_64/sing-box"}
		}
		for _, entry := range executables {
			if files[entry] != 0755 {
				t.Errorf("%s missing executable %s", name, entry)
			}
		}
	}
	if files["notices/Go-additional-LICENSES.txt"] != 0644 || len(files) != count {
		t.Fatalf("unexpected layout in %s: %d entries", name, len(files))
	}
}

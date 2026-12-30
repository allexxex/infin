//go:build linux && !infin_router

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestServerInstallArchive(t *testing.T) {
	member := func(name string) tar.Header {
		mode, _ := serverMember(name)
		return tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, Size: 1}
	}
	console, core := member("infin-console"), member("sing-box")
	pack := func(headers ...tar.Header) []byte {
		var data bytes.Buffer
		gz := gzip.NewWriter(&data)
		w := tar.NewWriter(gz)
		for _, h := range headers {
			if err := w.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if h.Size > 0 {
				if _, err := w.Write([]byte{1}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if w.Close() != nil || gz.Close() != nil {
			t.Fatal("test fixture")
		}
		return data.Bytes()
	}
	ok := pack(console, core, member("README.md"), member("infin-server"), member("third-party/GPLv3.txt"))
	dir := t.TempDir()
	if err := unpackServerPair(t.Context(), bytes.NewReader(ok), dir); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal("installed scripts or notices")
	}
	if _, err := serverPairSeal(t.Context(), dir, "1.2.3"); err == nil {
		t.Fatal("non-ELF binaries")
	}
	badPerm := console
	badPerm.Mode = 04755
	link := tar.Header{Typeflag: tar.TypeSymlink, Name: "infin-console", Linkname: "sing-box", Mode: 0755}
	corrupt := bytes.Clone(ok)
	corrupt[len(corrupt)-8] ^= 1
	for k, b := range [][]byte{
		pack(console), pack(console, core, core), pack(badPerm, core), pack(link, core),
		pack(console, core, member("../unsafe")), pack(console, core, member("third-party/unknown-LICENSE.txt")),
		ok[:len(ok)-5], append(bytes.Clone(ok), ok...), corrupt,
	} {
		if err := unpackServerPair(t.Context(), bytes.NewReader(b), t.TempDir()); err == nil {
			t.Fatalf("accepted invalid bundle %d", k)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := unpackServerPair(ctx, bytes.NewReader(ok), t.TempDir()); err == nil {
		t.Fatal("cancelled extraction")
	}
}

func TestServerInstallLockAndPointer(t *testing.T) {
	root := t.TempDir()
	if p, err := readServerPointer(root, serverCurrent); err != nil || p != "base" {
		t.Fatal(p, err)
	}
	if _, err := readServerPointer(root, serverPrevious); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := readServerPointer(root, "../other"); err == nil {
		t.Fatal("unexpected marker name")
	}
	lock, err := serverInstallLock(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := activateServerUpdate(root, "1.2.3"); err == nil {
		t.Fatal("concurrent writer")
	}
	if err := rollbackServerUpdate(root); err == nil {
		t.Fatal("concurrent rollback")
	}
	lock.Close()
	if err := os.Chmod(root, 0777); err != nil {
		t.Fatal(err)
	}
	if f, err := serverInstallLock(root); err == nil {
		f.Close()
		t.Fatal("writable installation")
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, serverCurrent)
	for _, s := range []string{"1.2.3", "../1.2.3\n", "99999999.2.3\n", "1.2.3\nbase\n", "v1.2.3\n"} {
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readServerPointer(root, serverCurrent); err == nil {
			t.Fatalf("accepted marker %q", s)
		}
	}
	if err := os.WriteFile(path, []byte("1.2.3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(root, serverPrevious)); err != nil {
		t.Fatal(err)
	}
	if _, err := readServerPointer(root, serverPrevious); err == nil {
		t.Fatal("symlinked marker")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, serverReleases)); err != nil {
		t.Fatal(err)
	}
	if err := stageServerUpdate(t.Context(), path, root, "1.2.4"); err == nil {
		t.Fatal("symlinked releases")
	}
	if err := activateServerUpdate(root, "1.2.2"); err == nil {
		t.Fatal("silent downgrade")
	}
	if p, err := readServerPointer(root, serverCurrent); err != nil || p != "1.2.3" {
		t.Fatal("active slot changed")
	}
}

// Optional end-to-end test. Supply the trusted, same-architecture tar.gz built
// from this checkout; the real programs are run only with version arguments.
func TestServerInstallPackagedPair(t *testing.T) {
	archive := os.Getenv("INFIN_TEST_SERVER_ARCHIVE")
	if archive == "" {
		t.Skip("set INFIN_TEST_SERVER_ARCHIVE to the trusted build")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	must(stageServerUpdate(t.Context(), archive, root, serverVersion))
	if _, err := os.Lstat(filepath.Join(root, serverCurrent)); !os.IsNotExist(err) {
		t.Fatal("staging activated update")
	}
	fresh := filepath.Join(root, serverReleases, serverVersion)
	if err := verifyServerVersions(t.Context(), fresh, "9999999.0.0"); err == nil {
		t.Fatal("version mismatch")
	}
	for _, name := range []string{"infin-console", "sing-box"} {
		source, err := os.Open(filepath.Join(fresh, name))
		must(err)
		target, err := os.OpenFile(filepath.Join(root, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		must(err)
		_, err = io.Copy(target, source)
		must(err)
		must(source.Close())
		must(target.Close())
	}
	must(activateServerUpdate(root, serverVersion))
	check := func(current, previous string) {
		t.Helper()
		for name, want := range map[string]string{serverCurrent: current, serverPrevious: previous} {
			got, err := readServerPointer(root, name)
			if err != nil || got != want {
				t.Fatalf("marker %s: %q %v, expected %s", name, got, err, want)
			}
		}
	}
	check(serverVersion, "base")
	must(rollbackServerUpdate(root))
	check("base", serverVersion)
	f, err := os.OpenFile(filepath.Join(fresh, "sing-box"), os.O_APPEND|os.O_WRONLY, 0)
	must(err)
	_, err = f.Write([]byte("x"))
	must(err)
	must(f.Close())
	if err = activateServerUpdate(root, serverVersion); err == nil {
		t.Fatal("activated corrupt staging area")
	}
	if err = rollbackServerUpdate(root); err == nil {
		t.Fatal("selected corrupt rollback target")
	}
	check("base", serverVersion)
}

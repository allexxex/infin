// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"bytes"
	"infin.local/console/internal/meshwire"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIdentity(t *testing.T) {
	root := t.TempDir()
	var out, log bytes.Buffer
	code := func(file string) string {
		out.Reset()
		log.Reset()
		if err := execute(t.Context(), []string{"-code", "-identity", filepath.Join(root, file)}, &out, &log); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(log.String(), "infin1:") {
			t.Fatal("code in logs")
		}
		return strings.TrimSpace(out.String())
	}
	a := code("one")
	if a != code("one") || a == code("two") {
		t.Fatal("unstable or shared identity")
	}
	inv, e := meshwire.Parse(a)
	if e != nil || !inv.Address.Addr().IsLoopback() {
		t.Fatal("bad default")
	}
	if e = os.WriteFile(filepath.Join(root, "one"), []byte("short"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = credentials(filepath.Join(root, "one")); e == nil {
		t.Fatal("corrupt file overwritten")
	}
}
func TestExplicitPublicAddress(t *testing.T) {
	root := t.TempDir()
	for _, v := range []string{"0.0.0.0:51821", "10.0.0.1:51821", "127.0.0.1:51821", "1.1.1.1:80", "name.invalid:65536"} {
		if e := execute(t.Context(), []string{"-identity", filepath.Join(root, "unused"), "-public", v, "-code"}, &bytes.Buffer{}, &bytes.Buffer{}); e == nil {
			t.Fatal("accepted non-public listener")
		}
	}
}

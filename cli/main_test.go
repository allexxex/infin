package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("INFIN_TEST_STUB") == "client" {
		os.Setenv("INFIN_TEST_STUB", "mock")
		main()
		return
	}
	if os.Getenv("INFIN_TEST_STUB") == "mock" {
		if len(os.Args) == 3 && os.Args[1] == "version" && os.Args[2] == "-n" {
			fmt.Println("1.14.9")
			os.Exit(0)
		}
		if len(os.Args) == 4 && os.Args[2] == "-c" && os.Args[3] == os.Getenv("INFIN_CONFIG") {
			switch os.Args[1] {
			case "check":
				fmt.Fprintln(os.Stderr, "private-token")
				fmt.Println("private-token")
				if os.Getenv("BAD_CONF") == "yes" {
					os.Exit(1)
				}
				os.Exit(0)
			case "run":
				os.Exit(0)
			}
		}
		if len(os.Args) >= 3 && os.Args[len(os.Args)-2] == "is-active" && os.Args[len(os.Args)-1] == "infin.service" {
			fmt.Println("active")
			os.Exit(0)
		}
		os.Exit(8)
	}
	os.Exit(m.Run())
}
func invoke(a ...string) (int, string) {
	var buf bytes.Buffer
	n := cli(a, &buf, &buf)
	return n, buf.String()
}
func TestStatusAndCheck(t *testing.T) {
	tmp := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctl := "systemctl"
	if filepath.Ext(self) == ".exe" {
		ctl += ".exe"
	}
	dst := filepath.Join(tmp, ctl)
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(dst, data, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tmp)
	t.Setenv("INFIN_CORE", self)
	t.Setenv("INFIN_CONFIG", filepath.Join(tmp, "有 空格.json"))
	t.Setenv("INFIN_TEST_STUB", "mock")
	if err = os.WriteFile(os.Getenv("INFIN_CONFIG"), []byte("private-token"), 0600); err != nil {
		t.Fatal(err)
	}
	n, s := invoke("status", "--json", "--user")
	var st report
	if json.Unmarshal([]byte(s), &st) != nil || n != 0 || st.Unit != "infin.service" || st.Scope != "user" || st.State != "active" || !st.Readable || st.CoreVersion != "1.14.9" || strings.Contains(s, "private-token") {
		t.Fatal(s)
	}
	for _, bad := range []string{"no", "yes"} {
		t.Setenv("BAD_CONF", bad)
		n, s = invoke("check", "--json")
		var obj map[string]any
		if json.Unmarshal([]byte(s), &obj) != nil || obj["ok"] != (bad == "no") || (n == 0) != (bad == "no") || strings.Contains(s, "private-token") {
			t.Fatal(s)
		}
	}
	if n, _ = invoke("check", "--config", tmp); n != 1 {
		t.Fatal(n)
	}
	if n, _ = invoke("check", "--core", filepath.Join(tmp, "absent")); n != 1 {
		t.Fatal(n)
	}
}
func TestRejectUnsafeArgs(t *testing.T) {
	for _, v := range [][]string{{"restart", "--core", "binary"}, {"start", "other.service"}, {"stop", "--config", "fake"}, {"run", "--json"}, {"--wrong"}, {"install"}, {"run", "--user"}} {
		if n, _ := invoke(v...); n != 2 {
			t.Fatal(v, n)
		}
	}
	if !reflect.DeepEqual(systemctlArgs("stop", true), []string{"--no-ask-password", "--no-pager", "--user", "stop", "infin.service"}) {
		t.Fatal("unit scope")
	}
	if !reflect.DeepEqual(systemctlArgs("start", false), []string{"--no-ask-password", "--no-pager", "start", "infin.service"}) {
		t.Fatal("system unit scope")
	}
}
func TestHelpVersion(t *testing.T) {
	for _, v := range [][]string{{"--help"}, {"--version"}, {"help"}, {"version", "--json"}, {"--json", "version"}} {
		if n, s := invoke(v...); n != 0 || len(s) == 0 {
			t.Fatal(n, s)
		}
	}
}
func TestIdentity(t *testing.T) {
	if n, s := invoke("version"); n != 0 || s != "infin CLI "+version+"\n" {
		t.Fatal(n, s)
	}
	_, s := invoke("help")
	for _, term := range []string{"∞", "infin <命令>", "INFIN_CORE", "INFIN_CONFIG", "infin.service",
		"Smart", "./infin-console --core ./sing-box --profile ./infin-runtime.json --check-profile",
		"./infin-console --core ./sing-box --profile ./infin-runtime.json\n"} {
		if !strings.Contains(s, term) {
			t.Fatalf("missing help text %q", term)
		}
	}
}
func TestVisiblePids(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "123")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "exe")
	if err := os.WriteFile(target, []byte("binary"), 0700); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pids(target, root), []int{123}) {
		t.Fatal("wrong process")
	}
}

func TestRunWithTrustedStub(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "测试 前台 config.json")
	if err = os.WriteFile(name, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	// Use a subprocess since exec(2) intentionally replaces the foreground caller on Linux.
	cmd := exec.Command(self, "run", "--config", name, "--core", self)
	cmd.Env = append(os.Environ(), "INFIN_TEST_STUB=client", "INFIN_CONFIG="+name)
	if output, err := cmd.CombinedOutput(); err != nil || len(output) != 0 {
		t.Fatalf("foreground handoff failed %v %q", err, output)
	}
}

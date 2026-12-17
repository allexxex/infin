// Standalone tests: go test -race mobile_link.go mobile_link_test.go
package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestInfinFeedHelper(t *testing.T) {
	if os.Getenv("INFIN_MOBILE_TEST_CHILD") != "child" {
		return
	}
	if os.Getenv("INFIN_ANDROID_LINK") != "1" {
		os.Exit(20)
	}
	b := bufio.NewScanner(os.Stdin)
	for b.Scan() {
		_, _ = os.Stdout.WriteString(b.Text() + "\n")
		if b.Text() == `{"kind":"other"}` {
			os.Exit(0)
		}
	}
	os.Exit(25)
}

func TestInfinFeedSequence(t *testing.T) {
	var m mobileFeed
	if string(m.snapshot()) != "{}\n" {
		t.Fatal("startup")
	}
	m.update(1, json.RawMessage("{ \n\"kind\" : \"ethernet\"}"))
	m.update(1, []byte(`{"kind":"wifi"}`))
	if string(m.snapshot()) != "{\"kind\":\"ethernet\"}\n" {
		t.Fatal("reordered")
	}
	c := exec.Command(os.Args[0], "-test.run=^TestInfinFeedHelper$")
	c.Env = append(os.Environ(), "INFIN_MOBILE_TEST_CHILD=child")
	done := make(chan struct{})
	out, e := c.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = m.start(c, done); e != nil {
		t.Fatal(e)
	}
	defer close(done)
	defer c.Process.Kill()
	response := make(chan string, 10)
	go func() {
		b := bufio.NewScanner(out)
		for b.Scan() {
			response <- b.Text()
		}
		close(response)
	}()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-response:
			if got != want {
				t.Fatal("want", want, "got", got)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("missing update")
		}
	}
	expect(`{"kind":"ethernet"}`)
	m.update(2, []byte(`{"kind":"cellular"}`))
	expect(`{"kind":"cellular"}`)
	m.update(3, nil)
	expect("{}")
	m.update(4, []byte(`{"kind":"other"}`))
	expect(`{"kind":"other"}`)
	if err := c.Wait(); err != nil {
		t.Fatal(err)
	}
}
func TestInfinFeedGuards(t *testing.T) {
	var m mobileFeed
	for i, raw := range []string{"[1]", strings.Repeat(" ", 4000), "{", "{}\n{}", "false"} {
		m.update(uint64(i+1), []byte(raw))
		if string(m.snapshot()) != "{}\n" {
			t.Fatal("unsafe frame")
		}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInfinFeedHelper$")
	cmd.Stdin = strings.NewReader("test")
	if m.start(cmd, make(chan struct{})) == nil {
		t.Fatal("took ownership of another input")
	}
	missing := exec.Command("absent-infin-test-child.invalid")
	if m.start(missing, make(chan struct{})) == nil || len(m.active) != 0 {
		t.Fatal("leaked subscription after failed start")
	}
}

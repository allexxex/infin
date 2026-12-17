package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type resourceTransport func(*http.Request) (*http.Response, error)

func (f resourceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCheckedRuleMirror(t *testing.T) {
	core := os.Getenv("INFIN_TEST_CORE")
	if core == "" {
		t.Skip("missing test core")
	}
	const url = "https://resources.example.org/a?token=private-credential"
	const source = `{"version":3,"rules":[{"domain_suffix":["assumed.invalid","local.example"]}]}`
	dir := t.TempDir()
	file := filepath.Join(dir, "raw.json")
	path := filepath.Join(dir, "out.srs")
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(core, "rule-set", "compile", "-o", path, file).Run(); err != nil {
		t.Fatal(err)
	}
	srs, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"source", "binary"} {
		t.Run(format, func(t *testing.T) {
			data := []byte(source)
			if format == "binary" {
				data = srs
			}
			root := t.TempDir()
			store := &ruleStore{core: core}
			store.init(root)
			var mode int
			client := &http.Client{Transport: resourceTransport(func(r *http.Request) (*http.Response, error) {
				payload := data
				code := 200
				switch mode {
				case 1:
					if r.Header.Get("If-None-Match") != `"ver1"` {
						t.Error("etag lost")
					}
					code = 304
					payload = nil
				case 2:
					return nil, errors.New("offline")
				case 3:
					payload = []byte(`{"version":3,"rules":[]}`)
				case 4:
					payload = []byte(`{"version":3,"rules":[{"bogus_type":"never"}]}`)
				case 5:
					payload = data[:len(data)-4]
				case 6:
					code = 403
				case 7:
					payload = nil
				}
				return &http.Response{StatusCode: code, Header: http.Header{"Etag": []string{`"ver1"`}}, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})}
			read := func(id string) (ruleSnapshot, error) { return store.refresh(t.Context(), client, id, format, "Data") }
			snap, err := read(url)
			if err != nil || !snap.Status.Stored || snap.Status.ChangedAt <= 0 || !bytes.Equal(data, snap.Body) {
				t.Fatalf("initial check %v %+v", err, snap.Status)
			}
			files, _ := store.files()
			encrypted, _ := os.ReadFile(files[0].path)
			if bytes.Contains(encrypted, data) || bytes.Contains(encrypted, []byte("private-credential")) {
				t.Fatal("plaintext")
			}
			store = &ruleStore{core: core}
			store.init(root)
			for mode = 1; mode <= 7; mode++ {
				current, err := read(url)
				if err != nil || current.Status.Fallback != (mode >= 2) || current.Status.ChangedAt != snap.Status.ChangedAt || !bytes.Equal(data, current.Body) {
					t.Fatalf("recovery mode %d: %v, %+v", mode, err, current.Status)
				}
			}
			mode = 2
			if _, err := read(url + "2"); err == nil {
				t.Error("served cache to different URL")
			}
			meta, _ := json.Marshal(store.snapshot(false))
			if strings.Contains(string(meta), "private-credential") || strings.Contains(string(meta), "assumed.invalid") {
				t.Fatal("sensitive metadata")
			}
			encrypted[len(encrypted)/2] ^= 0xff
			if os.WriteFile(files[0].path, encrypted, 0600) != nil {
				t.Fatal("fixture")
			}
			if _, err := read(url); err == nil {
				t.Fatal("tamper accepted")
			}
			if state := store.snapshot(true); state["files"] != 0 {
				t.Error("clear failed")
			}
			if _, err := read(url); err == nil {
				t.Fatal("empty read")
			}
		})
	}
}
func TestCacheDeletionDiscardsPending(t *testing.T) {
	const link = "https://feed.example.org/rules.json"
	store := &ruleStore{}
	store.init(t.TempDir())
	ready, resume := make(chan struct{}), make(chan struct{})
	client := &http.Client{Transport: resourceTransport(func(r *http.Request) (*http.Response, error) {
		close(ready)
		<-resume
		return nil, errors.New("failed")
	})}
	done := make(chan struct{})
	go func() { defer close(done); _, _ = store.refresh(t.Context(), client, link, "source", "data") }()
	<-ready
	store.snapshot(true)
	close(resume)
	<-done
	if len(store.book) != 0 {
		t.Fatal("in-flight data survived clear")
	}
}

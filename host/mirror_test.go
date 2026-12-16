package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestGuardRemote(t *testing.T) {
	var doc configRequest
	err := json.Unmarshal([]byte(`{"config":{"route":{"rule_set":[{"tag":"bad","url":"https://127.0.0.1/rules","type":"remote","format":"source"}]}}}`), &doc)
	if err != nil {
		t.Fatal(err)
	}
	if target, err := prepare(doc); err == nil {
		target.dispose()
		t.Fatal("private URL accepted")
	}
}
func TestPublicRules(t *testing.T) {
	path := os.Getenv("INFIN_TEST_CORE")
	if path == "" || os.Getenv("INFIN_TEST_PUBLIC_DOH") != "1" {
		t.Skip("opt-in public sample only")
	}
	prev := subscriptionDoH
	subscriptionDoH = true
	defer func() { subscriptionDoH = prev }()
	var req configRequest
	d := json.NewDecoder(strings.NewReader(`{"config":{"outbounds":[{"type":"direct","tag":"DIRECT"}],"route":{"final":"DIRECT","rules":[{"rule_set":"Github","outbound":"DIRECT","action":"route"}],"rule_set":[{"tag":"Github","type":"remote","format":"binary","url":"https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-github.srs","update_interval":"1h","http_client":{"detour":"DIRECT"}}]}}}`))
	d.UseNumber()
	if err := d.Decode(&req); err != nil {
		t.Fatal(err)
	}
	core, err := prepare(req)
	if err != nil {
		t.Fatal(err)
	}
	defer core.dispose()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := core.command(ctx, path, "run")
	var buf bytes.Buffer
	cmd.Stderr = &buf
	cmd.Stdout = &buf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ch := make(chan error, 1)
	go func() { ch <- cmd.Wait() }()
	for {
		select {
		case <-ch:
			log := regexp.MustCompile("[a-f0-9]{24,}").ReplaceAllString(buf.String(), "<secret>")
			t.Fatalf("rules failed %.450s", log)
		case <-time.After(150 * time.Millisecond):
			if _, err := core.call(ctx, "GET", "/proxies", nil); err == nil {
				signalChild(cmd)
				select {
				case <-ch:
				case <-time.After(4 * time.Second):
					cancel()
					<-ch
				}
				return
			}
		}
	}
}

package main

import "testing"

func TestVMessWSRuntimeSecurity(t *testing.T) {
	for _, tc := range []struct {
		kind, transport string
		tls             bool
		security, want  string
	}{
		{"vmess", "ws", true, "auto", "aes-128-gcm"},
		{"vmess", "ws", true, "", "aes-128-gcm"},
		{"vmess", "ws", true, "zero", "zero"},
		{"vmess", "ws", true, "none", "none"},
		{"vmess", "ws", true, "chacha20-poly1305", "chacha20-poly1305"},
		{"vmess", "ws", false, "auto", "auto"},
		{"vmess", "grpc", true, "auto", "auto"},
		{"vless", "ws", true, "auto", "auto"},
	} {
		node := map[string]any{"tag": "test", "type": tc.kind, "tls": map[string]any{"enabled": tc.tls}, "transport": map[string]any{"type": tc.transport}}
		if tc.security != "" {
			node["security"] = tc.security
		}
		source := []any{node}
		config := map[string]any{"outbounds": source}
		p := newPool()
		err := p.configure(config, nil)
		p.cancel()
		if err != nil {
			t.Fatal(err)
		}
		if got := asMap(arr(config["outbounds"])[0])["security"]; got != tc.want {
			t.Fatalf("%+v: got %v", tc, got)
		}
		if original, _ := asMap(source[0])["security"].(string); original != tc.security {
			t.Fatal("modified subscription")
		}
	}
}

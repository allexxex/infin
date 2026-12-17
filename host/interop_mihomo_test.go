//go:build !infin_router

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// A separate implementation both speaks each upstream protocol and parses
// its own listener configuration. All listeners and destinations are bound
// to loopback. The peer can reach only the ephemeral echo port. Do not
// capture stdout or report config text (it contains temporary credentials).
func TestInteropMihomo(t *testing.T) {
	path, peer := os.Getenv("INFIN_TEST_EXTENDED"), os.Getenv("INFIN_TEST_MIHOMO")
	if path == "" || peer == "" {
		t.Skip("set INFIN_TEST_EXTENDED and INFIN_TEST_MIHOMO to local binaries")
	}
	type M = map[string]any
	c := findCore(path)
	defer c.stop(true)
	ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancel()
	echo := testProtocolEcho(t)
	dst, _ := encodeDest(fmt.Sprintf("127.0.0.1:%d", echo))
	cert, key, pin, _ := localProxyIdentity(t)
	secret := randomToken()
	const uuid = "fe81d416-a9da-45fd-ae9b-3075bc9166d2"
	base := t.TempDir()
	file := func(name, content string) string {
		f := filepath.Join(base, name)
		if err := os.WriteFile(f, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	certPath, keyPath := file("peer.pem", cert), file("peer.key", key)
	used := map[int]bool{echo: true}
	reserve := func() int {
		for {
			port := protocolPort(t)
			if used[port] {
				continue
			}
			u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
			if err != nil {
				continue
			}
			u.Close()
			used[port] = true
			return port
		}
	}
	var nodes []M
	listeners := []M{}
	add := func(name, kind string, secure bool, transport string, ver int) M {
		port := reserve()
		client := M{"type": kind, "tag": name, "server": "127.0.0.1", "server_port": port}
		server := M{"name": "test-" + name, "type": kind, "listen": "127.0.0.1", "port": port}
		if secure {
			server["certificate"] = certPath
			server["private-key"] = keyPath
			client["tls"] = M{"enabled": true, "server_name": "loopback.invalid", "infin_cert_sha256": pin}
		}
		switch transport {
		case "ws":
			server["ws-path"] = "/example"
			client["transport"] = M{"type": "ws", "path": "/example", "headers": M{"Host": "loopback.invalid"}}
		case "grpc":
			server["grpc-service-name"] = "example"
			client["transport"] = M{"type": "grpc", "service_name": "example"}
		}
		switch kind {
		case "http", "socks":
			server["users"] = []M{{"username": "test", "password": secret}}
			client["username"] = "test"
			client["password"] = secret
			if kind == "socks" {
				client["version"] = "5"
				server["udp"] = true
			}
		case "snell":
			server["version"] = ver
			server["udp"] = true
			server["psk"] = secret
			client["version"] = ver
			client["psk"] = secret
		case "shadowsocks":
			method, psk := "aes-256-gcm", secret
			if ver == 2022 {
				method = "2022-blake3-aes-128-gcm"
				psk = base64.StdEncoding.EncodeToString([]byte(secret[:16]))
			}
			client["method"], client["password"] = method, psk
			server["cipher"], server["password"], server["udp"] = method, psk, true
		case "vmess", "vless":
			client["uuid"] = uuid
			if kind == "vmess" {
				client["security"] = "auto"
				client["alter_id"] = 0
			}
			server["users"] = []M{{"username": "test", "uuid": uuid}}
		case "trojan":
			server["users"] = []M{{"username": "test", "password": secret}}
			client["password"] = secret
		case "hysteria2", "anytls", "tuic":
			server["users"] = M{"test": secret}
			client["password"] = secret
			if kind == "tuic" {
				server["users"] = M{uuid: secret}
				client["uuid"] = uuid
			}
			if kind != "anytls" {
				server["alpn"] = []string{"h3"}
				asMap(client["tls"])["alpn"] = []string{"h3"}
			}
		}
		listeners = append(listeners, server)
		nodes = append(nodes, client)
		return client
	}
	ready := add("SOCKS", "socks", false, "", 0)["server_port"].(int)
	socksTLS := add("SOCKS5-TLS", "socks", true, "", 0)
	socksTLS["network"] = "tcp"
	socksUDP := add("SOCKS5-TLS-UDP", "socks", true, "", 0)
	socksUDP["network"] = []string{"tcp", "udp"}
	add("HY2", "hysteria2", true, "", 0)
	add("VMess-WS", "vmess", true, "ws", 0)
	add("VMess-gRPC", "vmess", true, "grpc", 0)
	add("VLESS-WS", "vless", true, "ws", 0)
	add("VLESS-gRPC", "vless", true, "grpc", 0)
	add("Trojan", "trojan", true, "", 0)
	add("Trojan-WS", "trojan", true, "ws", 0)
	add("SS", "shadowsocks", false, "", 0)
	add("SS2022", "shadowsocks", false, "", 2022)
	add("TUIC", "tuic", true, "", 0)
	add("AnyTLS", "anytls", true, "", 0)
	add("Snell4", "snell", false, "", 4)
	add("Snell6", "snell", false, "", 6)
	add("HTTP", "http", false, "", 0)
	add("HTTPS", "http", true, "", 0)
	for _, mode := range []string{"trust-h2", "trust-h3"} {
		client := add(mode, "http", true, "", 0)
		client["infin_connect"] = mode
		client["headers"] = M{"X-Test": "hello"}
		server := listeners[len(listeners)-1]
		server["type"] = "trusttunnel"
		if mode == "trust-h3" {
			server["network"] = []string{"udp"}
		} else {
			server["network"] = []string{"tcp"}
		}
	}
	config := M{"mode": "rule", "log-level": "silent", "allow-lan": false, "bind-address": "127.0.0.1",
		"geo-auto-update": false, "ipv6": false, "listeners": listeners,
		"rules": []string{fmt.Sprintf("AND,((IP-CIDR,127.0.0.1/32,no-resolve),(DST-PORT,%d)),DIRECT", echo), "MATCH,REJECT"}}
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	cfg := file("config.yaml", string(data))
	cmd := exec.CommandContext(ctx, peer, "-d", base, "-f", cfg)
	cmd.Dir = base
	setupChild(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	defer func() { cancel(); <-done }()
	for until := time.Now().Add(10 * time.Second); ; {
		conn, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(ready), 200*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		select {
		case err := <-done:
			t.Fatalf("peer exited: %v", err)
		default:
		}
		if time.Now().After(until) {
			t.Fatal("peer not ready")
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Run("SOCKS5-TLS-incorrect-digest", func(t *testing.T) {
		invalid := readProtocolNode(t, socksTLS)
		asMap(invalid["tls"])["infin_cert_sha256"] = fmt.Sprintf("%064x", 0)
		verifyPeerEcho(t, ctx, c, dst, invalid, false)
	})
	for _, node := range nodes {
		t.Run(node["tag"].(string), func(t *testing.T) { verifyPeerEcho(t, ctx, c, dst, node, true) })
	}
}

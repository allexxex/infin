//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	errProbeNodes = errors.New("请选择已启用的代理节点，节点变更后请刷新列表")
	errProbeStart = errors.New("独立测速内核启动失败，请检查节点配置和内核版本")
)

type probeRequest struct {
	Kind        string
	Group       string
	Target      *smartProbeOptions
	ID, Network string
	PID         int
	Direct      bool
	Stream      bool
	transferSpec
	Names []string
	Nodes json.RawMessage
}

func probeFields(v any, allowed string) bool {
	m := asMap(v)
	if m == nil {
		return false
	}
	fields := strings.Fields(allowed)
	for k := range m {
		if !slices.Contains(fields, k) {
			return false
		}
	}
	return true
}

// Keep the native and JSON entry points within the same hopping-port bounds
// as the subscription decoder, even when called independently of the UI.
func probePorts(data any) bool {
	ranges := arr(data)
	if len(ranges) < 1 || len(ranges) > 128 {
		return false
	}
	var used [65536]bool
	for _, raw := range ranges {
		text, _ := raw.(string)
		a, b, pair := strings.Cut(text, ":")
		if !pair {
			b = a
		}
		first, err := strconv.ParseUint(a, 10, 16)
		last, endErr := strconv.ParseUint(b, 10, 16)
		if err != nil || endErr != nil || first == 0 || last < first {
			return false
		}
		for port := first; port <= last; port++ {
			if used[port] {
				return false
			}
			used[port] = true
		}
	}
	return true
}

// Match the data-only subset emitted by InfinCodec. Reject unrecognized
// transport and TLS options rather than stripping security-relevant settings.
func validProbeIdentity(opts map[string]any) bool {
	n := 0
	for _, key := range []string{"infin_cert_sha256", "infin_verify_name", "certificate_public_key_sha256"} {
		raw, set := opts[key]
		if !set {
			continue
		}
		n++
		switch key {
		case "infin_cert_sha256":
			s, _ := raw.(string)
			if len(s) != 64 {
				return false
			}
			if _, err := hex.DecodeString(s); err != nil {
				return false
			}
		case "infin_verify_name":
			s, _ := raw.(string)
			if len(s) < 1 || len(s) > 253 || strings.ContainsAny(s, " \t\r\n\x00/@#?*[]") {
				return false
			}
		case "certificate_public_key_sha256":
			pins := arr(raw)
			if value, ok := raw.(string); ok {
				pins = []any{value}
			}
			if len(pins) == 0 || len(pins) > 16 {
				return false
			}
			for _, item := range pins {
				s, _ := item.(string)
				if len(s) != 44 {
					return false
				}
				b, err := base64.StdEncoding.Strict().DecodeString(s)
				if err != nil || len(b) != 32 {
					return false
				}
			}
		}
	}
	return n == 0 || n == 1 && opts["enabled"] == true && opts["insecure"] != true && opts["disable_sni"] != true && asMap(opts["reality"])["enabled"] != true
}

// Stopped tests may arrive over a native IPC channel without the JS parser.
// Apply the same bounds and do not forward framing or authentication headers.
func probeHTTP(n map[string]any) bool {
	if n["type"] != "http" {
		for _, key := range []string{"headers", "infin_connect", "infin_streams", "infin_udp"} {
			if _, ok := n[key]; ok {
				return false
			}
		}
		return true
	}
	if raw, ok := n["headers"]; ok {
		fields := asMap(raw)
		if len(fields) == 0 || len(fields) > 24 {
			return false
		}
		seen := map[string]bool{}
		for k, item := range fields {
			name := strings.ToLower(k)
			v, ok := item.(string)
			if !ok || len(k) == 0 || len(k) > 80 || seen[name] || len(v) == 0 || len(v) > 2048 || strings.TrimSpace(v) != v || strings.Contains(strings.ToLower(v), "<random-string") {
				return false
			}
			for _, c := range k {
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+.^_\x60|~-", c)) {
					return false
				}
			}
			for _, c := range v {
				if c < 32 || c == 127 {
					return false
				}
			}
			switch name {
			case "host", "cookie", "te", "trailer", "upgrade", "authorization", "proxy-authorization", "connection", "proxy-connection", "keep-alive", "content-length", "transfer-encoding", "capsule-protocol", "__proto__", "constructor", "prototype":
				return false
			}
			seen[name] = true
		}
	}
	raw, has := n["infin_connect"]
	if !has {
		_, udp := n["infin_udp"]
		_, streams := n["infin_streams"]
		return !udp && !streams
	}
	mode, _ := raw.(string)
	switch mode {
	case "h2", "masque", "trust-h2", "trust-h3":
	default:
		return false
	}
	if n["network"] != nil || n["transport"] != nil {
		return false
	}
	if value, ok := n["infin_udp"]; ok {
		if _, valid := value.(bool); !valid || value == true && !canRelayHTTP(n) {
			return false
		}
	}
	if value, ok := n["infin_streams"]; ok {
		r, _ := value.(json.Number)
		count, err := r.Int64()
		if err != nil || count < 1 || count > 1024 {
			return false
		}
	}
	u, _ := n["username"].(string)
	p, _ := n["password"].(string)
	if strings.Contains(u, ":") || u == "" && p != "" || strings.HasPrefix(mode, "trust-") && (u == "" || p == "") {
		return false
	}
	tls := asMap(n["tls"])
	if tls["enabled"] != true || asMap(tls["reality"])["enabled"] == true {
		return false
	}
	alpn := "h2"
	if httpUsesQUIC(n) {
		if asMap(tls["utls"])["enabled"] == true || tls["max_version"] != nil && tls["max_version"] != "1.3" {
			return false
		}
		alpn = "h3"
	}
	if raw, ok := tls["alpn"]; ok {
		values := arr(raw)
		if len(values) != 1 || values[0] != alpn {
			return false
		}
	}
	return true
}
func probeHopIntervals(n map[string]any) bool {
	var bounds [2]time.Duration
	for i, key := range [...]string{"hop_interval", "hop_interval_max"} {
		raw, ok := n[key]
		if !ok {
			continue
		}
		text, valid := raw.(string)
		if !valid || n["type"] != "hysteria2" || len(text) > 32 {
			return false
		}
		d, err := time.ParseDuration(text)
		if err != nil || d != 0 && d < 5*time.Second {
			return false
		}
		bounds[i] = d
	}
	return bounds[1] == 0 || bounds[0] > 0 && bounds[0] <= bounds[1]
}

func probeNode(n map[string]any) bool {
	switch n["type"] {
	case "wireguard":
		return wireEndpoint(n)
	case "snell", "ssh", "anytls", "socks", "http", "shadowsocks", "trojan", "vless", "vmess", "hysteria2", "tuic":
	default:
		return false
	}
	if n["type"] == "ssh" && len(arr(n["host_key"])) == 0 || n["type"] == "snell" && n["mode"] == "unsafe-raw" {
		return false
	}
	host, _ := n["server"].(string)
	port, _ := n["server_port"].(json.Number)
	num, err := port.Int64()
	if host == "" || len(host) > 255 || strings.ContainsAny(host, " \t\r\n\x00/\\@#?") || err != nil || num < 1 || num > 65535 {
		return false
	}
	if restricted(n) || !probeHTTP(n) || !probeFields(n, "type tag headers infin_connect infin_udp infin_streams server server_port server_ports network username password version uuid security alter_id global_padding authenticated_length flow packet_encoding method congestion_control udp_relay_mode udp_over_stream zero_rtt_handshake obfs up_mbps down_mbps hop_interval hop_interval_max tls transport psk userkey reuse obfs_mode obfs_host mode user host_key private_key private_key_passphrase") {
		return false
	}
	for key, kind := range map[string]string{"global_padding": "vmess", "authenticated_length": "vmess", "udp_over_stream": "tuic", "zero_rtt_handshake": "tuic"} {
		if value, present := n[key]; present {
			if _, valid := value.(bool); !valid || n["type"] != kind {
				return false
			}
		}
	}
	if n["udp_over_stream"] == true && n["udp_relay_mode"] != nil {
		return false
	}
	if !probeHopIntervals(n) {
		return false
	}
	if ports, ok := n["server_ports"]; ok && (n["type"] != "hysteria2" || !probePorts(ports)) {
		return false
	}
	if ob, ok := n["obfs"]; ok && !probeFields(ob, "type password") {
		return false
	}
	if tr, ok := n["transport"]; ok {
		if !probeFields(tr, "type service_name path host method headers max_early_data early_data_header_name") {
			return false
		}
		switch asMap(tr)["type"] {
		case "ws", "grpc", "http", "httpupgrade", "quic":
		default:
			return false
		}
	}
	if tls, ok := n["tls"]; ok {
		switch n["type"] {
		case "socks":
			networks := arr(n["network"])
			both := len(networks) == 2 && slices.Contains(networks, any("tcp")) && slices.Contains(networks, any("udp"))
			if n["version"] != "5" || asMap(tls)["enabled"] != true || asMap(asMap(tls)["reality"])["enabled"] == true || n["network"] != nil && n["network"] != "tcp" && !both {
				return false
			}
		case "ssh", "snell", "shadowsocks":
			return false
		}
		if !probeFields(tls, "enabled server_name insecure disable_sni alpn utls reality min_version max_version infin_cert_sha256 infin_verify_name certificate_public_key_sha256") || !validProbeIdentity(asMap(tls)) {
			return false
		}
		if u, ok := asMap(tls)["utls"]; ok && !probeFields(u, "enabled fingerprint") {
			return false
		}
		if r, ok := asMap(tls)["reality"]; ok && !probeFields(r, "enabled public_key short_id") {
			return false
		}
	}
	return true
}

func (s *server) probeInputs(req probeRequest) ([]any, error) {
	count := len(req.Names)
	if req.validate() != nil || req.Direct || req.PID != 0 {
		return nil, errors.New("一次最多测试 4 个节点的延迟或 UDP，上传下载每次 1 个节点")
	}
	for i, tag := range req.Names {
		// Tags are not URL paths. Slashes are valid in subscription names.
		if len(tag) > 512 || strings.TrimSpace(tag) == "" || strings.ContainsAny(tag, "\r\n\x00") || slices.Contains(req.Names[:i], tag) {
			return nil, errProbeNodes
		}
	}
	var nodes []map[string]any
	if req.Nodes == nil {
		var err error
		nodes, err = s.storedProbeNodes(req.Names)
		if err != nil {
			return nil, err
		}
	} else {
		d := json.NewDecoder(bytes.NewReader(req.Nodes))
		d.UseNumber()
		if d.Decode(&nodes) != nil {
			return nil, errProbeNodes
		}
	}
	if len(nodes) != count {
		return nil, errProbeNodes
	}
	out := make([]any, count)
	for _, n := range nodes {
		tag, _ := n["tag"].(string)
		i := slices.Index(req.Names, tag)
		if i < 0 || out[i] != nil || !probeNode(n) {
			return nil, errProbeNodes
		}
		out[i] = n
	}
	return out, nil
}

// In sing-box a TCP listen socket is not a readiness signal. The SOCKS
// inbound opens before endpoints finish PostStart. The bundled Clash API
// binds only at StartStateStarted, after all component startup stages.
// Keep the one-time token separate from the main controller. It must not
// enable any of the enhanced controller's extra management routes.
func addProbeController(config map[string]any) (*target, error) {
	ln, err := planListener(config)
	if err != nil {
		return nil, errProbeStart
	}
	defer ln.Close()
	api := &target{address: ln.Addr().String(), secret: randomToken()}
	config["experimental"] = map[string]any{"clash_api": map[string]any{
		"external_controller":         api.address,
		"secret":                      api.secret,
		"access_control_allow_origin": []string{"https://infin.invalid"},
	}}
	return api, nil
}

func waitProbeReady(ctx context.Context, api *target, version string) error {
	ready, cancel := context.WithTimeoutCause(ctx, 4*time.Second, errProbeStart)
	defer cancel()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ready.Done():
			return context.Cause(ready)
		case <-tick.C:
			body, err := api.call(ready, http.MethodGet, "/version", nil)
			if err != nil {
				continue
			}
			var response struct {
				Version string `json:"version"`
			}
			if json.Unmarshal(body, &response) != nil || response.Version != "sing-box "+version {
				return errProbeStart
			}
			return context.Cause(ready)
		}
	}
}

// No public listener, dashboard, automatic tests, tun, system proxy or profile
// paths. Both the private SOCKS ingress and startup controller use ephemeral
// loopback ports and independent random credentials. Child config is stdin-only.
func (c *console) isolatedProbe(parent context.Context, nodes []any, measure func(context.Context, *pool)) error {
	if parent.Err() != nil {
		return parent.Err()
	}
	p := newPool()
	defer p.cancel()
	config := map[string]any{
		"outbounds": []any{},
		"log":       map[string]any{"disabled": true},
		"dns":       map[string]any{"servers": []any{map[string]any{"type": "local", "tag": "system"}}, "final": "system"},
		"route":     map[string]any{"default_domain_resolver": "system"},
	}
	for _, n := range nodes {
		key := "outbounds"
		if asMap(n)["type"] == "wireguard" {
			key = "endpoints"
		}
		config[key] = append(arr(config[key]), n)
	}
	addTunnelDNS(config)
	if err := p.configure(config, nil); err != nil || len(p.users) != len(nodes) || len(nodes) == 0 {
		return errProbeStart
	}
	controller, err := addProbeController(config)
	if err != nil {
		return err
	}
	blob, err := json.Marshal(config)
	if err != nil {
		return errProbeStart
	}
	defer clear(blob)
	ctx, cancel := context.WithTimeout(parent, 29*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.core, "run", "-c", "stdin")
	setupChild(cmd)
	cmd.Stdin = bytes.NewReader(blob)
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return errProbeStart
	}
	done := make(chan struct{})
	child, exited := context.WithCancelCause(ctx)
	go func() { _ = cmd.Wait(); exited(errProbeStart); close(done) }()
	defer func() { cancel(); <-done }()
	if err := waitProbeReady(child, controller, c.version); err != nil {
		return err
	}
	measure(child, p)
	return context.Cause(child)
}

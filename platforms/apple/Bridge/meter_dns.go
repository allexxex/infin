// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Support a plain HTTPS bootstrap for the proxy hostname, including the
// Apple extension's fixed resolver. Custom routing, TLS, and DNS overrides
// are left entirely with the core. Never fall back to an unconfigured DNS.
type bootstrapHTTPS struct{ addr, name, path string }

func secureBootstrap(cfg map[string]any) *bootstrapHTTPS {
	dns := asMap(cfg["dns"])
	id, _ := asMap(cfg["route"])["default_domain_resolver"].(string)
	if id == "" || dns["strategy"] != nil || len(arr(dns["rules"])) > 0 {
		return nil
	}
	for _, raw := range arr(dns["servers"]) {
		s := asMap(raw)
		if s["tag"] != id || s["type"] != "https" {
			continue
		}
		for key := range s {
			switch key {
			case "tag", "type", "server", "server_port", "path", "tls":
			default:
				return nil
			}
		}
		host, _ := s["server"].(string)
		if ip := net.ParseIP(host); ip == nil || !ip.IsGlobalUnicast() {
			return nil
		}
		port := "443"
		if s["server_port"] != nil {
			port = fmt.Sprint(s["server_port"])
			if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
				return nil
			}
		}
		path := "/dns-query"
		if s["path"] != nil {
			path, _ = s["path"].(string)
			if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "\\?#%") {
				return nil
			}
		}
		name := host
		if s["tls"] != nil {
			opts := asMap(s["tls"])
			name, _ = opts["server_name"].(string)
			if len(opts) != 1 || name == "" || strings.ContainsAny(name, "/:@?#%[] \r\n") {
				return nil
			}
		}
		return &bootstrapHTTPS{net.JoinHostPort(host, port), name, path}
	}
	return nil
}

// Go's resolver handles DNS message matching, address families and Happy
// Eyeballs. A stream pipe gives each parallel query one length-prefixed DNS
// exchange over HTTPS, never a system DNS lookup of the proxy name.
func (b *bootstrapHTTPS) resolver(ctx context.Context) *net.Resolver {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{ServerName: b.name, MinVersion: tls.VersionTLS12},
		DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(c, "tcp", b.addr)
		},
		DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 8192,
	}
	_, port, _ := net.SplitHostPort(b.addr)
	u := url.URL{Scheme: "https", Host: net.JoinHostPort(b.name, port), Path: b.path}
	return &net.Resolver{PreferGo: true, Dial: func(_ context.Context, _, _ string) (net.Conn, error) {
		a, z := net.Pipe()
		go func() {
			defer z.Close()
			z.SetDeadline(time.Now().Add(5 * time.Second))
			c, stop := context.WithTimeout(ctx, 5*time.Second)
			defer stop()
			h, err := recv(z, 2)
			if err != nil {
				return
			}
			n := int(binary.BigEndian.Uint16(h))
			if n < 12 || n > 4096 {
				return
			}
			query, err := recv(z, n)
			if err != nil {
				return
			}
			req, err := http.NewRequestWithContext(c, http.MethodPost, u.String(), bytes.NewReader(query))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/dns-message")
			req.Header.Set("Accept", "application/dns-message")
			resp, err := tr.RoundTrip(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 || !strings.EqualFold(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]), "application/dns-message") {
				return
			}
			answer, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
			if err != nil || len(answer) < 12 || len(answer) > 65535 {
				return
			}
			z.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(answer))), answer...))
		}()
		return a, nil
	}}
}
func (ep meteredEndpoint) connect(parent context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	dialer := net.Dialer{}
	address := ep.address
	if ep.bootstrap != nil {
		name, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		dialer.Resolver = ep.bootstrap.resolver(ctx)
		address = net.JoinHostPort(strings.TrimSuffix(name, ".")+".", port)
	}
	return dialer.DialContext(ctx, "tcp", address)
}

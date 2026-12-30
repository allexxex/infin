package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const maxSubscription = 4 << 20

// Set once before serving requests. This opt-in never accepts a fake IP as
// the destination of a subscription request.
var subscriptionDoH bool

var (
	fakeV4         = netip.MustParsePrefix("198.18.0.0/15")
	fakeV6         = netip.MustParsePrefix("2001:2::/48")
	errFakeDNS     = errors.New("系统 DNS 返回了模拟 IP，无法连接订阅服务器。可仅本次使用 Cloudflare 安全解析订阅域名，或改用文件导入")
	errRedirectDNS = errors.New("订阅跳转到了其他域名或端口，系统 DNS 返回了模拟 IP。本次解析授权仅限原地址，请改用文件导入")
	errDoH         = errors.New("无法通过 Cloudflare 安全解析订阅域名，请改用文件导入")
)

var excludedRanges = func() []netip.Prefix {
	var p []netip.Prefix
	for _, s := range strings.Fields(`
 0.0.0.0/8 100.64.0.0/10 192.0.0.0/24 192.0.2.0/24 192.31.196.0/24
 192.52.193.0/24 192.88.99.0/24 192.175.48.0/24 198.18.0.0/15
 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 168.63.129.16/32
 2001::/23 2001:db8::/32 2002::/16 2620:4f:8000::/48 3fff::/20`) {
		p = append(p, netip.MustParsePrefix(s))
	}
	return p
}()

func publicIP(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return false
	}
	if ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return false
	}
	for _, p := range excludedRanges {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

func validSubscription(u *url.URL) bool {
	if u == nil || u.User != nil || u.Scheme != "https" || u.Hostname() == "" || u.Opaque != "" || u.Fragment != "" || strings.ContainsAny(u.Host, "%\\") {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return false
		}
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	for _, suffix := range []string{"localhost", "local", "internal", "home.arpa", "onion", "invalid", "test", "example"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return false
		}
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return publicIP(ip)
	}
	return strings.Contains(host, ".")
}

var errUnsafe = errors.New("订阅地址必须是可访问的公网 HTTPS 地址")

// A literal, a private or ambiguous answer, or an IPv6-only benchmark
// address never triggers an external lookup. Only the IPv4 benchmark range
// (possibly paired with the IPv6 benchmark range) signals a fake-IP mode.
func resolveSubscription(ctx context.Context, host string, ips []netip.Addr, enabled bool, lookup func(context.Context, string) ([]netip.Addr, error)) ([]netip.Addr, error) {
	if len(ips) == 0 {
		return nil, errUnsafe
	}
	var synthetic4, synthetic6 bool
	for _, ip := range ips {
		switch {
		case ip.Zone() != "":
			return nil, errUnsafe
		case fakeV4.Contains(ip.Unmap()):
			synthetic4 = true
		case fakeV6.Contains(ip):
			synthetic6 = true
		case !publicIP(ip):
			return nil, errUnsafe
		}
	}
	if !synthetic4 && !synthetic6 {
		return ips, nil
	}
	host = strings.TrimSuffix(host, ".")
	if !synthetic4 || !dnsName(host) {
		return nil, errUnsafe
	}
	if !enabled {
		return nil, errFakeDNS
	}
	resolved, err := lookup(ctx, host)
	if err != nil || len(resolved) == 0 {
		return nil, errDoH
	}
	for _, ip := range resolved {
		if !publicIP(ip) {
			return nil, errDoH
		}
	}
	return resolved, nil
}

func dnsName(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return validSubscription(&url.URL{Scheme: "https", Host: host})
}

type dnsRR struct {
	Name string
	Type int
	Data string
}

func parseDoH(body []byte, host string, typ int) ([]netip.Addr, error) {
	var reply struct {
		Status                                  *int
		TC                                      *bool
		Question, Answer, Authority, Additional []dnsRR
	}
	if json.Unmarshal(body, &reply) != nil || reply.Status == nil || *reply.Status != 0 || reply.TC == nil || *reply.TC || len(reply.Question) != 1 ||
		reply.Question[0].Type != typ || !strings.EqualFold(strings.TrimSuffix(reply.Question[0].Name, "."), host) {
		return nil, errDoH
	}
	var result []netip.Addr
	for _, records := range [][]dnsRR{reply.Authority, reply.Additional} {
		for _, rr := range records {
			if rr.Type == 1 || rr.Type == 28 {
				if ip, err := netip.ParseAddr(rr.Data); err != nil || !publicIP(ip) {
					return nil, errDoH
				}
			}
		}
	}
	owner := host
	for _, rr := range reply.Answer {
		if !strings.EqualFold(strings.TrimSuffix(rr.Name, "."), owner) {
			return nil, errDoH
		}
		if rr.Type == 5 && len(result) == 0 {
			owner = strings.TrimSuffix(rr.Data, ".")
			if !dnsName(owner) {
				return nil, errDoH
			}
			continue
		}
		ip, err := netip.ParseAddr(rr.Data)
		if rr.Type != typ || err != nil || !publicIP(ip) || ip.Is4In6() || (typ == 1) != ip.Is4() {
			return nil, errDoH
		}
		result = append(result, ip)
	}
	return result, nil
}

// Bypass the system resolver for the resolver itself. TLS still authenticates
// cloudflare-dns.com. No environment proxy, credentials, redirects or referrer.
func lookupDoH(ctx context.Context, host string) ([]netip.Addr, error) {
	if !dnsName(host) {
		return nil, errDoH
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "cloudflare-dns.com:443" {
				return nil, errDoH
			}
			d := net.Dialer{Timeout: 2 * time.Second}
			for _, addr := range []string{"1.1.1.1:443", "1.0.0.1:443"} {
				if c, err := d.DialContext(ctx, network, addr); err == nil {
					return c, nil
				}
			}
			return nil, errDoH
		},
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 4 * time.Second, MaxResponseHeaderBytes: 32 << 10,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return errDoH }}
	var ips []netip.Addr
	for _, q := range []struct {
		name string
		typ  int
	}{{"A", 1}, {"AAAA", 28}} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://cloudflare-dns.com/dns-query?name="+url.QueryEscape(host)+"&type="+q.name, nil)
		if err != nil {
			return nil, errDoH
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, errDoH
		}
		const limit = 64 << 10
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || len(body) > limit {
			return nil, errDoH
		}
		answers, err := parseDoH(body, host, q.typ)
		if err != nil {
			return nil, errDoH
		}
		ips = append(ips, answers...)
	}
	return ips, nil
}

type subscriptionResolver struct {
	system func(context.Context, string, string) ([]netip.Addr, error)
	doh    func(context.Context, string) ([]netip.Addr, error)
}

func defaultSubscriptionResolver() subscriptionResolver {
	return subscriptionResolver{system: net.DefaultResolver.LookupNetIP, doh: lookupDoH}
}

// Keep only the HTTPS authority in the permission. Never pass the URL, path,
// query string, or a redirect's destination to a resolver as a DNS name.
func subscriptionOrigin(host, port string) string {
	if port == "" {
		port = "443"
	}
	return net.JoinHostPort(strings.ToLower(strings.TrimSuffix(host, ".")), port)
}

// Other consumers (remote rules) only inherit the process-wide CLI opt-in.
func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	return defaultSubscriptionResolver().dial(ctx, network, address, "", false)
}

// Resolve once per actual connection. The TLS stack retains the original DNS name.
func (d subscriptionResolver) dial(ctx context.Context, network, address, origin string, once bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errUnsafe
	}
	ips, err := d.system(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errUnsafe
	}
	sameOrigin := origin == subscriptionOrigin(host, port)
	ips, err = resolveSubscription(ctx, host, ips, subscriptionDoH || (once && sameOrigin), d.doh)
	if err == errFakeDNS && origin != "" && !sameOrigin {
		return nil, errRedirectDNS
	}
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 4 * time.Second}
	for _, ip := range ips {
		c, e := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if e == nil {
			return c, nil
		}
	}
	return nil, errUnsafe
}

func loadSubscription(ctx context.Context, raw string) (string, error) {
	return defaultSubscriptionResolver().load(ctx, raw, false, "")
}

// A server may return different node sets for different clients. Select a
// fixed header per request, never a caller-supplied header or a global mode.
func subscriptionUserAgent(client string) (string, error) {
	switch client {
	case "infin":
		return "infin/0.1 sing-box", nil
	case "", "clash":
		return "clash.meta/1.19.0", nil
	case "shadowrocket":
		return "Shadowrocket", nil
	default:
		return "", errors.New("不支持此订阅兼容模式")
	}
}

func (d subscriptionResolver) load(ctx context.Context, raw string, once bool, client string) (string, error) {
	agent, err := subscriptionUserAgent(client)
	if err != nil {
		return "", err
	}
	if len(raw) > 8192 {
		return "", errUnsafe
	}
	u, err := url.Parse(raw)
	if err != nil || !validSubscription(u) {
		return "", errUnsafe
	}
	origin := subscriptionOrigin(u.Hostname(), u.Port())
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return d.dial(ctx, network, address, origin, once)
		},
		DisableKeepAlives: true, TLSHandshakeTimeout: 6 * time.Second, MaxResponseHeaderBytes: 128 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	defer transport.CloseIdleConnections()
	c := &http.Client{Timeout: 15 * time.Second, Transport: transport,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			r.Header.Del("Referer")
			if len(via) > 3 || !validSubscription(r.URL) {
				return errUnsafe
			}
			return nil
		}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", errUnsafe
	}
	req.Header.Set("User-Agent", agent)
	resp, err := c.Do(req)
	if err != nil {
		if errors.Is(err, errRedirectDNS) {
			return "", errRedirectDNS
		}
		if errors.Is(err, errFakeDNS) {
			return "", errFakeDNS
		}
		if errors.Is(err, errDoH) {
			return "", errDoH
		}
		if errors.Is(err, errUnsafe) {
			return "", errUnsafe
		}
		return "", errors.New("订阅读取失败，请检查连接、HTTPS 证书和订阅链接")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", errors.New("上游未返回订阅，请检查权限或有效期")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscription+1))
	if err != nil || len(b) == 0 || len(b) > maxSubscription || !utf8.Valid(b) {
		return "", errors.New("订阅应为不超过 4 MiB 的 UTF-8 文本")
	}
	return strings.TrimPrefix(string(b), "\ufeff"), nil
}

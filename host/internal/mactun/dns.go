package mactun

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const Gateway = "172.19.0.2"
const probeName = "infin-transport-check.invalid"
const probeAnswer = probeName + ". 0 IN A 192.0.2.53"

func desktopTun(config map[string]any) map[string]any {
	rows, _ := config["inbounds"].([]any)
	for _, v := range rows {
		row, _ := v.(map[string]any)
		if row["type"] == "tun" && row["auto_route"] == true && (row["tag"] == "tun-in" || row["tag"] == "infin-tun-web") {
			return row
		}
	}
	return nil
}
func CaptureDNS(config map[string]any) bool {
	return desktopTun(config)["dns_mode"] == "hijack"
}

func ProbeEnabled(config map[string]any) bool {
	dns, _ := config["dns"].(map[string]any)
	rules, _ := dns["rules"].([]any)
	if len(rules) == 0 {
		return false
	}
	top, _ := rules[0].(map[string]any)
	answers, _ := top["answer"].([]any)
	return top["action"] == "predefined" && len(answers) == 1 && answers[0] == probeAnswer
}

func addProbe(config, route, row map[string]any, tag string) {
	dns, _ := config["dns"].(map[string]any)
	if dns == nil || ProbeEnabled(config) {
		return
	}
	rules, _ := dns["rules"].([]any)
	check := map[string]any{"domain": []any{probeName}, "query_type": []any{"A"}, "action": "predefined", "answer": []any{probeAnswer}}
	dns["rules"] = append([]any{check}, rules...)
	// With system DNS left alone, reserve only the virtual peer for the
	// local readiness probe. No other queries are redirected to the core.
	if row["dns_mode"] != "hijack" {
		rr, _ := route["rules"].([]any)
		peer := map[string]any{"inbound": []any{tag}, "ip_cidr": []any{Gateway + "/32"}, "port": []any{53}, "action": "hijack-dns"}
		route["rules"] = append([]any{peer}, rr...)
	}
}

// Read only the first unscoped, default resolver. Never repurpose a VPN's
// per-domain DNS or leak its queries to a public fallback.
func PrimaryResolvers(output string) []string {
	var result []string
	started := false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "DNS configuration (") {
			break
		}
		if strings.HasPrefix(line, "resolver #") {
			if started {
				break
			}
			started = true
			continue
		}
		if !started {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		field = strings.TrimSpace(field)
		if field == "domain" || field == "options" && strings.Contains(value, "mdns") || field == "flags" && strings.Contains(value, "Supplemental") {
			return nil
		}
		if !strings.HasPrefix(field, "nameserver[") {
			continue
		}
		ip, err := netip.ParseAddr(strings.TrimSpace(value))
		if err == nil && ip.IsGlobalUnicast() && ip.String() != Gateway && ip.Zone() == "" && len(result) < 8 {
			result = append(result, netip.PrefixFrom(ip, ip.BitLen()).String())
		}
	}
	return result
}

// scutil can also display a scoped entry that isn't used by ordinary apps.
func ResolverPublished(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "DNS configuration (") {
			break
		}
		if strings.HasPrefix(line, "nameserver[") {
			_, address, found := strings.Cut(line, ":")
			if found && strings.TrimSpace(address) == Gateway {
				return true
			}
		}
	}
	return false
}

// Match the original system resolver only as a last resort before the
// catch-all proxy. User route/block rules, FakeIP and hijack take priority.
func PreserveResolvers(config map[string]any, servers []string) {
	row := desktopTun(config)
	route, _ := config["route"].(map[string]any)
	if row == nil || row["dns_mode"] != "disabled" || len(servers) == 0 || route == nil || route["final"] == "DIRECT" || route["final"] == "REJECT" {
		return
	}
	outbounds, _ := config["outbounds"].([]any)
	direct := false
	for _, v := range outbounds {
		out, _ := v.(map[string]any)
		if out["type"] == "direct" && out["tag"] == "DIRECT" {
			direct = true
		}
	}
	if !direct {
		return
	}
	rules, _ := route["rules"].([]any)
	for _, v := range rules {
		r, _ := v.(map[string]any)
		if r["action"] == "hijack-dns" && r["ip_cidr"] == nil || r["outbound"] == "DIRECT" && r["ip_cidr"] != nil && r["port"] != nil && r["inbound"] != nil {
			return
		}
	}
	route["rules"] = append(rules, map[string]any{"inbound": []any{row["tag"]}, "ip_cidr": servers, "port": []any{53}, "action": "route", "outbound": "DIRECT"})
}

// This never resolves an external name. The caller supplies a socket bound to
// the new utun, or an in-memory pipe for tests.
func VerifyDNS(ctx context.Context, conn net.Conn) error {
	var seed [2]byte
	if _, err := rand.Read(seed[:]); err != nil {
		return err
	}
	id := binary.BigEndian.Uint16(seed[:])
	q := dnsmessage.Question{Name: dnsmessage.MustNewName(probeName + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	msg := dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	query, err := msg.Pack()
	if err != nil {
		return err
	}
	var buf [2048]byte
	for attempt := 0; attempt < 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := time.Now().Add(700 * time.Millisecond)
		if t, ok := ctx.Deadline(); ok && t.Before(end) {
			end = t
		}
		if err := conn.SetDeadline(end); err != nil {
			return err
		}
		if _, err := conn.Write(query); err != nil {
			continue
		}
		n, err := conn.Read(buf[:])
		if err != nil {
			continue
		}
		var reply dnsmessage.Message
		if reply.Unpack(buf[:n]) != nil || reply.ID != id || !reply.Response || reply.Truncated || reply.RCode != dnsmessage.RCodeSuccess ||
			len(reply.Questions) != 1 || reply.Questions[0] != q {
			continue
		}
		for _, r := range reply.Answers {
			a, ok := r.Body.(*dnsmessage.AResource)
			if ok && r.Header.Name == q.Name && r.Header.Class == q.Class && a.A == [4]byte{192, 0, 2, 53} {
				return nil
			}
		}
	}
	return errors.New("Mac TUN 本地 DNS 自检未收到预期回复，已取消切换。请检查虚拟网卡与其他 VPN 是否冲突")
}

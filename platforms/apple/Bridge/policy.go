package tunnel

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Group labels never become command names. Apple profiles use contiguous,
// opaque tags and a fixed device tunnel, with no auxiliary API or remote data.
type policySettings struct {
	Names     []string
	Plans     []groupPlan
	Kinds     []string
	DNSDetour string
}

// Validate every branch, including dormant networks, before starting the VPN.
// The core only receives literal interface data and local policy identifiers.
func appleSubnet(g map[string]any, members map[string]bool, defaultTag string) bool {
	rows := arr(g["infin_subnet"])
	if len(rows) == 0 || len(rows) > 128 {
		return false
	}
	seen := map[string]bool{}
	used := map[string]bool{defaultTag: true}
	for _, item := range rows {
		r := asMap(item)
		key, _ := r["test"].(string)
		target, _ := r["target"].(string)
		k, v, ok := strings.Cut(key, ":")
		if len(r) != 2 || !ok || seen[key] || !members[target] || len(v) < 1 || len(v) > 256 || strings.TrimSpace(v) != v || strings.ContainsAny(v, "\r\n\x00") || strings.Contains(v, "://") {
			return false
		}
		switch k {
		case "type":
			if v != "ethernet" && v != "wifi" && v != "cellular" && v != "other" {
				return false
			}
		case "cidr":
			if _, err := netip.ParsePrefix(v); err != nil {
				return false
			}
		case "gateway":
			if addr, err := netip.ParseAddr(v); err != nil || addr.Zone() != "" {
				return false
			}
		case "interface", "ssid", "bssid", "legacy":
		default:
			return false
		}
		seen[key] = true
		used[target] = true
	}
	return len(used) == len(members)
}

func appleNode(n map[string]any, tag string) bool {
	if n["tag"] != tag {
		return false
	}
	for _, k := range []string{"detour", "plugin", "private_key_path", "domain_resolver", "bind_interface", "routing_mark", "network_strategy", "protect_path"} {
		if n[k] != nil {
			return false
		}
	}
	switch n["type"] {
	case "socks", "http", "vmess", "vless", "trojan", "hysteria2", "tuic", "shadowsocks", "snell", "anytls":
		return true
	case "ssh":
		return len(arr(n["host_key"])) > 0
	case "wireguard":
		return appleWire(n)
	}
	return false
}

// A complete policy can depend on another validated edge or group. Only
// the top-level detour is removed for single-node safety checks. Offline
// measurements keep using appleNode directly and cannot bypass the chain.
var appleHop = regexp.MustCompile("^(edge|group)-(0|[1-9][0-9]?)$")

func applePolicyNode(node map[string]any, tag string, measurement bool) bool {
	if raw, present := node["detour"]; present {
		hop, ok := raw.(string)
		if !ok || hop == tag || !appleHop.MatchString(hop) || node["type"] == "wireguard" {
			return false
		}
		node = maps.Clone(node)
		delete(node, "detour")
	}
	return appleNode(node, tag) && (!measurement || measureSafe(node, 0))
}

func appleDNS(dns map[string]any, final string) bool {
	rows := arr(dns["servers"])
	if len(dns) != 2 || len(rows) < 1 || len(rows) > 2 {
		return false
	}
	for i, v := range rows {
		s := asMap(v)
		tls := asMap(s["tls"])
		if s["type"] != "https" || s["server"] != "1.1.1.1" || len(tls) != 1 || tls["server_name"] != "cloudflare-dns.com" {
			return false
		}
		if i == 0 {
			if len(s) != 4 || s["tag"] != "bootstrap" {
				return false
			}
		} else if len(s) != 5 || s["tag"] != "via-node" || s["detour"] != final {
			return false
		}
	}
	return dns["final"] == asMap(rows[len(rows)-1])["tag"]
}
func appleNotice(raw any, final bool) bool {
	m := asMap(raw)
	i, a := m["rule"].(float64)
	s, b := m["seconds"].(float64)
	text, c := m["text"].(string)
	return len(m) == 3 && a && b && c && i == float64(int(i)) && i >= 0 && i <= 512 && (i == 0) == final && s >= 0 && s <= 31536000 && s == float64(int(s)) && strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= 160 && !strings.ContainsFunc(text, func(c rune) bool {
		return unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || c == 0x2028 || c == 0x2029
	})
}
func appleCondition(r map[string]any, depth int, known map[string]bool) bool {
	return appleRulePart(r, depth, known, r["infin_pre"] == true)
}
func appleRulePart(r map[string]any, depth int, known map[string]bool, early bool) bool {
	if depth > 12 {
		return false
	}
	count := 0
	for k, v := range r {
		switch k {
		case "action":
			if depth != 0 {
				return false
			}
		case "outbound":
			if depth != 0 || r["action"] != "route" {
				return false
			}
		case "infin_notice":
			if depth != 0 || !appleNotice(v, false) {
				return false
			}
		case "infin_http_agent", "infin_http_url":
			s, ok := v.(string)
			if !ok || s == "" || len(s) > 2048 || early {
				return false
			}
			if k == "infin_http_url" {
				if _, err := regexp.Compile(s); err != nil {
					return false
				}
			}
			count++
		case "infin_http_alternate":
			if v != true || r["infin_http_url"] == nil {
				return false
			}
		case "infin_domain":
			if (v != "request" && v != "either") || (r["domain"] == nil && r["domain_suffix"] == nil && r["domain_keyword"] == nil && r["domain_regex"] == nil) {
				return false
			}
		case "method", "no_drop", "infin_pre":
			if depth != 0 || r["action"] != "reject" || k == "method" && (v != "drop" || r["no_drop"] != nil) || k != "method" && v != true {
				return false
			}
		case "invert":
			if _, ok := v.(bool); !ok {
				return false
			}
		case "type":
			if v != "logical" {
				return false
			}
		case "mode":
			if r["type"] != "logical" || v != "and" && v != "or" {
				return false
			}
		case "rules":
			if r["type"] != "logical" || r["mode"] == nil || len(arr(v)) < 2 || len(arr(v)) > 4096 {
				return false
			}
			for _, entry := range arr(v) {
				if !appleRulePart(asMap(entry), depth+1, known, early) {
					return false
				}
			}
			count++
		case "ip_is_private":
			if v != true {
				return false
			}
			count++
		case "ip_version":
			if v != float64(4) && v != float64(6) {
				return false
			}
			count++
		case "port", "source_port":
			if len(arr(v)) == 0 {
				return false
			}
			for _, entry := range arr(v) {
				p, ok := entry.(float64)
				if !ok || p != float64(int(p)) || p < 1 || p > 65535 {
					return false
				}
			}
			count++
		case "infin_network":
			raw, _ := v.(string)
			key, arg, ok := strings.Cut(raw, ":")
			if !ok || len(arg) == 0 || len(arg) > 256 || strings.TrimSpace(arg) != arg || strings.ContainsAny(arg, "\r\n\x00") || strings.Contains(arg, "://") {
				return false
			}
			switch key {
			case "gateway":
				if ip, err := netip.ParseAddr(arg); err != nil || ip.Zone() != "" {
					return false
				}
			case "interface":
			default:
				return false
			}
			count++
		case "network_type", "default_interface_address":
			values := arr(v)
			if len(values) != 1 {
				return false
			}
			value, _ := values[0].(string)
			if k == "network_type" {
				if value != "wifi" && value != "ethernet" && value != "cellular" && value != "other" {
					return false
				}
			} else if _, err := netip.ParsePrefix(value); err != nil {
				return false
			}
			count++
		case "domain", "domain_suffix", "domain_keyword", "domain_regex", "ip_cidr", "infin_geoip", "infin_asn", "network", "protocol", "port_range", "source_port_range", "source_ip_cidr":
			if len(arr(v)) == 0 {
				return false
			}
			for _, entry := range arr(v) {
				s, ok := entry.(string)
				if !ok || len(s) > 2048 || s == "" {
					return false
				}
				if k == "domain_regex" {
					if _, err := regexp.Compile(s); err != nil {
						return false
					}
				}
			}
			count++
		default:
			return false
		}
	}
	if count != 1 || r["type"] == "logical" && r["rules"] == nil {
		return false
	}
	if depth > 0 {
		return true
	}
	tag, _ := r["outbound"].(string)
	return r["action"] == "reject" && r["outbound"] == nil || r["action"] == "route" && known[tag]
}
func appleRoute(m map[string]any, known map[string]bool, dnsDetour string) bool {
	route := asMap(m["route"])
	final, _ := route["final"].(string)
	dns := asMap(m["dns"])
	if dnsDetour == "" {
		dnsDetour = final
	} else if !known[dnsDetour] || dnsDetour == "direct" || dnsDetour == "reject" || len(arr(dns["servers"])) != 2 {
		return false
	}
	if !known[final] || !appleDNS(dns, dnsDetour) {
		return false
	}
	rules := arr(route["rules"])
	size := 3
	if raw, present := route["infin_final_notice"]; present {
		if !appleNotice(raw, true) {
			return false
		}
		size++
	}
	if len(rules) < 2 || len(rules) > 517 || len(route) != size {
		return false
	}
	if !validRoutes(map[string]any{"final": final, "default_domain_resolver": route["default_domain_resolver"], "rules": rules[:2]}, final) {
		return false
	}
	for _, entry := range rules[2:] {
		r := asMap(entry)
		if r["action"] == "resolve" && (len(r) == 1 || len(r) == 2 && r["infin_dns_failed"] == true) {
			continue
		}
		if !appleCondition(r, 0, known) {
			return false
		}
	}
	return true
}

// Only derive DNS rejects from validated, entire domain predicates. No
// imported DNS server, match-all fallback or arbitrary DNS action is accepted.
func appleDomainReject(r map[string]any) map[string]any {
	d := make(map[string]any, len(r))
	for k, v := range r {
		switch k {
		case "infin_pre", "infin_domain":
		case "infin_notice", "domain", "domain_suffix", "domain_keyword", "domain_regex", "action", "method", "no_drop", "invert", "type", "mode":
			d[k] = v
		case "rules":
			var children []any
			for _, item := range arr(v) {
				child := appleDomainReject(asMap(item))
				if child == nil {
					return nil
				}
				children = append(children, child)
			}
			d[k] = children
		default:
			return nil
		}
	}
	return d
}
func applePreMatch(m map[string]any) {
	route := asMap(m["route"])
	rows := arr(route["rules"])
	var early, late, dns []any
	for _, entry := range rows[2:] {
		r := asMap(entry)
		if r["infin_pre"] != true {
			late = append(late, entry)
			continue
		}
		delete(r, "infin_pre")
		early = append(early, r)
		if d := appleDomainReject(r); d != nil {
			dns = append(dns, d)
		}
	}
	if len(early) > 0 {
		// Retain the tunnel's DNS hijack. Evaluate early rejects before sniffing.
		out := append([]any{rows[1]}, early...)
		out = append(out, rows[0])
		route["rules"] = append(out, late...)
	}
	if len(dns) > 0 {
		asMap(m["dns"])["rules"] = dns
	}
}

func prepareRules(m map[string]any, settings string) (string, *pool, error) {
	var data policySettings
	d := json.NewDecoder(strings.NewReader(settings))
	d.DisallowUnknownFields()
	if d.Decode(&data) != nil || d.Decode(new(any)) != io.EOF {
		return "", nil, badPlan
	}
	count := len(data.Names)
	outs := arr(m["outbounds"])
	expected := count + len(data.Kinds) + 1
	block := asMap(m["route"])["final"] == "reject"
	if count > 0 && count <= 64 && len(data.Kinds) <= 24 && len(outs) >= count+len(data.Kinds) {
		for i, kind := range data.Kinds {
			if kind == "subnet" {
				for _, tag := range arr(asMap(outs[count+i])["outbounds"]) {
					if tag == "reject" {
						block = true
					}
				}
			}
		}
	}
	if block {
		expected++
	}
	if count < 1 || count > 64 || len(data.Kinds) > 24 || len(outs) != expected {
		return "", nil, badPlan
	}
	log := asMap(m["log"])
	direct := asMap(outs[len(outs)-1])
	if len(log) != 1 || log["disabled"] != true || len(direct) != 2 || direct["tag"] != "direct" || direct["type"] != "direct" {
		return "", nil, badPlan
	}
	labels := map[string]string{}
	known := map[string]bool{"direct": true}
	if block {
		reject := asMap(outs[len(outs)-2])
		if len(reject) != 2 || reject["type"] != "block" || reject["tag"] != "reject" {
			return "", nil, badPlan
		}
		known["reject"] = true
	}
	for i, label := range data.Names {
		tag := fmt.Sprintf("edge-%d", i)
		if strings.TrimSpace(label) == "" || len(label) > 1024 || !applePolicyNode(asMap(outs[i]), tag, false) {
			return "", nil, badPlan
		}
		labels[tag] = label
		known[tag] = true
	}
	aliases := map[string][]string{}
	plans := map[string]groupPlan{}
	for _, plan := range data.Plans {
		if _, ok := plans[plan.Tag]; ok || (plan.Interval < 30 && !(plan.Interval == 0 && plan.Type == "smart" && !plan.Scheduled)) || plan.Interval > 86400 {
			return "", nil, badPlan
		}
		if !plan.normalizeExit() {
			return "", nil, badPlan
		}
		for _, member := range plan.ExitSources {
			if labels[member] == "" {
				return "", nil, badPlan
			}
		}
		plans[plan.Tag] = plan
	}
	for i := range data.Kinds {
		known[fmt.Sprintf("group-%d", i)] = true
	}
	for i, kind := range data.Kinds {
		g := asMap(outs[count+i])
		tag := fmt.Sprintf("group-%d", i)
		if g["tag"] != tag {
			return "", nil, badPlan
		}
		plan, hasPlan := plans[tag]
		members := arr(g["outbounds"])
		if len(members) < 1 || len(members) > 89 {
			return "", nil, badPlan
		}
		if kind == "urltest" && !hasPlan {
			if g["type"] != "urltest" || g["url"] != "https://www.gstatic.com/generate_204" {
				return "", nil, badPlan
			}
			for k := range g {
				switch k {
				case "type", "tag", "outbounds", "url", "interval", "tolerance", "idle_timeout":
				default:
					return "", nil, badPlan
				}
			}
		} else {
			fields := 4
			if kind == "subnet" {
				if hasPlan {
					return "", nil, badPlan
				}
				fields = 5
			}
			if g["type"] != "selector" || len(g) != fields {
				return "", nil, badPlan
			}
			if hasPlan {
				if kind != plan.Type || len(members) != len(plan.Outbounds) {
					return "", nil, badPlan
				}
				delete(plans, tag)
			} else if kind != "selector" && kind != "subnet" {
				return "", nil, badPlan
			}
		}
		used := map[string]bool{}
		for j, item := range members {
			edge, ok := item.(string)
			if !ok || !known[edge] || used[edge] || hasPlan && (labels[edge] == "" || plan.Outbounds[j] != edge) {
				return "", nil, badPlan
			}
			used[edge] = true
			aliases[tag] = append(aliases[tag], edge)
		}
		if g["type"] == "selector" {
			chosen, _ := g["default"].(string)
			if !used[chosen] || kind == "subnet" && !appleSubnet(g, used, chosen) {
				return "", nil, badPlan
			}
		}
	}
	path, done := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(k string) bool {
		if path[k] {
			return false
		}
		if done[k] {
			return true
		}
		path[k] = true
		for _, child := range aliases[k] {
			if !visit(child) {
				return false
			}
		}
		delete(path, k)
		done[k] = true
		return true
	}
	for k := range aliases {
		if !visit(k) {
			return "", nil, badPlan
		}
	}
	if len(plans) > 0 || !appleRoute(m, known, data.DNSDetour) || validateChains(physicalRows(m)) != nil {
		return "", nil, badPlan
	}
	applePreMatch(m)
	splitAppleEndpoints(m)
	var p *pool
	if len(data.Plans) > 0 {
		p = newPool()
		if err := p.configure(m, data.Plans); err != nil {
			p.cancel()
			return "", nil, err
		}
		for _, e := range p.engines {
			if e.plan.Type != "smart" || e.plan.Priority == "" {
				continue
			}
			rules, err := parsePriority(e.plan.Priority)
			if err != nil {
				p.cancel()
				return "", nil, badPlan
			}
			e.mu.Lock()
			e.priority = map[string]float64{}
			for i, tag := range e.plan.Outbounds {
				member := tag
				if i < len(e.plan.ExitSources) {
					member = e.plan.ExitSources[i]
				}
				e.priority[tag] = priorityFor(rules, labels[member])
			}
			e.mu.Unlock()
		}
	}
	b, err := json.Marshal(m)
	if err != nil && p != nil {
		p.cancel()
		p = nil
	}
	return string(b), p, err
}

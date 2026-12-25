package tunnel

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
)

var domainName = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

// ValidatePriorities accepts the already limited app settings and checks
// all regular expressions with the same RE2 compiler as the running engine.
func ValidatePriorities(raw string) bool {
	var data struct {
		Priority string
		Plans    []struct{ Priority string }
	}
	if len(raw) > 64<<10 || json.Unmarshal([]byte(raw), &data) != nil || len(data.Plans) > 24 || validatePriority(data.Priority) != nil {
		return false
	}
	for _, p := range data.Plans {
		if validatePriority(p.Priority) != nil {
			return false
		}
	}
	return true
}

func validRoutes(route map[string]any, final string) bool {
	if len(route) != 3 || route["final"] != final || route["default_domain_resolver"] != "bootstrap" {
		return false
	}
	rules := arr(route["rules"])
	if len(rules) < 2 || len(rules) > 4 {
		return false
	}
	sniff, dns := asMap(rules[0]), asMap(rules[1])
	if len(sniff) != 1 || sniff["action"] != "sniff" || len(dns) != 2 || dns["action"] != "hijack-dns" || dns["port"] != float64(53) {
		return false
	}
	for _, extra := range rules[2:] {
		r := asMap(extra)
		if len(r) != 3 || r["action"] != "route" || r["outbound"] != "direct" {
			return false
		}
		if r["ip_is_private"] == true {
			continue
		}
		suffixes := arr(r["domain_suffix"])
		if len(suffixes) == 0 {
			return false
		}
		for _, s := range suffixes {
			name, ok := s.(string)
			if !ok || len(name) > 253 || !domainName.MatchString(name) {
				return false
			}
		}
	}
	return true
}

type result map[string]any

func localListener(port int) (net.Listener, error) {
	return net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
}
func randomToken() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Keep the fixed device tunnel. Validate file groups and their routes independently.
func prepare(config, mode, smartSettings string) (string, *pool, error) {
	var m map[string]any
	if len(config) > 192*1024 || json.Unmarshal([]byte(config), &m) != nil ||
		len(smartSettings) > 64*1024 || (mode != "smart" && mode != "rules" && smartSettings != "") {
		return "", nil, badPlan
	}
	for k := range m {
		switch k {
		case "inbounds", "outbounds", "route", "dns", "log":
		default:
			return "", nil, badPlan
		}
	}
	inbound := arr(m["inbounds"])
	if len(inbound) != 1 {
		return "", nil, badPlan
	}
	tun := asMap(inbound[0])
	addresses := arr(tun["address"])
	if tun["type"] != "tun" || tun["tag"] != "device" || tun["stack"] != "gvisor" || tun["auto_route"] != true || tun["mtu"] != float64(1400) ||
		len(addresses) != 2 || addresses[0] != "172.19.0.1/30" || addresses[1] != "fdfe:dcba:9876::1/126" {
		return "", nil, badPlan
	}
	for k := range tun {
		switch k {
		case "type", "tag", "stack", "auto_route", "mtu", "address":
		default:
			return "", nil, badPlan
		}
	}
	if mode == "rules" {
		return prepareRules(m, smartSettings)
	}
	final, group := "edge-0", ""
	switch mode {
	case "manual":
	case "urltest":
		final, group = "best", "urltest"
	case "smart", "fallback", "load-balance":
		final, group = "PROXY", "selector"
	default:
		return "", nil, badPlan
	}
	route := asMap(m["route"])
	if !validRoutes(route, final) {
		return "", nil, badPlan
	}
	outs := arr(m["outbounds"])
	count := len(outs) - 1
	if group != "" {
		count--
	}
	if count < 1 || count > 64 || group == "" && count != 1 {
		return "", nil, badPlan
	}
	members := make([]string, count)
	for i := 0; i < count; i++ {
		node := asMap(outs[i])
		members[i] = fmt.Sprintf("edge-%d", i)
		if !appleNode(node, members[i]) {
			return "", nil, badPlan
		}
	}
	direct := asMap(outs[len(outs)-1])
	if direct["tag"] != "direct" || direct["type"] != "direct" || len(direct) != 2 {
		return "", nil, badPlan
	}
	if group != "" {
		entry := asMap(outs[count])
		tags := arr(entry["outbounds"])
		if entry["tag"] != final || entry["type"] != group || len(tags) != count {
			return "", nil, badPlan
		}
		for i, member := range members {
			if tags[i] != member {
				return "", nil, badPlan
			}
		}
	}
	split := splitAppleEndpoints(m)
	if group != "selector" {
		if split {
			data, err := json.Marshal(m)
			return string(data), nil, err
		}
		return config, nil, nil
	}
	plan := groupPlan{Tag: final, Type: mode, Outbounds: members, Tolerance: 80}
	var options struct {
		IncludeExitCountries, ExcludeExitCountries exitCountries
		Priority                                   string   `json:"priority"`
		Probe                                      bool     `json:"probe"`
		EvaluateBeforeUse                          bool     `json:"evaluateBeforeUse"`
		Names                                      []string `json:"names"`
	}
	if smartSettings != "" {
		d := json.NewDecoder(strings.NewReader(smartSettings))
		d.DisallowUnknownFields()
		if d.Decode(&options) != nil || d.Decode(new(any)) != io.EOF || len(options.Names) != count {
			return "", nil, badPlan
		}
		for _, name := range options.Names {
			if strings.TrimSpace(name) == "" {
				return "", nil, badPlan
			}
		}
		plan.IncludeExitCountries, plan.ExcludeExitCountries = options.IncludeExitCountries, options.ExcludeExitCountries
		plan.Priority = options.Priority
		plan.EvaluateBeforeUse = options.EvaluateBeforeUse
		if options.Probe {
			plan.Scheduled = true
			plan.Interval = 300
		}
	}
	rules, err := parsePriority(plan.Priority)
	if err != nil {
		return "", nil, badPlan
	}
	relay := newPool()
	if err := relay.configure(m, []groupPlan{plan}); err != nil {
		relay.cancel()
		return "", nil, err
	}
	if len(options.Names) != 0 {
		// Keep provider names private. Only the local scoring engine needs
		// the original names, while libbox receives opaque edge-N tags.
		engine := relay.engines[0]
		engine.mu.Lock()
		engine.priority = make(map[string]float64, len(members))
		for i, member := range members {
			engine.priority[member] = priorityFor(rules, options.Names[i])
		}
		engine.mu.Unlock()
	}
	data, err := json.Marshal(m)
	if err != nil {
		relay.cancel()
		return "", nil, err
	}
	return string(data), relay, nil
}

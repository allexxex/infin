// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"maps"
	"net"
	"strings"
	"time"
)

// Check before replacing selectors with local SOCKS relays. Otherwise the core
// can no longer see cycles that pass through one of the local policy groups.
func validateChains(list []any) error {
	byTag := make(map[string]map[string]any, len(list))
	var roots []string
	duplicate := false
	for _, item := range list {
		row := asMap(item)
		tag, _ := row["tag"].(string)
		if tag != "" {
			if byTag[tag] != nil {
				duplicate = true
			}
			byTag[tag] = row
		}
		if row["detour"] != nil {
			if tag == "" {
				return badPlan
			}
			roots = append(roots, tag)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	if duplicate {
		return badPlan
	}
	depth := map[string]int{}
	networks := map[string]int{}
	var walk func(string, int) (int, error)
	walk = func(tag string, remaining int) (int, error) {
		row := byTag[tag]
		if row == nil || remaining <= 0 {
			return 0, badPlan
		}
		if n, seen := depth[tag]; seen {
			if n < 1 || n > remaining {
				return 0, badPlan
			}
			return n, nil
		}
		depth[tag] = -1
		var next []any
		networks[tag] = 3
		switch row["type"] {
		case "selector", "urltest":
			next = arr(row["outbounds"])
			if len(next) == 0 || row["detour"] != nil {
				return 0, badPlan
			}
		case "socks", "http", "shadowsocks", "trojan", "vless", "vmess", "hysteria2", "tuic", "snell", "ssh", "anytls", "wireguard":
			if row["network"] == "udp" {
				networks[tag] = 2
			} else if tcpOnlyPeer(row) {
				networks[tag] = 1
			}
			if row["detour"] != nil {
				if row["type"] == "wireguard" || row["bind_interface"] != nil || row["routing_mark"] != nil || row["domain_resolver"] != nil || row["plugin"] != nil {
					return 0, badPlan
				}
				next = []any{row["detour"]}
			}
		default:
			return 0, badPlan
		}
		d := 1
		for _, entry := range next {
			name, _ := entry.(string)
			n, err := walk(name, remaining-1)
			if err != nil {
				return 0, err
			}
			if row["detour"] == nil {
				networks[tag] &= networks[name]
			} else if chainUsesUDP(row) {
				if networks[name]&2 == 0 {
					return 0, badPlan
				}
			} else if networks[name]&1 == 0 {
				return 0, badPlan
			}
			d = max(d, 1+n)
		}
		depth[tag] = d
		return d, nil
	}
	for _, root := range roots {
		if _, err := walk(root, 64); err != nil {
			return err
		}
	}
	return nil
}

func chainUsesUDP(row map[string]any) bool {
	return httpUsesQUIC(row) || row["type"] == "hysteria2" || row["type"] == "tuic" || asMap(row["transport"])["type"] == "quic"
}

type chainPath struct {
	group, site, network string
	front                *engine
	via                  map[string]string
}

// Native detours stay intact. For Smart as the immediate front, make one
// private exit per front member. That lets us observe the *exit* handshake,
// including its TLS/authentication failure after the first hop connected.
func (p *pool) expandChains(m map[string]any, plans []groupPlan) error {
	list := arr(m["outbounds"])
	if err := validateChains(physicalRows(m)); err != nil {
		return err
	}
	fronts := map[string][]string{}
	for _, pl := range plans {
		if pl.Type == "smart" {
			fronts[pl.Tag] = pl.Outbounds
		}
	}
	count := 0
	for _, item := range list {
		row := asMap(item)
		detour, _ := row["detour"].(string)
		members := fronts[detour]
		if len(members) == 0 {
			continue
		}
		if count+len(members) > 4096 {
			return badPlan
		}
		count += len(members)
		tag := row["tag"].(string)
		host, _ := row["server"].(string)
		if host == "" {
			return badPlan
		}
		c := &chainPath{group: detour, site: service(host), network: "tcp", via: map[string]string{}}
		if chainUsesUDP(row) {
			c.network = "udp"
		}
		for _, n := range members {
			twin := maps.Clone(row)
			private := "infin-chain-" + randomToken()[:24]
			twin["tag"], twin["detour"] = private, n
			list = append(list, twin)
			c.via[n] = private
		}
		if p.chains == nil {
			p.chains = map[string]*chainPath{}
		}
		p.chains[tag] = c
	}
	if count > 0 {
		m["outbounds"] = list
	}
	return nil
}

// A rule or manual selector may also use the exit directly. Share one
// authenticated listener across these exits, never a listener per replica.
func (p *pool) bindChains(m map[string]any, nodes map[string]int) error {
	if len(p.chains) == 0 {
		return nil
	}
	l, err := planListener(m)
	if err != nil {
		return err
	}
	pass := randomToken()
	p.chainIngress = map[string]*engine{}
	for tag, path := range p.chains {
		for _, e := range p.engines {
			if e.plan.Tag == path.group {
				path.front = e
				break
			}
		}
		if path.network == "udp" {
			if p.quicAliases == nil {
				p.quicAliases = map[string]string{}
			}
			for _, alias := range path.via {
				p.quicAliases[alias] = tag
			}
		}
		if path.front == nil {
			l.Close()
			return badPlan
		}
		u := "infin-flow-" + randomToken()
		p.chainIngress[u] = newEngine(groupPlan{Type: "chain", Tag: tag, Outbounds: []string{tag}})
		arr(m["outbounds"])[nodes[tag]] = map[string]any{"tag": tag, "type": "socks", "server": "127.0.0.1", "server_port": l.Addr().(*net.TCPAddr).Port, "version": "5", "username": u, "password": pass}
	}
	go p.serve(l, nil, "", pass)
	return nil
}

func (p *pool) chainUser(raw []byte) (string, *engine) {
	user, _, _ := strings.Cut(string(raw), ":")
	return user, p.chainIngress[user]
}

func (p *pool) prepareChain(ctx context.Context, node string) {
	if c := p.chains[node]; c != nil && ctx.Err() == nil {
		p.beforeUse(c.front)
	}
}

func (p *pool) dial(ctx context.Context, node string, cmd byte, dst []byte) (net.Conn, []byte, error) {
	chain := p.chains[node]
	if chain == nil {
		return p.dialSingle(ctx, node, cmd, dst)
	}
	if ctx.Err() != nil || !p.beforeUse(chain.front) {
		return nil, nil, badSOCKS
	}
	network := chain.network
	if cmd == 3 && p.noUDP[node] {
		return nil, nil, badSOCKS
	}
	members := chain.front.order(network, chain.site)
	// No data has been forwarded here. Once a SOCKS association or CONNECT
	// succeeds the caller owns it; do not replay application bytes or datagrams.
	members = members[:min(len(members), 3)]
	for i, n := range members {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		tag := chain.via[n]
		if tag == "" {
			return nil, nil, badPlan
		}
		start := time.Now()
		limit := 6 * time.Second
		if i+1 < len(members) {
			limit = 2500 * time.Millisecond
		}
		attempt, cancel := context.WithTimeout(ctx, limit)
		conn, bound, err := p.dialSingle(attempt, tag, cmd, dst)
		cancel()
		if ctx.Err() != nil {
			if conn != nil {
				conn.Close()
			}
			return nil, nil, ctx.Err()
		}
		if cmd == 1 {
			now := time.Now()
			chain.front.observe(network, chain.site, n, now.Sub(start), err == nil, now, start)
		}
		if err == nil {
			return conn, bound, nil
		}
	}
	return nil, nil, badSOCKS
}

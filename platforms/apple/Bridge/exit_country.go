// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

const exitTTL = 10 * time.Minute
const isoExitCodes = " AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW "

type exitCountries []string

func validExitCode(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z' && strings.Contains(isoExitCodes, " "+s+" ")
}
func (c *exitCountries) UnmarshalJSON(raw []byte) error {
	var list []string
	if json.Unmarshal(raw, &list) != nil || len(list) == 0 {
		return badPlan
	}
	*c = list
	return c.normalize()
}
func (c *exitCountries) normalize() error {
	if *c == nil {
		return nil
	}
	if len(*c) == 0 {
		return badPlan
	}
	var out exitCountries
	for _, item := range *c {
		item = strings.TrimSpace(item)
		if len(item) != 2 {
			return badPlan
		}
		v := strings.ToUpper(item)
		if !validExitCode(v) {
			return badPlan
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	*c = out
	return nil
}
func (pl groupPlan) restricted() bool {
	return pl.IncludeExitCountries != nil || pl.ExcludeExitCountries != nil
}
func (pl *groupPlan) normalizeExit() bool {
	if pl.ExitSources != nil && (!pl.restricted() || pl.Type != "smart" || len(pl.ExitSources) != len(pl.Outbounds)) {
		return false
	}
	if pl.Type == "chain" && (!pl.restricted() || len(pl.Outbounds) != 1 || pl.OnDemand || pl.EvaluateBeforeUse) {
		return false
	}
	return !pl.restricted() || (pl.Type == "smart" || pl.Type == "chain") && pl.IncludeExitCountries.normalize() == nil && pl.ExcludeExitCountries.normalize() == nil
}

type exitResult struct{ code, reason string }
type exitSample struct {
	exitResult
	checked, expires, retry time.Time
	failures                int
	running                 bool
}
type exitEntry struct {
	node     string
	family   [2]exitSample
	revision [2]uint64
	live     map[*exitConn]struct{}
}
type exitProbe func(context.Context, string, int) exitResult
type exitBook struct {
	mu           sync.Mutex // never acquires engine locks or performs I/O
	ctx, network context.Context
	stop         context.CancelFunc
	now          func() time.Time
	probe        exitProbe
	entries      map[[32]byte]*exitEntry
	wake         chan struct{}
	changed      chan struct{}
	once         sync.Once
	slots        chan struct{}
}
type exitGuard struct {
	book        *exitBook
	paths       map[string]*exitEntry
	allow, deny exitCountries
}

var errNoExit = errors.New("无合格出口")

func newExitBook(ctx context.Context, probe exitProbe) *exitBook {
	network, stop := context.WithCancel(ctx)
	return &exitBook{ctx: ctx, network: network, stop: stop, now: time.Now, probe: probe, entries: make(map[[32]byte]*exitEntry), wake: make(chan struct{}, 1), changed: make(chan struct{}), slots: make(chan struct{}, 4)}
}

// Each pool owns one immutable configuration. Bind only complete physical
// paths, never a selector that could change between a check and CONNECT.
func (p *pool) bindExits(m map[string]any, plans []groupPlan) (map[string]*exitGuard, error) {
	guards := map[string]*exitGuard{}
	rows := map[string]map[string]any{}
	for _, r := range physicalRows(m) {
		row := asMap(r)
		name, _ := row["tag"].(string)
		if name != "" {
			rows[name] = row
		}
	}
	for i := range plans {
		pl := plans[i]
		if !pl.normalizeExit() {
			return nil, badPlan
		}
		if !pl.restricted() {
			continue
		}
		if p.exits == nil {
			p.exits = newExitBook(p.ctx, func(ctx context.Context, node string, family int) exitResult {
				return p.checkExit(ctx, node, family, nil)
			})
		}
		g := &exitGuard{p.exits, map[string]*exitEntry{}, pl.IncludeExitCountries, pl.ExcludeExitCountries}
		guards[pl.Tag] = g
		for _, name := range pl.Outbounds {
			// Hash all hop settings in order. Only the digest stays in this cache.
			var path []map[string]any
			for key := name; key != ""; {
				row := rows[key]
				if len(path) >= 64 || row == nil {
					return nil, badPlan
				}
				switch row["type"] {
				case "socks", "http", "shadowsocks", "trojan", "vless", "vmess", "hysteria2", "tuic", "snell", "ssh", "anytls", "wireguard":
				default:
					return nil, badPlan
				}
				copy := maps.Clone(row)
				delete(copy, "tag")
				delete(copy, "detour")
				path = append(path, copy)
				key, _ = row["detour"].(string)
				if key == "" && row["detour"] != nil {
					return nil, badPlan
				}
			}
			if len(path) == 0 || pl.Type == "chain" && len(path) < 2 {
				return nil, badPlan
			}
			raw, err := json.Marshal(path)
			if err != nil {
				return nil, badPlan
			}
			key := sha256.Sum256(raw)
			entry := p.exits.entries[key]
			if entry == nil {
				entry = &exitEntry{node: name, live: map[*exitConn]struct{}{}}
				p.exits.entries[key] = entry
			}
			g.paths[name] = entry
		}
	}
	// A restricted Smart used as a raw, non-materialized detour cannot
	// establish the final exit. The chain compiler emits pinned copies instead.
	for _, row := range rows {
		if detour, _ := row["detour"].(string); guards[detour] != nil {
			return nil, badPlan
		}
	}
	return guards, nil
}

// The fixed echo service receives a plain HTTPS GET over the exact same
// private SOCKS route as business traffic. Never consult OS proxy settings.
func (p *pool) checkExit(ctx context.Context, node string, family int, roots *x509.CertPool) exitResult {
	host := [2]string{"api.ipify.org", "api6.ipify.org"}[family]
	dst, _ := encodeDest(host + ":443")
	tr := &http.Transport{
		TLSClientConfig:    &tls.Config{RootCAs: roots, ServerName: host, MinVersion: tls.VersionTLS12},
		DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 8192,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, _, err := p.dialSingle(ctx, node, 1, dst)
			return conn, err
		},
	}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
	req.Header.Set("User-Agent", "")
	resp, err := client.Do(req)
	if err != nil {
		return exitResult{reason: "检测失败或超时"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return exitResult{reason: "回显服务未返回成功"}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65))
	if err != nil || len(data) > 64 {
		return exitResult{reason: "回显无效"}
	}
	return exitFromAddress(strings.TrimSpace(string(data)), family)
}
func exitFromAddress(raw string, family int) exitResult {
	ip, err := netip.ParseAddr(raw)
	if err != nil || ip.Is4In6() || !publicIP(ip) || ip.Is6() != (family == 1) {
		return exitResult{reason: "地址或地址族无效"}
	}
	code := infinRegion(ip)
	if !validExitCode(code) {
		return exitResult{reason: "地区未知"}
	}
	return exitResult{code: code}
}
func (b *exitBook) signalLocked() {
	close(b.changed)
	b.changed = make(chan struct{})
}
func (b *exitBook) kick() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}
func (b *exitBook) start() {
	if b == nil {
		return
	}
	b.once.Do(func() {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				b.schedule()
				select {
				case <-b.ctx.Done():
					b.invalidate()
					return
				case <-b.wake:
				case <-ticker.C:
				}
			}
		}()
	})
}
func (b *exitBook) schedule() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx.Err() != nil {
		return
	}
	now := b.now()
	for _, entry := range b.entries {
		for i := range entry.family {
			f := &entry.family[i]
			if !f.expires.IsZero() && !now.Before(f.expires) {
				f.expires = time.Time{}
				f.reason = "已过期"
				entry.revokeLocked(1 << i)
				b.signalLocked()
			}
			if f.running || now.Before(f.retry) {
				continue
			}
			select {
			case b.slots <- struct{}{}:
				f.running = true
				go b.run(b.network, entry, i)
			default: // still sweep expiry on other entries
			}
		}
	}
}
func (b *exitBook) run(network context.Context, entry *exitEntry, i int) {
	ctx, cancel := context.WithTimeout(network, 5*time.Second)
	r := b.probe(ctx, entry.node, i)
	if ctx.Err() != nil {
		r = exitResult{reason: "检测超时"}
	}
	cancel()
	b.mu.Lock()
	if network == b.network && network.Err() == nil {
		b.updateLocked(entry, i, r)
	}
	<-b.slots
	b.mu.Unlock()
	b.kick()
}
func (b *exitBook) updateLocked(entry *exitEntry, i int, r exitResult) {
	now := b.now()
	f := &entry.family[i]
	if !validExitCode(r.code) || r.reason != "" {
		r.code = ""
		if r.reason == "" {
			r.reason = "地区未知"
		}
	}
	if f.code != r.code || r.code == "" || !now.Before(f.expires) {
		entry.revokeLocked(1 << i)
	}
	f.running = false
	f.checked = now
	f.exitResult = r
	if r.code != "" {
		f.failures = 0
		f.expires = now.Add(exitTTL)
		f.retry = f.expires.Add(-time.Minute)
	} else {
		f.expires = time.Time{}
		f.retry = now.Add(15 * time.Second << min(f.failures, 4))
		f.failures++
	}
	b.signalLocked()
}
func (entry *exitEntry) revokeLocked(mask exitFamilies) {
	for i := range 2 {
		if mask&(1<<i) != 0 {
			entry.revision[i]++
		}
	}
	for c := range entry.live {
		if c.proof.families&mask == 0 {
			continue
		}
		delete(entry.live, c)
		go c.Conn.Close()
	}
}
func (b *exitBook) invalidate() {
	if b == nil {
		return
	}
	b.mu.Lock()
	old := b.stop
	b.network, b.stop = context.WithCancel(b.ctx)
	for _, e := range b.entries {
		e.family = [2]exitSample{}
		e.revokeLocked(exitBoth)
	}
	b.signalLocked()
	b.mu.Unlock()
	old()
	b.kick()
}
func (g *exitGuard) recheck(node string) error {
	if g == nil || g.paths[node] == nil {
		return badPlan
	}
	b := g.book
	b.mu.Lock()
	for i := range g.paths[node].family {
		g.paths[node].family[i].retry = time.Time{}
	}
	b.mu.Unlock()
	b.start()
	b.kick()
	return nil
}

// A proof is scoped to an ordered path, its network and one or both
// observed address families. A live connection keeps only the family used.
type exitFamilies uint8

const (
	exitV4 exitFamilies = 1 << iota
	exitV6
	exitBoth = exitV4 | exitV6
)

type exitProof struct {
	families exitFamilies
	revision [2]uint64
}

func (p exitProof) one(i int) exitProof {
	p.families &= 1 << i
	return p
}
func exitFamilyFor(host string) exitFamilies {
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Unmap().Is4() {
			return exitV4
		}
		return exitV6
	}
	return exitBoth
}
func (g *exitGuard) reasonLocked(e *exitEntry, i int, now time.Time) string {
	if e == nil || g.book.ctx.Err() != nil {
		return "路径不可用"
	}
	f := e.family[i]
	switch {
	case f.reason != "":
		return f.reason
	case f.checked.IsZero():
		return "待检测"
	case !now.Before(f.expires):
		return "已过期"
	case !validExitCode(f.code):
		return "地区未知"
	case slices.Contains(g.deny, f.code):
		return f.code + " 在黑名单内"
	case len(g.allow) > 0 && !slices.Contains(g.allow, f.code):
		return f.code + " 不在白名单内"
	}
	return ""
}
func (g *exitGuard) permittedLocked(e *exitEntry, want exitFamilies, now time.Time) exitFamilies {
	var allowed exitFamilies
	for i := range 2 {
		if want&(1<<i) != 0 && g.reasonLocked(e, i, now) == "" {
			allowed |= 1 << i
		}
	}
	return allowed
}
func (g *exitGuard) report(name string) result {
	b := g.book
	b.mu.Lock()
	defer b.mu.Unlock()
	e := g.paths[name]
	now := b.now()
	allowed := g.permittedLocked(e, exitBoth, now)
	label := [4]string{"无合格出口", "仅 IPv4", "仅 IPv6", "IPv4 和 IPv6"}[allowed]
	r := result{"eligible": allowed != 0, "family": label, "reason": "", "udp": "未验证，已拒绝"}
	var reasons []string
	for i, f := range e.family {
		reason := g.reasonLocked(e, i, now)
		if reason != "" {
			reasons = append(reasons, [2]string{"IPv4 · ", "IPv6 · "}[i]+reason)
		}
		r[[2]string{"v4", "v6"}[i]] = result{"country": f.code, "eligible": reason == "", "checkedAt": millis(f.checked), "expiresAt": millis(f.expires), "checking": f.running, "reason": reason}
	}
	if allowed == 0 {
		r["reason"] = strings.Join(reasons, " / ")
	}
	return r
}
func (g *exitGuard) eligible(names []string, network string, want exitFamilies, proof map[string]exitProof) []string {
	if network != "tcp" {
		return nil
	}
	b := g.book
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	var out []string
	for _, n := range names {
		e := g.paths[n]
		if mask := g.permittedLocked(e, want, now); mask != 0 {
			out = append(out, n)
			if proof != nil {
				proof[n] = exitProof{mask, e.revision}
			}
		}
	}
	return out
}
func (g *exitGuard) ready(want exitFamilies) bool {
	if g == nil {
		return true
	}
	b := g.book
	b.start()
	deadline := time.NewTimer(2200 * time.Millisecond)
	defer deadline.Stop()
	for {
		b.mu.Lock()
		now, changed, waiting := b.now(), b.changed, false
		for _, e := range g.paths {
			if g.permittedLocked(e, want, now) != 0 {
				b.mu.Unlock()
				return true
			}
			for i, f := range e.family {
				if want&(1<<i) == 0 {
					continue
				}
				if f.running || f.checked.IsZero() || !f.retry.After(now) {
					waiting = true
				}
			}
		}
		b.mu.Unlock()
		if !waiting {
			return false
		}
		select {
		case <-b.ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-changed:
		}
	}
}
func (g *exitGuard) validLocked(name string, proof exitProof) bool {
	e := g.paths[name]
	if e == nil || proof.families == 0 {
		return false
	}
	for i := range 2 {
		if proof.families&(1<<i) != 0 && proof.revision[i] != e.revision[i] {
			return false
		}
	}
	return g.permittedLocked(e, proof.families, g.book.now()) == proof.families
}
func (g *exitGuard) valid(name string, proof exitProof) bool {
	if g == nil {
		return true
	}
	b := g.book
	b.mu.Lock()
	defer b.mu.Unlock()
	return g.validLocked(name, proof)
}
func (g *exitGuard) attach(name string, proof exitProof, c net.Conn) net.Conn {
	if g == nil {
		return c
	}
	b := g.book
	b.mu.Lock()
	defer b.mu.Unlock()
	if !g.validLocked(name, proof) {
		return nil
	}
	wrapped := &exitConn{c, g, name, proof}
	g.paths[name].live[wrapped] = struct{}{}
	return wrapped
}

type exitConn struct {
	net.Conn
	g     *exitGuard
	name  string
	proof exitProof
}

func (c *exitConn) Close() error {
	b := c.g.book
	b.mu.Lock()
	delete(c.g.paths[c.name].live, c)
	b.mu.Unlock()
	return c.Conn.Close()
}
func (c *exitConn) Write(buf []byte) (int, error) {
	if !c.g.valid(c.name, c.proof) {
		c.Close()
		return 0, errNoExit
	}
	return c.Conn.Write(buf)
}
func (c *exitConn) Read(buf []byte) (int, error) {
	n, err := c.Conn.Read(buf)
	if !c.g.valid(c.name, c.proof) {
		c.Close()
		return 0, errNoExit
	}
	return n, err
}

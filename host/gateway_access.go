package main

import (
	"context"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode"
)

var (
	errNoPeers        = errors.New("没有有效授权的设备，请先恢复、续期或配对")
	errPeerChanged    = errors.New("设备列表或授权已变化，请刷新并重新确认")
	errGatewayGrant   = errors.New("未能核实设备授权，接入已停止。请刷新后检查授权状态")
	errGatewayNetwork = errors.New("当前网络与配对时不同，请切回原网络后再试")
	errGatewayService = errors.New("只能共享同一子网内其他设备上的单项服务，不能填写本机、网络或广播地址")
)

func validGatewayLabel(name string) bool {
	return len(name) > 0 && len(name) <= 96 && strings.TrimSpace(name) == name && !strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029'
	})
}

func validGatewayPublic(secret, public string) bool {
	if !validWireKey(secret) || !validWireKey(public) || public == gatewayPublic(secret) {
		return false
	}
	peerBytes, _ := base64.StdEncoding.DecodeString(public)
	// Require canonical encodings and reject low-order public keys.
	if peerBytes[31]&0x80 != 0 {
		return false
	}
	secretBytes, _ := base64.StdEncoding.DecodeString(secret)
	defer clear(secretBytes)
	local, err := ecdh.X25519().NewPrivateKey(secretBytes)
	if err != nil {
		return false
	}
	peer, err := ecdh.X25519().NewPublicKey(peerBytes)
	if err != nil {
		return false
	}
	shared, err := local.ECDH(peer)
	clear(shared)
	return err == nil
}

func gatewayHash(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:16])
}
func gatewayNetworkID(id string) string {
	if id == "" {
		return ""
	}
	return gatewayHash("network\x00" + id)
}

// A network fingerprint can legitimately change while a user keeps the
// same LAN address. Bind approval to the exact observed identity and grant
// revision, then require a separate explicit start. No silent migration.
func (g *lanGateway) challenge(identity string) string {
	cfg := g.config
	if identity == "" || cfg.BindID == "" || identity == cfg.BindID || len(cfg.Peers) == 0 {
		return ""
	}
	if g.trustSecret == "" {
		g.trustSecret = randomToken()
	}
	proof := hmac.New(sha256.New, []byte(g.trustSecret))
	proof.Write([]byte("accept-network\x00" + identity + "\x00" + cfg.revision()))
	return hex.EncodeToString(proof.Sum(nil)[:16])
}

func (g *lanGateway) trust(req gatewayRequest) error {
	cfg := *g.config
	if g.live != nil || !req.Confirm || req.NetworkProof == "" || req.Bind != cfg.Bind || req.Port != cfg.Port || req.Revision == "" || req.Revision != cfg.revision() {
		return errPeerChanged
	}
	current := gatewayNetworkID(g.identity(cfg.Bind))
	if !hmac.Equal([]byte(g.challenge(current)), []byte(req.NetworkProof)) {
		return errGatewayNetwork
	}
	if !g.safeServices(cfg) {
		return errGatewayService
	}
	cfg.BindID = current
	if err := g.save(cfg); err != nil {
		return err
	}
	g.status = "已确认新网络，尚未启动"
	return nil
}

// A pairing grant lives in the existing protected file. The HTTP editor
// addresses the device with a digest, never with either WireGuard key.
func (d pairedDevice) id() string {
	return gatewayHash("device\x00" + d.IP + "\x00" + d.Public)
}
func (cfg *gatewayConfig) revision() string {
	data, _ := json.Marshal(cfg.Peers)
	defer clear(data)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}
func (d pairedDevice) expired(now int64) bool   { return d.Expires != 0 && now >= d.Expires }
func (d pairedDevice) effective(now int64) bool { return !d.Paused && !d.expired(now) }

// A vanished fixed exit cannot widen this grant to the default route.
// Exclude only this peer and keep independent grants available.
func (d pairedDevice) missingNode(p *process) bool {
	return d.Mode == "node" && p != nil && (p.pool == nil || p.pool.users[d.Node] == "")
}
func (d pairedDevice) slot() int {
	addr, err := netip.ParseAddr(d.IP)
	if err != nil || !addr.Is4() {
		return 0
	}
	return int(addr.As4()[3])
}
func (cfg *gatewayConfig) hasEnabled(p *process) bool {
	now := time.Now().UnixMilli()
	for _, d := range cfg.Peers {
		if d.effective(now) && !d.missingNode(p) {
			return true
		}
	}
	return false
}

func gatewayExpiry(minutes int, now time.Time) (int64, error) {
	if minutes < 0 || minutes > 365*24*60 {
		return 0, errors.New("授权时长为 1 至 525600 分钟，填 0 表示长期授权")
	}
	if minutes == 0 {
		return 0, nil
	}
	return now.Add(time.Duration(minutes) * time.Minute).UnixMilli(), nil
}

func (d pairedDevice) validLimits() bool {
	if !validGatewayLabel(d.Label) || d.Expires < 0 || d.Transport != "" && d.Transport != "tcp" && d.Transport != "udp" || len(d.Ports) > 16 || d.Mode == "service" && len(d.Ports) > 0 {
		return false
	}
	for i, v := range d.Ports {
		if v < 1 || v > 65535 || i > 0 && d.Ports[i-1] >= v {
			return false
		}
	}
	return true
}
func (d pairedDevice) restrict(rule result) result {
	rule["network"] = []string{"tcp", "udp"}
	if d.Transport != "" {
		rule["network"] = []string{d.Transport}
	}
	if len(d.Ports) > 0 {
		rule["port"] = d.Ports
	}
	return rule
}

// Service authorization must not inadvertently grant access to the admin
// machine via another local address, or to a network/broadcast destination.
func gatewayServiceAddress(sub netip.Prefix, addr netip.Addr) bool {
	if !sub.IsValid() || !addr.Is4() || !addr.IsPrivate() || !sub.Contains(addr) || addr == sub.Addr() || sub.Bits() < 8 || sub.Bits() > 30 {
		return false
	}
	network := sub.Masked().Addr().As4()
	last := network
	for i := sub.Bits(); i < 32; i++ {
		last[i/8] |= 1 << (7 - uint(i%8))
	}
	return addr != netip.AddrFrom4(network) && addr != netip.AddrFrom4(last)
}
func (g *lanGateway) safeServices(cfg gatewayConfig) bool {
	var targets []netip.Addr
	bind, err := netip.ParsePrefix(cfg.Bind)
	if err != nil {
		return false
	}
	for _, d := range cfg.Peers {
		if d.Mode != "service" || d.expired(time.Now().UnixMilli()) {
			continue
		}
		target, e := netip.ParseAddrPort(d.Target)
		if e != nil || target.Port() == 0 || !gatewayServiceAddress(bind, target.Addr()) {
			return false
		}
		targets = append(targets, target.Addr())
	}
	if len(targets) == 0 {
		return true
	}
	if g.discover != nil {
		for _, row := range g.visible() {
			sub, e := netip.ParsePrefix(row.Bind)
			if e != nil || slices.Contains(targets, sub.Addr()) {
				return false
			}
		}
		return true
	}
	list, e := net.InterfaceAddrs()
	if e != nil {
		return false
	}
	for _, v := range list {
		ip, ok := v.(*net.IPNet)
		if !ok {
			return false
		}
		addr, ok := netip.AddrFromSlice(ip.IP)
		if !ok || slices.Contains(targets, addr.Unmap()) {
			return false
		}
	}
	return true
}

type gatewayActivity struct {
	Slot        int    `json:"slot"`
	Enabled     bool   `json:"enabled"`
	Session     string `json:"session"`
	Established int64  `json:"established,omitempty"`
	Active      int    `json:"active"`
	Upload      int64  `json:"upload"`
	Download    int64  `json:"download"`
}

func (h *gatewayHelper) activities(parent context.Context) (map[int]gatewayActivity, error) {
	ctx, cancel := context.WithTimeout(parent, 900*time.Millisecond)
	defer cancel()
	data, err := h.target.call(ctx, http.MethodGet, "/infin/gateway", nil)
	if err != nil || len(data) > 32<<10 {
		return nil, errGatewayGrant
	}
	var rows []gatewayActivity
	if json.Unmarshal(data, &rows) != nil || rows == nil || len(rows) > 32 {
		return nil, errGatewayGrant
	}
	mapped := make(map[int]gatewayActivity, len(rows))
	for _, a := range rows {
		if a.Slot < 2 || a.Slot > 253 || a.Active < 0 || a.Download < 0 || a.Upload < 0 || a.Established < 0 || mapped[a.Slot].Slot != 0 {
			return nil, errGatewayGrant
		}
		switch a.Session {
		case "idle", "handshake", "established", "expired":
		default:
			return nil, errGatewayGrant
		}
		mapped[a.Slot] = a
	}
	return mapped, nil
}

// The helper owns the normal deadline timer. A single verification after
// each crossed deadline also covers systems whose monotonic clock stops
// advancing in suspend. No per-peer poll or gateway traffic is needed.
func (h *gatewayHelper) checkExpiry(ctx context.Context, cfg *gatewayConfig, now int64) bool {
	for _, p := range cfg.Peers {
		if p.Expires > h.expiredThrough && p.expired(now) {
			rows, err := h.activities(ctx)
			if err != nil {
				return false
			}
			for _, old := range cfg.Peers {
				if old.expired(now) && rows[old.slot()].Enabled {
					return false
				}
			}
			h.expiredThrough = now
			break
		}
	}
	return true
}
func (h *gatewayHelper) change(action string, d pairedDevice) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	payload, _ := json.Marshal(result{"slot": d.slot(), "action": action})
	if _, err := h.target.call(ctx, http.MethodPost, "/infin/gateway", payload); err != nil {
		return errGatewayGrant
	}
	return nil
}

func (g *lanGateway) finishLocked(reason string) {
	if run := g.live; run != nil {
		run.cancel()
		run.helper.stop()
		run.helper = nil
		g.live = nil
	}
	g.status = reason
}

// A failed restrictive update must never leave an old live grant in place.
// Persist first; before acknowledging, remove the peer in the helper and
// terminate its existing streams. A lost helper response stops the listener.
func (g *lanGateway) change(req gatewayRequest, p *process) error {
	if !req.Confirm {
		return errPeer
	}
	cfg := *g.config
	i := slices.IndexFunc(cfg.Peers, func(d pairedDevice) bool {
		if req.ID != "" {
			return req.ID == d.id()
		}
		return req.IP == d.IP && req.Public == d.Public
	})
	if i < 0 {
		return errPeerChanged
	}
	cfg.Peers = slices.Clone(cfg.Peers)
	d := cfg.Peers[i]
	now := time.Now()
	switch req.Action {
	case "revoke":
		cfg.Peers = slices.Delete(cfg.Peers, i, i+1)
	case "pause":
		if d.Paused || d.expired(now.UnixMilli()) {
			return errPeerChanged
		}
		cfg.Peers[i].Paused = true
	case "resume":
		if !d.Paused || d.expired(now.UnixMilli()) {
			return errPeerChanged
		}
		if !cfg.permits(d, p) || !g.safeServices(cfg) {
			return errPeer
		}
		cfg.Peers[i].Paused = false
	case "renew":
		if g.live != nil {
			return errors.New("续期前请先停止网关。续期不改变设备权限")
		}
		expiry, err := gatewayExpiry(req.Minutes, now)
		if err != nil {
			return err
		}
		cfg.Peers[i].Expires = expiry
	default:
		return errPeer
	}
	if err := g.save(cfg); err != nil {
		if g.live != nil && (req.Action == "revoke" || req.Action == "pause") {
			g.finishLocked("授权保存失败，接入已停止")
			return errors.New("未能保存授权变更，接入已停止。请重试后再启动")
		}
		return err
	}
	if run := g.live; run != nil {
		if !cfg.hasEnabled(p) {
			g.finishLocked("已无有效授权，接入已停止")
		} else if run.helper != nil && !d.expired(time.Now().UnixMilli()) && !d.missingNode(p) {
			if err := run.helper.change(req.Action, d); err != nil {
				g.finishLocked("无法核实设备授权，接入已停止")
				return err
			}
		}
	}
	return nil
}

func (g *lanGateway) snapshot(c *console, p *process) result {
	cfg := g.config
	now := time.Now().UnixMilli()
	var evidence map[int]gatewayActivity
	if g.live != nil && g.live.helper != nil {
		evidence, _ = g.live.helper.activities(context.Background())
	}
	peers := make([]result, 0, len(cfg.Peers))
	enabled := 0
	for _, d := range cfg.Peers {
		if d.effective(now) && !d.missingNode(p) {
			enabled++
		}
		row := result{
			"id": d.id(), "label": d.Label, "fingerprint": gatewayHash("public\x00" + d.Public)[:12],
			"ip": d.IP, "mode": d.Mode, "node": d.Node, "target": d.Target, "created": d.Created,
			"transport": d.Transport, "ports": d.Ports, "expires": d.Expires,
			"paused": d.Paused, "expired": d.expired(now), "missingNode": d.missingNode(p),
		}
		if a, ok := evidence[d.slot()]; ok && d.effective(now) {
			row["activity"] = a
		}
		peers = append(peers, row)
	}
	running := g.live != nil
	current := ""
	if cfg.BindID != "" {
		current = gatewayNetworkID(g.identity(cfg.Bind))
	}
	proof := ""
	if !running {
		proof = g.challenge(current)
	}
	status := g.status
	if status == "" {
		status = "已停止"
	}
	pid := 0
	nodes := []string{}
	if p != nil && p.cmd != nil && p.cmd.Process != nil && p.pool != nil {
		pid = p.cmd.Process.Pid
		for n := range p.pool.users {
			nodes = append(nodes, n)
		}
		slices.Sort(nodes)
	}
	return result{"ok": true, "enabled": running, "active": running && g.live.helper != nil, "state": status, "interfaces": g.visible(), "pid": pid, "enhanced": c.enhanced,
		"upgradePending": g.legacy, "bind": cfg.Bind, "port": cfg.Port, "nodes": nodes, "peers": peers, "enabledCount": enabled, "revision": cfg.revision(),
		"networkMatches": cfg.BindID == "" || cfg.BindID == current, "networkProof": proof,
		"statsReady": evidence != nil, "now": now}
}

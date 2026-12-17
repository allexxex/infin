//go:build !infin_router

// SPDX-License-Identifier: GPL-3.0-or-later
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"infin.local/console/internal/meshwire"
)

type meshRequest struct {
	Action, Code, Revision string
	IDs                    []string
	ExpectedPID            int
	Confirm                bool
}
type meshController struct {
	mu   sync.Mutex
	live *meshSession
}

type meshSession struct {
	ctx                                                context.Context
	cancel                                             context.CancelFunc
	done                                               chan struct{}
	helper                                             *gatewayHelper
	endpoint, localEndpoint, publicKey, localPublicKey string
	rx, tx                                             atomic.Uint64
	mu                                                 sync.Mutex
	peers                                              []pairedDevice
	state                                              string
	connected                                          bool
	manualStop                                         bool
}

func (s *server) serveMesh(w http.ResponseWriter, r *http.Request) {
	req := meshRequest{Action: "status"}
	if r.Method == http.MethodPost && !decode(w, r, &req) {
		return
	}
	switch req.Action {
	case "status":
	case "stop":
		s.mesh.stop()
	case "start":
		if err := s.mesh.start(req, &s.gateway, s.core); err != nil {
			fail(w, 422, err.Error())
			return
		}
	default:
		fail(w, 422, "无法识别跨网操作")
		return
	}
	reply(w, 200, s.mesh.snapshot())
}

func (m *meshController) running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.live != nil && m.live.ctx.Err() == nil
}

func (m *meshController) stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.live != nil {
		m.live.stop("已停止")
		m.live = nil
	}
}
func (s *meshSession) stop(reason string) {
	s.mu.Lock()
	if s.ctx.Err() == nil {
		s.state = reason
		s.manualStop = true
		s.connected = false
		s.cancel()
	}
	s.mu.Unlock()
	<-s.done
}

func (m *meshController) snapshot() result {
	m.mu.Lock()
	s := m.live
	m.mu.Unlock()
	if s == nil {
		return meshIdle("已停止")
	}
	s.mu.Lock()
	if s.ctx.Err() != nil {
		state := s.state
		s.mu.Unlock()
		return meshIdle(state)
	}
	peers := slices.Clone(s.peers)
	state, connected := s.state, s.connected
	s.mu.Unlock()
	activity, _ := s.helper.activities(s.ctx)
	rows := make([]result, 0, len(peers))
	ids := make([]string, 0, len(peers))
	for _, peer := range peers {
		id := peer.id()
		ids = append(ids, id)
		row := result{"id": id, "label": peer.Label, "ip": peer.IP, "paused": peer.Paused, "expired": peer.expired(time.Now().UnixMilli())}
		if a, ok := activity[peer.slot()]; ok {
			row["activity"] = a
		}
		rows = append(rows, row)
	}
	return result{"ok": true, "enabled": true, "connected": connected, "state": state, "ids": ids, "peers": rows,
		"endpoint": s.endpoint, "publicKey": s.publicKey, "localEndpoint": s.localEndpoint, "localPublicKey": s.localPublicKey, "rx": s.rx.Load(), "tx": s.tx.Load()}
}
func meshIdle(state string) result {
	return result{"ok": true, "enabled": false, "connected": false, "state": state, "ids": []string{}, "peers": []result{}, "rx": 0, "tx": 0, "endpoint": "", "publicKey": "", "localEndpoint": "", "localPublicKey": ""}
}

// Derive a separate stable X25519 private key for the remote endpoint.
// WireGuard clients keep their own identity but LAN handshakes cannot be
// replayed into a second listener sharing the same server static key.
func meshKey(lanKey string) string {
	raw, e := base64.StdEncoding.DecodeString(lanKey)
	if e != nil || len(raw) != 32 {
		return ""
	}
	defer clear(raw)
	mac := hmac.New(sha256.New, raw)
	mac.Write([]byte("infin/remote-wireguard/server/v1"))
	digest := mac.Sum(nil)
	defer clear(digest)
	return base64.StdEncoding.EncodeToString(digest)
}

func selectedMesh(cfg gatewayConfig, req meshRequest, p *process) (gatewayConfig, error) {
	if req.Revision == "" || cfg.revision() != req.Revision {
		return gatewayConfig{}, errPeerChanged
	}
	if !req.Confirm || len(req.IDs) < 1 || len(req.IDs) > 32 {
		return gatewayConfig{}, errors.New("请勾选允许跨网的设备并确认授权")
	}
	now := time.Now().UnixMilli()
	out := cfg
	out.Peers = nil
	out.Key = meshKey(cfg.Key)
	seen := map[string]bool{}
	for _, id := range req.IDs {
		i := slices.IndexFunc(cfg.Peers, func(d pairedDevice) bool { return id == d.id() })
		if seen[id] || i < 0 {
			return gatewayConfig{}, errPeerChanged
		}
		peer := cfg.Peers[i]
		if !peer.effective(now) || peer.missingNode(p) || !cfg.permits(peer, p) {
			return gatewayConfig{}, errPeerChanged
		}
		out.Peers = append(out.Peers, peer)
		seen[id] = true
	}
	return out, nil
}

func (m *meshController) start(req meshRequest, g *lanGateway, c *console) error {
	inv, err := meshwire.Parse(req.Code)
	if err != nil || !(publicIP(inv.Address.Addr()) || inv.Address.Addr() == netip.MustParseAddr("127.0.0.1")) {
		return errors.New("配对码无效，请使用中继生成的完整配对码及可用的公网 IPv4")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.live != nil {
		if m.live.ctx.Err() == nil {
			return errors.New("跨网接入正在运行，请先停用")
		}
		<-m.live.done
	}
	if c == nil || g.live == nil || g.live.helper == nil || g.config == nil {
		return errors.New("请先启动设备网关")
	}
	p := c.current()
	if p == nil || p.pool == nil || p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid != req.ExpectedPID || !c.enhanced {
		return errCoreChanged
	}
	if g.live.snapshot == "" || g.live.snapshot != g.identity(g.live.bind) || !g.safeServices(*g.config) {
		return errGatewayNetwork
	}
	cfg, err := selectedMesh(*g.config, req, p)
	if err != nil {
		return err
	}
	prefix, err := netip.ParsePrefix(cfg.Bind)
	if err != nil {
		return errLAN
	}
	original := netip.AddrPortFrom(prefix.Addr(), uint16(cfg.Port)).String()
	// Use the exact same policy compiler, including LAN service validation
	// against the physical network. Change only the outer WG bind at the end.
	local := net.IPv4(127, 0, 0, 1)
	reserve, err := net.ListenUDP("udp4", &net.UDPAddr{IP: local})
	if err != nil {
		return errGatewayStart
	}
	bind := reserve.LocalAddr().(*net.UDPAddr)
	cfg.Port = bind.Port
	reserve.Close()
	plan, err := gatewayPlan(cfg, p)
	if err != nil {
		return err
	}
	endpoint := plan["endpoints"].([]any)[0].(result)
	endpoint["infin_bind"] = "127.0.0.1/32"
	ctx, cancel := context.WithCancel(p.pool.ctx)
	helper, err := launchGateway(ctx, c.core, plan)
	if err != nil {
		cancel()
		return err
	}
	if c.current() != p || g.live.snapshot != g.identity(g.live.bind) || !g.safeServices(cfg) || ctx.Err() != nil {
		cancel()
		helper.stop()
		return errCoreChanged
	}
	s := &meshSession{ctx: ctx, cancel: cancel, done: make(chan struct{}), peers: cfg.Peers, helper: helper,
		endpoint: inv.Address.String(), localEndpoint: original, publicKey: gatewayPublic(cfg.Key), localPublicKey: gatewayPublic(g.config.Key), state: "正在连接中继"}
	m.live = s
	g.live.remote = s
	go s.watch(inv, bind)
	return nil
}

func (s *meshSession) watch(inv meshwire.Invitation, bind *net.UDPAddr) {
	defer close(s.done)
	relayDone := make(chan error, 1)
	go func() {
		relayDone <- inv.Run(s.ctx, bind, func(up bool) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.ctx.Err() != nil {
				return
			}
			s.connected = up
			if up {
				s.state = "中继已连接"
			} else {
				s.state = "正在重新连接中继"
			}
		}, func(in bool, n int) {
			if in {
				s.rx.Add(uint64(n))
			} else {
				s.tx.Add(uint64(n))
			}
		})
	}()
	reason := "主代理已停止"
	select {
	case <-s.ctx.Done():
	case <-s.helper.done:
		reason = "跨网内核已停止"
	case err := <-relayDone:
		relayDone = nil
		if errors.Is(err, meshwire.ErrIdentity) || errors.Is(err, meshwire.ErrDenied) {
			reason = "中继身份或配对码不匹配，已断开"
		} else if s.ctx.Err() == nil {
			reason = "中继连接异常，已断开"
		}
	}
	s.mu.Lock()
	if !s.manualStop {
		s.state = reason
	}
	s.connected = false
	s.cancel()
	s.mu.Unlock()
	s.helper.stop()
	if relayDone != nil {
		<-relayDone
	}
}

// Called while holding g.mu, on every successful grant mutation and on the
// one-second network watcher. Never add a peer to the original selection.
func (s *meshSession) update(cfg gatewayConfig, p *process) {
	if s.ctx.Err() != nil {
		return
	}
	if err := s.sync(cfg, p); err != nil {
		s.stop(err.Error())
	}
}
func (s *meshSession) sync(cfg gatewayConfig, p *process) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	for i := len(s.peers) - 1; i >= 0; i-- {
		old := s.peers[i]
		j := slices.IndexFunc(cfg.Peers, func(peer pairedDevice) bool { return old.id() == peer.id() })
		if j < 0 {
			if !old.expired(now) && s.helper.change("revoke", old) != nil {
				return errGatewayGrant
			}
			s.peers = slices.Delete(s.peers, i, i+1)
			continue
		}
		d := cfg.Peers[j]
		if d.missingNode(p) || old.Expires != d.Expires {
			return errGatewayGrant
		}
		if old.Paused != d.Paused && !old.expired(now) {
			action := "pause"
			if !d.Paused {
				action = "resume"
			}
			if s.helper.change(action, d) != nil {
				return errGatewayGrant
			}
			s.peers[i].Paused = d.Paused
		}
	}
	selected := gatewayConfig{Peers: s.peers}
	if !selected.hasEnabled(p) {
		return errors.New("已无有效的跨网授权")
	}
	if !s.helper.checkExpiry(s.ctx, &selected, now) {
		return errGatewayGrant
	}
	return nil
}

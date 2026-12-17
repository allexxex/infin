package main

// The optional gateway is a separate userspace WireGuard peer. It never
// changes the host's routes, DHCP, firewall or default resolver. No helper
// receives a copy of the user's subscription. A running core is its parent.
import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	errLAN          = errors.New("请选择正在使用的私有 IPv4 接口和有效的 UDP 端口")
	errPeer         = errors.New("请检查设备名称、密钥、出口和允许访问的目标")
	errLocalKeys    = errors.New("配对文件无法安全读取或写入，未更改授权")
	errGatewayStart = errors.New("设备网关启动失败，请检查接口、端口和增强内核")
)

type lanPort struct {
	Name string `json:"name"`
	Bind string `json:"bind"`
}

func liveLAN() []lanPort {
	rows := []lanPort{}
	all, e := net.Interfaces()
	if e != nil {
		return rows
	}
	for _, it := range all {
		if it.Flags&net.FlagUp == 0 || it.Flags&net.FlagLoopback != 0 || it.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		addresses, _ := it.Addrs()
		for _, raw := range addresses {
			prefix, e := netip.ParsePrefix(raw.String())
			ip := prefix.Addr()
			if e == nil && ip.Is4() && ip.IsPrivate() && prefix.Bits() >= 8 && prefix.Bits() < 32 {
				rows = append(rows, lanPort{it.Name, prefix.String()})
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Bind < rows[j].Bind })
	return rows
}

type pairedDevice struct {
	Transport string `json:"transport,omitempty"`
	Ports     []int  `json:"ports,omitempty"`
	Expires   int64  `json:"expires,omitempty"`
	Paused    bool   `json:"paused,omitempty"`
	Label     string `json:"label"`
	Public    string `json:"public"`
	IP        string `json:"ip"`
	Mode      string `json:"mode"`
	Node      string `json:"node,omitempty"`
	Target    string `json:"target,omitempty"`
	Created   int64  `json:"created"`
}
type gatewayConfig struct {
	BindID  string
	Key     string
	Network string
	Bind    string
	Port    int
	Peers   []pairedDevice
}

// Legacy versions ignore unknown fields. Keep all grant data, including
// the server key, inside the versioned payload. Otherwise an older build
// would silently disregard temporary, paused or port-limited access.
type gatewayFile struct {
	Format string
	Grants *gatewayConfig
}

const gatewayFormat = "infin-gateway-v2"

type gatewayRequest struct {
	UpgradeConfirmed                           bool
	NetworkProof                               string
	ID, Revision, Transport                    string
	Ports                                      []int
	Minutes                                    int
	Action                                     string
	Bind                                       string
	Port, ExpectedPID                          int
	Label, Public, Mode, Node, Target, IP, DNS string
	Confirm, Resume                            bool
}
type lanGateway struct {
	legacy      bool
	trustSecret string
	mu          sync.Mutex
	path        string
	config      *gatewayConfig
	live        *gatewayRun
	status      string
	// Injectable interface enumeration for process-local tests only.
	discover func() []lanPort
	network  func() networkSample
}

func (g *lanGateway) init(base string) {
	if filepath.IsAbs(base) {
		g.path = filepath.Join(base, "infin", "peers", "gateway.bin")
	}
}
func (g *lanGateway) visible() []lanPort {
	if g.discover != nil {
		return g.discover()
	}
	return liveLAN()
}
func (g *lanGateway) identity(bind string) string {
	observe := observeNetwork
	if g.network != nil {
		observe = g.network
	}
	for _, row := range g.visible() {
		if row.Bind == bind {
			key := observe().Key
			if key != "" {
				return row.Name + "|" + key
			}
		}
	}
	return ""
}
func (g *lanGateway) load() error {
	if g.config != nil {
		return nil
	}
	if g.path == "" {
		return errLocalKeys
	}
	info, e := os.Lstat(g.path)
	if os.IsNotExist(e) {
		g.legacy = false
		g.config = &gatewayConfig{}
		return nil
	}
	if e != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return errLocalKeys
	}
	protected, e := os.ReadFile(g.path)
	if e != nil {
		return errLocalKeys
	}
	data, e := protectRules(filepath.Dir(g.path), protected, false)
	if e != nil {
		return errLocalKeys
	}
	defer clear(data)
	var file gatewayFile
	if json.Unmarshal(data, &file) != nil {
		return errLocalKeys
	}
	var cfg gatewayConfig
	legacy := file.Format == "" && file.Grants == nil
	switch {
	case legacy:
		if json.Unmarshal(data, &cfg) != nil {
			return errLocalKeys
		}
	case file.Format == gatewayFormat && file.Grants != nil:
		cfg = *file.Grants
	default:
		return errLocalKeys
	}
	if len(cfg.Peers) > 32 || !validWireKey(cfg.Key) {
		return errLocalKeys
	}
	g.config = &cfg
	g.legacy = legacy
	return nil
}
func (g *lanGateway) save(cfg gatewayConfig) error {
	data, e := json.Marshal(gatewayFile{Format: gatewayFormat, Grants: &cfg})
	if e != nil {
		return errLocalKeys
	}
	defer clear(data)
	dir := filepath.Dir(g.path)
	if os.MkdirAll(dir, 0700) != nil {
		return errLocalKeys
	}
	sealed, e := protectRules(dir, data, true)
	if e != nil {
		return errLocalKeys
	}
	f, e := os.CreateTemp(dir, ".pair-*")
	if e != nil {
		return errLocalKeys
	}
	defer os.Remove(f.Name())
	_, e = f.Write(sealed)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); closeErr != nil || e != nil || os.Rename(f.Name(), g.path) != nil {
		return errLocalKeys
	}
	g.config = &cfg
	g.legacy = false
	g.trustSecret = ""
	return nil
}
func wireKey() (string, string, error) {
	secret, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	enc := base64.StdEncoding
	return enc.EncodeToString(secret.Bytes()), enc.EncodeToString(secret.PublicKey().Bytes()), nil
}
func gatewayPublic(key string) string {
	raw, e := base64.StdEncoding.DecodeString(key)
	if e != nil {
		return ""
	}
	defer clear(raw)
	private, e := ecdh.X25519().NewPrivateKey(raw)
	if e != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(private.PublicKey().Bytes())
}
func gatewayPrefix(bind netip.Prefix) netip.Prefix {
	for _, raw := range []string{"10.247.84.0/24", "172.27.234.0/24", "192.168.245.0/24"} {
		v := netip.MustParsePrefix(raw)
		if !v.Overlaps(bind) {
			return v
		}
	}
	return netip.Prefix{}
}
func (cfg gatewayConfig) permits(d pairedDevice, p *process) bool {
	ip, e := netip.ParseAddr(d.IP)
	local, err := netip.ParsePrefix(cfg.Network)
	if !d.validLimits() || e != nil || err != nil || local.Bits() != 24 || !local.Addr().IsPrivate() || !ip.Is4() || !local.Contains(ip) || ip.As4()[3] < 2 || ip.As4()[3] > 253 || !validWireKey(d.Public) {
		return false
	}
	switch d.Mode {
	case "rules":
		return p != nil && p.port != 0 && d.Target == "" && d.Node == ""
	case "node":
		return p != nil && p.pool != nil && p.pool.users[d.Node] != "" && d.Target == ""
	case "service":
		ap, e := netip.ParseAddrPort(d.Target)
		bound, e2 := netip.ParsePrefix(cfg.Bind)
		return e == nil && e2 == nil && ap.Port() != 0 && gatewayServiceAddress(bound, ap.Addr()) && d.Node == ""
	}
	return false
}

// Pairing a single device emits a standard WireGuard client profile once.
// Only its public key is retained. The client may supply its own public key.
func (g *lanGateway) pair(req gatewayRequest, p *process) (result, error) {
	identity := gatewayNetworkID(g.identity(req.Bind))
	if !req.Confirm || req.Port < 1024 || req.Port > 65535 || identity == "" {
		return nil, errLAN
	}
	bind, err := netip.ParsePrefix(req.Bind)
	if err != nil {
		return nil, errLAN
	}
	cfg := *g.config
	if cfg.BindID != "" && cfg.BindID != identity {
		return nil, errGatewayNetwork
	}
	cfg.BindID = identity
	if cfg.Key == "" {
		cfg.Key, _, err = wireKey()
		if err != nil {
			return nil, errLocalKeys
		}
		cfg.Bind, cfg.Port, cfg.Network = req.Bind, req.Port, gatewayPrefix(bind).String()
	}
	if cfg.Bind != req.Bind || cfg.Port != req.Port {
		return nil, errors.New("当前设备使用另一地址。请先解除已有配对")
	}
	label := strings.TrimSpace(req.Label)
	if !validGatewayLabel(label) || len(cfg.Peers) >= 32 {
		return nil, errPeer
	}
	private, public := "", strings.TrimSpace(req.Public)
	if public == "" {
		private, public, err = wireKey()
		if err != nil {
			return nil, errLocalKeys
		}
	}
	serverKey := gatewayPublic(cfg.Key)
	if !validGatewayPublic(cfg.Key, public) || serverKey == "" {
		return nil, errPeer
	}
	netblock, e := netip.ParsePrefix(cfg.Network)
	if e != nil {
		return nil, errLocalKeys
	}
	used := make(map[string]bool)
	for _, item := range cfg.Peers {
		if item.Label == label || item.Public == public {
			return nil, errors.New("设备名称或公钥已配对")
		}
		used[item.IP] = true
	}
	next := netblock.Addr().Next().Next()
	for used[next.String()] {
		next = next.Next()
	}
	now := time.Now()
	deadline, err := gatewayExpiry(req.Minutes, now)
	if err != nil {
		return nil, err
	}
	ports := slices.Clone(req.Ports)
	slices.Sort(ports)
	peer := pairedDevice{Label: label, IP: next.String(), Public: public, Mode: req.Mode, Target: req.Target, Node: req.Node, Transport: req.Transport, Ports: ports, Created: now.UnixMilli(), Expires: deadline}
	if req.Mode == "service" && req.DNS != "" {
		return nil, errPeer
	}
	if req.DNS != "" && (req.Transport == "tcp" || len(ports) > 0 && !slices.Contains(ports, 53)) {
		return nil, errors.New("使用客户端 DNS 需同时允许 UDP 和端口 53。可清空 DNS 字段")
	}
	if req.Mode == "service" {
		if !g.safeServices(gatewayConfig{Bind: cfg.Bind, Peers: []pairedDevice{peer}}) {
			return nil, errGatewayService
		}
	}
	if !cfg.permits(peer, p) {
		return nil, errPeer
	}
	profile := "[Interface]\nAddress = " + peer.IP + "/32\n"
	if private != "" {
		profile += "PrivateKey = " + private + "\n"
	}
	allowed := "0.0.0.0/0"
	if req.Mode == "service" {
		ap, _ := netip.ParseAddrPort(req.Target)
		allowed = ap.Addr().String() + "/32"
	} else if req.DNS != "" {
		addr, e := netip.ParseAddr(req.DNS)
		if e != nil || !addr.Is4() || !publicIP(addr) {
			return nil, errors.New("请填写公网 IPv4 DNS 地址，或留空")
		}
		profile += "DNS = " + addr.String() + "\n"
	}
	profile += "MTU = 1340\n\n[Peer]\nPublicKey = " + serverKey + "\nEndpoint = " + netip.AddrPortFrom(bind.Addr(), uint16(cfg.Port)).String() + "\nAllowedIPs = " + allowed + "\nPersistentKeepalive = 25\n"
	if gatewayNetworkID(g.identity(cfg.Bind)) != identity {
		return nil, errGatewayNetwork
	}
	cfg.Peers = append(append([]pairedDevice(nil), cfg.Peers...), peer)
	if err = g.save(cfg); err != nil {
		return nil, err
	}
	return result{"ok": true, "id": peer.id(), "profile": profile, "ownKey": private == "", "ip": peer.IP, "expires": peer.Expires}, nil
}

func gatewayPlan(cfg gatewayConfig, p *process) (map[string]any, error) {
	if len(cfg.Peers) == 0 || !validWireKey(cfg.Key) || cfg.Port < 1024 || cfg.Port > 65535 {
		return nil, errPeer
	}
	local, err := netip.ParsePrefix(cfg.Network)
	if err != nil {
		return nil, errLAN
	}
	peers, rules, exits := []any{}, []any{}, []any{}
	sharedService := false
	// Never forward access to the management interface, to another client, to
	// multicast, to link-local metadata, or to unapproved private destinations.
	denied := []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.168.0.0/16", "198.18.0.0/15", "224.0.0.0/3", "::/0"}
	var shared []any
	var leases []any
	effective := false
	now := time.Now().UnixMilli()
	for index, d := range cfg.Peers {
		if d.expired(now) || d.missingNode(p) {
			continue
		}
		if !d.Paused {
			effective = true
		}
		leases = append(leases, result{"Paused": d.Paused, "Until": d.Expires})
		if !cfg.permits(d, p) {
			return nil, errPeer
		}
		source := []string{d.IP + "/32"}
		peers = append(peers, result{"public_key": d.Public, "allowed_ips": source})
		if d.Mode == "service" {
			if !sharedService {
				exits = append(exits, result{"type": "direct", "tag": "allowed-service"})
				sharedService = true
			}
			ap, _ := netip.ParseAddrPort(d.Target)
			rules = append(rules, d.restrict(result{"source_ip_cidr": source, "ip_cidr": []string{ap.Addr().String() + "/32"}, "port": []int{int(ap.Port())}, "action": "route", "outbound": "allowed-service"}))
			continue
		}
		label := fmt.Sprintf("device-%d", index+1)
		upstream := result{"type": "socks", "tag": label, "server": "127.0.0.1", "server_port": p.port, "version": "5"}
		if d.Mode == "node" {
			u, e := netip.ParseAddrPort(p.pool.dispatch)
			if e != nil || !u.Addr().IsLoopback() {
				return nil, errPeer
			}
			upstream["server_port"] = int(u.Port())
			upstream["username"] = p.pool.users[d.Node]
			upstream["password"] = p.pool.pass
		}
		exits = append(exits, upstream)
		shared = append(shared, d.restrict(result{"source_ip_cidr": source, "action": "route", "outbound": label}))
	}
	if !effective {
		return nil, errNoPeers
	}
	rules = append(rules, result{"ip_cidr": denied, "action": "reject"})
	rules = append(rules, shared...)
	rules = append(rules, result{"network": []string{"tcp", "udp", "icmp"}, "action": "reject"})
	endpoint := result{"type": "wireguard", "tag": "shared-devices", "address": []string{local.Addr().Next().String() + "/24"}, "mtu": 1340, "workers": 2, "private_key": cfg.Key, "listen_port": cfg.Port, "infin_bind": cfg.Bind, "infin_leases": leases, "peers": peers}
	// Route and enforce the grant afresh for every remote destination.
	// Reusing the default source-only UDP mapping would apply a previous
	// destination's route to another port on the same client socket.
	endpoint["udp_mapping"] = "address_and_port_dependent"
	endpoint["udp_filtering"] = "address_and_port_dependent"
	return map[string]any{"log": result{"disabled": true}, "endpoints": []any{endpoint}, "outbounds": exits, "route": result{"rules": rules}}, nil
}

type gatewayRun struct {
	// A separate, opt-in remote listener must never outlive the exact LAN
	// grant set. The router build does not install one.
	remote interface {
		update(gatewayConfig, *process)
		stop(string)
	}
	cancel   context.CancelFunc
	done     chan struct{}
	snapshot string
	bind     string
	resume   bool
	helper   *gatewayHelper
}
type gatewayHelper struct {
	expiredThrough int64
	cancel         context.CancelFunc
	done           chan struct{}
	target         *target
}

func (h *gatewayHelper) stop() {
	if h != nil {
		h.cancel()
		<-h.done
	}
}
func openGateway(ctx context.Context, core string, cfg gatewayConfig, p *process) (*gatewayHelper, error) {
	plan, err := gatewayPlan(cfg, p)
	if err != nil {
		return nil, err
	}
	return launchGateway(ctx, core, plan)
}
func launchGateway(ctx context.Context, core string, plan map[string]any) (*gatewayHelper, error) {
	l, e := localListener(0)
	if e != nil {
		return nil, errGatewayStart
	}
	t := &target{address: l.Addr().String(), secret: "infin-v1-" + randomToken()}
	l.Close()
	plan["experimental"] = result{"clash_api": result{"external_controller": t.address, "secret": t.secret}}
	raw, e := json.Marshal(plan)
	if e != nil {
		return nil, errGatewayStart
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, core, "run", "-c", "stdin")
	setupGatewayChild(cmd)
	cmd.Stdin = bytes.NewReader(raw)
	cmd.WaitDelay = time.Second
	if e = cmd.Start(); e != nil {
		cancel()
		clear(raw)
		return nil, errGatewayStart
	}
	helper := &gatewayHelper{cancel: cancel, done: make(chan struct{}), target: t}
	go func() { defer close(helper.done); defer clear(raw); _ = cmd.Wait() }()
	ready, stop := context.WithTimeout(ctx, 7*time.Second)
	defer stop()
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ready.Done():
			helper.stop()
			return nil, errGatewayStart
		case <-helper.done:
			cancel()
			return nil, errGatewayStart
		case <-tick.C:
			if _, e := helper.activities(ready); e == nil {
				return helper, nil
			}
		}
	}
}
func (g *lanGateway) start(req gatewayRequest, c *console, p *process) error {
	if p == nil || p.pool == nil || !c.enhanced || !req.Confirm || p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid != req.ExpectedPID {
		return errCoreChanged
	}
	if g.live != nil {
		return errors.New("设备网关已启用")
	}
	cfg := *g.config
	snapshot := g.identity(cfg.Bind)
	if snapshot == "" || cfg.Bind != req.Bind || cfg.Port != req.Port {
		return errLAN
	}
	if cfg.BindID != "" && cfg.BindID != gatewayNetworkID(snapshot) {
		return errGatewayNetwork
	}
	if !g.safeServices(cfg) {
		return errGatewayService
	}
	if !cfg.hasEnabled(p) {
		return errNoPeers
	}
	if cfg.BindID == "" || g.legacy {
		cfg.BindID = gatewayNetworkID(snapshot)
		if err := g.save(cfg); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(p.pool.ctx)
	run := &gatewayRun{cancel: cancel, done: make(chan struct{}), snapshot: snapshot, bind: cfg.Bind, resume: req.Resume}
	helper, err := openGateway(ctx, c.core, cfg, p)
	if err != nil || c.current() != p || snapshot != g.identity(cfg.Bind) {
		cancel()
		helper.stop()
		if err != nil {
			return err
		}
		return errCoreChanged
	}
	run.helper = helper
	g.live = run
	g.status = "运行中"
	go g.watch(ctx, run, p, c)
	return nil
}
func (g *lanGateway) watch(ctx context.Context, run *gatewayRun, p *process, c *console) {
	defer close(run.done)
	defer run.cancel()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	final := "已停止"
	defer func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if run.remote != nil {
			run.remote.stop("设备网关已停止，跨网接入已关闭")
		}
		run.helper.stop()
		if g.live == run {
			g.live = nil
			g.status = final
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.done:
			final = "主代理已退出，接入已停止"
			return
		case <-tick.C:
			same := run.snapshot == g.identity(run.bind)
			g.mu.Lock()
			if ctx.Err() != nil || c.current() != p || g.live != run {
				g.mu.Unlock()
				return
			}
			// Use the latest grant set. A network interruption must not resurrect
			// a key revoked while the endpoint was suspended.
			cfg := *g.config
			if !cfg.hasEnabled(p) {
				final = "已无有效授权，接入已停止"
				g.mu.Unlock()
				return
			}
			if same && !g.safeServices(cfg) {
				final = "服务地址已变化，接入已停止"
				g.mu.Unlock()
				return
			}
			if !same {
				if run.remote != nil {
					run.remote.stop("本地网络已改变，请在确认网络后重新开启跨网接入")
					run.remote = nil
				}
				run.helper.stop()
				run.helper = nil
				if !run.resume {
					final = "网络已改变，接入已停止"
					g.mu.Unlock()
					return
				}
				g.status = "等待原网络恢复"
			} else if run.helper == nil {
				next, e := openGateway(ctx, c.core, cfg, p)
				if e != nil || ctx.Err() != nil || c.current() != p || run.snapshot != g.identity(run.bind) {
					next.stop()
					final = "恢复失败，请检查网络和端口占用"
					g.mu.Unlock()
					return
				}
				run.helper = next
				g.status = "原网络已恢复"
			} else {
				if run.remote != nil {
					run.remote.update(cfg, p)
				}
				if !run.helper.checkExpiry(ctx, &cfg, time.Now().UnixMilli()) {
					final = "未能核实到期权限，接入已停止"
					g.mu.Unlock()
					return
				}
				select {
				case <-run.helper.done:
					final = "网关进程已退出，请检查接口"
					g.mu.Unlock()
					return
				default:
				}
			}
			g.mu.Unlock()
		}
	}
}
func (g *lanGateway) stop() {
	g.mu.Lock()
	run := g.live
	if run != nil {
		run.cancel()
	}
	g.mu.Unlock()
	if run != nil {
		<-run.done
	}
}
func (g *lanGateway) handle(req gatewayRequest, c *console) (result, error) {
	if req.Action == "stop" {
		g.stop()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if req.Revision != "" && req.Action != "stop" && req.Action != "status" {
		if err := g.load(); err != nil {
			return nil, err
		}
		if req.Revision != g.config.revision() {
			return nil, errPeerChanged
		}
	}
	if req.Action == "forget" && req.Confirm && g.live == nil {
		if e := os.Remove(g.path); e != nil && !os.IsNotExist(e) {
			return nil, errLocalKeys
		}
		g.config = &gatewayConfig{}
		g.legacy = false
		g.trustSecret = ""
		g.status = "已停止"
	}
	if e := g.load(); e != nil {
		return nil, e
	}
	if g.legacy && !req.UpgradeConfirmed && req.Action != "status" && req.Action != "stop" && req.Action != "forget" {
		return nil, errors.New("保存或启动后，旧版将无法读取这些网关授权。请刷新设备列表并确认升级")
	}
	p := c.current()
	switch req.Action {
	case "status", "stop":
	case "forget":
		if !req.Confirm || g.live != nil {
			return nil, errPeer
		}
	case "trust":
		if err := g.trust(req); err != nil {
			return nil, err
		}
	case "pair":
		if req.ExpectedPID != 0 && (p == nil || p.cmd == nil || p.cmd.Process == nil || p.cmd.Process.Pid != req.ExpectedPID) {
			return nil, errCoreChanged
		}
		if g.live != nil {
			return nil, errors.New("请先停止设备接入")
		}
		return g.pair(req, p)
	case "revoke", "pause", "resume", "renew":
		run := g.live
		err := g.change(req, p)
		if run != nil && run.remote != nil {
			if run != g.live {
				run.remote.stop("设备网关已停止，跨网接入已关闭")
			} else if err == nil {
				run.remote.update(*g.config, p)
			}
		}
		if err != nil {
			return nil, err
		}
	case "start":
		if err := g.start(req, c, p); err != nil {
			return nil, err
		}
	default:
		return nil, errPeer
	}
	return g.snapshot(c, p), nil
}

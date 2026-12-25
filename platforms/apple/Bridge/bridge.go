// Built inside the pinned sing-box source tree by build-engine.sh.
// Bounded commands are dispatched separately from tunnel lifecycle calls.
package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/infinquality"
	box "github.com/sagernet/sing-box/experimental/libbox"
)

var (
	unsupported    = errors.New("unavailable in this packet tunnel")
	command        *box.CommandServer
	trafficSession int64
	activePool     *pool
	lifecycle      sync.Mutex
	opened         atomic.Bool
	monitor        struct {
		sync.Mutex
		listener box.InterfaceUpdateListener
		applePath
		expensive, constrained bool
	}
)

type apple struct{}

var _ box.CommandServerHandler = apple{}
var _ box.PlatformInterface = apple{}

// Start is called only after NEPacketTunnelNetworkSettings have succeeded.
// Numeric failure codes prevent configuration fragments from reaching logs.
func Start(folder, config, mode, smartSettings, session string) int32 {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if command != nil || !filepath.IsAbs(folder) || !measureKey.MatchString(session) {
		return 1
	}
	original := config
	config, relay, err := prepare(config, mode, smartSettings)
	if err != nil {
		return 3
	}
	if relay != nil {
		defer func() {
			if activePool != relay {
				relay.cancel()
			}
		}()
	}
	opened.Store(false)
	if err := box.Setup(&box.SetupOptions{BasePath: folder, WorkingPath: folder, TempPath: folder,
		CrashReportSource: "tunnel", LogMaxLines: 16, OomKillerEnabled: true}); err != nil {
		return 2
	}
	if err := box.CheckConfig(config); err != nil {
		return 3
	}
	svc, err := box.NewCommandServer(apple{}, apple{})
	if err != nil {
		return 4
	}
	// Do not start the optional gRPC listener.
	if err = svc.StartOrReloadService(config, &box.OverrideOptions{}); err != nil {
		svc.Close()
		return 5
	}
	if !opened.Load() {
		_ = svc.CloseService()
		svc.Close()
		return 6
	}
	command = svc
	trafficSession = time.Now().UnixNano()
	activePool = relay
	if instance := svc.StartedService.Instance(); instance != nil && instance.Box() != nil {
		if tests := bindMeasures(session, original, instance.Box().Outbound(), relay); tests != nil {
			monitor.Lock()
			tests.online = monitor.name != "" && monitor.index > 0
			activeMeasures.Store(tests)
			monitor.Unlock()
		}
	}
	if relay != nil {
		if instance := svc.StartedService.Instance(); instance != nil && instance.Box() != nil {
			router := instance.Box().InfinDNSRouter()
			relay.lookupMu.Lock()
			relay.lookupExit = func(ctx context.Context, name string, family int) ([]netip.Addr, error) {
				if router == nil {
					return nil, errNoExit
				}
				var options adapter.DNSQueryOptions
				options.Strategy = C.DomainStrategyIPv4Only
				if family == 1 {
					options.Strategy = C.DomainStrategyIPv6Only
				}
				return router.Lookup(ctx, name, options)
			}
			relay.lookupMu.Unlock()
		}
		relay.monitorNetwork()
		relay.startNativeProbes()
		// Read from the embedded outbound manager. No listener is opened.
		if instance := svc.StartedService.Instance(); instance != nil && instance.Box() != nil {
			manager := instance.Box().Outbound()
			var quality infinquality.Collector
			relay.monitorQUIC(relay.ctx, func(ctx context.Context) ([]quicCounters, error) {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				samples := quality.Read(manager)
				rows := make([]quicCounters, len(samples))
				for i, s := range samples {
					rows[i] = quicCounters(s)
				}
				return rows, nil
			})
		}
	}
	return 0
}

// Smart dispatches a message from the containing app over PacketTunnel IPC.
func Smart(request string) string {
	lifecycle.Lock()
	// The app gets anonymous aggregate counters, even for manual and URLTest
	// exits. Never expose per-connection metadata or open a control listener.
	if request == "traffic.v1" {
		defer lifecycle.Unlock()
		if command != nil {
			if instance := command.StartedService.Instance(); instance != nil {
				if manager := instance.TrafficManager(); manager != nil {
					up, down := manager.Total()
					return fmt.Sprintf("%d,%d,%d,%d", trafficSession, up, down, manager.ConnectionsLen())
				}
			}
		}
		return ""
	}
	if request == "notices.list" || request == "notices.clear" {
		defer lifecycle.Unlock()
		if command != nil {
			if instance := command.StartedService.Instance(); instance != nil && instance.Box() != nil {
				if feed, ok := instance.Box().Router().(interface{ InfinRuleNotices(bool) string }); ok {
					return feed.InfinRuleNotices(request == "notices.clear")
				}
			}
		}
		return ""
	}
	p := activePool
	lifecycle.Unlock()
	return smartMessage(p, request)
}

func Stop() {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	monitor.Lock()
	monitor.applePath = applePath{index: -1, kind: "other"}
	monitor.expensive, monitor.constrained = false, false
	monitor.Unlock()
	if tests := activeMeasures.Swap(nil); tests != nil {
		tests.close()
	}
	if activePool != nil {
		activePool.cancel()
		activePool = nil
	}
	if command != nil {
		_ = command.CloseService()
		command.Close()
		command = nil
	}
}

// Network is fed by NWPathMonitor, not by enumerating another app's sockets.
func Network(name string, index int32, kind, gateways string, expensive, constrained bool) {
	path := networkPath(name, index, kind, gateways)
	monitor.Lock()
	if monitor.applePath != path || monitor.expensive != expensive || monitor.constrained != constrained {
		mobileNetwork.Add(1)
		signalMobileNetwork()
		if tests := activeMeasures.Load(); tests != nil {
			tests.networkChanged(path.index > 0)
		}
	}
	monitor.applePath, monitor.expensive, monitor.constrained = path, expensive, constrained
	listener := monitor.listener
	monitor.Unlock()
	if listener != nil {
		listener.UpdateDefaultInterface(path.name, path.index, expensive, constrained)
	}
}

// Queried only by the in-process Apple adapter. An uncertain path remains
// usable for transport but may never select a network-specific policy.
func (apple) InfinPathAllowed(name string, index int32) bool {
	monitor.Lock()
	defer monitor.Unlock()
	return monitor.applePath.matches(name, index)
}

func (apple) OpenTun(options box.TunOptions) (int32, error) {
	if options.GetMTU() != 1400 || !options.GetAutoRoute() {
		return -1, unsupported
	}
	fd := box.GetTunnelFileDescriptor()
	if fd < 0 {
		return -1, errors.New("utun unavailable")
	}
	opened.Store(true)
	return fd, nil
}
func (apple) StartDefaultInterfaceMonitor(listener box.InterfaceUpdateListener) error {
	monitor.Lock()
	monitor.listener = listener
	name, index, expensive, constrained := monitor.name, monitor.index, monitor.expensive, monitor.constrained
	monitor.Unlock()
	if index <= 0 {
		index = -1
	}
	listener.UpdateDefaultInterface(name, index, expensive, constrained)
	return nil
}
func (apple) CloseDefaultInterfaceMonitor(box.InterfaceUpdateListener) error {
	monitor.Lock()
	monitor.listener = nil
	monitor.Unlock()
	return nil
}

type sequence[T any] struct{ items []T }

func (s *sequence[T]) Len() int32    { return int32(len(s.items)) }
func (s *sequence[T]) HasNext() bool { return len(s.items) > 0 }
func (s *sequence[T]) Next() T {
	var v T
	if len(s.items) > 0 {
		v, s.items = s.items[0], s.items[1:]
	}
	return v
}

func (apple) GetInterfaces() (box.NetworkInterfaceIterator, error) {
	monitor.Lock()
	path := monitor.applePath
	monitor.Unlock()
	items, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := &sequence[*box.NetworkInterface]{}
	for _, i := range items {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || strings.HasPrefix(i.Name, "utun") {
			continue
		}
		ips := &sequence[string]{}
		entries, _ := i.Addrs()
		for _, addr := range entries {
			if prefix, err := netip.ParsePrefix(addr.String()); err == nil {
				ips.items = append(ips.items, prefix.String())
			}
		}
		kind := box.InterfaceTypeOther
		medium, gateways := path.details(i.Name, int32(i.Index))
		switch medium {
		case "cellular":
			kind = box.InterfaceTypeCellular
		case "wifi":
			kind = box.InterfaceTypeWIFI
		case "ethernet":
			kind = box.InterfaceTypeEthernet
		}
		flags := int32(syscall.IFF_UP | syscall.IFF_RUNNING)
		if i.Flags&net.FlagBroadcast != 0 {
			flags |= syscall.IFF_BROADCAST
		}
		if i.Flags&net.FlagMulticast != 0 {
			flags |= syscall.IFF_MULTICAST
		}
		out.items = append(out.items, &box.NetworkInterface{Index: int32(i.Index), Name: i.Name, MTU: int32(i.MTU), Type: kind, Flags: flags, Addresses: ips,
			Gateway: &sequence[string]{items: gateways}})
	}
	return out, nil
}

// The generated profile uses TUN and routed DNS only. Explicitly reject
// optional services rather than opening listeners, a shell or a bridge.
func (apple) LocalDNSTransport() box.LocalDNSTransport    { return nil }
func (apple) UsePlatformAutoDetectInterfaceControl() bool { return false }
func (apple) AutoDetectInterfaceControl(int32) error      { return unsupported }
func (apple) UnderNetworkExtension() bool                 { return true }
func (apple) UnderAppStore() bool                         { return true }
func (apple) IncludeAllNetworks() bool                    { return false }
func (apple) FindConnectionOwner(int32, string, int32, string, int32) (*box.ConnectionOwner, error) {
	return nil, unsupported
}
func (apple) ReadWIFIState() *box.WIFIState                         { return nil }
func (apple) ClearDNSCache()                                        {}
func (apple) SendNotification(*box.Notification) error              { return unsupported }
func (apple) CancelNotification(string, int32) error                { return unsupported }
func (apple) StartNeighborMonitor(box.NeighborUpdateListener) error { return unsupported }
func (apple) CloseNeighborMonitor(box.NeighborUpdateListener) error { return nil }
func (apple) RegisterMyInterface(string)                            {}
func (apple) UsePlatformShell() bool                                { return false }
func (apple) CheckPlatformShell() error                             { return unsupported }
func (apple) OpenShellSession(*box.PlatformUser, string, box.StringIterator, string, int32, int32) (box.ShellSession, error) {
	return nil, unsupported
}
func (apple) LookupUser(string) (*box.PlatformUser, error)               { return nil, unsupported }
func (apple) LookupSFTPServer() (string, error)                          { return "", unsupported }
func (apple) ReadSystemSSHHostKey() (string, error)                      { return "", unsupported }
func (apple) TailscaleHostname() string                                  { return "" }
func (apple) UsePlatformBridge() bool                                    { return false }
func (apple) CreateBridge(*box.BridgeOptions) (box.BridgeSession, error) { return nil, unsupported }
func (apple) ServiceStop() error                                         { return unsupported }
func (apple) ServiceReload() error                                       { return unsupported }
func (apple) GetSystemProxyStatus() (*box.SystemProxyStatus, error) {
	return &box.SystemProxyStatus{}, nil
}
func (apple) SetSystemProxyEnabled(bool) error { return unsupported }
func (apple) TriggerNativeCrash() error        { return unsupported }
func (apple) WriteDebugMessage(string)         {}
func (apple) ConnectSSHAgent() (int32, error)  { return -1, unsupported }

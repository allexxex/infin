package tunnel

import (
	"net/netip"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/route/rule"
	"github.com/sagernet/sing/common/control"
	sbjson "github.com/sagernet/sing/common/json"
	svc "github.com/sagernet/sing/service"
)

// No OS interfaces or real VPN are used. Exercise the embedded parser and
// real matchers against the same changing snapshot as a network selector.
type appleLinkFixture struct {
	adapter.NetworkManager
	active *adapter.NetworkInterface
}

func (f *appleLinkFixture) DefaultNetworkInterface() *adapter.NetworkInterface { return f.active }

func TestEmbeddedNetworkRules(t *testing.T) {
	manager := &appleLinkFixture{}
	ctx := svc.ContextWith[adapter.NetworkManager](include.Context(t.Context()), manager)
	literal := []string{
		`"infin_network":"interface:en*"`, `"infin_network":"gateway:192.0.2.1"`,
		`"default_interface_address":["192.0.2.0/28"]`, `"default_interface_address":["2001:db8::/64"]`,
		`"network_type":["wifi"]`, `"network_type":["cellular"]`,
	}
	var rules []adapter.Rule
	for _, item := range literal {
		raw := `{` + item + `,"outbound":"direct"}`
		optionRule, err := sbjson.UnmarshalExtendedContext[option.Rule](ctx, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		test, err := rule.NewRule(ctx, nil, optionRule, true)
		if err != nil {
			t.Fatal(err)
		}
		rules = append(rules, test)
	}
	expect := func(active *adapter.NetworkInterface, want string) {
		t.Helper()
		manager.active = active
		got := ""
		for _, test := range rules {
			if test.Match(&adapter.InboundContext{}) {
				got += "1"
			} else {
				got += "0"
			}
		}
		if got != want {
			t.Fatalf("physical rule matches %s, want %s", got, want)
		}
	}
	wifi := &adapter.NetworkInterface{
		Interface: control.Interface{Index: 4, Name: "en0", Addresses: []netip.Prefix{
			netip.MustParsePrefix("192.0.2.9/24"), netip.MustParsePrefix("2001:db8::42/64"),
		}},
		Gateways: []netip.Addr{netip.MustParseAddr("192.0.2.1")}, Type: C.InterfaceTypeWIFI,
	}
	expect(wifi, "111110")
	// Same interface, different gateway and assigned IP. The new /24 still
	// overlaps the condition's /28 but its address is outside that /28.
	changed := *wifi
	changed.Addresses = []netip.Prefix{netip.MustParsePrefix("192.0.2.201/24")}
	changed.Gateways = []netip.Addr{netip.MustParseAddr("192.0.2.254")}
	expect(&changed, "100010")
	expect(nil, "000000")
	expect(&adapter.NetworkInterface{Interface: control.Interface{Index: 12, Name: "pdp_ip0"},
		Type: C.InterfaceTypeCellular}, "000001")
	expect(nil, "000000")
	expect(wifi, "111110")
}

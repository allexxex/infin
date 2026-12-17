package tunnel

import (
	"context"
	"encoding/json"
	"net"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sbjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
)

// Called in the containing app, never over the provider message channel.
// Construct exactly one outbound and no inbound. The dialer only accepts
// the built-in measurement targets and never falls back to a default route.
func MeasureNode(session int64, request string) string {
	return doMeasure(session, request, openMeasurementBox, nil)
}

func openMeasurementBox(parent context.Context, node map[string]any) (probeDial, func(), error) {
	if node["tag"] != "measure" || !appleNode(node, "measure") || !measureSafe(node, 0) {
		return nil, nil, badPlan
	}
	config := map[string]any{
		"log":       map[string]any{"disabled": true},
		"dns":       map[string]any{"servers": []any{map[string]any{"type": "https", "tag": "bootstrap", "server": "1.1.1.1", "tls": map[string]string{"server_name": "cloudflare-dns.com"}}}, "final": "bootstrap"},
		"route":     map[string]string{"default_domain_resolver": "bootstrap", "final": "measure"},
		"outbounds": []any{node},
	}
	splitAppleEndpoints(config)
	data, err := json.Marshal(config)
	if err != nil {
		return nil, nil, err
	}
	ctx := include.Context(parent)
	opts, err := sbjson.UnmarshalExtendedContext[option.Options](ctx, data)
	if err != nil {
		return nil, nil, err
	}
	instance, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		return nil, nil, err
	}
	if err = instance.Start(); err != nil {
		return nil, nil, err
	}
	close := func() { _ = instance.Close() }
	outbound, ok := instance.Outbound().Outbound("measure")
	if !ok || outbound.Type() != node["type"] {
		close()
		return nil, nil, badPlan
	}
	return fixedMeasureDial(outbound), close, nil
}

// Both measurement paths have the same short list of built-in destinations.
func fixedMeasureDial(outbound adapter.Outbound) probeDial {
	return func(c context.Context, network, address string) (net.Conn, error) {
		if err := c.Err(); err != nil {
			return nil, err
		}
		if !(network == "tcp" && (address == "www.gstatic.com:443" || address == "speed.cloudflare.com:443") || network == "udp" && address == "1.1.1.1:53") {
			return nil, badPlan
		}
		return outbound.DialContext(c, network, M.ParseSocksaddr(address))
	}
}

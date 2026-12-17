package tunnel

import (
	"context"
	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sbjson "github.com/sagernet/sing/common/json"
	"testing"
)

func TestEmbeddedAddressPolicy(t *testing.T) {
	ctx := include.Context(context.Background())
	for _, condition := range []string{`"infin_http_url":"^http://sample[.]test/media","infin_http_alternate":true`, `"infin_http_agent":"Player/?"`, `"infin_geoip":["US","UNKNOWN"]`, `"infin_asn":["AS13335"]`, `"infin_geoip":["invalid"]`} {
		data := []byte(`{"log":{"disabled":true},"outbounds":[{"type":"direct","tag":"direct"}],"route":{"rules":[{` + condition + `,"action":"route","outbound":"direct"}],"final":"direct"}}`)
		opts, err := sbjson.UnmarshalExtendedContext[option.Options](ctx, data)
		if err != nil {
			t.Fatal(err)
		}
		engine, err := box.New(box.Options{Context: ctx, Options: opts})
		if condition == `"infin_geoip":["invalid"]` && err != nil {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = engine.Start(); err != nil {
			t.Fatal(err)
		}
		_ = engine.Close()
		if condition == `"infin_geoip":["invalid"]` {
			t.Fatal("invalid country accepted")
		}
	}
}

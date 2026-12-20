package mactun

import (
	"context"
	"net"
	"reflect"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestDNSRuntime(t *testing.T) {
	const scoped = "DNS configuration (for scoped queries)\nresolver #1\n  nameserver[0] : 172.19.0.2\n"
	const primary = "DNS configuration\nresolver #1\n nameserver[0] : 192.0.2.15\n nameserver[1] : 2001:db8::2\nresolver #2\n domain : internal\n nameserver[0] : 10.0.0.1\n"
	resolvers := PrimaryResolvers(primary + scoped)
	if !reflect.DeepEqual(resolvers, []string{"192.0.2.15/32", "2001:db8::2/128"}) || ResolverPublished(primary+scoped) || !ResolverPublished("resolver #1\nnameserver[0] : "+Gateway+"\n"+scoped) {
		t.Fatal("wrong resolver scope", resolvers)
	}
	for _, s := range []string{scoped, "resolver #1\ndomain : internal\nnameserver[0] : 10.0.0.1", "resolver #1\nnameserver[0] : 127.0.0.1", "resolver #1\nnameserver[0] : 172.19.0.2", "resolver #1\nnameserver[0] : 10.0.0.1\nflags : Supplemental"} {
		if len(PrimaryResolvers(s)) != 0 {
			t.Fatal("selected scoped or recursive resolver")
		}
	}
	for _, capture := range []bool{false, true} {
		row := input(false)
		if capture {
			row["dns_mode"] = "hijack"
		}
		block := map[string]any{"action": "reject"}
		route := map[string]any{"final": "PROXY", "rules": []any{block}}
		dns := map[string]any{"rules": []any{block}}
		config := map[string]any{"inbounds": []any{row}, "outbounds": []any{map[string]any{"tag": "DIRECT", "type": "direct"}}, "route": route, "dns": dns}
		for i := 0; i < 2; i++ {
			ConfigureRuntime(config)
			PreserveResolvers(config, resolvers)
		}
		if !ProbeEnabled(config) || CaptureDNS(config) != capture || len(dns["rules"].([]any)) != 2 {
			t.Fatal("probe or DNS selection")
		}
		rules := route["rules"].([]any)
		if !reflect.DeepEqual(rules[1], block) {
			t.Fatal("lost user rule")
		}
		first := rules[0].(map[string]any)
		if capture {
			if len(rules) != 2 || first["ip_cidr"] != nil || first["action"] != "hijack-dns" {
				t.Fatal("capture scope", rules)
			}
		} else {
			if len(rules) != 3 || !reflect.DeepEqual(first["ip_cidr"], []any{Gateway + "/32"}) {
				t.Fatal("probe not isolated", rules)
			}
			last := rules[2].(map[string]any)
			if !reflect.DeepEqual(last["ip_cidr"], resolvers) || last["outbound"] != "DIRECT" || !reflect.DeepEqual(last["port"], []any{53}) {
				t.Fatal("resolver scope", last)
			}
		}
	}
}

func TestDNSProbe(t *testing.T) {
	for _, scenario := range []string{"valid", "wrong-id", "wrong-ip", "wrong-name", "malformed", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			client, peer := net.Pipe()
			defer client.Close()
			defer peer.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if scenario == "cancel" {
				cancel()
			}
			go func() {
				var packet [512]byte
				for i := 0; i < 3; i++ {
					n, err := peer.Read(packet[:])
					if err != nil {
						return
					}
					var msg dnsmessage.Message
					if msg.Unpack(packet[:n]) != nil || len(msg.Questions) != 1 {
						return
					}
					q := msg.Questions[0]
					if q.Name.String() != probeName+"." {
						return
					}
					msg.Response = true
					body := &dnsmessage.AResource{A: [4]byte{192, 0, 2, 53}}
					if scenario == "wrong-id" {
						msg.ID++
					}
					if scenario == "wrong-ip" {
						body.A[3]++
					}
					if scenario == "wrong-name" {
						msg.Questions[0].Name = dnsmessage.MustNewName("other.invalid.")
					}
					msg.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class}, Body: body}}
					raw, err := msg.Pack()
					if err != nil {
						return
					}
					if scenario == "malformed" {
						raw = raw[:4]
					}
					if _, err = peer.Write(raw); err != nil {
						return
					}
				}
			}()
			err := VerifyDNS(ctx, client)
			if (err == nil) != (scenario == "valid") {
				t.Fatal("unexpected result", err)
			}
		})
	}
}

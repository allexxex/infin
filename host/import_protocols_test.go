//go:build !infin_router

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Exercise the browser decoder with synthetic Clash, sing-box, Xray and
// Base64 subscriptions. Every proxy endpoint is a loopback address.
const importProtocolFixtures = `const {readFileSync}=require("node:fs")
const codec=require("node:vm").runInNewContext(readFileSync("../src/codec.js","utf8")+"\n;InfinCodec",{URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa})
const uuid="01234567-89ab-4def-8123-0123456789ab", password="example-only", username="test"
const key=n=>Buffer.alloc(32,n).toString('base64')
const tls={tls:true,servername:"host.invalid"}
const ws={network:"ws","ws-opts":{path:"/probe",headers:{Host:"host.invalid"}}}
const proxies=[
  ...["auto","zero","none","aes-128-gcm","chacha20-poly1305"].map(cipher=>({type:"vmess",name:"vmess-"+cipher,uuid,cipher,...ws,...tls})),
  ...["tcp","grpc"].map(network=>({type:"vmess",name:"vmess-auto-"+network,uuid,cipher:"auto",network,...tls})),
  {type:"vless",uuid,network:"grpc","grpc-opts":{"grpc-service-name":"example"},...tls},
  {type:"vless",name:"vision",uuid,flow:"xtls-rprx-vision","reality-opts":{"public-key":Buffer.alloc(32,11).toString('base64url'),"short-id":"deadbeef"},...tls},
  {type:"vless",name:"legacy",uuid,tls:true,network:"ws","ws-path":"/legacy","ws-headers":{Host:"legacy.invalid"}},
  {type:"trojan",password,...ws,...tls},
  {type:"ss",cipher:"aes-128-gcm",password},
  {type:"ss",name:"ss2022",cipher:"2022-blake3-aes-128-gcm",password:Buffer.alloc(16,12).toString("base64")},
  {type:"hysteria2",password,ports:"18080-18090,18100",obfs:"salamander","obfs-password":password,...tls},
  {type:"tuic",uuid,password,"congestion-controller":"bbr","udp-relay-mode":"quic",...tls},
  {type:"anytls",password,...tls},
  {type:"snell",name:"snell4",version:4,psk:password,"obfs-opts":{mode:"http",host:"host.invalid"}},
  {type:"snell",name:"snell6",version:6,psk:password},
  {type:"ssh",username,password,"host-key":["ssh-ed25519 "+Buffer.concat([Buffer.from("0000000b7373682d6564323535313900000020","hex"),Buffer.alloc(32,3)]).toString("base64")]},
  {type:"wireguard",ip:"10.88.13.2","private-key":key(1),"public-key":key(2),"allowed-ips":["0.0.0.0/0"]},
  ...["socks4","socks4a","socks5","socks5-tls","http","https","h2-connect","masque","trust-tunnel"].map(type=>({type,username,password})),
].map(node=>({name:node.type,server:"127.0.0.1",port:12443,...node}))
const parsed=codec.parse(JSON.stringify({proxies}))
for(const input of proxies){
  const node=parsed.outbounds.find(q=>q.tag===input.name)
  if(!node)throw Error("decoder lost "+input.name+": "+parsed.warnings.join(", "))
}
const assert=require("node:assert/strict")
for(const row of parsed.outbounds.filter(n=>n.tag.startsWith("vmess-auto")))assert.equal(row.security,"aes-128-gcm")
const legacy=parsed.outbounds.find(n=>n.tag==="legacy")
assert.equal(legacy.transport.path,"/legacy")
assert.equal(legacy.transport.headers.Host,"legacy.invalid")
assert.equal(legacy.tls.server_name,"legacy.invalid")
const native=[
  {type:"vmess",tag:"vmess-aes-128-cfb",uuid,security:"aes-128-cfb",global_padding:true,authenticated_length:true,transport:{type:"ws",path:"/probe"}},
  {type:"hysteria2",tag:"hy-hop",password,server_ports:["18080:18090"],hop_interval:"15s",hop_interval_max:"30s"},
  {type:"tuic",tag:"tuic-stream",uuid,password,udp_over_stream:true,zero_rtt_handshake:true},
  {type:"vless",tag:"dual",uuid,network:["tcp","udp"]},
  {type:"vmess",tag:"native-auto",uuid,security:"auto",transport:{type:"ws",path:"/probe"}},
].map(n=>({server:"127.0.0.1",server_port:18080,tls:{enabled:true,server_name:"host.invalid"},...n}))
const imported=codec.parse(JSON.stringify({outbounds:native}))
assert.equal(imported.outbounds.length,native.length,imported.warnings.join(", "))
const [cfb,hy,stream,dual]=imported.outbounds
assert.equal(cfb.global_padding,true)
assert.equal(cfb.authenticated_length,true)
assert.equal(hy.hop_interval,"15s")
assert.equal(hy.hop_interval_max,"30s")
assert.equal(stream.udp_over_stream,true)
assert.equal(stream.zero_rtt_handshake,true)
assert.deepEqual(Array.from(dual.network).sort(),["tcp","udp"])
const xray=codec.parse(JSON.stringify({outbounds:[{
  protocol:"vless",tag:"xray",settings:{address:"127.0.0.1",port:8443,id:uuid,encryption:"none"},
  streamSettings:{security:"tls",tlsSettings:{serverName:"edge.invalid"},network:"ws",
    wsSettings:{host:"cdn.invalid",path:"/ws?ed=1024"}}
}]}))
assert.equal(xray.outbounds[0].transport.max_early_data,1024)
const base64=codec.parse(Buffer.from("trojan://example@127.0.0.1:443?security=tls&sni=host.invalid&type=ws&path=%2Ftest#base64").toString("base64"))
assert.equal(base64.outbounds[0].transport.path,"/test")
process.stdout.write(JSON.stringify(parsed.outbounds.concat(imported.outbounds,xray.outbounds,base64.outbounds)))`

func TestImportedProtocolCompatibility(t *testing.T) {
	c := probeTestCore(t)
	if !c.enhanced {
		t.Skip("requires the enhanced core for Snell, secure SOCKS and CONNECT transports")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires Node.js to load the subscription decoder")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, node, "-e", importProtocolFixtures).CombinedOutput()
	if err != nil {
		t.Fatalf("decode: %v %s", err, output)
	}
	dec := json.NewDecoder(bytes.NewReader(output))
	dec.UseNumber()
	var nodes []map[string]any
	if err = dec.Decode(&nodes); err != nil || len(nodes) == 0 {
		t.Fatalf("invalid decoder output: %v", err)
	}

	t.Logf("%d synthetic imports", len(nodes))
	// The probe endpoint decodes an independent copy. Reassemble the accepted
	// records for a single offline check against the same core as the app.
	var s server
	runtimeConfig := map[string]any{}
	probeConfig := map[string]any{}
	for _, n := range nodes {
		tag, _ := n["tag"].(string)
		body, err := json.Marshal([]any{n})
		if err != nil {
			t.Fatal(err)
		}
		accepted, err := s.probeInputs(probeRequest{Kind: "delay", Names: []string{tag}, Nodes: body})
		if err != nil {
			t.Fatalf("probe rejected %s: %v", tag, err)
		}
		key := "outbounds"
		if n["type"] == "wireguard" {
			key = "endpoints"
		}
		runtimeConfig[key] = append(arr(runtimeConfig[key]), n)
		probeConfig[key] = append(arr(probeConfig[key]), accepted[0])
	}
	target, err := prepare(configRequest{Config: runtimeConfig, Probe: true})
	if err != nil {
		t.Fatal(err)
	}
	defer target.dispose()
	p := newPool()
	defer p.cancel()
	addTunnelDNS(probeConfig)
	if err = p.configure(probeConfig, nil); err != nil {
		t.Fatal(err)
	}
	if len(p.users) != len(nodes) || len(target.pool.users) != len(nodes) {
		t.Fatal("missing private probe account")
	}
	if !reflect.DeepEqual(physicalRows(runtimeConfig), physicalRows(probeConfig)) {
		t.Fatal("probe and connection nodes diverged")
	}
	for _, raw := range physicalRows(runtimeConfig) {
		row := asMap(raw)
		if row["type"] == "vmess" {
			want := strings.TrimPrefix(row["tag"].(string), "vmess-")
			if row["tag"] == "native-auto" {
				want = "auto"
			} else if want == "auto" || strings.HasPrefix(want, "auto-") {
				want = "aes-128-gcm"
			}
			if row["security"] != want {
				t.Errorf("%s got %v, want %s", row["tag"], row["security"], want)
			}
		}
	}
	for label, config := range map[string]map[string]any{"runtime": runtimeConfig, "probe": probeConfig} {
		data, err := json.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, c.core, "check", "-c", "stdin")
		setupChild(cmd)
		cmd.Stdin = bytes.NewReader(data)
		if logs, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s check: %v %s", label, err, logs)
		}
	}
}

func TestImportedProtocolProbeFields(t *testing.T) {
	for _, tc := range []struct {
		kind    string
		valid   map[string]any
		invalid []map[string]any
	}{
		{"vmess", map[string]any{"global_padding": true, "authenticated_length": false}, []map[string]any{
			{"global_padding": "true"}, {"authenticated_length": 1}, {"udp_over_stream": true}, {"hop_interval": "15s"},
		}},
		{"tuic", map[string]any{"udp_over_stream": true, "zero_rtt_handshake": false}, []map[string]any{
			{"udp_relay_mode": "quic"}, {"udp_over_stream": "yes"}, {"zero_rtt_handshake": nil}, {"global_padding": true},
		}},
		{"hysteria2", map[string]any{"hop_interval": "5s", "hop_interval_max": "1m"}, []map[string]any{
			{"hop_interval": "4s"}, {"hop_interval": 5}, {"hop_interval_max": "invalid"}, {"hop_interval": "2m"}, {"hop_interval_max": "-5s"},
		}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			n := map[string]any{"type": tc.kind, "server": "127.0.0.1", "server_port": json.Number("8443"), "tag": "sample"}
			maps.Copy(n, tc.valid)
			if !probeNode(n) {
				t.Fatal("valid protocol options rejected")
			}
			for _, patch := range tc.invalid {
				bad := maps.Clone(n)
				maps.Copy(bad, patch)
				if probeNode(bad) {
					t.Errorf("invalid options admitted: %v", patch)
				}
			}
		})
	}
}

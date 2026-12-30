// SPDX-License-Identifier: GPL-3.0-or-later
// The service owns only the Windows adapter. sing-box still runs the usual
// unprivileged packet stack, routing, DNS, selectors and telemetry.
'use strict'
module.exports=function tunBridge(patch,save,overlay){
 // Only a host actually observed on this connection can replace an IP.
 // A reverse DNS cache entry may belong to a different site on the same CDN.
 patch('adapter/inbound.go',['type InboundContext struct {','type InboundContext struct {\nInfinWebHost string `json:"-"`'])
 for(const protocol of ['tls','quic','http']){
  patch('common/sniff/'+protocol+'.go',['metadata.Domain = domain','metadata.Domain = domain\nmetadata.InfinWebHost = domain'])
 }
 overlay('route/infin_tun_web.go','tun-web')
 // Keep address evidence for matching and telemetry only. A geolocation
 // lookup must not force a domain-capable proxy to dial that probe's IP.
 patch('option/route.go',['type RouteOptions struct {','type RouteOptions struct {\nInfinSmartDNS bool `json:"infin_smart_dns,omitempty"`'])
 patch('route/router.go',['type Router struct {','type Router struct {\ninfinSmartDNS bool'],
   ['return &Router{','return &Router{\ninfinSmartDNS: options.InfinSmartDNS,'])
 patch('route/route.go',
  ['outbound := chain[len(chain)-1]', 'outbound := chain[len(chain)-1]\nif r.infinSmartDNS { infinSmartDestination(&metadata, outbound.Type()) }',2],
  ['conn = tracker.RoutedConnection(ctx, conn, metadata, selectedRule, selectedOutbound)\n\t}',
   'conn = tracker.RoutedConnection(ctx, conn, metadata, selectedRule, selectedOutbound)\n\t}\n infinTunWebDestination(&metadata, chain[len(chain)-1].Type())'],
  ['if metadata.FakeIP {\n\t\tconn = newFakeIPNATPacketConn',
   'if metadata.FakeIP || infinTunWebDestination(&metadata, chain[len(chain)-1].Type()) {\n\t\tconn = newFakeIPNATPacketConn'])
 patch('protocol/tun/inbound.go',
  ['t.tunOptions.Name = tun.CalculateInterfaceName("")','t.tunOptions.Name = infinTunDefaultName()'],
  ['tunInterface, err = tun.New(tunOptions)','tunInterface, err = infinOpenTun(&tunOptions, t.stack)'],
  ['tun.NewStack(t.stack, tun.StackOptions{','tun.NewStack(infinTunStack(t.stack, tunInterface), tun.StackOptions{'])
 patch('cmd/sing-box/cmd_version.go',
  ['version += "Environment: "','if runtime.GOOS == "windows" || runtime.GOOS == "darwin" { version += "infin tun service v1\\n" }\nversion += "Environment: "'])
 overlay('protocol/tun/infin_bridge_darwin.go','tun-bridge_darwin')
 overlay('protocol/tun/infin_bridge_windows.go','tun-bridge_windows')
 overlay('protocol/tun/infin_gvisor_windows.go','tun-gvisor_windows')
 const fs=require('node:fs'),path=require('node:path')
 const shared=fs.readFileSync(path.join(__dirname,'../platforms/desktop/windows/tunservice/pipeio_windows.go'),'utf8')
 if(!/^package main$/m.test(shared))throw Error('Unexpected Windows pipe package')
 save('protocol/tun/infin_pipeio_windows.go',shared.replace(/^package main$/m,'package tun'))
 save('protocol/tun/infin_bridge_other.go',`//go:build !windows && (!darwin || ios)

package tun

import "github.com/sagernet/sing-tun"

func infinTunDefaultName() string { return tun.CalculateInterfaceName("") }
func infinTunStack(requested string, _ tun.Tun) string { return requested }
func infinOpenTun(options *tun.Options, _ string) (tun.Tun, error) {
 return tun.New(*options)
}
`)
}

// Optional, test-only overlay. After prepare.cjs, run this file with the
// same source and overlay directories. From the source directory run
// go test -overlay <overlay>/infin-tun-tests.json -run TestInfinTun ./protocol/tun
if(require.main===module){
 const fs=require('node:fs'),path=require('node:path')
 const src=path.resolve(process.argv[2]),out=path.resolve(process.argv[3])
 const data=JSON.parse(fs.readFileSync(path.join(out,'overlay.json'),'utf8'))
 const pkg=path.join(src,'protocol/tun')
 if(!data.Replace[path.join(pkg,'infin_bridge_windows.go')])throw Error('Prepare the matching infin overlay first')
 data.Replace[path.join(pkg,'infin_bridge_windows_test.go')]=path.join(__dirname,'tun-bridge_windows_test.go.in')
 data.Replace[path.join(pkg,'infin_gvisor_windows_test.go')]=path.join(__dirname,'tun-gvisor_windows_test.go.in')
 data.Replace[path.join(src,'route/infin_tun_web_test.go')]=path.join(__dirname,'tun-web_test.go.in')
 data.Replace[path.join(src,'adapter/infin_flow_dns_test.go')]=path.join(__dirname,'flow-dns_test.go.in')
 fs.writeFileSync(path.join(out,'infin-tun-tests.json'),JSON.stringify(data,null,2))
}

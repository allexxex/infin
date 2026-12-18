// SPDX-License-Identifier: GPL-3.0-or-later
// The service owns only the Windows adapter. sing-box still runs the usual
// unprivileged packet stack, routing, DNS, selectors and telemetry.
'use strict'
module.exports=function tunBridge(patch,save,overlay){
 patch('protocol/tun/inbound.go',
  ['t.tunOptions.Name = tun.CalculateInterfaceName("")','t.tunOptions.Name = infinTunDefaultName()'],
  ['tunInterface, err = tun.New(tunOptions)','tunInterface, err = infinOpenTun(&tunOptions, t.stack)'])
 patch('cmd/sing-box/cmd_version.go',
  ['version += "Environment: "','if runtime.GOOS == "windows" { version += "infin tun service v1\\n" }\nversion += "Environment: "'])
 overlay('protocol/tun/infin_bridge_windows.go','tun-bridge_windows')
 const fs=require('node:fs'),path=require('node:path')
 const shared=fs.readFileSync(path.join(__dirname,'../platforms/desktop/windows/tunservice/pipeio_windows.go'),'utf8')
 if(!/^package main$/m.test(shared))throw Error('Unexpected Windows pipe package')
 save('protocol/tun/infin_pipeio_windows.go',shared.replace(/^package main$/m,'package tun'))
 save('protocol/tun/infin_bridge_other.go',`//go:build !windows

package tun

import "github.com/sagernet/sing-tun"

func infinTunDefaultName() string { return tun.CalculateInterfaceName("") }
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
 fs.writeFileSync(path.join(out,'infin-tun-tests.json'),JSON.stringify(data,null,2))
}

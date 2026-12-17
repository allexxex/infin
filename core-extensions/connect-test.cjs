// SPDX-License-Identifier: GPL-3.0-or-later
// After prepare.cjs, extend a private test overlay only. Neither tests nor
// test credentials enter release executables or the original source tree.
'use strict'
const fs=require('node:fs'),path=require('node:path')
const root=path.resolve(process.argv[2]),overlay=path.resolve(process.argv[3],'overlay.json')
const data=JSON.parse(fs.readFileSync(overlay,'utf8'))
if(!data.Replace[path.join(root,'protocol/http/infin_http_pool.go')])throw Error('prepare the matching test overlay first')
data.Replace[path.join(root,'protocol/http/infin_connect_test.go')]=path.join(__dirname,'connect_test.go.in')
// Reuse the guest loopback checks on desktop builds. Its separate NIC
// test only runs inside the guest, where the test controls addressing.
const netTest=fs.readFileSync(path.join(__dirname,'../platforms/android/tests/infin_local_android_test.go.in'),'utf8')
 .split('func TestInfinAndroidNonLoopback')[0].replace('//go:build android','//go:build linux || windows || darwin')
 .replaceAll('TestInfinAndroid','TestInfinLink')
const filename=path.join(path.dirname(overlay),'infin_link_test.go')
fs.writeFileSync(filename,netTest)
data.Replace[path.join(root,'route/infin_link_test.go')]=filename
data.Replace[path.join(root,'protocol/group/infin_subnet_test.go')]=path.join(__dirname,'subnet_test.go.in')
data.Replace[path.join(root,'route/rule/infin_network_item_test.go')]=path.join(__dirname,'network_item_test.go.in')
fs.writeFileSync(overlay,JSON.stringify(data,null,2))

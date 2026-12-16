// Materialize a standalone copy for the Apple source archive. No desktop
// controller or executable is linked into the network extension.
const fs = require('node:fs')
const { join } = require('node:path')
const host = join(__dirname, '../../../host')
for (const filename of ['smart.go','relay.go','udp.go','transport.go','upstream.go',
  'telemetry_windows.go','telemetry_linux.go','telemetry_darwin.go','native_probe.go',
  'meter_dns.go','asn.go']) {
  const body=fs.readFileSync(join(host,filename),'utf8').replace(/\r\n/g,'\n')
    .replace('package main','package tunnel').replace(/\bGroupPlan\b/g,'groupPlan')
  fs.writeFileSync(join(__dirname,filename),'// Adapted from infin/host by sync.cjs. Keep private to the packet extension.\n'+body)
}
fs.copyFileSync(join(host,'asn.bin'),join(__dirname,'asn.bin'))

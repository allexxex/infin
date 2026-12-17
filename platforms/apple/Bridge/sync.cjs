// Materialize a standalone copy for the Apple source archive. No desktop
// controller or executable is linked into the network extension.
const fs = require('node:fs')
const { join } = require('node:path')
const host = join(__dirname, '../../../host')
for (const filename of ['smart.go','quic.go','smart_explain.go','relay.go','flow.go','endpoints.go','udp.go','transport.go','upstream.go',
  'telemetry_windows.go','telemetry_linux.go','telemetry_darwin.go','native_probe.go','probe_udp.go','probe_transfer.go','network_sample.go','auto_group.go',
  'meter_dns.go','asn.go']) {
  const body=fs.readFileSync(join(host,filename),'utf8').replace(/\r\n/g,'\n')
    .replace('package main','package tunnel').replace(/\bGroupPlan\b/g,'groupPlan')
  fs.writeFileSync(join(__dirname,filename),'// Adapted from infin/host by sync.cjs. Keep private to the packet extension.\n'+body)
}
for (const name of ['asn.bin','country.bin'])fs.copyFileSync(join(host,name),join(__dirname,name))
for (const name of ['address.cjs','address.go.in','quic.cjs','quic.go.in','identity.cjs','identity.go.in','notices.cjs','notices.go.in','links.cjs','subnet.cjs','subnet.go.in','android-local.cjs','android-local.go.in','local-lan.go.in','http_pool.go.in','http_stream.go.in','http_udp.go.in','http-rules.cjs','http_fields.go.in','http_item.go.in','http_state.go.in'])fs.copyFileSync(join(host,'../core-extensions',name),join(__dirname,name))

fs.copyFileSync(join(host,'../core-extensions/network_item.go.in'),join(__dirname,'network_item.go.in'))

// Keep data-only parsers in the source package synchronized with desktop.
for(const name of ['codec','proxy-profile','groups','surge-rules','policy']){
  fs.copyFileSync(join(host,'..','src',name+'.js'),join(__dirname,'../App/Resources',name+'.js'))
}

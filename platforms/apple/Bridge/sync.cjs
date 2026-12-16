// Run from a full infin tree. Keep the endpoint dispatcher and TCP/UDP
// learning code in sync without exposing a desktop controller to gomobile.
const { readFileSync, writeFileSync } = require('node:fs')
const { join } = require('node:path')
const host = join(__dirname, '../../../host')
for (const filename of ['smart.go', 'relay.go', 'udp.go','transport.go','upstream.go','telemetry_windows.go','telemetry_linux.go','telemetry_darwin.go','native_probe.go']) {
  let body = readFileSync(join(host, filename), 'utf8').replace(/\r\n/g, '\n')
  if (filename === 'native_probe.go') body=body.replace('//go:build infin_router','').trimStart()
  if (filename === 'smart.go') {
    const start = body.indexOf('func (t *target) monitor(')
    const end = body.indexOf('var badPlan =', start)
    if (start < 0 || end < 0) throw Error('Review the host policy engine layout')
    body = (body.slice(0, start) + body.slice(end)).replace(/^\s*"(context|encoding\/json|net\/http|net\/url)"\n/gm, '\n')
  }
  body = body.replace(/\n{3,}/g, '\n\n').replace(/import \(\n\n/,'import (\n').replace('package main','package tunnel').replace(/\bGroupPlan\b/g, 'groupPlan')
  writeFileSync(join(__dirname,filename), '// Adapted from infin/host by sync.cjs. Keep private to the packet extension.\n' + body)
}


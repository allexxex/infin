'use strict'
const { readFileSync } = require('node:fs')
const { join } = require('node:path')
const vm = require('node:vm')
const assert = require('node:assert/strict')
const host = {
  nativeURL(value) {
    try {
      const url = new URL(value)
      return JSON.stringify({
        hostname: url.hostname, port: url.port, username: url.username, password: url.password,
        pathname: url.pathname, search: url.search, items: [...url.searchParams]
      })
    } catch { return 'null' }
  }
}
vm.createContext(host)
for (const name of ['environment.js', 'js-yaml.min.js', 'codec.js']) {
  vm.runInContext(readFileSync(join(__dirname, '../App/Resources', name), 'utf8'), host)
}
const decode = vm.runInContext('InfinCodec.parse',host)
const key = '9f702a26-4425-41b9-856f-f964f2034393'
const body = [
  'trojan://demo@test.invalid:443?security=tls#%E6%B5%8B%E8%AF%95',
  'vless://'+key+'@test.invalid:8443?security=tls&type=ws&path=%2Ftest#vless',
  'ss://'+Buffer.from('aes-128-gcm:demo').toString('base64url')+'@test.invalid:8388#test',
  'hy2://demo@test.invalid:8443#hy2',
  'socks5://demo:test@127.0.0.1:8080#local'
].join('\n')
const nodes = decode(Buffer.from(body).toString('base64')).outbounds
assert.equal(nodes.length,5)
assert.equal(nodes[0].tag,'测试')
assert.equal(nodes[1].transport.path,'/test')
assert.equal(decode(JSON.stringify({outbounds:nodes})).outbounds.length,5)
assert.equal(decode('proxies: [{name: demo, type: http, server: test.invalid, port: 8080}]').outbounds.length,1)
const unsafe = decode('trojan://secret@test.invalid:443?pinSHA256=sample')
assert.equal(unsafe.skipped,1)
assert.doesNotMatch(JSON.stringify(unsafe.warnings),/secret|test\.invalid/)
console.log('离线订阅解析脚本通过')


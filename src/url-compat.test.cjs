const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {createContext,runInContext}=require('node:vm')
// Android 13 with WebView 129 returns no host or port for a non-special
// scheme. Simulate that older parser even on Node with a modern URL.
class LegacyURL extends URL {
 get hostname(){return /^https?:$/.test(this.protocol)?super.hostname:''}
 get port(){return /^https?:$/.test(this.protocol)?super.port:''}
}
const context=createContext({URL:LegacyURL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa})
for(const file of ['codec.js','policy.js'])runInContext(readFileSync(join(__dirname,file),'utf8'),context)
const [codec,policy]=runInContext('[InfinCodec,InfinPolicy]',context)
const parse=s=>codec.parse(s).outbounds
test('opaque custom URL schemes do not erase node endpoints, explicit 443 or credentials',()=>{
 const uuid='00000000-0000-0000-0000-000000000001'
 for(const [scheme,port,user] of [['socks5',43851,''],['socks4a',443,'u@'],['http',80,''],['https',443,'u:p@'],['trojan',443,'p@'],['hy2',443,'p%40a@'],['tuic',8443,uuid+':p%23a@'],['vless',443,uuid+'@'],['ss',4443,btoa('aes-128-gcm:test')+'@'],['anytls',443,'p@']]){
  const [node]=parse(scheme+'://'+user+'127.0.0.1:'+port+'#demo')
  assert.ok(node,scheme)
  assert.equal(node.server,'127.0.0.1')
  assert.equal(node.server_port,port)
  if(scheme==='hy2')assert.equal(node.password,'p@a')
  if(scheme==='tuic')assert.equal(node.password,'p#a')
 }
 assert.equal(parse('socks5://[2001:db8::8]:443')[0].server,'2001:db8::8')
 assert.equal(parse('socks5://例子.测试:8888')[0].server,'xn--fsqu00a.xn--0zwm56d')
})
test('default URL ports cannot silently fill a missing or malformed node endpoint',()=>{
 for(const endpoint of ['demo.example.com','demo.example.com:','demo.example.com:0',':81','demo.example.com:99999','/example.com:443','example.com:43@bad','user@x\\bad:443','demo.example.com%2e:1234','example.org:443/a/..','example.org:443/abc','example.org:443?x=1','user@bad:443:80']){
  assert.equal(parse('socks5://'+endpoint).length,0,endpoint)
 }
})
test('DNS ports and paths survive on WebViews without a generic URL parser',()=>{
 const server=(dnsType,dnsAddress)=>policy.dnsPlan({...policy.defaults(),dnsType,dnsAddress}).servers.find(s=>s.tag==='custom')
 for(const type of ['tcp','udp','tls','quic','h3','https']){
  const s=server(type,type+'://[2001:db8::2]:443')
  assert.equal(s.server,'2001:db8::2')
  assert.equal(s.server_port,type==='https'?undefined:443)
 }
 const item=server('h3','h3://resolver.example.org:4443/path')
 assert.equal(item.path,'/path');assert.equal(item.server_port,4443)
 for(const u of ['tls://1.1.1.1:443','udp://1.1.1.1/path','udp://user@1.1.1.1','udp:///1.1.1.1','udp://1.1.1.1:0']){
  assert.throws(()=>server('udp',u))
 }
})

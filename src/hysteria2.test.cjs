const test = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs'), vm = require('node:vm'), path = require('node:path')
const ctx=vm.createContext({URL, URLSearchParams, TextEncoder, TextDecoder, atob, btoa})
for (const file of ['assets/js-yaml.min.js','src/codec.js']) vm.runInContext(fs.readFileSync(path.join(__dirname,'..',file),'utf8'),ctx)
const codec=vm.runInContext('InfinCodec',ctx)
const parse=s=>JSON.parse(JSON.stringify(codec.parse(s)))
const link='hysteria2://test%21@relay.example.org:2083/?alpn=h3&security=tls&obfs=salamander&obfs-password=sample&sni=relay.example.org&mport='

test('Base64 mixed subscription preserves Hysteria 2 hopping and VMess nodes',()=>{
 const vmess='vmess://'+btoa(JSON.stringify({ps:'B',add:'relay.example.org',port:443,id:'12345678-1111-2222-3333-444455556666',net:'ws',tls:'tls'}))
 const sub=btoa([link+'20000-30000%2C443#A',vmess,vmess].join('\n'))
 const {outbounds,skipped,warnings}=parse(sub)
 assert.equal(skipped,0)
 assert.equal(outbounds.length,3)
 assert.deepEqual(warnings,[])
 const node=outbounds[0]
 assert.equal(node.type,'hysteria2')
 assert.equal(node.server_port,2083)
 assert.deepEqual(node.server_ports,['20000:30000','443:443'])
 assert.deepEqual(node.obfs,{type:'salamander',password:'sample'})
 assert.deepEqual(node.tls.alpn,['h3'])
 assert.deepEqual(parse(codec.share(node)).outbounds[0],node)
 assert.deepEqual(parse(JSON.stringify({outbounds})).outbounds,outbounds)
})
test('hy2 URI, Clash and native sing-box range formats',()=>{
 for(const source of ['hy2://p@[2001:db8::1]:20000-30000,443?sni=example.org',
    'proxies:\n - {name: A, type: hysteria2, server: s.example.org, port: 2083, ports: "20000-30000,443", password: p}',
    JSON.stringify({type:'hysteria2',server:'s.example.org',server_ports:['20000:30000','443'],password:'p',tls:{enabled:true}})]){
   const r=parse(source)
   assert.equal(r.skipped,0)
   assert.deepEqual(r.outbounds[0]?.server_ports,['20000:30000','443:443'])
 }
})
test('reject malformed hops, repeated parameters and unsupported TLS rather than dropping constraints',()=>{
 for(const suffix of ['','0','-123','30-10','65536','0-65535','1-5,4-20','10,,11','2-3&mport=22','20000-30000&pinSHA256=sample','2000-3000&splitHttp=x','2-3,4:65536',Array.from({length:129},(_,i)=>i+1).join(',')]){
   assert.equal(parse(link+suffix).outbounds.length,0)
 }
 assert.equal(parse(link.replace('hysteria2','trojan')+'8443').outbounds.length,0)
 assert.equal(parse('hy2://p@relay.example.org:100-200?mport=200-300').outbounds.length,0)
})

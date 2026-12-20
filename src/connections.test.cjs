// Exercise the exact fields used by both filtering and rendering.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const source=readFileSync(join(__dirname,'workspace.js'),'utf8')
function renderRows(connections,tunIssue){
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,location:{search:'?console'},connections,tunIssue}
 return runInNewContext('(()=>{\n'+source.replace('return {active,init}','')+
  '\nstat={running:true};traffic={connections,tunIssue};return (s="")=>{connectionFilter=s;return connectionRows()}})()',ctx)
}
test('internal SOCKS rule details are removed before search and chains read from group to exit',()=>{
 const ip='2001:db8::42'
 const row={id:'abc-1',metadata:{destinationIP:ip,destinationPort:'443',network:'tcp'},
  chains:['node1','Smart','PROXY'],rule:'auth_user=privateMarker'}
 const render=renderRows([row])
 assert.match(render(),/\[2001:db8::42\]:443/)
 assert.match(render(),/tcp · 内部转接 · PROXY → Smart → node1/)
 assert.deepEqual(row.chains,['node1','Smart','PROXY'])
 assert.match(render('privateMarker'),/暂无匹配/)
 assert.match(render('smart'),/close:abc-1/)
 row.rule='privateMarker'
 row.metadata.type='socks/infin-1234'
 assert.doesNotMatch(render(),/privateMarker|infin-/)
 assert.match(render(),/内部转接/)
 row.metadata.type='mixed'
 row.rule='inbound=infin-abcdef'
 assert.match(render(),/内部转接/)
 row.rule='final'
 assert.match(render(),/FINAL · 未命中其他规则/)
})
test('URL credentials, arbitrary IDs and private chain labels never appear or match a search',()=>{
 const credential='https://name:privateMarker@example.invalid/data'
 const render=renderRows([{id:credential,metadata:{host:credential,destinationPort:'8080',
  process:'privateMarker@example.invalid',network:'tcp'},rule:'token=privateMarker',
  chains:['infin-tcp-a1b2c3','vless://privateMarker','<img onerror=alert(1)>','Smart']}])
 assert.doesNotMatch(render(),/privateMarker|infin-|<img|data-act="close:/)
 assert.match(render(),/Smart → &lt;img onerror=alert\(1\)&gt; → 已隐藏 → 已隐藏/)
 assert.match(render('privateMarker'),/暂无匹配/)
})
test('desktop TUN traffic is not the private SOCKS dispatch',()=>{
 assert.match(renderRows([],'UDP 或 QUIC 连接超时')(),/近期 TUN 错误 · UDP 或 QUIC 连接超时/)
 assert.doesNotMatch(renderRows([],'<img onerror=alert(1)>')(),/<img/)
 for(const type of ['tun/infin-tun-web','tun/tun-in']){
  const row={metadata:{type,host:'example.invalid',network:'tcp'},rule:'final',chains:['PROXY']}
  const html=renderRows([row])()
  assert.match(html,/tcp · TUN · FINAL/)
  assert.doesNotMatch(html,/内部转接|infin-tun-web/)
  assert.doesNotMatch(renderRows([{...row,rule:'auth_user=privateMarker'}])(),/privateMarker/)
 }
})
test('ordinary process, domain, IP and rule searches keep the close action',()=>{
 const render=renderRows([null,{id:'a_b-9',metadata:{host:'media.example.org',
  destinationIP:'192.0.2.1',process:'Demo.exe',network:'udp',destinationPort:443},
  rule:'DOMAIN-SUFFIX,example.org',chains:null}])
 for(const key of ['MEDIA','192.0.2.1','Demo','domain-suffix','UDP']){
  const html=render(key)
  assert.match(html,/media.example.org:443/)
  assert.match(html,/close:a_b-9/)
 }
})

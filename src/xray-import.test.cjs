// Synthetic 3X-UI and Xray exports. No subscription access or network calls.
const test=require('node:test'),assert=require('node:assert/strict')
const {readFileSync}=require('node:fs'),{join}=require('node:path')
const {runInNewContext}=require('node:vm')
const codec=runInNewContext(readFileSync(join(__dirname,'codec.js'),'utf8')+';InfinCodec',
 {URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa})
const parse=v=>JSON.parse(JSON.stringify(codec.parse(JSON.stringify(v))))
const id='12345678-1234-4321-9123-123456789012',address='example.invalid',port=443
const ws={network:'ws',security:'tls',wsSettings:{host:'cdn.invalid',path:'/test',headers:{'X-Test':'one'}},
 tlsSettings:{serverName:'edge.invalid',alpn:['http/1.1'],fingerprint:'chrome',allowInsecure:false}}
const flat={protocol:'vmess',tag:'proxy',settings:{address,port,id,security:'auto',level:8},streamSettings:ws}
const legacy={...flat,settings:{vnext:[{address,port,users:[{id,alterId:0,security:'auto'}]}]}}
const profile=(node,remarks)=>({remarks,outbounds:[node,{protocol:'freedom',tag:'direct'},{protocol:'blackhole',tag:'block'}],
 inbounds:[{port:8080}],dns:{servers:['ignore.invalid']},routing:{rules:[{outboundTag:'block'}]}})
test('3X-UI flat and legacy Xray JSON profiles import the same independent VMess WS endpoint',()=>{
 const r=parse([profile(flat,'Flat'),profile(legacy,'Legacy')])
 assert.equal(r.format,'Xray JSON')
 assert.equal(r.skipped,0)
 assert.deepEqual(r.outbounds.map(n=>n.tag),['Flat','Legacy'])
 assert.ok(!JSON.stringify(r).includes('ignore.invalid'))
 const [n,other]=r.outbounds
 assert.deepEqual({...n,tag:'Legacy'},other)
 assert.deepEqual(n.transport,{type:'ws',path:'/test',headers:{Host:'cdn.invalid','X-Test':'one'}})
 assert.deepEqual(n.tls,{enabled:true,server_name:'edge.invalid',alpn:['http/1.1'],utls:{enabled:true,fingerprint:'chrome'}})
 assert.equal(n.uuid,id)
 assert.equal(n.server_port,port)
 assert.equal(n.alter_id,0)
 assert.equal(n.security,'auto')
})
test('Xray VLESS Reality supports both client key names and retains the short ID and flow',()=>{
 const key='b'.repeat(43)
 for(const alias of ['publicKey','password']){
  const settings={address,port,id,flow:'xtls-rprx-vision',encryption:'none'}
  const streamSettings={network:'raw',security:'reality',tcpSettings:{header:{type:'none'}},
   realitySettings:{[alias]:key,shortId:'01ab',serverName:'sni.invalid',fingerprint:'firefox',show:false,mldsa65Verify:''}}
  const r=parse(profile({protocol:'vless',tag:'proxy',settings,streamSettings},'Reality'))
  assert.equal(r.skipped,0)
  const [n]=r.outbounds
  assert.equal(n.flow,settings.flow)
  assert.deepEqual(n.tls.reality,{enabled:true,public_key:key,short_id:'01ab'})
  assert.equal(n.tls.utls.fingerprint,'firefox')
  assert.equal(n.tls.server_name,'sni.invalid')
  assert.ok(!n.tls.insecure)
 }
})
test('Xray standalone and nested JSON supports Trojan gRPC TLS and Shadowsocks',()=>{
 const pass='fake-password',server={address,port,password:pass}
 const streamSettings={network:'grpc',security:'tls',tlsSettings:{serverName:address,minVersion:'1.2'},
  grpcSettings:{serviceName:'service',multiMode:false}}
 const trojan={tag:'Trojan',protocol:'trojan',settings:{servers:[server]},streamSettings}
 const ss={tag:'SS',protocol:'shadowsocks',settings:{...server,method:'aes-128-gcm'}}
 const n=parse(trojan).outbounds[0]
 assert.deepEqual(n.transport,{type:'grpc',service_name:'service'})
 assert.equal(n.password,pass)
 assert.equal(n.tls.min_version,'1.2')
 const r=parse({outbounds:[trojan,ss]})
 assert.equal(r.skipped,0)
 assert.equal(r.outbounds[1].method,'aes-128-gcm')
 assert.equal(r.outbounds[1].password,pass)
 assert.deepEqual(parse({...ss,settings:{servers:[ss.settings]}}).outbounds,[r.outbounds[1]])
})
test('Xray websocket early data and HTTPUpgrade headers survive import without changing unrelated query values',()=>{
 const headers={host:'example.invalid','X-Test':'one'}
 const wsSettings={path:'/test?ed=1024&k=a%2Bb',headers}
 const web={...flat,streamSettings:{...ws,wsSettings}}
 const upgrade={...flat,streamSettings:{security:'tls',network:'httpupgrade',httpupgradeSettings:{path:'/other',headers}}}
 const result=parse([web,upgrade])
 assert.deepEqual(result.outbounds.map(n=>n.transport),[
  {type:'ws',path:'/test?k=a%2Bb',headers:{Host:'example.invalid','X-Test':'one'},max_early_data:1024,early_data_header_name:'Sec-WebSocket-Protocol'},
  {type:'httpupgrade',path:'/other',host:'example.invalid',headers:{'X-Test':'one'}}
 ])
})
test('Xray VMess preserves explicit padding and authenticated length, rejecting conflicting experiment flags',()=>{
 const importWith=flags=>parse({...flat,settings:{...flat.settings,...flags}})
 for(const flags of [{globalPadding:true,authenticatedLength:true},{globalPadding:true,experiments:'AuthenticatedLength|'}]){
  const [n]=importWith(flags).outbounds
  assert.equal(n.global_padding,true)
  assert.equal(n.authenticated_length,true)
 }
 assert.equal(importWith({authenticatedLength:false,experiments:'AuthenticatedLength'}).skipped,1)
 assert.equal(importWith({globalPadding:'yes'}).skipped,1)
})
test('3X-UI Hysteria imports only verified version 2 settings with a TLS transport',()=>{
 const settings={address,port,version:2},hysteriaSettings={version:2,auth:'fake-hysteria-password'}
 const streamSettings={network:'hysteria',security:'tls',tlsSettings:{serverName:address,alpn:['h3']},hysteriaSettings}
 const hy={protocol:'hysteria',tag:'proxy',settings,streamSettings}
 const r=parse(profile(hy,'HY2'))
 assert.deepEqual(r.outbounds,[{type:'hysteria2',tag:'HY2',server:address,server_port:port,password:hysteriaSettings.auth,tls:{enabled:true,server_name:address,alpn:['h3']}}])
 for(const bad of [{...hy,settings:{...settings,version:1}},{...hy,streamSettings:{...streamSettings,security:'none'}},
  {...hy,streamSettings:{...streamSettings,tlsSettings:{echConfigList:'unsupported'}}},
  {...hy,streamSettings:{...streamSettings,tlsSettings:{pinnedPeerCertSha256:'unsupported'}}},
  {...hy,streamSettings:{...streamSettings,hysteriaSettings:{...hysteriaSettings,version:1}}}]){
  assert.equal(parse(bad).skipped,1)
 }
})
test('Xray import refuses dependencies, ambiguous users, and lossy TLS or transport conversions',()=>{
 const secret='do-not-print'
 const tls=tlsSettings=>({...flat,streamSettings:{...ws,tlsSettings:{...ws.tlsSettings,...tlsSettings}}})
 const stream=streamSettings=>({...flat,streamSettings})
 const bad=[
  {...flat,proxySettings:{tag:secret}},
  {...legacy,settings:{vnext:[{address,port,users:[{id},{id}]}]}},
  {...legacy,settings:{...legacy.settings,address:secret}},
  {...flat,protocol:'vless',settings:{address,port,id,encryption:'unsupported'}},
  stream({...ws,sockopt:{dialerProxy:secret}}),
  stream({...ws,network:'xhttp'}),
  stream({...ws,security:'none'}),
  stream({...ws,wsSettings:{...ws.wsSettings,headers:{Host:secret}}}),
  stream({security:'reality',realitySettings:{publicKey:'A'.repeat(43),mldsa65Verify:secret}}),
  stream({network:'grpc',grpcSettings:{multiMode:true}}),
  stream({network:'tcp',tcpSettings:{header:{type:'http'}}}),
  tls({allowInsecure:'false'}),tls({pinnedPeerCertSha256:secret}),tls({echConfigList:secret}),
  tls({certificates:[{certificateFile:secret}]}),tls({verifyPeerCertByName:[secret]})
 ]
 for(const candidate of bad){
  const r=parse({outbounds:[candidate,flat]})
  assert.equal(r.outbounds.length,1)
  assert.equal(r.skipped,1)
  assert.doesNotMatch(JSON.stringify(r),/do-not-print/)
 }
})

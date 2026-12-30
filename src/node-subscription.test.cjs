// Subscription import only. Synthetic fixtures, no network or platform calls.
const test=require('node:test'),assert=require('node:assert/strict')
const {readFileSync}=require('node:fs'),{join}=require('node:path')
const {createContext,runInContext}=require('node:vm')
const context=createContext({URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa})
for(const file of ['assets/js-yaml.min.js','src/codec.js','src/proxy-profile.js'])
 runInContext(readFileSync(join(__dirname,'..',file),'utf8'),context)
const [codec,profile]=runInContext('[InfinCodec,InfinProxyProfile]',context)
const encode=s=>Buffer.from(s).toString('base64url')
const variants=s=>[s,encode(s),Buffer.from(s).toString('base64').match(/.{1,60}/g).join('\n')]
const uuid='12345678-1111-2222-3333-444455556666'
const tags=result=>Array.from(result.outbounds,node=>node.tag)
const ignored=/IGNORE_THIS|remote\.invalid|RULE-SET|script-path/
test('sub:// unwraps only a single remote subscription, leaving the signed query untouched',()=>{
 const url='https://subscription.example.org/组/feed?a=1&b=2+%2F%3D&b=~?'
 const standard=Buffer.from(url).toString('base64')
 for(const payload of [standard,standard.replace(/=+$/,''),encode(url),encodeURIComponent(standard),encode(encodeURIComponent(url))]){
  for(const suffix of ['','?remarks=%E5%90%8D&group=abc#demo','#中文备注','?url=https://remote.invalid/other']){
   assert.equal(codec.subscriptionURL('  sUb://'+payload+suffix+'\n'),url)
  }
 }
 const proxy='https://name:demo@example.org:443#Proxy'
 for(const value of [url,proxy,'proxies: []',encode(proxy),'vless://'+uuid+'@a.example.org:443#A']){
  assert.equal(codec.subscriptionURL('  '+value+'  '),value)
 }
 assert.equal(codec.parse(proxy).outbounds[0].type,'http')
 assert.equal(codec.parse('sub://'+encode(url)).outbounds.length,0)
})
test('malformed, nested or non-HTTPS sub:// inputs fail with a fixed safe diagnostic',()=>{
 const good='https://example.org/feed'
 const invalid=['','a','%xx','bad!','A+_z','//8=',encode(good)+'===',encode(good)+'%0A',
  encode(good)+'\n#IGNORE_THIS',encode(good)+'\nsub://'+encode(good),'A'.repeat(33000),
  ...['sub://'+encode(good),'http://example.org/','https:example.org','https:///example.org',
   'https://name:IGNORE_THIS@example.org:443','https://@example.org','https://example.org:0/',
   'https://example.org\\@remote.invalid/feed',good+'#fragment',good+'?key=%XZ',good+'\n',
   'vless://'+uuid+'@a.example.org:443#A',good+'?key='+'a'.repeat(8192)].map(encode)]
 for(const payload of invalid){
  assert.throws(()=>codec.subscriptionURL('sub://'+payload),e=>e.safe===true&&/HTTPS/.test(e.message)&&!ignored.test(e.message))
 }
})
test('only plain YAML nulls in VLESS flow are optional, quoted strings and unknown flows fail closed',()=>{
 const node='name: A, type: vless, server: a.example.org, port: 443, uuid: '+uuid+', network: ws, ws-opts: {path: /ws}'
 const parseFlow=v=>codec.parse('proxies: [{'+node+', flow: '+v+'}]')
 for(const value of ['null','Null','NULL','~','""','']){
  const result=parseFlow(value)
  assert.equal(result.skipped,0,value)
  assert.equal(result.outbounds[0].transport.path,'/ws')
  assert.equal(result.outbounds[0].flow,undefined)
 }
 for(const value of ['"null"',"'null'",'"~"','!!str null','unsupported','null, tls: null','null, tls: bad']){
  assert.equal(parseFlow(value).skipped,1,value)
 }
 assert.equal(parseFlow('xtls-rprx-vision').outbounds[0].flow,'xtls-rprx-vision')
 const doc=codec.parse('proxies:\n - type: vless\n   uuid: '+uuid+'\n   server: a.example.org\n   port: 443\n   flow: &empty null # note\n - {type: trojan, name: null, server: b.example.org, port: 443, password: *empty}')
 assert.equal(doc.skipped,0)
 assert.equal(doc.outbounds[1].password,'null')
 assert.equal(doc.outbounds[1].tag,'null')
 const n={type:'vless',server:'a.example.org',server_port:443,uuid}
 for(const flow of ['null',false,0])assert.equal(codec.parse(JSON.stringify({...n,flow})).skipped,1)
 assert.equal(codec.parse('vless://'+uuid+'@a.example.org:443?flow=null').skipped,1)
})
test('Shadowrocket header metadata is separate from invalid lines and never echoed',()=>{
 const link='vless://'+uuid+'@a.example.org:443?type=tcp#A'
 for(const input of variants(['# first','STATUS=IGNORE_THIS',link,'STATUS=second','bad',link].join('\r\n'))){
  const r=codec.parse(input)
  assert.equal(r.format,'Shadowrocket')
  assert.equal(r.ignored,1)
  assert.equal(r.skipped,2)
  assert.match(r.warnings.join(' '),/第 4 行.*第 5 行/)
  assert.doesNotMatch(JSON.stringify(r),ignored)
  assert.deepEqual(tags(r),['A','A (2)'])
 }
 for(const invalid of ['STATUS','STATUS=','STATUS_EXTRA=demo','STATUS://IGNORE_THIS']){
  assert.equal(codec.parse(invalid+'\n'+link).skipped,1,invalid)
 }
 const colon=codec.parse(encode('STATUS=剩余流量: 8 GB\n'+link))
 assert.equal(colon.ignored,1)
 assert.equal(colon.outbounds.length,1)
})
test('one native node plus five builtin entries, and 28 distinct compatibility nodes with shared endpoints',()=>{
 const n={type:'vless',tag:'A',server:'a.example.org',server_port:443,uuid}
 const native=codec.parse(JSON.stringify({outbounds:[n,...['selector','direct','block','dns','urltest'].map(type=>({type}))]}))
 assert.equal(native.ignored,5)
 assert.equal(native.skipped,0)
 assert.deepEqual(tags(native),['A'])
 const names=Array.from({length:28},(_,i)=>'A'+i)
 const yaml='proxies:\n'+names.map((name,i)=>'  - {name: '+name+', type: vless, server: n'+i%25+'.example.org, port: 443, uuid: '+uuid+(i===27?', network: ws, flow: null, ws-opts: {path: /ws}':', network: tcp')+'}').join('\n')
 const shadowrocket=['STATUS=demo',...names.map((name,i)=>'vless://'+uuid+'@n'+i%25+'.example.org:443?type=tcp#'+name)].join('\n')
 for(const input of [yaml,...variants(shadowrocket)]){
  const result=codec.parse(input)
  assert.equal(result.skipped,0)
  assert.equal(result.warnings.length,0)
  assert.deepEqual(tags(result),names)
  assert.equal(result.ignored,input===yaml?0:1)
 }
})
test('Clash YAML extracts local nodes and inline providers, ignoring groups, setup, remote providers and rules',()=>{
 const input=[
  '---','# fixture','mixed-port: 9090','dns: {enable: true, nameserver: [remote.invalid]}',
  'script: |','  [Proxy]','  IGNORE_THIS = socks5, remote.invalid, 8080',
  'proxies:','  - {name: JP, type: socks5, server: 127.0.0.1, port: 3081}',
  '  - {name: builtin, type: direct}','proxy-providers:',
  '  local:','    type: inline','    payload:',
  '      - {name: US, type: trojan, server: 127.0.0.1, port: 3082, password: example}',
  '  remote: {type: http, url: https://remote.invalid:443/feed}',
  'proxy-groups:','  - {name: IGNORE_THIS, type: select, proxies: [US]}',
  'rules:','  - MATCH,IGNORE_THIS','rule-providers:',
  '  IGNORE_THIS: {type: http, url: https://remote.invalid/other}'
 ].join('\n')
 for(const text of variants(input)){
  const result=codec.parse(text)
  assert.equal(result.format,'Clash YAML')
  assert.deepEqual(tags(result),['JP','US'])
  assert.equal(result.nodesOnly,true)
  assert.equal(result.ignored,3)
  assert.equal(result.skipped,0)
  assert.ok(result.warnings.every(w=>/^(?:仅提取独立节点|已略过内置出站)/.test(w)))
  assert.doesNotMatch(JSON.stringify(result),ignored)
 }
})
test('provider files and inline payloads import, remote-only configurations cannot become proxy links',()=>{
 const node='{name: JP, type: ss, server: 127.0.0.1, port: 3080, cipher: aes-256-gcm, password: example}'
 for(const key of ['proxies','Proxy']){
  const result=codec.parse(key+':\n  - '+node)
  assert.deepEqual(tags(result),['JP'])
  assert.equal(result.outbounds[0].method,'aes-256-gcm')
  assert.equal(!!result.nodesOnly,false)
 }
 assert.deepEqual(tags(codec.parse('proxy-providers:\n  local:\n    type: inline\n    payload:\n      - '+node)),['JP'])
 const bad=codec.parse('proxy-providers:\n  remote:\n    type: http\n    url: https://remote.invalid:8080')
 assert.deepEqual(tags(bad),[])
 assert.match(bad.warnings[0],/^此 Clash 配置/)
 assert.doesNotMatch(JSON.stringify(bad),ignored)
})
test('Shadowrocket subscriptions preserve remarks, auth, TLS, IPv6 and websocket options',()=>{
 const vmess='vmess://'+encode('auto:'+uuid+'@[2001:db8::5]:443')+'?remarks='+encodeURIComponent('🇯🇵 JP')+'&tls=1&alterId=0&peer=server.invalid&obfs=websocket&path=%2Fws&obfsParam=host.invalid'
 const ss='ss://'+encode('aes-128-gcm:example@127.0.0.1:8080')+'?remarks=SG&obfs=tls&obfsParam=host.invalid'
 const trojan='trojan://example@127.0.0.1:8443?remarks=US&peer=server.invalid&obfs=websocket&path=%2Fapi&obfsParam='+encodeURIComponent('{"Host":"api.invalid"}')
 const vless='vless://'+encode('none:'+uuid+'@127.0.0.1:443')+'?tls=1&remarks=DE&pbk='+'A'.repeat(43)+'&sid=abcd&xtls=2'
 const socks='socks5://'+encode('name:example@127.0.0.1:8888')+'?remarks=KR'
 for(const input of variants(['# fixture',vmess,ss,trojan,vless,socks].join('\r\n'))){
  const result=codec.parse(input)
  assert.equal(result.format,'Shadowrocket')
  assert.equal(result.skipped,0)
  assert.deepEqual(tags(result),['🇯🇵 JP','SG','US','DE','KR'])
  const [v,s,t,l,k]=result.outbounds
  assert.equal(v.uuid,uuid)
  assert.equal(v.server,'2001:db8::5')
  assert.equal(v.tls.server_name,'server.invalid')
  assert.equal(v.transport.type,'ws')
  assert.equal(v.transport.path,'/ws')
  assert.equal(v.transport.headers.Host,'host.invalid')
  assert.equal(s.plugin_opts,'obfs=tls;obfs-host=host.invalid')
  assert.equal(t.transport.headers.Host,'api.invalid')
  assert.equal(l.flow,'xtls-rprx-vision')
  assert.equal(l.tls.reality.short_id,'abcd')
  assert.equal(k.username,'name')
  assert.equal(k.password,'example')
 }
})
test('Shadowrocket [Proxy] accepts common option aliases and ignores unrelated sections, even inside Base64',()=>{
 const conf=['[General]','dns-server = remote.invalid','[Proxy]',
  'JP = vmess, 127.0.0.1, 443, password='+uuid+', tls=true, peer=host.invalid, method=auto, alterId=0, obfs=websocket, path=/ws, obfsParam=ws.invalid, tfo=0',
  'US = ss, 127.0.0.1, 3081, method=aes-128-gcm, password=example, plugin=none',
  'HK = trojan, 127.0.0.1, 3082, password=example, peer=server.invalid, allowInsecure=0',
  '[Proxy Group]','IGNORE_THIS = select, JP','[Rule]','RULE-SET,https://remote.invalid,IGNORE_THIS',
  '[Rule]','FINAL,IGNORE_THIS','[Script]','script-path = https://remote.invalid'
 ].join('\n')
 for(const input of variants(conf)){
  const result=codec.parse(input)
  assert.equal(result.format,'Shadowrocket')
  assert.equal(result.skipped,0)
  assert.equal(result.nodesOnly,true)
  assert.deepEqual(tags(result),['JP','US','HK'])
  assert.equal(result.outbounds[0].transport.headers.Host,'ws.invalid')
  assert.equal(result.outbounds[1].method,'aes-128-gcm')
  assert.equal(result.outbounds[2].tls.server_name,'server.invalid')
  assert.doesNotMatch(JSON.stringify(result),ignored)
 }
 assert.throws(()=>profile.decode(conf),/重复/)
})
test('ambiguous transport and credential options fail without disclosing raw links or credentials',()=>{
 const vmess='vmess://'+encode('auto:'+uuid+'@remote.invalid:443')+'?tls=1&remarks=IGNORE_THIS'
 for(const source of [vmess+'&tls=0',vmess+'&obfs=unknown',vmess+'&peer=bad.invalid&sni=host.invalid',
  vmess+'&obfs=websocket&obfsParam='+encodeURIComponent('{"Host":"bad\\nheader"}'),
  '[Proxy]\nJP = vmess, remote.invalid, 443, password='+uuid+', username=IGNORE_THIS',
  '[Proxy]\nJP = trojan, remote.invalid, 443, password=IGNORE_THIS, allowInsecure=1, skip-cert-verify=false',
  'proxies:\n  - {name: IGNORE_THIS, type: socks5, server: remote.invalid, port: 1080, dialer-proxy: group}']){
  const result=codec.parse(source)
  assert.deepEqual(tags(result),[])
  assert.doesNotMatch(JSON.stringify(result),ignored)
 }
})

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
for (const name of ['environment.js', 'js-yaml.min.js', 'codec.js','proxy-profile.js','policy.js','groups.js','surge-rules.js','smart-probe.js','native-policy.js']) {
  vm.runInContext(readFileSync(join(__dirname, '../App/Resources', name), 'utf8'), host)
}
const decode = vm.runInContext('InfinCodec.parse',host)
const subscriptionURL = vm.runInContext('InfinCodec.subscriptionURL',host)
const feed='https://subscription.example.org/feed?a=1&b=2+%2F'
const wrapped='sub://'+Buffer.from(feed).toString('base64url')+'?remarks=苹果#demo'
assert.equal(subscriptionURL(wrapped),feed)
assert.equal(decode(wrapped).outbounds.length,0)
assert.throws(()=>subscriptionURL('sub://'+Buffer.from(wrapped).toString('base64')),/HTTPS/)
const partial = decode('\n# test\n\nsocks5://127.0.0.1:1080#good\nsecret-protocol://credential@invalid')
assert.equal(partial.outbounds.length,1)
assert.equal(partial.skipped,1)
assert(partial.warnings.some(row=>row.startsWith('第 5 行 · ')))
assert(!partial.warnings.some(row=>row.includes('credential')||row.includes('secret-protocol')))
const key = '9f702a26-4425-41b9-856f-f964f2034393'
for (const network of ['tcp','grpc','ws']) {
  const proxy={type:'vmess',name:'vm',server:'vm.example.org',port:443,uuid:key,cipher:'auto',network,tls:network!=='tcp'}
  if(network==='grpc')proxy['grpc-opts']={'grpc-service-name':'demo'}
  const clash=JSON.stringify({proxies:[proxy]})
  const node=decode(clash).outbounds[0]
  assert.equal(node.security,'aes-128-gcm')
  assert.equal(node.transport?.type??'tcp',network)
  assert.equal(decode(Buffer.from(clash).toString('base64')).outbounds[0].security,'aes-128-gcm')
  assert.equal(decode(clash.replace('"auto"','"none"')).outbounds[0].security,'none')
  assert.equal(decode(JSON.stringify({outbounds:[{...node,security:'auto'}]})).outbounds[0].security,'auto')
}
const yamlFlow='proxies: [{type: vless, name: A, server: a.example.org, port: 443, uuid: '+key+', network: ws, flow: null}]'
assert.equal(decode(yamlFlow).outbounds[0].transport.type,'ws')
assert.equal(decode(yamlFlow.replace('flow: null','flow: "null"')).skipped,1)
const body = [
  'trojan://demo@test.invalid:443?security=tls#%E6%B5%8B%E8%AF%95',
  'vless://'+key+'@test.invalid:8443?security=tls&type=ws&path=%2Ftest#vless',
  'ss://'+Buffer.from('aes-128-gcm:demo').toString('base64url')+'@test.invalid:8388#test',
  'hy2://demo@test.invalid:8443#hy2',
  'socks5://demo:test@127.0.0.1:8080#local'
].join('\n')
const nodes = decode(Buffer.from(body).toString('base64')).outbounds
const rocket=decode(Buffer.from('STATUS=demo\n'+body).toString('base64'))
assert.equal(rocket.ignored,1)
assert.equal(rocket.skipped,0)
assert.deepEqual(rocket.outbounds,nodes)
assert.equal(nodes.length,5)
assert.equal(nodes[0].tag,'测试')
assert.equal(nodes[1].transport.path,'/test')
assert.equal(decode(JSON.stringify({outbounds:nodes})).outbounds.length,5)
assert.equal(decode('proxies: [{name: demo, type: http, server: test.invalid, port: 8080}]').outbounds.length,1)
const unsafe = decode('trojan://secret@test.invalid:443?pinSHA256=sample')
assert.equal(unsafe.skipped,1)
assert.doesNotMatch(JSON.stringify(unsafe.warnings),/secret|test\.invalid/)
console.log('离线订阅解析脚本通过')


const readProfile=vm.runInContext('InfinApplePolicy.parse',host)
const tutorial=readFileSync(join(__dirname,'web-import.conf'),'utf8')
const entry=readProfile(tutorial)
assert.ok(entry.policy,entry.error)
const first=entry.policy.groups.find(g=>g.title==='Relay · hop 1')
assert.ok(first&&first.kind==='smart')
assert.deepEqual(Array.from(first.members),['edge-0','edge-2'])
assert.equal(entry.outbounds.find(e=>e.tag==='Relay').detour,first.tag)
const exit=readProfile(tutorial.replace('chain, Smart, JP-01','chain, JP-01, Smart'))
assert.ok(exit.policy,exit.error)
const last=exit.policy.groups.find(g=>g.title==='Relay')
assert.ok(last&&last.kind==='smart')
assert.equal(last.members.length,2)
for(const edge of last.members)assert.equal(exit.outbounds[Number(edge.slice(5))].detour,'edge-3')
const fixed=readProfile(tutorial.replace('chain, Smart, JP-01','chain, HK-01, JP-01'))
assert.ok(fixed.policy,fixed.error)
assert.equal(fixed.outbounds.find(e=>e.tag==='Relay').detour,'edge-3')
assert.ok(readProfile(tutorial.replace('chain, Smart, JP-01','chain, Smart, DoesNotExist')).error)
console.log('Smart 入口、Smart 出口、固定链与缺失节点检查通过')
const chainedText=[
 '[General]',
 'proxy-test-url=https://cp.cloudflare.com/generate_204',
 'test-timeout=2.5',
 '[Proxy]',
 'Relay = socks5, 127.0.0.1, 8811',
 'Exit = socks5, 127.0.0.1, 8822, test-timeout=1.25',
 'Other = socks5, 127.0.0.1, 8833, underlying-proxy=Via',
 '[Proxy Group]',
 'Via = smart, Relay',
 'Main = smart, Exit, underlying-proxy=Via',
 '[Rule]',
 'DOMAIN-SUFFIX,example.org,Other',
 'FINAL,Main'
].join('\n')
const chained=readProfile(chainedText)
assert.ok(chained.policy,chained.error)
assert.equal(chained.outbounds.length,4)
assert.equal(chained.outbounds[1].detour,undefined)
assert.equal(chained.outbounds[2].detour,'group-0')
assert.equal(chained.outbounds[3].detour,'group-0')
assert.equal(chained.policy.groups[1].members.join(','),'edge-3')
assert.equal(chained.policy.final,'group-1')
assert.match(chained.policy.probeSummary,/cp\.cloudflare\.com/)
assert.deepEqual(JSON.parse(chained.policy.plans)[1].smartProbe,{
 url:'https://cp.cloudflare.com/generate_204',timeoutMS:2500,nodes:{'edge-3':{timeoutMS:1250}}
})
for(const bad of [
 chainedText.replace('Via = smart, Relay','Via = smart, Other'),
 chainedText.replace('Via = smart, Relay','Via = select, Relay, DIRECT'),
 chainedText.replace('underlying-proxy=Via','underlying-proxy=Missing'),
 chainedText.replace('cp.cloudflare.com','untrusted.invalid'),
 chainedText.replace('test-timeout=1.25','test-timeout=11')
])assert.ok(readProfile(bad).error)
console.log('前置代理、派生节点、Smart 测速覆盖及非法链路检查通过')
const profile=[
 '[Proxy]',
 'hy2 = socks5, 127.0.0.1, 8811',
 'vmess = socks5, 127.0.0.1, 8822',
 '[Proxy Group]',
 'AI-Fixed = select, hy2, vmess',
 'Smart = smart, hy2, vmess, policy-priority=vmess:0.8',
 'Video = smart, include-other-group=Smart',
 'Main = select, Smart, Video, AI-Fixed, DIRECT',
 'Fast = url-test, hy2, vmess, interval=300',
 '[Rule]',
 'DOMAIN-SUFFIX,example.org,Smart',
 'AND,((DOMAIN-SUFFIX,media.test),(PROTOCOL,UDP)),Video',
 'RULE-SET,Private,DIRECT',
 'FINAL,Main',
 '[Ruleset Private]',
 'IP-CIDR,192.0.2.0/24,no-resolve',
 '[General]',
 'http-listen=0.0.0.0:8080',
 '[Script]',
 'confidential=type=event,script-path=https://untrusted.invalid/script'
].join('\n')
const mixed=readProfile(profile.replace('Smart = smart, hy2, vmess','Smart = smart, hy2, DIRECT, AI-Fixed, vmess').replace('FINAL,Main','DOMAIN,deny.test,REJECT-DROP,pre-matching\nDOMAIN,hidden.test,Smart,extended-matching\nIP-ASN,AS15169,Video\nFINAL,Main,dns-failed'))
assert.ok(mixed.policy,mixed.error)
const mixedRules=JSON.parse(mixed.policy.rules)
assert.equal(mixedRules[0].infin_pre,true)
assert.equal(mixedRules[0].method,'drop')
assert.ok(mixedRules.some(r=>r.infin_dns_failed===true))
assert.ok(mixedRules.some(r=>r.infin_domain==='either'&&r.outbound==='group-1'))
assert.ok(mixed.warnings.some(s=>s.includes('跳过了 2 个')))
const notified=readProfile(profile.replace('FINAL,Main','DOMAIN,deny.test,REJECT,pre-matching,notification-text=测试\nFINAL,Main,notification-text=其他,notification-interval=12'))
assert.ok(notified.policy,notified.error)
assert.equal(JSON.parse(notified.policy.rules)[0].infin_notice.text,'测试')
assert.equal(notified.policy.finalNotice.seconds,12)
assert.equal(notified.warnings.some(s=>s.includes('命中提醒')),true)
const http=readProfile(profile.replace('FINAL,Main','URL-REGEX,^http://sample\\.test/media,Smart,extended-matching\nUSER-AGENT,Player/?,Video\nFINAL,Main'))
assert.ok(http.policy,http.error)
assert.ok(http.warnings.some(s=>s.includes('不会解密 HTTPS')))
assert.ok(JSON.parse(http.policy.rules).some(r=>r.infin_http_url==='^http://sample\\.test/media'&&r.infin_http_alternate&&r.outbound==='group-1'))
assert.ok(JSON.parse(http.policy.rules).some(r=>r.infin_http_agent==='Player/?'))
const geo=readProfile(profile.replace('RULE-SET,Private,DIRECT','GEOIP,us,DIRECT,no-resolve\nIP-ASN,AS13335,Smart\nRULE-SET,Private,DIRECT'))
assert.ok(geo.policy,geo.error)
const geoRules=JSON.parse(geo.policy.rules)
assert.ok(geoRules.some(x=>x.infin_geoip?.[0]==='US'&&x.outbound==='direct'))
assert.ok(geoRules.some(x=>x.infin_asn?.[0]==='AS13335'&&x.outbound==='group-1'))
assert.equal(geoRules.filter(x=>x.action==='resolve').length,1)
const parsed=readProfile(profile)
assert.ok(parsed.policy,parsed.error)
const layout=parsed.policy
assert.equal(layout.groups.length,5)
assert.equal(layout.groups[3].members.join(','),'group-1,group-2,group-0,direct')
assert.equal(layout.groups[3].selection,'group-1')
assert.equal(layout.groups[2].members.join(','),'edge-0,edge-1')
assert.equal(layout.count,3)
assert.equal(layout.final,'group-3')
const plans=JSON.parse(layout.plans)
assert.equal(plans.length,3)
assert.equal(plans[0].scheduled,true)
assert.equal(plans[0].priority,'vmess:0.8')
assert.equal(plans[2].onDemand,true)
assert.equal(JSON.parse(layout.rules)[0].outbound,'group-1')
assert.equal(JSON.parse(layout.rules)[1].outbound,'group-2')
assert.equal(JSON.parse(layout.rules)[2].outbound,'direct')
assert.doesNotMatch(JSON.stringify(parsed),/0\.0\.0\.0|untrusted|confidential/)
for(const bad of [
 profile.replace('DOMAIN-SUFFIX,example.org,Smart','DOMAIN-SUFFIX,example.org,Missing'),
 profile.replace('include-other-group=Smart','include-other-group=Video'),
 profile.replace('include-other-group=Smart','policy-path=https://example.org/private'),
 profile.replace('Private,DIRECT','https://untrusted.invalid/secret,DIRECT'),
 profile.replace('DOMAIN-SUFFIX,example.org','PROCESS-NAME,Program.exe')
]){
 const r=readProfile(bad)
 assert.ok(r.error)
 assert.doesNotMatch(JSON.stringify(r),/private|untrusted|secret/)
}
assert.equal(decode('hy2://demo@test.invalid:443?mport=5000-5060#hy2').outbounds[0].server_ports[0],'5000:5060')
assert.equal(decode('[Proxy]\nTest = socks5, 127.0.0.1, 9000').outbounds[0].type,'socks')
assert.equal(host.btoa(host.atob(key.slice(0,8))),key.slice(0,8))
assert.equal(Buffer.from(new host.TextEncoder().encode('中文 🎬')).toString(),'中文 🎬')
console.log('单文件策略、多 Smart、内联规则、拒绝外链和不支持条件通过')

const attached=profile.slice(profile.indexOf('[Proxy Group]'))
 .replace('[Rule]','Home = subnet, default=Smart, TYPE:WIRED=Video, SSID:Test*=DIRECT, TYPE:OTHER=REJECT\n[Rule]')
 .replace('[Rule]','[Rule]\nSUBNET,INTERFACE:en*,Smart\nSUBNET,ROUTER:192.0.2.1,Video\nSUBNET,IP-CIDR:192.0.2.0/24,Main\nSUBNET,IP-CIDR6:2001:db8::/64,Main\nSUBNET,TYPE:CELLULAR,Video')
 .replace('FINAL,Main','FINAL,Home')
const names=['hy2','vmess']
const reused=readProfile(attached,names)
assert.ok(reused.policy,reused.error)
assert.equal(reused.outbounds,undefined)
assert.equal(reused.policy.final,'group-5')
assert.equal(reused.policy.plans,parsed.policy.plans)
const home=reused.policy.groups[5]
assert.equal(home.kind,'subnet')
const pathRules=JSON.parse(reused.policy.rules)
for(const [field,value] of [['infin_network','interface:en*'],['infin_network','gateway:192.0.2.1'],
 ['default_interface_address',['192.0.2.0/24']],['default_interface_address',['2001:db8::/64']],['network_type',['cellular']]]){
 assert(pathRules.some(rule=>JSON.stringify(rule[field])===JSON.stringify(value)),field)
}
for(const test of ['SSID:Home','BSSID:aa:bb:cc:dd:ee:ff','ROUTER:example.invalid','IP-CIDR:192.0.2.0/33']){
 assert(readProfile('[Rule]\nSUBNET,'+test+',DIRECT\nFINAL,hy2',names).error)
}
assert.equal(home.selection,'group-1')
assert.equal(home.members.join(','),'group-1,group-2,direct,reject')
assert.deepEqual(JSON.parse(JSON.stringify(home.subnet)),[
 {test:'type:ethernet',target:'group-2'},{test:'ssid:Test*',target:'direct'},{test:'type:other',target:'reject'}
])
const inline=readProfile(profile.slice(0,profile.indexOf('[Proxy Group]'))+attached)
assert.deepEqual(inline.policy,reused.policy)
assert.equal(readProfile('Mixed = smart, hy2, vmess',names).policy.groups[0].kind,'smart')
assert.equal(readProfile('Mixed = smart, hy2, vmess\n[Rule]\nFINAL,Mixed',names).policy.final,'group-0')
assert.equal(readProfile('[Rule]\nFINAL,vmess',names).policy.final,'edge-1')
assert.equal(readProfile('[Proxy Group]\nAll = smart, include-all-proxies=true',names).policy.groups[0].members.join(','),'edge-0,edge-1')
for(const [input,labels] of [
 [profile,names],[attached,undefined],[attached,[]],[attached,['hy2','hy2']],
 [attached.replace('TYPE:WIRED=Video','TYPE:WIRED=Missing'),names],
 [attached.replace('SSID:Test*=DIRECT','SSID:Test*=Home'),names],
 [attached.replace('include-other-group=Smart','policy-path=https://untrusted.invalid/secret'),names],
 ['[Proxy Group]\nAll = smart, include-all-proxies=true',Array.from({length:65},(_,i)=>'N'+i)]
]){
 const result=readProfile(input,labels)
 assert.ok(result.error)
 assert.doesNotMatch(result.error,/untrusted|secret|confidential/)
}
console.log('复用当前节点、网络策略组、禁止混用来源和缺失成员检查通过')

const readLayer=vm.runInContext('InfinApplePolicy.localModule',host)
const titles=parsed.policy.groups.map(g=>g.title)
const layerText=['#!name=上班','[Rule]','DOMAIN,work.test,Smart,notification-text=办公室',
 'RULE-SET,Work,vmess','DOMAIN,bad.test,REJECT,pre-matching','IP-CIDR,203.0.113.0/24,DIRECT',
 '[Ruleset Work]','DOMAIN-SUFFIX,internal.test'].join('\n')
const layer=readLayer(layerText,names,titles)
assert.equal(layer.error,undefined)
assert.equal(layer.name,'上班')
assert.equal(layer.count,4)
assert.equal(layer.bindings['group-1'],'Smart')
assert.equal(layer.bindings['edge-1'],'vmess')
const layerRules=JSON.parse(layer.rules)
assert.ok(layerRules.some(r=>r.action==='resolve'))
assert.equal(layerRules[0].infin_pre,true)
assert.ok(layerRules.some(r=>r.outbound==='group-1'&&r.infin_notice?.rule===1))
const layer2=readLayer('DOMAIN,work.test,DIRECT',names,titles)
assert.equal(layer2.count,1)
assert.equal(JSON.parse(layer2.rules)[0].outbound,'direct')
assert.equal(readLayer('DOMAIN,x.test,PROXY',names,['PROXY']).bindings['group-0'],'PROXY')
for(const invalid of [
 'DOMAIN,a.test,PROXY','DOMAIN,a.test,Missing','[Rule]\nFINAL,DIRECT',
 'DOMAIN,a.test,DIRECT\nFINAL,REJECT','RULE-SET,https://secret.invalid/token,DIRECT',
 'RULE-SET,Work,DIRECT','DOMAIN,a.test,DIRECT\n[Ruleset NotUsed]\nDOMAIN,b.test',
 '#!update-url=https://secret.invalid/token\n[Rule]\nDOMAIN,a.test,DIRECT',
 '#!system=other\n[Rule]\nDOMAIN,a.test,DIRECT',
 '#!arguments=mode:DIRECT\n[Rule]\nDOMAIN,a.test,{{{mode}}}',
 '#include https://secret.invalid/token\nDOMAIN,a.test,DIRECT',
 '[Rule]\nDOMAIN,a.test,DIRECT\n[Script]\nsecret',
 '[Proxy Group]\nOffice = smart, hy2\n[Rule]\nDOMAIN,a.test,Office',
 '[MITM]\nhostname = *\n[Rule]\nDOMAIN,a.test,DIRECT',
 '[General]\ndns-server=1.1.1.1\n[Rule]\nDOMAIN,a.test,DIRECT',
 '[Rule]\nDOMAIN,a.test,DIRECT\n[Rule]\nDOMAIN,b.test,DIRECT',
 'DOMAIN,secret.test,DIRECT\n'+'a'.repeat(65536)
]){
 const result=readLayer(invalid,names,titles)
 assert.ok(result.error,invalid.slice(0,50))
 assert.doesNotMatch(result.error,/secret|token/)
}
console.log('本地规则模块、内联列表、命中提醒和拒绝外部内容通过')

const filteredChains=[]
for(const [pair,kind] of [['Smart, JP-01','smart'],['JP-01, Smart','smart'],['HK-01, JP-01','chain']]){
 const filtered=readProfile(tutorial.replace('chain, Smart, JP-01','chain, '+pair+', include-exit-country="JP,SG", exclude-exit-country=US'))
 filteredChains.push(filtered)
 assert.ok(filtered.policy,filtered.error)
 const row=filtered.policy.groups.find(g=>g.title==='Relay')
 const plan=JSON.parse(filtered.policy.plans).find(g=>g.tag===row?.tag)
 assert.equal(row.kind,kind)
 assert.deepEqual(plan.includeExitCountries,['JP','SG'])
 assert.deepEqual(plan.excludeExitCountries,['US'])
 if(kind==='smart')assert.ok(plan.exitSources.length===plan.outbounds.length&&plan.exitSources.every(s=>/^edge-\d+$/.test(s)))
 for(const member of plan.outbounds)assert.match(filtered.outbounds[Number(member.slice(5))].detour,/^edge-\d+$/)
}
assert.ok(readProfile(tutorial.replace('include-all-proxies=true','include-all-proxies=true, include-exit-country=ZZ')).error)
console.log('实测出口地区 · Smart 入口、出口与固定链通过')

if(process.argv[2]==='--fixture'&&process.argv[3]){
 const fs=require('node:fs'),path=require('node:path')
 // Hand the real parser output to the bridge test without starting a VPN.
 const chains=[entry,exit,fixed,...filteredChains].map(({outbounds,policy})=>({
   outbounds:outbounds.map((node,i)=>({...node,tag:'edge-'+i})).concat(
     policy.groups.map(g=>({type:'selector',tag:g.tag,outbounds:g.members,default:g.selection})),
     {type:'direct',tag:'direct'}),
   settings:{names:outbounds.map(n=>n.tag),kinds:policy.groups.map(g=>g.kind),plans:JSON.parse(policy.plans)},
   final:policy.final,rules:JSON.parse(policy.rules)
 }))
 fs.writeFileSync(path.join(path.dirname(process.argv[3]),'web-chains.json'),JSON.stringify(chains))
 const provider=fs.readFileSync(path.join(__dirname,'../Tunnel/PacketTunnelProvider.swift'),'utf8')
 const from=provider.indexOf('    private func reportPath('),to=provider.indexOf('    override func startTunnel',from)
 assert(from>=0&&to>from)
 const stub=fs.readFileSync(path.join(__dirname,'NetworkPath.swift.in'),'utf8')
 fs.writeFileSync(path.join(path.dirname(process.argv[3]),'NetworkPath.swift'),
  stub.replace('    // REPORT_PATH',()=>provider.slice(from,to)))
 require('node:fs').writeFileSync(process.argv[3],JSON.stringify({...parsed,networkPolicy:reused.policy,
  layer,layer2,layerText,extendedPolicy:mixed.policy,chained})+'\n')
}

assert.equal(readProfile(profile.replace('FINAL,Main','FINAL,REJECT')).policy.final,'reject')

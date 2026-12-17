const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','desktop','codec','proxy-profile','groups','surge-rules','profile-import','resource-sync','strategy-config','route-trace','flow-view','workspace']
const source=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n').replace('return {active,init}','')
function setup(){
 return runInNewContext('(()=>{\n'+source+`
 model=blank()
 save=()=>{rev++};say=render=()=>{}
 return {
  diff:diffHTML,remember:rememberVersion,refs:profileReferences,fetch:downloadSources,preview:completeProfile,
  load:(text,sources=new Map(),keep=false,withDNS=false)=>{const b=completeProfile(text,sources);const next=importModel(b,'',keep,false,false,withDNS);rememberVersion(model,next,'import');model=validateProfile(JSON.parse(JSON.stringify(next)));return b},
  get state(){return model},get config(){return currentModel()},get plan(){return selectionPlan()},
  trace:(q)=>traceRoute(currentModel(),selectionPlan(),model,{host:'app.example.org',network:'tcp',port:443,...q}),
  restore:()=>model=restoredVersion(model,0),
  bind:sourceMembers,
  change:(i,tags)=>{const profiles=model.profiles.map((p,j)=>j!==i?p:{...p,nodes:tags.map(tag=>({...p.nodes[0],tag}))});const groups=sourceMembers(profiles,model.groups);currentModel({...model,profiles,groups});model={...model,profiles,groups}},
  refresh,schedule,update:refreshRuleSet,key:InfinPolicy.ruleIdentity,
  override:(p,i,node)=>model=checkedSourceProfile(p,editSourceNode(p,i,node)),
  network:(load,onStart)=>{
   token='fixture';stat=onStart?{running:true,available:true,pid:91,enhanced:true}:{running:false,available:false}
   api=async(name,data)=>{
    if(name==='check')return {ok:true}
    if(name==='start')return onStart(data)
    if(name==='fetch')return {text:await load(data.url)}
    throw Error(name)
   }
  }
 }
 })()`,{URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,document:{querySelector:()=>null},location:{search:'?console'}})
}
const nodeA='A = socks5,127.0.0.1,9001'
const nodeB='B = socks5,127.0.0.1,9002'
const source1='https://cdn.example.org/policies?t=secret'
const source2='https://cdn.example.org/masks'
const source3='https://cdn.example.org/rules'
test('node and group chains through Smart survive backup, with derived paths shared only by matching groups',()=>{
 const a=setup()
 const text=[
  '[Proxy]',nodeA,nodeB,
  'Exit = https,127.0.0.1,8100,underlying-proxy=A',
  'Via = http,127.0.0.1,8101,underlying-proxy=PROXY',
  '[Proxy Group]','PROXY = smart,B',
  'Back = smart,Exit,underlying-proxy=PROXY',
  'Reuse = smart,include-other-group=Back',
  'Fixed = select,Exit,Back,DIRECT,underlying-proxy=PROXY',
  '[Rule]','DOMAIN,service.example,Via','FINAL,Fixed'
 ].join('\n')
 const batch=a.load(text)
 const alias=batch.alias,name='Exit (via '+alias+')'
 const out=tag=>a.config.outbounds.find(n=>n.tag===tag)
 assert.equal(out('Exit').detour,'A')
 assert.equal(out('Via').detour,alias)
 assert.equal(out(name).detour,alias)
 assert.equal(out(name).tls.enabled,true)
 assert.equal(a.config.outbounds.filter(n=>n.tag===name).length,1)
 assert.deepEqual([...out('Fixed').outbounds],[name,'Back','DIRECT'])
 assert.equal(out('Fixed').default,name)
 for(const tag of ['Back','Reuse']){
  const plan=a.plan.find(n=>n.tag===tag)
  assert.deepEqual([...plan.outbounds],[name])
  assert.deepEqual(plan.outbounds,out(tag).outbounds)
  assert.equal(plan.underlyingProxy,undefined)
 }
 assert.equal(a.config.route.final,'Fixed')
 assert.equal(a.state.profiles[0].nodes.length,4)
 assert.deepEqual([...a.state.groups[1].outbounds],['Exit'])
 a.state.groups[3].default=name
 assert.equal(out('Fixed').default,name)
 assert.equal(a.load(text).alias,alias)
 assert.equal(out('Via').detour,alias)
})
test('external policies filter before prefix, retain modifier across refresh, group overrides stay isolated',async()=>{
 const a=setup(),text=[
  '[Proxy]',nodeA,nodeB,'[Proxy Group]',
  'Remote = smart,B,policy-path='+source1+',policy-regex-filter=^A,external-policy-name-prefix="Cloud ",external-policy-modifier="underlying-proxy=A"',
  'Next = smart,include-other-group=Remote,policy-regex-filter=^Cloud,underlying-proxy=B',
  '[Rule]','FINAL,Next'
 ].join('\n')
 const list=new Map([[source1,nodeA+'\n'+nodeB]])
 const batch=a.load(text,list)
 assert.deepEqual([...batch.resolved[0].outbounds],['B','Cloud A'])
 assert.deepEqual([...a.plan[1].outbounds],['Cloud A (via B)'])
 const out=tag=>a.config.outbounds.find(n=>n.tag===tag)
 assert.equal(out('B').detour,undefined)
 assert.equal(out('Cloud A').detour,'A')
 assert.equal(out('Cloud A (via B)').detour,'B')
 assert.doesNotMatch(JSON.stringify(a.config),/secret/)
 const p=a.state.profiles[1]
 a.network(async()=>nodeA.replace('A =','A2 ='))
 await a.refresh(p)
 assert.deepEqual([...a.plan[0].outbounds],['B','Cloud A2'])
 assert.equal(out('Cloud A2').detour,'A')
 assert.equal(out('Cloud A2 (via B)').detour,'B')
 const saved=JSON.stringify(a.state)
 for(const bad of ['tfo=true','underlying-proxy=missing','underlying-proxy=A,skip-cert-verify=true']){
  assert.throws(()=>a.load(text.replace('underlying-proxy=A',bad),list))
 }
 assert.throws(()=>a.load(text.replace('Cloud ','Bad='),list))
 assert.equal(JSON.stringify(a.state),saved)
})
test('underlying-proxy rejects missing, recursive or incompatible paths without changing the previous model',()=>{
 const a=setup()
 a.load('[Proxy]\n'+nodeA+'\n'+nodeB+'\n[Rule]\nFINAL,B')
 const saved=JSON.stringify(a.state)
 const cases=[
  nodeA+',underlying-proxy=Missing',
  nodeA+',underlying-proxy=A',
  nodeA+',underlying-proxy=B\n'+nodeB+',underlying-proxy=A',
  nodeA+',underlying-proxy=First\n'+nodeB+'\n[Proxy Group]\nFirst = smart,B,A',
  nodeA+'\n'+nodeB+'\n[Proxy Group]\nFirst = smart,A,underlying-proxy=Second\nSecond = select,First',
  nodeA+'\n'+nodeB+'\n[Proxy Group]\nFirst = smart,A,underlying-proxy=Second\nSecond = select,DIRECT,B',
  nodeA+'\n'+nodeB+'\n[Proxy Group]\nFirst = smart,A,underlying-proxy=First',
  nodeA+'\n'+nodeB+'\n[Proxy Group]\nFirst = smart,A,underlying-proxy=Missing',
  nodeA+'\n'+nodeB+'\n[Proxy Group]\nFirst = subnet,default=B,underlying-proxy=A',
  nodeA+'\n'+nodeB+'\nA (via B) = http,localhost,8010\n[Proxy Group]\nFirst = smart,A,underlying-proxy=B',
  nodeA+'\nQ = hysteria2,127.0.0.1,9988,password=secret,underlying-proxy=A'
 ]
 for(const bad of cases){
  assert.throws(()=>a.load('[Proxy]\n'+bad),e=>!e.message.includes('secret'),bad)
  assert.equal(JSON.stringify(a.state),saved)
 }
 const q='Q = hysteria2,127.0.0.1,9988,password=secret,underlying-proxy=Hop'
 a.load('[Proxy]\n'+nodeA+',udp-relay=true\n'+nodeB+'\n'+q+'\n[Proxy Group]\nHop = smart,A\nBack = smart,Q')
 assert.equal(a.config.outbounds.find(n=>n.tag==='Q').detour,'Hop')
})
const conf=`[Proxy]
${nodeA}
${nodeB}
[Proxy Group]
AI-Fixed = select, A, B
Smart = smart, A, B
Media = smart, include-other-group=Smart, policy-path=${source1}, update-interval=900
[Rule]
AND,((SRC-IP,10.0.0.0/8),(OR,((SRC-PORT,>50000),(DEST-PORT,80))),(NOT,((DOMAIN,skip.example.org)))),AI-Fixed
DOMAIN-SET,${source2},Smart,update-interval=600
RULE-SET,${source3},Media,no-resolve
RULE-SET,Test,DIRECT
FINAL,PROXY
[Ruleset Test]
DOMAIN-WILDCARD,*.home.test
[Script]
bad = type=event,script-path=https://ignore.example.org/f
[General]
ipv6=false`
const sources=new Map([[source1,'C = socks5, 127.0.0.1, 9003\n'+nodeA],[source2,'.example.org\nexample.test'],[source3,'DOMAIN-SUFFIX,media.test\nIP-CIDR,192.0.2.0/24']])
test('include-all-proxies follows its own [Proxy] on refresh and leaves standalone imports global',()=>{
 const app=setup()
 const b=app.load('[Proxy]\n'+nodeA+'\n'+nodeB+'\n[Proxy Group]\nAll = smart, include-all-proxies=true, category=Test, hidden=true, icon-url=https://example.org/secret\nOther = select, policy-path='+source1,sources)
 assert.deepEqual([...b.resolved[0].outbounds],['A','B'])
 assert.match(b.notes.join(' '),/忽略.*icon-url/)
 assert.doesNotMatch(b.notes.join(' '),/secret/)
 app.change(0,['D','E'])
 assert.deepEqual([...app.plan.find(g=>g.tag==='All').outbounds],['D','E'])
 const global=app.preview('[Proxy Group]\nGlobalTest = smart, include-all-proxies=true')
 assert.deepEqual([...global.resolved[0].outbounds],['D','E','C'])
})
test('a single file from empty profile, multiple Smart groups, nested rules, source order and update intervals',async()=>{
 const app=setup()
 const refs=app.refs(conf)
 assert.equal(refs.requests.length,3)
 assert.throws(()=>app.preview(conf),/确认/)
 assert.equal(app.state.profiles.length,0)
 const seen=[]
 const loaded=await app.fetch(refs.requests,async url=>{seen.push(url);return sources.get(url)})
 assert.deepEqual(seen,[source1,source2,source3])
 const batch=app.load(conf,loaded)
 assert.ok(batch.ignored.includes('[script]'))
 assert.equal(app.plan.length,2)
 assert.equal(app.plan[1].outbounds.join(','),'A,B,C')
 assert.equal(app.state.profiles[1].period,15)
 assert.equal(app.state.policy.ruleSets[0].seconds,600)
 assert.equal(app.state.policy.rules[0].sourceLine,9)
 assert.doesNotMatch(JSON.stringify(app.config),/secret|ignore\.example/)
 assert.equal(app.trace({sourceIP:'10.0.0.1',sourcePort:50001}).path[0],'AI-Fixed')
 assert.equal(app.trace({sourceIP:'10.0.0.1',sourcePort:50000}).path[0],'Smart')
 assert.equal(app.trace({host:'video.media.test',sourceIP:'192.168.1.2'}).path[0],'Media')
 assert.equal(app.trace({host:'www.home.test',sourceIP:'192.168.1.2'}).path[0],'DIRECT')
 assert.equal(app.trace({host:'www.media.other',sourceIP:'192.168.1.2'}).path[0],'PROXY')
 const saved=JSON.stringify(app.state)
 assert.throws(()=>app.change(1,[]))
 assert.equal(saved,JSON.stringify(app.state))
 app.change(1,['C','D'])
 assert.equal(app.plan[1].outbounds.join(','),'A,B,C,D')
 app.load('[Rule]\nFINAL,Media')
 assert.equal(app.config.route.final,'Media')
 app.restore()
 assert.equal(app.config.route.final,'PROXY')
 assert.equal(app.state.policy.rules.length,4)
})
test('same-name, cyclic, partial or malformed resources cannot displace active data',async()=>{
 const app=setup()
 app.load(conf,sources)
 const old=JSON.stringify(app.state)
 const bad=[new Map(sources).set(source1,''),new Map(sources).set(source2,'bad address'),new Map(sources).set(source3,'FINAL,REJECT'),new Map(sources).set(source1,nodeA)]
 for(const x of bad)assert.throws(()=>app.load(conf,x))
 assert.throws(()=>app.load(conf.replace('Smart = smart, A, B','Smart = smart, include-other-group=Media'),sources))
 assert.throws(()=>app.refs(conf.replace(source3,'http://127.0.0.1/rules')))
 assert.equal(JSON.stringify(app.state),old)
})
test('protocol and network rules retain runtime uncertainty, ports and operators are literal',()=>{
 const app=setup()
 app.load(`[Proxy]
${nodeA}
[Rule]
AND,((IN-PORT,>=1000),(SUBNET,TYPE:WIRED)),A
PROTOCOL,QUIC,REJECT
SRC-PORT,<1000,DIRECT
FINAL,A`)
 assert.equal(app.trace({inbound:'mixed-in'}).unknown,true)
 assert.equal(app.trace({inbound:'mixed-in',networkType:'ethernet'}).path[0],'A')
 assert.equal(app.trace({inbound:'mixed-in',networkType:'wifi',protocol:'quic'}).path[0],'REJECT')
 assert.equal(app.trace({inbound:'mixed-in',networkType:'wifi',protocol:'tls',sourcePort:51}).path[0],'DIRECT')
})

test('update-interval refreshes are independent, retain good data, drop stale results and keep node overrides',async()=>{
 const app=setup()
 app.load(conf,sources)
 const [base,remote]=app.state.profiles
 const [domains,rules]=app.state.policy.ruleSets
 const hand={...remote.nodes[0],server_port:9008}
 app.override(remote,0,hand)
 const p=app.state.profiles[1]
 assert.equal(p.nodes[0].server_port,9008)
 const calls=[]
 let replies=new Map([[source1,'C = socks5,127.0.0.1,9010\nD = socks5,127.0.0.1,9011'],[source2,''],[source3,'DOMAIN,rule-new.example.com']])
 app.network(async url=>{calls.push(url);return replies.get(url)})
 for(const x of [p,domains,rules])x.at=1
 await app.schedule()
 assert.deepEqual(calls,[source1,source2,source3])
 assert.equal(app.plan[1].outbounds.join(','),'A,B,C,D')
 assert.equal(p.nodes[0].server_port,9008)
 assert.equal(domains.error,'内容无效')
 assert.ok(domains.failedAt)
 assert.equal(domains.entries[0].value,'example.org')
 const updated=app.state.policy.ruleSets[1]
 assert.equal(updated.entries[0].value,'rule-new.example.com')
 assert.ok(updated.changedAt&&updated.changes===1)
 await app.schedule()
 assert.equal(calls.length,3)
 replies.set(source1,'E = socks5,127.0.0.1,9012')
 await app.refresh(p)
 assert.equal(p.nodes[1].server_port,9008)
 await app.refresh(p,false,null,true)
 assert.equal(p.nodes.length,1)
 assert.equal(p.nodes[0].tag,'E')
 assert.equal(p.overrides,undefined)
 replies.set(source2,'new-domain.example')
 await app.update(domains)
 assert.equal(app.state.policy.ruleSets[0].error,undefined)
 const latest=app.state.policy.ruleSets[0]
 assert.equal(latest.entries[0].value,'new-domain.example')
 let finish
 app.network(()=>new Promise(done=>finish=done))
 const task=app.update(latest)
 latest.url='https://changed.example.org/resource'
 finish('.bad.example')
 await task
 assert.equal(app.state.policy.ruleSets[0],latest)
 assert.equal(latest.entries[0].value,'new-domain.example')
 assert.equal(base.nodes.length,2)
})
test('only explicitly permitted rule deltas use hot-only; incompatible updates retain the old set',async()=>{
 const app=setup()
 app.load(conf,sources)
 const set=app.state.policy.ruleSets[1]
 set.live=true
 const starts=[]
 app.network(async()=> 'DOMAIN,test.replace.test',r=>{starts.push(r);throw new Error('incompatible')})
 await app.update(set)
 assert.equal(starts.length,1)
 assert.equal(starts[0].hotOnly,true)
 assert.equal(starts[0].expectedPID,91)
 assert.equal(set.error,'运行中更新失败')
 assert.equal(set.entries[0].value,'media.test')
 app.network(async()=> 'DOMAIN,test.replace.test',r=>{starts.push(r);return {running:true,pid:91}})
 await app.update(set)
 assert.equal(starts.length,2)
 assert.equal(app.state.policy.ruleSets[1].entries[0].value,'test.replace.test')
 assert.equal(app.state.policy.ruleSets[1].error,undefined)
})
test('editing an imported rule shadows its original across reimport and can be undone',()=>{
 const app=setup()
 app.load(conf,sources)
 const r=app.state.policy.rules[0]
 r.overridesRule=app.key(r);r.origin='local';r.enabled=false;r.target='REJECT'
 app.load(conf,sources,true)
 assert.equal(app.state.policy.rules.length,4)
 assert.equal(app.state.policy.rules.filter(v=>v.target==='REJECT'&&!v.enabled).length,1)
 app.load(conf,sources,false)
 assert.equal(app.state.policy.rules[0].target,'AI-Fixed')
 app.restore()
 assert.equal(app.state.policy.rules.find(v=>v.origin==='local').target,'REJECT')
})
test('profile DNS needs approval, runs in file order, preserves local settings and is reversible',()=>{
 const app=setup()
 const text='[Proxy]\n'+nodeA+'\n'+[
  '[General]','http-listen = 0.0.0.0:8123','dns-server = 127.0.0.1:9101, [::1]:9102',
  'encrypted-dns-server = https://resolver.example.org/query,h3://resolver.example.org,tls://resolver.example.org,quic://[::1]:9103',
  'always-real-ip = *.example.org',
  '[Host]','pl?.example.org = 192.0.2.77, 2001:db8::1','*.example.org = server:127.0.0.1:9104',
  'original.example.test = alias.example.test, server:syslib',
  'blocked.test = script:untrusted','[SSID Setting]','SSID:"Test WLAN" dns-server=127.0.0.1:9105',
  '[MITM]','hostname = *.test'
 ].join('\n')
 app.state.policy.dnsHosts='keep.test 127.0.0.2'
 const b=app.load(text)
 assert.equal(b.dnsProfile.count,4)
 assert.equal(b.dnsProfile.networks,1)
 assert.equal(b.dnsProfile.extra,true)
 assert.match(b.notes.join(' '),/General.*DNS 脚本/)
 assert.equal(b.ignored.join(','),'[mitm]')
 assert.doesNotMatch(b.dnsProfile.text,/untrusted|8123|hostname/)
 assert.equal(app.config.dns.final,'system')
 assert.equal(app.config.route.infin_dns_rules,undefined)
 app.load(text,new Map(),false,true)
 const {dns,route}=app.config
 assert.equal(route.infin_dns_rules,true)
 assert.equal(dns.rules[0].domain[0],'keep.test')
 assert.equal(dns.rules[1].domain_regex[0],'(?i)^pl.\\.example\\.org$')
 assert.equal(dns.rules[2].domain_regex[0],'(?i)^.*\\.example\\.org$')
 const get=tag=>dns.servers.find(v=>v.tag===tag)
 const sec=get(dns.final)
 assert.equal(sec.servers.map(t=>get(t).type).join(','),'https,h3,tls,quic')
 assert.equal(get(sec.servers[1]).path,'/dns-query')
 assert.equal(get(dns.rules[1].server).addresses.join(','),'192.0.2.77,2001:db8::1')
 assert.equal(get(dns.rules[3].server).alias,'alias.example.test')
 assert.equal(get(dns.rules[3].server).servers[0],'system')
 assert.equal(get(sec.servers[2]).domain_resolver,get(sec.servers[0]).domain_resolver)
 assert.equal(get(get(sec.servers[0]).domain_resolver).servers.map(t=>get(t).server_port).join(','),'9101,9102')
 assert.equal(get(dns.rules.at(-1).server).server_port,9105)
 app.state.policy.dnsHosts='new.test 127.0.0.3'
 app.restore()
 assert.equal(app.config.dns.final,'system')
 assert.equal(app.config.route.infin_dns_rules,undefined)
 assert.equal(app.config.dns.rules[0].domain[0],'new.test')
})
test('malformed profile overrides cannot silently replace DNS or expose credentials in import notes',()=>{
 const app=setup()
 for(const bad of [
  '[General]\nencrypted-dns-server = https://user:fake-secret@dns.example.org/dns-query',
  '[General]\nencrypted-dns-server = https://dns.example.org/dns-query?token=fake-secret',
  '[General]\nencrypted-dns-server = udp://127.0.0.1',
  '[General]\ndns-server = https://dns.example.org/dns-query',
  '[General]\ndns-server = 127.0.0.1,',
  '[General]\ndns-server = 127.0.0.1\ndns-server = 127.0.0.2',
  '[Host]\na.test = a.test',
  '[Host]\nb.test = 127.0.0.1, 127.0.0.2, bad-ip',
  '[Host]\nb.test = server:bad.server',
  '[SSID Setting]\nSSID:Home dns-server=127.0.0.1, proxy=unknown'
 ]){
  const b=app.preview('[Proxy]\n'+nodeA+'\n'+bad)
  assert.equal(b.dnsProfile,null,bad)
  assert.match(b.notes.join(' '),/未导入 DNS/)
  assert.doesNotMatch(b.notes.join(' '),/fake-secret/)
 }
 assert.equal(app.state.profiles.length,0)
})
test('an imported RULE-SET can add IP rules later, preserving the actual no-resolve option',async()=>{
 for(const flag of ['',',no-resolve']){
  const app=setup()
  app.load('[Proxy]\n'+nodeA+'\n[Rule]\nRULE-SET,'+source3+',A'+flag+'\nFINAL,A',new Map([[source3,'DOMAIN,old.example.org']]))
  const original=app.state
  assert.equal(app.config.route.rules.some(x=>x.action==='resolve'),false)
  app.network(async()=> 'IP-CIDR,192.0.2.0/24')
  await app.update(original.policy.ruleSets[0])
  assert.equal(app.config.route.rules.some(x=>x.action==='resolve'),!flag)
  const html=app.diff(original,app.state)
  assert.match(html,/旧|old.example.org/)
  assert.match(html,/192\.0\.2\.0\/24/)
  assert.doesNotMatch(html,/https:|secret/)
 }
})
test('undo of the very first import can return to an empty editor and recovery never drops older snapshots on overflow',()=>{
 const app=setup(),old=app.state
 app.load(conf,sources)
 const inner=app.diff(old,app.state)
 assert.doesNotMatch(inner,/https:|secret|undefined|invalid-group/)
 assert.match(inner,/来源|策略组/)
 assert.match(inner,/排除/)
 assert.equal(app.state.versions.length,1)
 const big={...app.state,profiles:[{...app.state.profiles[0],unused:'X'.repeat(2097152)}]}
 const next={...big,profiles:[]}
 assert.equal(app.remember(big,next,'oversize'),false)
 assert.deepEqual(next.versions,app.state.versions)
 app.restore()
 assert.equal(app.state.profiles.length,0)
 assert.equal(app.state.groups.length,0)
})

test('rollback restores rule options and removes new FINAL options for old snapshots',()=>{
 const plain=['[Proxy]',nodeA,'[Rule]','DOMAIN,blocked.invalid,REJECT','IP-CIDR,192.0.2.0/24,DIRECT','FINAL,A'].join('\n')
 const marked=plain.replace('blocked.invalid,REJECT','blocked.invalid,REJECT-NO-DROP,pre-matching,notification-text=TestRule42')
  .replace('FINAL,A','FINAL,A,dns-failed,notification-text=TestFinal42,notification-interval=2')
 const a=setup()
 a.load(plain);const before=a.state
 a.load(marked);const current=a.state
 const summary=a.diff(before,current)
 assert.match(summary,/默认出口的命中提醒/)
 assert.match(summary,/提前匹配/)
 assert.doesNotMatch(summary,/TestRule42|TestFinal42/)
 assert.ok(a.config.route.rules.some(r=>r.infin_dns_failed))
 assert.equal(a.config.route.infin_final_notice.seconds,2)
 a.restore()
 assert.doesNotMatch(JSON.stringify(a.config),/infin_dns_failed|infin_final_notice|infin_notice|no_drop/)
 a.load(marked);a.load(plain)
 assert.equal(a.config.route.infin_final_notice,undefined)
 a.restore()
 assert.equal(a.config.route.infin_final_notice.text,'TestFinal42')
 assert.equal(a.config.route.rules[0].no_drop,true)
 assert.equal(a.config.route.rules[0].infin_notice.text,'TestRule42')
 assert.ok(a.config.route.rules.some(r=>r.infin_dns_failed))
})

test('a profile imports HTTP URL and User-Agent in rulesets with Smart and select, and restores them',()=>{
 const app=setup()
 const text=['[Proxy]',nodeA,nodeB,'[Proxy Group]','AI-Fixed = select, A, B','Smart = smart, A, B','[Rule]',
  'RULE-SET,Apps,AI-Fixed,extended-matching','USER-AGENT,Player/?,Smart','FINAL,DIRECT','[Ruleset Apps]','URL-REGEX,^http://video\\.test/'].join('\n')
 app.load(text)
 assert.equal(app.config.route.rules[0].action,'sniff')
 const q={httpAgent:'Player/3',httpMatches:new Map([['^http://video\\.test/',{original:false,alternate:true}]])}
 assert.equal(app.trace(q).path[0],'AI-Fixed')
 assert.equal(app.trace({...q,httpConnect:true}).path[0],'Smart')
 app.load(text.replace('Player/?','Other/?'))
 assert.equal(app.trace({...q,httpConnect:true}).path[0],'DIRECT')
 app.restore()
 assert.equal(app.trace({...q,httpConnect:true}).path[0],'Smart')
})

test('one profile can route different Smart groups over HTTP/2, Trust Tunnel and HTTP/3',()=>{
 const app=setup()
 const text='[Proxy]\nOne = h2-connect,127.0.0.1,20001,udp-relay=true,max-streams=4\nTwo = masque,127.0.0.1,20002\nThree = trust-tunnel,127.0.0.1,20003,u,p,h3=true\n[Proxy Group]\nWork = smart, One, Two\nBrowse = smart, Two, Three\n[Rule]\nDOMAIN-SUFFIX,example.org,Work\nFINAL,Browse'
 app.load(text)
 const conf=app.config
 assert.equal(conf.outbounds.find(o=>o.tag==='One').infin_streams,4)
 assert.equal(conf.outbounds.find(o=>o.tag==='Two').infin_udp,true)
 assert.equal(conf.outbounds.find(o=>o.tag==='Three').infin_connect,'trust-h3')
 assert.equal(app.trace({host:'a.example.org'}).path[0],'Work')
 assert.equal(app.trace({host:'a.test'}).path[0],'Browse')
 const before=JSON.stringify(app.state)
 assert.throws(()=>app.load(text.replace('h3=true','h3=bad')))
 assert.equal(JSON.stringify(app.state),before)
})

// Network groups and rules share a single imported transaction. Matched
// selection is live state and must never overwrite the saved default.
const netProfile=`[Proxy]
${nodeA}
${nodeB}
[Proxy Group]
Main = smart, A, B
Backup = smart, B, A
Home = subnet, default=Main, TYPE:WIRED=Backup, SSID:Home*=DIRECT, BSSID:02:11:22:33:44:55=REJECT, ROUTER:192.0.2.1=A, IP-CIDR:198.51.100.0/24=B, INTERFACE:ppp*=Backup
[Rule]
DOMAIN,override.example.org,Home
FINAL,Home`
test('network selectors preserve rule order, named Smart destinations and conservative tracing',()=>{
 const a=setup()
 const result=a.load(netProfile)
 assert.equal(a.state.groups[2].type,'subnet')
 const c=a.config,net=c.outbounds.find(x=>x.tag==='Home')
 assert.equal(c.route.final,'Home')
 assert.equal(net.type,'selector')
 assert.equal(net.default,'Main')
 assert.equal(net.infin_subnet.length,6)
 assert.equal(net.infin_subnet[0].test,'type:ethernet')
 assert.equal(net.infin_subnet[3].test,'gateway:192.0.2.1')
 assert.equal(c.outbounds.filter(o=>o.type==='block'&&o.tag==='REJECT').length,1)
 assert.equal(a.plan.filter(x=>x.type==='smart').length,2)
 assert.equal(a.trace({}).unknown,true)
 const q={networkType:'cellular',interface:'pdp0',interfaceIP:'203.0.113.2',gateway:'203.0.113.1'}
 assert.equal(a.trace({...q,networkType:'ethernet'}).group.tag,'Backup')
 assert.equal(a.trace({...q,networkType:'wifi',ssid:'Home 2',bssid:'02:11:22:33:44:55'}).path.at(-1),'DIRECT')
 assert.equal(a.trace({...q,networkType:'wifi',ssid:'lab',bssid:'02:11:22:33:44:55'}).path.at(-1),'REJECT')
 assert.equal(a.trace({...q,gateway:'192.0.2.1'}).path.at(-1),'A')
 assert.equal(a.trace({...q,interfaceIP:'198.51.100.123'}).path.at(-1),'B')
 assert.equal(a.trace({...q,interface:'ppp01'}).group.tag,'Backup')
 assert.equal(a.trace(q).group.tag,'Main')
 assert.equal(a.trace({...q,networkType:'wifi'}).unknown,true)
 assert.equal(a.state.groups[2].default,'Main')
 assert.equal(a.state.groups[2].subnet[5].target,'Backup')
})
test('legacy SSID groups and explicit cellular precedence without flattening the original members',()=>{
 const a=setup()
 a.load(netProfile.replace(/Home = subnet,.*/,'Home = ssid, default=Main, Cabin=Backup, TYPE:CELLULAR=B, cellular=A, 192.0.2.1=DIRECT'))
 const g=a.state.groups[2]
 assert.equal(g.subnet.length,3)
 assert.equal(g.subnet[0].test,'type:cellular')
 assert.equal(a.trace({networkType:'cellular'}).path.at(-1),'A')
 assert.equal(a.trace({networkType:'wifi',ssid:'Cabin'}).group.tag,'Backup')
 assert.equal(a.trace({networkType:'ethernet',gateway:'192.0.2.1'}).path.at(-1),'DIRECT')
})
test('invalid network conditions are rejected before any state is committed',()=>{
 for(const invalid of ['TYPE:LAN=A','TYPE:WIRED=A, TYPE:ethernet=B','ROUTER:999.0.0.1=B','IP-CIDR:10.1.2.3/35=A','IP-CIDR:10.1.2.3/16/24=A','ROUTER:1::2::3=A','ROUTER:1:2:3:4=A','TYPE:WIFI=Unknown','SSID:bad=Home','BSSID:bad-mac=B','default=B,TYPE:WIFI=B','MCCMNC:123=Backup','policy-path=https://example.org']){
  const a=setup()
  assert.throws(()=>a.load(netProfile.replace(/Home = subnet,.*/,'Home = subnet, default=Main, '+invalid)),invalid)
  assert.equal(a.state.profiles.length,0)
 }
})

test('Android VPN handoff guide enables both UDP paths and keeps the two Smart groups',()=>{
 const guide=readFileSync(join(__dirname,'..','docs','Android实测.md'),'utf8')
 const text=guide.match(/```ini\r?\n([^`]+)\r?\n```/)[1]
 for (const enableUDP of [true,false]){
  const app=setup()
  app.load(enableUDP?text:text.replaceAll(', udp-relay=true',''))
  assert.equal(app.config.route.final,'SmartA')
  assert.equal(app.state.groups.filter(g=>g.type==='smart').length,2)
  const peers=app.config.outbounds.filter(o=>o.type==='socks')
  assert.equal(peers.length,2)
  assert.deepEqual(Array.from(peers,x=>x.server_port).sort(),[43851,43852])
  for(const p of peers){
   assert.equal(p.server,'127.0.0.1')
   assert.equal(p.network==='tcp',!enableUDP)
  }
 }
})

test('SUBNET distinguishes outgoing device address, gateway and explicit interface names',()=>{
 const app=setup()
 app.load(`[Proxy]
${nodeA}
[Rule]
SUBNET,IP-CIDR:192.0.2.200/32,REJECT
SUBNET,INTERFACE:eth*,A
SUBNET,ROUTER:192.0.2.1,DIRECT
FINAL,REJECT`)
 const q={interfaceIP:'192.0.2.30',gateway:'192.0.2.1',networkType:'ethernet'}
 assert.equal(app.trace({...q,interface:'eth0'}).path[0],'A')
 assert.equal(app.trace({...q,interface:'en0'}).path[0],'DIRECT')
 assert.equal(app.trace({...q,interfaceIP:'192.0.2.200',interface:'eth0'}).path[0],'REJECT')
 assert.equal(app.trace(q).unknown,true)
})

test('the Android handoff fixture compiles all physical network tests without accepting tunnel metadata',()=>{
 const text=readFileSync(join(__dirname,'..','platforms','android','tests','handoff.conf'),'utf8')
 const a=setup()
 a.load(text)
 const q={networkType:'ethernet',interfaceIP:'10.0.2.15',interface:'eth0',gateway:'10.0.2.2',ssid:'Home',bssid:'aa:bb:cc:00:00:01'}
 for (const [name,expect] of Object.entries({type:'B',iface:'B',anyiface:'B',net:'B',gw:'B',ip:'B',other:'A',tun:'A',vpn:'A',ssid:'A',home:'A',bssid:'A'})) {
  const seen=a.trace({...q,host:'r-'+name+'.invalid'})
  assert.equal(seen.path.at(-1),'Edge'+expect,name+' '+seen.why)
 }
})

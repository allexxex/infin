const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['../assets/js-yaml.min','policy','desktop','codec','proxy-profile','groups','surge-rules','profile-import','resource-sync','strategy-config','studio-profiles','studio-subs','studio-web','workspace']
const source=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
function setup(){
 return runInNewContext('(()=>{\n'+source+`
 model=blank()
 const studioJob=null,$=()=>null
 save=()=>{studioProfilesSync(model);rev++};say=render=()=>{}
 return {
  initial:text=>{const batch=completeProfile(text);model=importModel(batch);model.profiles.forEach(p=>{delete p.importedLocal;delete p.proxyScope});return model},
  get state(){return model},get config(){return currentModel()},get name(){return studioProfileName()},get sample(){return spSample},
  get library(){return spLibrary()},
  insert:async(name,raw)=>{const entry=spFileList({...spNew('local'),name,raw});await spSaveFiles(entry.files,spLibrary().index)},
  edit:(index,name,raw)=>spFileList({index,name,format:'local',raw,baseRaw:spLibrary().files[index].raw}),
  activate:(index,downloads)=>{const {next}=spPrepare(model,spLibrary().files,index,downloads);model=next;return model},
  sync:()=>studioProfilesSync(model),
  visual:policy=>{model=editedRuleModel(model,policy);studioProfilesSync(model);return model},
  plans:()=>selectionPlan(model),
  reload:()=>model=validateProfile(JSON.parse(JSON.stringify(model))),
  validate:validateProfile,
  link:webImportSource,web:webImportPreview,draft:webDraftPreview,options:webImportOptions,
  simulate:(link,response)=>{
   const dialogs=[],requests=[]
   openDialog=(title,body,submit)=>dialogs.push({title,body,submit})
   getRemote=async url=>{requests.push(url);return response}
   spShow=()=>{}
   studioWebOpen(link)
   return {dialogs,requests}
  },
  adopt:next=>{model=validateProfile(JSON.parse(JSON.stringify(next)))},
  render:()=>studioProfilesPage(),
  display:(raw,name)=>{spEdit={...spNew('local'),raw,name};return studioProfilesPage()}
 }
 })()`,{URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,i:()=>'',document:{querySelector:()=>null},location:{search:'?console'}})
}
const nodes='[Proxy]\nA = socks5,127.0.0.1,9001\nB = socks5,127.0.0.1,9002'
const feed='https://feed.example.org/nodes?private-ID=sample&kind=auto'
const policy='[Proxy Group]\nSmart = smart, include-all-proxies=true\nGlobal = select, include-all-proxies=true\n办公 = url-test, include-all-proxies=true, policy-regex-filter="JP|SG"\n\n[Rule]\nRULE-SET,LAN,DIRECT,no-resolve\nDOMAIN-SUFFIX,example.org,办公\nFINAL,Smart\n'
const draftLink=(text=policy,url=feed,v=1)=>'infin://import?draft='+Buffer.from(JSON.stringify([v,url,text])).toString('base64url')
const clash='proxies:\n  - {name: JP, type: socks5, server: 127.0.0.1, port: 3081}\ndns: {enable: true}\nproxy-providers:\n  remote: {type: http, url: https://ignore.invalid/feed}\nrules:\n  - MATCH,REJECT'
const sr='socks5://'+Buffer.from('user:secret@127.0.0.1:8888').toString('base64url')+'?remarks=SG'
test('web draft validates the source and permitted policy before authorizing a fetch',()=>{
 const a=setup()
 assert.equal(a.link(draftLink()).url,feed)
 assert.equal(a.link(draftLink()).draft,policy)
 const invalid=[
  draftLink(policy,'http://example.org'),draftLink(policy,'https://user@example.org'),
  draftLink(policy,'https://127.0.0.1'),draftLink(policy,feed,2),draftLink(policy,1),
  draftLink(policy,feed+'#secret'),draftLink(policy,feed+'%GG'),
  draftLink()+'=',draftLink()+'&name=X',draftLink()+'&draft=x',draftLink()+'&url=https://example.org',
  'infin://import?draft=__8','infin://import?draft=AA','infin://import?draft='+'x'.repeat(8192),
  ...['[Proxy]\nA = socks5,127.0.0.1,9001','[Host]\na.example = 127.0.0.1',
   '[General]\nhttp-listen = 0.0.0.0','[General]\ndns-server = 256.0.0.1',
   '[General]\nencrypted-dns-server = https://account@host.example.org',
   '[General]\ndns-server = system\nbypass-system = true','[Script]\nx = other'].map(extra=>draftLink(extra+'\n\n'+policy)),
  draftLink(policy+'[Rule]\nFINAL,DIRECT'),draftLink(policy.replace('FINAL,Smart','FINAL,Unknown')),
  draftLink(policy.replace('include-all-proxies=true','policy-path='+feed)),
  draftLink(policy.replace('DOMAIN-SUFFIX,example.org','RULE-SET,https://other.example.org/list')),
  draftLink(policy.replace('DOMAIN-SUFFIX,example.org','PROCESS-NAME,secret')),
  draftLink(policy.replace('DOMAIN-SUFFIX,example.org','IP-CIDR,10.0.0.0/33')),
  draftLink(policy.replace('JP|SG','(.*)+')),draftLink(policy.replace('JP|SG','SG", test-url="https://other.example.org/'))
 ]
 for(const input of invalid)assert.throws(()=>a.link(input),e=>e.safe&&!e.message.includes('private-ID'))
 assert.equal(a.state.profiles.length,0)
})
test('web drafts preview only subscription nodes and the local plan, with user-controlled DNS',()=>{
 for(const [text,format,tag,dns] of [
  [clash,'Clash YAML','JP','dns-server = 1.1.1.1, 9.9.9.9'],
  [Buffer.from(clash).toString('base64'),'Clash YAML','JP','dns-server = system'],
  [sr,'Shadowrocket','SG','encrypted-dns-server = tls://dns.example.org'],
  [Buffer.from(sr).toString('base64'),'Shadowrocket','SG','encrypted-dns-server = https://dns.example.org/dns-query']
 ]){
  const a=setup(),before=JSON.stringify(a.state),raw='[General]\n'+dns+'\n\n'+policy
  const {next,batch,info,file}=a.draft(a.link(draftLink(raw)),text)
  assert.equal(JSON.stringify(a.state),before)
  assert.equal(file.format,'local')
  assert.equal(file.url,'')
  assert.equal(file.raw,raw)
  assert.ok(info.includes(format))
  assert.match(info,/1 个节点/)
  assert.doesNotMatch(info,/secret|private-ID|ignore\.invalid/)
  assert.equal(next.profiles.length,1)
  assert.equal(next.profiles[0].url,feed)
  assert.equal(next.profiles[0].period,0)
  assert.equal(next.profiles[0].nodes[0].tag,tag)
  assert.equal(next.policy.final,'Smart')
  assert.equal(next.policy.rules.at(-1).target,'办公')
  assert.equal(a.options(next,batch,false).policy.dnsProfile,a.state.policy.dnsProfile)
  a.adopt(a.options(next,batch,true))
  a.reload()
  assert.ok(a.state.policy.dnsProfile.includes(dns))
  assert.equal(a.config.route.final,'Smart')
  assert.equal(a.activate(0).profiles.length,1)
  assert.equal(a.activate(1).policy.final,'Smart')
 }
})
test('web drafts preserve independent subscriptions, reject incomplete imports and reuse existing local edits',()=>{
 const a=setup(),source=a.link(draftLink())
 a.initial(nodes)
 const before=JSON.stringify(a.state)
 assert.throws(()=>a.draft(source,'proxy-providers:\n  remote: {type: http, url: https://ignore.invalid/feed}'))
 assert.throws(()=>a.draft(source,nodes))
 assert.equal(JSON.stringify(a.state),before)
 a.adopt(a.draft(source,clash).next)
 assert.equal(a.state.profiles.length,2)
 const local=a.state.profiles[1]
 local.sourceEdited=true;local.period=180
 const again=a.draft(source,sr)
 assert.equal(again.next.profiles.length,2)
 assert.equal(again.next.profiles[1].period,180)
 assert.equal(again.next.profiles[1].sourceEdited,true)
 assert.equal(again.next.profiles[1].nodes[0].tag,'JP')
 assert.match(again.info,/沿用原订阅/)
 assert.equal(again.file.name,'feed.example.org 2.conf')
 local.enabled=false
 assert.throws(()=>a.draft(source,sr),/停用/)
 assert.equal(local.enabled,false)
})
test('web draft activation never fetches before consent or commits before the final confirmation',async()=>{
 const a=setup(),link=draftLink('[General]\ndns-server = 1.1.1.1\n\n'+policy)
 const before=JSON.stringify(a.state)
 const {dialogs,requests}=a.simulate(link,clash)
 assert.equal(requests.length,0)
 assert.equal(dialogs.length,1)
 assert.match(dialogs[0].body,/feed\.example\.org/)
 assert.doesNotMatch(dialogs[0].body,/private-ID/)
 await dialogs[0].submit()
 assert.deepEqual([...requests],[feed])
 assert.equal(dialogs.length,2)
 assert.match(dialogs[1].body,/Clash YAML/)
 assert.doesNotMatch(dialogs[1].body,/ignore\.invalid|private-ID/)
 assert.equal(JSON.stringify(a.state),before)
 await dialogs[1].submit(new Set(['dns']))
 assert.equal(a.state.profiles.length,1)
 assert.match(a.state.policy.dnsProfile,/1\.1\.1\.1/)
 const existing=a.simulate(link,'unexpected')
 await existing.dialogs[0].submit()
 assert.equal(existing.requests.length,0)
 assert.match(existing.dialogs[1].body,/沿用原订阅/)
 a.reload()
 await assert.rejects(existing.dialogs[1].submit(new Set()),/已变化/)
 assert.equal(a.state.profiles.length,1)
})
const webSample=readFileSync(join(__dirname,'../docs/web-import.conf'),'utf8').trim()
test('both web import tutorial examples and the static HTML link use the live parser',()=>{
 const doc=readFileSync(join(__dirname,'../docs/WebImport.md'),'utf8').replaceAll('\r\n','\n')
 const [direct,external]=[...doc.matchAll(/^```ini\n([\s\S]*?)\n```/gm)].map(m=>m[1])
 assert.equal(direct,webSample)
 const a=setup(),url=doc.match(/href="(infin:\/\/import\?[^"]+)"/)[1].replaceAll('&amp;','&')
 const source=a.link(url)
 assert.equal(source.url,'https://example.org/team.conf')
 assert.equal(source.name,'Team.conf')
 const downloads=new Map([['https://example.org/nodes',nodes]])
 const {next}=a.web(source,external,downloads)
 assert.equal(next.profiles[0].nodes.length,2)
 assert.equal(next.profiles[0].seconds,86400)
 assert.equal(next.policy.final,'Smart')
})
test('web activation accepts only an unambiguous public HTTPS configuration URL',()=>{
 const a=setup()
 const url='https://example.org/team.conf?first=1&second=2'
 const prefix='infin://import?url=',link=prefix+encodeURIComponent(url)
 assert.equal(a.link(link).url,url)
 assert.equal(a.link(link+'&name='+encodeURIComponent('工作')).name,'工作.conf')
 assert.equal(a.link(url).host,'example.org')
 for(const bad of ['','file:///tmp/a','https://127.0.0.1/a','http://example.org','https://user@example.org','https://example.org/#part','https://[::1]/','https://intranet.local/'])
  assert.throws(()=>a.link(prefix+encodeURIComponent(bad)))
 for(const bad of ['infin://node/a','infin://import@other/?url=x',link+'&url=other',link+'&apply=1',link+'&name=a&name=b',link+'&name=..%2Fother',link+'#x',link+'%GG',link+'a'.repeat(8200)])assert.throws(()=>a.link(bad))
})
test('web import previews a single transaction, preserves old sources, supports DNS opt-out and reload',()=>{
 const a=setup()
 a.initial(nodes)
 const source=a.link('https://example.org/sample.conf?private-ID')
 const before=JSON.stringify(a.state)
 const {next,batch,info}=a.web(source,webSample,new Map())
 assert.equal(JSON.stringify(a.state),before)
 assert.doesNotMatch(info,/private-ID/)
 assert.match(info,/3 个节点/)
 assert.equal(next.strategyFiles.length,2)
 assert.equal(next.profiles.filter(p=>p.strategyOwned).length,1)
 assert.equal(next.profiles[0].nodes[0].tag,'A')
 assert.equal(next.policy.final,'Smart')
 assert.equal(next.policy.rules.length,2)
 assert.equal(a.options(next,batch,false).policy.dnsProfile,a.state.policy.dnsProfile)
 const saved=a.options(next,batch,true)
 assert.match(saved.policy.dnsProfile,/dns-server = 1.1.1.1/)
 assert.equal(saved.system,a.state.system)
 assert.equal(saved.policy.tun,a.state.policy.tun)
 a.adopt(saved)
 assert.equal(a.state.activeStrategy,1)
 assert.equal(a.web(source,webSample,new Map()).file.name,'example.org 2.conf')
 assert.equal(a.activate(0).profiles.length,1)
 assert.match(a.state.policy.dnsProfile,/9.9.9.9/)
})
test('web configuration also works on a fresh workspace and never commits failed references',()=>{
 const a=setup(),source=a.link('https://example.org/file')
 const before=JSON.stringify(a.state)
 assert.throws(()=>a.web(source,nodes,new Map()),/普通订阅/)
 assert.throws(()=>a.web(source,webSample.replace('FINAL,Smart','FINAL,Missing'),new Map()))
 assert.equal(before,JSON.stringify(a.state))
 const {next,batch}=a.web(source,webSample,new Map())
 a.adopt(a.options(next,batch,true))
 assert.equal(a.config.route.final,'Smart')
 assert.equal(a.state.profiles[0].nodes.length,3)
})
test('published policy examples load, compile and survive a profile reload',async()=>{
 const read=name=>readFileSync(join(__dirname,'..',name),'utf8').replaceAll('\r\n','\n')
 const starter=read('docs/policy.conf').trim()
 const examples=name=>[...read(name).matchAll(/^```ini\n([\s\S]*?)\n```/gm)].map(m=>m[1])
 const guide=examples('docs/Policy.md')
 assert.equal(guide.length,5)
 assert.equal(guide[0],starter)
 assert.ok(examples('README.md').includes(starter))
 assert.ok(examples('docs/0.3.10.md').includes(guide[3]))
 const groups=[...read('docs/Policy.md').matchAll(/^\|[^\n]+\| `([^`]+ = [^`]+)` \|/gm)]
 assert.equal(groups.length,5)
 for(const [,line] of groups){
  const a=setup(),name=line.split(' = ')[0]
  a.initial(nodes.replace('A =','HK-01 =').replace('B =','JP-01 ='))
  await a.insert('group','[Proxy Group]\n'+line+'\n[Rule]\nFINAL,'+name)
  a.activate(1)
  assert.equal(a.config.route.final,name)
 }
 for(const [index,raw] of guide.entries()){
  const a=setup()
  a.initial(nodes.replace('A =','HK-01 =').replace('B =','JP-01 ='))
  const text=raw.startsWith('[Rule]')?starter.split('[Rule]')[0]+raw:raw
  await a.insert('example',text)
  a.activate(1)
  a.reload()
  const cfg=a.config
  assert.equal(cfg.route.final,index===1?'DIRECT':'Smart')
  if(index===2)assert.deepEqual([...a.plans().find(p=>p.tag==='Asia').outbounds],['JP-01'])
  if(index===3){
   const exit=cfg.outbounds.find(o=>o.tag==='Relay')
   assert.equal(exit.server_port,9002)
   assert.equal(cfg.outbounds.find(o=>o.tag===exit.detour).server_port,9001)
  }
  if(index===4){
   const get=tag=>cfg.outbounds.find(n=>n.tag===tag)
   assert.deepEqual([...get(get('FixedExit').detour).outbounds],['HK-01'])
   const exit=get(get('FixedEntry').outbounds[0])
   assert.equal(exit.server_port,9001)
   assert.equal(get(exit.detour).server_port,9002)
  }
 }
})
const one='[Proxy Group]\n日常 = select,A,B\n全局 = select,B,A\n\n[Rule]\nDOMAIN-SUFFIX,github.com,DIRECT\nFINAL,日常'
const two='[Proxy Group]\n影音 = smart,include-all-proxies=true\n\n[Rule]\nDOMAIN-SUFFIX,youtube.com,影音\nFINAL,DIRECT'
test('rule and FINAL filters share a Smart group, match names only and survive visual edits',async()=>{
 const a=setup()
 a.initial(nodes.replace('A =','JP-大阪 =').replace('B =','🇸🇬 Hub =')+'\nUS = socks5,127.0.0.1,9003')
 const raw='[Rule]\n# keep\nDOMAIN-SUFFIX,example.org,REGEX(^(jp|sg)-|🇸🇬)\nFINAL,REGEX(^(jp|sg)-|🇸🇬)'
 await a.insert('regions',raw)
 const state=a.activate(1)
 assert.equal(state.groups.length,1)
 assert.equal(state.groups[0].type,'smart')
 assert.equal(state.policy.rules[0].target,state.policy.final)
 assert.deepEqual([...a.plans()[0].outbounds],['JP-大阪','🇸🇬 Hub'])
 assert.equal(a.library.files[1].raw,raw)
 state.policy.rules[0].value='sample.org'
 a.sync()
 assert.equal(a.library.files[1].raw,raw.replace('example.org','sample.org'))
 a.activate(1)
 const before=a.state
 assert.throws(()=>a.visual({...before.policy,final:'REGEX(Unknown)'}),/未匹配到节点/)
 assert.equal(a.state,before)
 a.visual({...before.policy,final:'REGEX(^US)'})
 assert.equal(a.state.groups.length,2)
 assert.match(a.library.files[1].raw,/FINAL,REGEX\(\^US\)/)
 a.visual({...a.state.policy,rules:[]})
 assert.equal(a.state.groups.length,1)
 assert.deepEqual([...a.plans()[0].outbounds],['US'])
 a.reload()
 a.activate(1)
 assert.deepEqual([...a.plans()[0].outbounds],['US'])
})
test('errors identify the source line without committing partial generated groups',async()=>{
 const a=setup()
 a.initial(nodes)
 for(const [i,[target,reason]] of [
  ['REGEX(日本|新加坡)',/第 4 行.*未匹配到节点/],
  ['REGEX(A|)',/第 4 行.*空串/],
  ['REGEX((?=A))',/第 4 行.*正则/],
  ['REGEX()',/第 4 行.*节点名正则/],
  ['JP-03',/第 4 行.*FINAL.*JP-03/]
 ].entries()){
  await a.insert('bad'+i,'[Rule]\nDOMAIN,one.example,REGEX(A)\n# test\nFINAL,'+target)
  assert.throws(()=>a.activate(i+1),reason)
  assert.equal(a.state.groups.length,0)
 }
 await a.insert('badGroup','[Proxy Group]\nEntry = select,A,JP-404')
 assert.throws(()=>a.activate(6),/第 2 行.*Entry.*JP-404/)
})
test('regex destinations avoid real tag collisions and expand named definitions when edited manually',async()=>{
 const a=setup()
 a.initial(nodes)
 await a.insert('manual','[Proxy Group]\n"Regex · A" = select,B\n[Rule]\nFINAL,REGEX(A)')
 const state=a.activate(1)
 assert.equal(state.groups.length,2)
 assert.notEqual(state.policy.final,'Regex · A')
 const chosen=state.groups[1]
 chosen.type='selector'
 chosen.default='A'
 delete chosen.scheduled
 a.sync()
 assert.doesNotMatch(a.library.files[1].raw,/FINAL,REGEX\(/)
 const reloaded=a.activate(1)
 assert.equal(reloaded.groups[1].type,'selector')
 assert.equal(reloaded.policy.final,chosen.tag)
})
test('the template and Smart profiles use language-independent policy names without rewriting source',async()=>{
 for(const tag of ['Global','global','GLOBAL']){
  const a=setup()
  a.initial(nodes)
  assert.doesNotMatch(a.sample,/[^\x00-\x7f]/)
  assert.match(a.sample,/^Global = /m)
  const raw='[Proxy Group]\nSmart = smart, include-all-proxies=true\n'+tag+' = smart, include-all-proxies=true\n\n[Rule]\n# 全局\nDOMAIN-SUFFIX,campus.example.org,DIRECT\nRULE-SET,LAN,DIRECT,no-resolve\nDOMAIN-SUFFIX,global.example,GLOBAL\nFINAL,Smart'
  await a.insert('Smart',raw)
  a.state.mode=1
  const active=a.activate(1)
  assert.deepEqual(Array.from(active.groups,g=>g.tag),['Smart','Global'])
  assert.equal(active.picked,'Global')
  assert.equal(active.policy.final,'Smart')
  assert.equal(active.policy.rules.at(-1).target,'Global')
  assert.equal(active.policy.rules.at(-1).value,'global.example')
  assert.equal(a.config.route.final,'PROXY')
  assert.equal(a.config.outbounds[0].default,'Global')
  a.sync()
  a.reload()
  assert.equal(a.library.files[1].raw,raw)
 }
})
test('native strategy files normalize only Global policy references',async()=>{
 const a=setup()
 a.initial(nodes)
 const raw=JSON.stringify({kind:'infin-strategy-v1',groups:[
  {tag:'GLOBAL',type:'selector',outbounds:['A','B'],default:'B'},
  {tag:'Entry',type:'selector',outbounds:['global','A'],default:'global'}
 ],rules:[],final:'gLoBaL'})
 await a.insert('local.json',raw)
 const next=a.activate(1)
 assert.equal(next.policy.final,'Global')
 assert.equal(next.groups[1].default,'Global')
 assert.equal(next.groups[1].outbounds[0],'Global')
 assert.equal(a.library.files[1].raw,raw)
})
test('independent whole files replace groups and FINAL and preserve subscriptions, selectors and original version',async()=>{
 const a=setup(),state=a.initial(nodes)
 state.policy.port=8833
 await a.insert('日常 v2',one)
 await a.insert('影音',two)
 assert.equal(a.state.strategyFiles.length,3)
 assert.equal(a.state.activeStrategy,0)
 assert.equal(a.state.groups.length,0)
 const first=a.activate(1)
 assert.equal(a.name,'日常 v2.conf')
 assert.equal(first.policy.final,'日常')
 assert.deepEqual(Array.from(first.groups,g=>g.tag),['日常','全局'])
 first.groups[0].default='B'
 a.sync()
 assert.equal(a.library.files[1].raw,one)
 a.reload()
 const second=a.activate(2)
 assert.equal(second.groups.length,1)
 assert.equal(second.policy.final,'DIRECT')
 assert.equal(second.policy.rules.length,1)
 assert.equal(second.policy.rules[0].value,'youtube.com')
 assert.equal(second.policy.port,8833)
 assert.equal(second.profiles.length,1)
 assert.equal(second.profiles[0].nodes.length,2)
 second.mode=1
 const restored=a.activate(1)
 assert.equal(restored.mode,1)
 assert.equal(restored.picked,'全局')
 assert.equal(restored.groups[0].default,'B')
 assert.equal(a.config.route.final,'PROXY')
 const legacy=a.activate(0)
 assert.equal(legacy.groups.length,0)
 assert.equal(legacy.policy.rules[0].type,'ip_is_private')
})
test('visual edits update only the active source, keep comments and support a fresh file with no subscriptions',async()=>{
 const a=setup()
 const contents=nodes+'\n# keep\n'+one
 await a.insert('线路',contents)
 await a.insert('旧版本',contents)
 const state=a.activate(1)
 state.policy.rules[0].target='日常'
 state.groups[1].type='smart'
 delete state.groups[1].default
 a.sync()
 const raw=a.library.files[1].raw
 assert.ok(raw.includes('# keep'))
 assert.ok(raw.includes('全局 = smart'))
 assert.ok(raw.includes('github.com,日常'))
 assert.equal(a.library.files[2].raw,contents)
 assert.equal(a.activate(2).profiles.length,1)
 assert.equal(a.activate(1).groups[1].type,'smart')
})
test('invalid files and duplicate names never partially replace the live policy',async()=>{
 const a=setup()
 a.initial(nodes)
 await a.insert('A',one)
 await a.insert('B','[Rule]\nFINAL,missing')
 a.activate(1)
 const state=a.state
 assert.throws(()=>a.activate(2),/未找到|不存在/)
 assert.equal(a.state,state)
 assert.throws(()=>a.edit(1,'B',two),/同名/)
 const bad=JSON.parse(JSON.stringify(a.state))
 bad.activeStrategy=55
 assert.throws(()=>a.validate(bad),/策略文件库/)
 assert.throws(()=>a.edit(1,'../file',two),/文件名/)
})
test('URL sources must be explicitly resolved and file-owned assets do not pollute subsequent files',async()=>{
 const a=setup()
 a.initial(nodes)
 const url='https://cdn.example.org/external'
 const raw='[Proxy Group]\nExternal = smart,policy-path='+url+'\n[Rule]\nFINAL,External'
 await a.insert('External',raw)
 await a.insert('local',one)
 assert.throws(()=>a.activate(1),/外部来源/)
 assert.equal(a.state.activeStrategy,0)
 const state=a.activate(1,new Map([[url,'[Proxy]\nC = socks5,127.0.0.1,10003']]))
 assert.equal(state.profiles.length,2)
 assert.equal(state.profiles[1].strategyOwned,true)
 assert.equal(a.activate(2).profiles.length,1)
})
test('source content cannot escape the text editor or inject markup',()=>{
 const a=setup()
 const html=a.display('</textarea><img src=x>','"><b>test</b>')
 assert.ok(!html.includes('<img'))
 assert.ok(!html.includes('<b>test'))
 assert.ok(html.includes('&lt;/textarea&gt;'))
})
test('chain and relay policy text keep hop order through visual edits and file switches',async()=>{
 const a=setup()
 a.initial(nodes)
 const raw='[Proxy Group]\nRelay = chain, A, B\nGlobal = select, Relay, A\n[Rule]\nFINAL,Relay'
 await a.insert('Chain',raw)
 const s=a.activate(1)
 assert.equal(s.groups[0].type,'chain')
 assert.deepEqual([...s.groups[0].outbounds],['A','B'])
 s.groups[0].outbounds.reverse()
 a.sync()
 assert.match(a.library.files[1].raw,/Relay = chain, B, A/)
 a.activate(0)
 assert.deepEqual([...a.activate(1).groups[0].outbounds],['B','A'])
 await a.insert('Alias',raw.replace('= chain','= relay'))
 assert.equal(a.activate(2).groups[0].type,'chain')
})
test('Smart chain endpoints round-trip as group names, with independent filtered candidates',async()=>{
 const a=setup()
 a.initial(nodes+'\nC = socks5,127.0.0.1,9003')
 const raw='[Proxy Group]\nPath = chain, Pool, A\nPool = smart, include-all-proxies=true, policy-regex-filter="^(A|B)$"\n[Rule]\nFINAL,Path'
 await a.insert('Auto',raw)
 const s=a.activate(1)
 assert.deepEqual([...a.plans().find(g=>g.tag==='Path · hop 1').outbounds],['B'])
 s.groups[0].outbounds.reverse()
 a.sync()
 assert.match(a.library.files[1].raw,/Path = chain, A, Pool/)
 a.activate(0)
 a.activate(1)
 a.reload()
 assert.deepEqual([...a.state.groups[0].outbounds],['A','Pool'])
 const names=a.plans().find(g=>g.tag==='Path').outbounds
 assert.equal(names.length,1)
 assert.equal(a.config.outbounds.find(o=>o.tag===names[0]).server_port,9002)
})
test('an existing local chain or disabled rule can be reselected losslessly',async()=>{
 const a=setup(),state=a.initial(nodes)
 state.groups=[{tag:'链',type:'chain',outbounds:['A','B'],interval:300,tolerance:50}]
 state.policy.rules[0].enabled=false
 await a.insert('新建',a.sample)
 a.activate(1)
 a.reload()
 const old=a.activate(0)
 assert.equal(old.policy.rules[0].enabled,false)
 assert.equal(old.groups[0].type,'chain')
})

test('pre-0.3.7 profiles restore without tunDomains and retain subscriptions, nodes and rules',()=>{
 const a=setup()
 a.initial(nodes)
 const legacy=JSON.parse(JSON.stringify(a.state))
 legacy.profiles[0].url='https://example.org/subscription'
 legacy.policy.rules=[{type:'domain',value:'example.org',target:'DIRECT',enabled:true}]
 delete legacy.policy.tunDomains
 const original=JSON.parse(JSON.stringify(legacy))
 const imported=a.validate(legacy)
 assert.equal(imported.policy.tunDomains,true)
 assert.equal(imported.profiles[0].url,original.profiles[0].url)
 assert.equal(JSON.stringify(imported.profiles[0].nodes.map(n=>n.tag)),JSON.stringify(original.profiles[0].nodes.map(n=>n.tag)))
 assert.equal(JSON.stringify(imported.policy.rules),JSON.stringify(original.policy.rules))
 const optedOut=JSON.parse(JSON.stringify(original))
 optedOut.policy.tunDomains=false
 assert.equal(a.validate(optedOut).policy.tunDomains,false)
})

// Exit policy is part of the editable profile and the runtime plan, never a
// name filter. Reuse the real import, persistence and export paths above.
test('country fields round trip without turning a Smart group into REGEX',async()=>{
 const app=setup()
 app.initial(nodes)
 await app.insert('地区.conf','[Proxy Group]\nS = smart, include-all-proxies=true, include-exit-country=" hk, jp,HK, SG"\nC = chain, A, S, exclude-exit-country="jp,cn"\n[Rule]\nFINAL,C')
 app.activate(1)
 const s=app.state.groups[0]
 assert.equal(String(s.includeExitCountries),'HK,JP,SG')
 s.excludeExitCountries=['US','CN']
 app.sync()
 const raw=app.library.files[1].raw
 assert.match(raw,/exclude-exit-country="US,CN"/)
 assert.match(raw,/C = chain, A, S, exclude-exit-country="JP,CN"/)
 app.reload()
 assert.equal(app.plans()[1].excludeExitCountries.join(','),'JP,CN,US')
 const fresh=setup()
 fresh.initial(nodes)
 await fresh.insert('副本.conf',raw)
 fresh.activate(1)
 assert.equal(JSON.stringify(app.plans()),JSON.stringify(fresh.plans()))
 fresh.state.profiles[0].nodes[1].server_port=8089
 fresh.reload()
 assert.equal(fresh.plans()[1].includeExitCountries.join(','),'HK,JP,SG')
 assert(fresh.config.outbounds.some(x=>x.detour&&x.server_port===8089))
 delete fresh.state.groups[0].excludeExitCountries
 fresh.sync()
 assert(!fresh.library.files[1].raw.includes('US,CN'))
})
test('Smart and chain validate regions and retain each ordered concrete path',()=>{
 const n=nodes+'\nC = socks5,127.0.0.1,9003\nD = socks5,127.0.0.1,9004'
 for(const kind of ['smart','chain']){
  for(const opt of ['',', include-exit-country="hk,SG"',', exclude-exit-country="us,cn"',', include-exit-country=JP, exclude-exit-country=JP']){
   const app=setup()
   app.initial(n+'\n[Proxy Group]\nT = '+kind+', A, B'+opt+'\n[Rule]\nFINAL,T')
   const p=app.plans()[0]
   if(!opt&&kind==='chain'){assert(!p);continue}
   assert.equal(!!p.includeExitCountries,opt.includes('include'))
   assert.equal(!!p.excludeExitCountries,opt.includes('exclude'))
  }
  for(const opt of ['""','"HK,,"','ZZ','USA','UK','00','XK','" , jp"','US, include-exit-country=HK']){
   assert.throws(()=>setup().initial(n+'\n[Proxy Group]\nT = '+kind+', A, B, include-exit-country='+opt+'\n[Rule]\nFINAL,T'))
  }
 }
 const app=setup()
 app.initial(n+'\n[Proxy Group]\nS = smart, A, B, C, include-exit-country="HK,SG,JP"\nE = chain, A, S, exclude-exit-country=JP\nF = chain, S, D, include-exit-country=MO\nB2 = chain, A, B, include-exit-country=HK\nM = chain, A, C, D, exclude-exit-country=CN\n[Rule]\nFINAL,E')
 const map=new Map(app.config.outbounds.map(x=>[x.tag,x]))
 const paths=app.plans().map(p=>p.outbounds.map(name=>{
  const seq=[]
  while(name){const row=map.get(name);seq.unshift(row.server_port);name=row.detour}
  return seq.join('>')
 }).join('|'))
 assert.equal(paths.join(';'),'9001|9002|9003;9001>9002|9001>9003;9001>9004|9002>9004|9003>9004;9001>9002;9001>9003>9004')
 const empty=app.plans()[2]
 assert(empty.includeExitCountries.every(code=>empty.excludeExitCountries.includes(code)))
})
test('exit filters preserve unrelated routes and the unrestricted default',()=>{
 const app=setup()
 const rules='[Rule]\nDOMAIN,api.example.org,Filtered\nDOMAIN,www.example.org,DIRECT\nFINAL,Smart'
 app.initial(nodes+'\n[Proxy Group]\nSmart = smart, include-all-proxies=true\nFiltered = smart, include-all-proxies=true, exclude-exit-country="US,CN"\n'+rules)
 const plans=app.plans()
 assert.equal(plans.length,2)
 assert.equal(plans[0].excludeExitCountries,undefined)
 assert.equal(plans[1].excludeExitCountries.join(','),'US,CN')
 assert(app.config.route.rules.some(r=>r.outbound==='Filtered'&&[].concat(r.domain).includes('api.example.org')))
 assert(app.config.route.rules.some(r=>r.outbound==='DIRECT'&&[].concat(r.domain).includes('www.example.org')))
})

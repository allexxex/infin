const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','desktop','codec','proxy-profile','groups','surge-rules','profile-import','resource-sync','strategy-config','studio-profiles','studio-web','workspace']
const source=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
function setup(){
 return runInNewContext('(()=>{\n'+source+`
 model=blank()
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
  link:webImportSource,web:webImportPreview,options:webImportOptions,
  adopt:next=>{model=validateProfile(JSON.parse(JSON.stringify(next)))},
  render:()=>studioProfilesPage(),
  display:(raw,name)=>{spEdit={...spNew('local'),raw,name};return studioProfilesPage()}
 }
 })()`,{URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,i:()=>'',document:{querySelector:()=>null},location:{search:'?console'}})
}
const nodes='[Proxy]\nA = socks5,127.0.0.1,9001\nB = socks5,127.0.0.1,9002'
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

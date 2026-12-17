const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','desktop','codec','proxy-profile','groups','surge-rules','modules','module-editor','profile-import','resource-sync','strategy-config','route-trace','flow-view','workspace']
const source=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
const base=`[Proxy]
A = socks5,127.0.0.1,9001
B = socks5,127.0.0.1,9002
[Proxy Group]
Work = smart, A, B
[Rule]
RULE-SET,Test,DIRECT
DOMAIN,example.org,B
FINAL,Work
[Ruleset Test]
DOMAIN,intranet.test
[General]
dns-server = 9.9.9.9
always-real-ip = legacy.test
[Host]
site.test = 192.0.2.110`
function setup(){
 return runInNewContext('(()=>{\n'+source+`
 model=blank()
 save=()=>{rev++};say=render=poll=()=>{}
 return {
  scan:InfinModules.scan, expand:InfinModules.expand, httpDraft:InfinModules.httpDraft,
  layer:layeredPolicy, describe:moduleSummary,renderPanel:modulePanel,
  get state(){return model}, get policy(){return layeredPolicy(model)},get config(){return currentModel()},
  get record(){return deskWindowsRecord()},
  get info(){return moduleSummary(model)},
  replace:(records)=>{const next={...model,modules:records};validateProfile(next);currentModel(next);rememberVersion(model,next,'layers');model=next},
  load:(text)=>{const b=completeProfile(text,new Map());model=importModel(b,'',false,false,false,true)},
  restore:(index=0)=>{model=restoredVersion(model,index)},
  withoutGroups:()=>currentModel({...model,groups:[],policy:{...model.policy,final:'DIRECT'}}),
  serialized:()=>{model=validateProfile(JSON.parse(JSON.stringify(model)))},
  trace:host=>traceRoute(currentModel(),selectionPlan(),model,{host,port:443,network:'tcp'}),
  timer:(fetch,run)=>{token='fixture';stat={running:true,pid:311,enhanced:true,available:true};getRemote=fetch;api=run;dirty=false},schedule,
  stage:(record)=>{token='fixture';stat={running:true,pid:128,available:true};api=async endpoint=>{if(endpoint==='status')return stat;throw Object.assign(new Error('start-refused'),{safe:true})};return applyPrepared({...model,modules:[record]},new Map(),128,null,'module')}
 }
 })()`,{i:()=>'',URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,document:{querySelector:()=>null},location:{search:'?console'}})
}
const entry=(text,args={},enabled=true)=>({text,args,enabled})
const front=entry(`#!name=工作网络
#!arguments=site:example.org,policy:DIRECT
#!arguments-desc=使用现有策略
[Rule]
DOMAIN,{{{site}}},{{{policy}}}
[Ruleset Test]
DOMAIN,extra.test
[Host]
site.test = 192.0.2.10
[General]
always-real-ip = %INSERT% front.test
dns-server = %APPEND% 1.1.1.1`,{policy:'Work'})
const lower=entry(`#!name=后备
[Rule]
DOMAIN,example.org,A
RULE-SET,Local,B
[Ruleset Local]
DOMAIN-SUFFIX,cdn.test
[General]
always-real-ip = %APPEND% tail.test`)
test('module precedence, policy references, DNS append/insert, inline merging, history and native routes',()=>{
 const a=setup()
 a.load(base)
 const previous=JSON.stringify(a.state.policy),config=JSON.stringify(a.config)
 a.replace([front,lower]);a.serialized()
 assert.equal(a.policy.rules[0].target,'Work')
 assert.equal(a.policy.rules[0].sourceLine,5)
 assert.equal(a.policy.rules[1].target,'A')
 assert.equal(a.policy.rules[2].target,'B')
 assert.equal(a.policy.ruleSets[0].entries.length,2)
 assert.equal(a.policy.ruleSets.length,2)
 assert.equal(a.policy.final,'Work')
 assert.match(a.policy.dnsProfile,/front\.test, legacy\.test, tail\.test/)
 assert.match(a.policy.dnsProfile,/9\.9\.9\.9, 1\.1\.1\.1/)
 assert(a.policy.dnsProfile.indexOf('192.0.2.10')<a.policy.dnsProfile.indexOf('192.0.2.110'))
 assert.equal(JSON.stringify(a.state.policy),previous)
 const route=a.record.runtime.config.route
 assert.equal(route.rules.find(r=>r.domain?.includes('example.org')).outbound,'Work')
 assert.match(a.trace('example.org').why,/模块「工作网络」/)
 assert.equal(a.trace('example.org').group.tag,'Work')
 assert.match(a.info.text,/工作网络 → 后备 → 主配置/)
 a.replace([lower,front])
 assert.equal(a.trace('example.org').path[0],'A')
 a.restore()
 assert.equal(a.policy.rules[0].target,'Work')
 a.restore(1)
 assert.deepEqual(JSON.parse(JSON.stringify(a.config)),JSON.parse(config))
 assert.equal(a.state.modules.length,0)
})
test('disabled overlay is inert, safe metadata, no duplicate rules after reimport',()=>{
 const a=setup()
 a.load(base)
 a.replace([{...front,enabled:false}])
 assert.equal(a.policy,a.state.policy)
 a.replace([front,entry('#!name=<svg/onload=x>\n[Rule]\nDOMAIN,login.test,DIRECT')])
 a.load(base)
 assert.equal(a.policy.rules.length,4)
 assert.equal(a.policy.ruleSets[0].entries.length,2)
 assert.equal(a.state.policy.ruleSets[0].entries.length,1)
 assert(!a.renderPanel().includes('<svg/onload=x>'))
 assert.match(a.renderPanel(),/&lt;svg/)
 assert.throws(()=>a.withoutGroups(),/未找到出站策略/)
 assert.equal(a.state.groups[0].tag,'Work')
})
test('invalid module cannot alter the base, open a listener, fetch code or install an unknown policy',()=>{
 const a=setup();a.load(base)
 const initial=JSON.stringify(a.state)
 for(const rec of [
  entry('[Proxy]\nB = socks5, 127.0.0.1, 20'),entry('[Proxy Group]\nX = select, B'),
  entry('[Rule]\nFINAL,DIRECT'),entry('[Rule]\nDOMAIN,example.com,Missing'),
  entry('[Rule]\nRULE-SET,https://example.org/set,A'),entry('[Rule]\nDOMAIN,example.org,{{{Policy}}}'),
  entry('[MITM]\nhostname = example.org'),entry('[Script]\na = type=event'),
  entry('[General]\nhttp-listen = 0.0.0.0:8080'),entry('[Host]\nexample.com = script:file'),
  entry('#!requirement=CORE_VERSION >= 20\n[Rule]\nDOMAIN,example.com,A'),
  entry('#!arguments=constructor:A\n[Rule]\nDOMAIN,example.com,A'),
  entry('#!arguments=domain\n[Rule]\nDOMAIN,{{{domain}}},A',{domain:'site.org,DIRECT\nFINAL,A'}),
  {...front,url:'https://localhost/secret'}, {...lower,args:{unknown:'y'}},
  entry('#!system=mac\n[Rule]\nDOMAIN,example.com,A'),
  entry('[Rule]\n# include more\nDOMAIN,example.org,A'),
  entry('[Rule]\nDOMAIN,example.org,A\n'+'#'.repeat(262145))
 ]){
  assert.throws(()=>a.replace([rec]),rec.text.slice(0,60))
  assert.equal(JSON.stringify(a.state),initial)
 }
})
test('stopped vs live module transition preserves model if core refuses a change',async()=>{
 const a=setup();a.load(base)
 const initial=JSON.stringify(a.state)
 await assert.rejects(a.stage(front),/start-refused/)
 assert.equal(JSON.stringify(a.state),initial)
})

test('mixed module previews keep the lab and the activated policy completely separate',()=>{
 const a=setup();a.load(base)
 const body=['#!name=Overlay','#!arguments=label:example','[Rule]','DOMAIN,private.example.org,A','[URL Rewrite]','^http://echo.invalid/old http://echo.invalid/new header',
 '[Host]','news.test = 192.0.2.71','[Header Rewrite]','http-response ^http://echo header-add X-Debug-Result {{{label}}}',
 '[URL Rewrite]','^http://echo.invalid/again http://echo.invalid/old header','[Panel]','Tips = title=Message,content="{{{label}}}"'].join('\n')
 const r=entry(body,{label:'mixed'})
 a.replace([r])
 assert.doesNotMatch(JSON.stringify(a.config),/echo\.invalid|X-Debug-Result|Message/)
 assert.equal(a.policy.rules[0].target,'A')
 assert.equal(a.policy.rules[0].value,'private.example.org')
 assert.match(a.renderPanel(),/调试副本/)
 const lab=a.httpDraft(r)
 assert.equal(lab.origin,'http://echo.invalid')
 assert.equal(lab.listen,false)
 assert.equal(Object.keys(lab.scripts).length,0)
 const text=lab.modules[0].content
 assert.doesNotMatch(text,/\[Rule\]|\[Host\]|private\.example|192\.0/)
 assert.match(text,/X-Debug-Result mixed/)
 assert.equal(text.match(/\[URL Rewrite\]/g).length,2)
 assert.ok(text.indexOf('again')>text.indexOf('X-Debug'))
 lab.modules[0].content='altered'
 assert.equal(a.state.modules[0].text,body)
 assert.throws(()=>a.httpDraft(entry(body+'\n[Script]\ntest=type=event')))
 assert.throws(()=>a.httpDraft(entry(body+'\n[MITM]\nhostname=*')))
 assert.throws(()=>a.httpDraft(entry(body+'\nActions = title=Never, script-name=foo')))
 assert.throws(()=>a.httpDraft(entry(body,{label:'line\n[Script]'})))
 const only=entry('[Map Local]\n^http://echo.invalid/local data-type=text data=demo')
 assert.throws(()=>a.replace([only]))
 assert.match(a.httpDraft(only).modules[0].content,/Map Local/)
})

const moduleURL='https://updates.example.org/content?v=private-token'
const remoteModule=(opt={})=>({...entry('#!name=Worklist\n#!arguments=dest:Work\n[Rule]\nDOMAIN,prev.test,{{{dest}}}',{dest:'A'}),period:60,live:true,url:moduleURL,checked:1,at:1,...opt})
const newRules=remoteModule().text.replace('prev.test','new.test')
test('approved module updates preserve arguments, only replace routes, and keep an undo snapshot',async()=>{
 const m=setup()
 m.load(base)
 m.replace([remoteModule()])
 const calls=[]
 m.timer(async url=>{assert.equal(url,moduleURL);return newRules},async (kind,data)=>{
  calls.push(kind)
  if(kind==='start'){
   assert.equal(data.hotOnly,true)
   assert.equal(data.expectedPID,311)
   return {running:true,pid:311,enhanced:true}
  }
  assert.equal(kind,'check');return {ok:true}
 })
 await m.schedule()
 assert.equal(m.state.modules[0].text,newRules)
 assert.equal(m.state.modules[0].args.dest,'A')
 assert.equal(m.trace('new.test').path.at(-1),'A')
 assert.equal(m.state.modules[0].changes,1)
 assert.equal(m.state.modules[0].at,m.state.modules[0].checked)
 assert.doesNotMatch(m.renderPanel(),/private-token/)
 await m.schedule()
 assert.deepEqual(calls,['check','start'])
 m.restore()
 assert.equal(m.trace('prev.test').path.at(-1),'A')
})
test('automatic modules do not inherit new exits, DNS, executable sections, notices or arguments',async()=>{
 for(const text of [
  newRules+'\nDOMAIN,skip.test,DIRECT',newRules+'\n[Host]\nx.test = 192.0.2.18',
  newRules+'\n[Panel]\nsample = title=x',newRules+'\n[Script]\nasync = script-path=https://example.org',
  newRules+'\nDOMAIN,skip.test,A,notification-text=surprise',newRules.replace('dest:Work','extra:Work,dest:Work'),
  newRules.replace('Worklist','Impostor'),newRules+'\n[RuleSet Test]\nDOMAIN,extra.test',
  newRules+'\nRULE-SET,https://other.invalid/rules,A'
 ]){
  const m=setup();m.load(base);m.replace([remoteModule()])
  const calls=[]
  m.timer(async()=>{calls.push('fetch');return text},async kind=>calls.push(kind))
  await m.schedule()
  assert.equal(m.state.modules[0].text,remoteModule().text)
  assert.equal(m.state.modules[0].failures,1)
  await m.schedule()
  assert.deepEqual(calls,['fetch'])
  m.serialized()
 }
})
test('scheduled module rejects stale edits, disabled rows, unsafe intervals and failed hot commits',async()=>{
 const m=setup();m.load(base)
 for(const invalid of [{url:''},{period:-1},{period:99999999},{period:0},{period:1.1},{seconds:30},{text:'[Host]\nx.test = 192.0.2.1',args:{}}]){
  assert.throws(()=>m.replace([remoteModule(invalid)]))
 }
 m.replace([remoteModule({enabled:false})])
 let calls=0
 m.timer(async()=>{calls++;return newRules},async()=>{})
 await m.schedule();assert.equal(calls,0)
 m.replace([remoteModule()])
 m.timer(async()=>{m.replace([remoteModule({enabled:false})]);return newRules},async()=>{})
 await m.schedule()
 assert.equal(m.state.modules[0].enabled,false);assert.equal(m.state.modules[0].failedAt,undefined)
 m.replace([remoteModule()])
 m.timer(async()=>newRules,async kind=>{if(kind==='start')throw Error('unchanged')})
 await m.schedule()
 assert.equal(m.state.modules[0].text,remoteModule().text);assert.equal(m.state.modules[0].error,'运行中更新失败')
 const mark=m.state.modules[0].failedAt
 m.timer(async()=>remoteModule().text,async()=>{})
 m.state.modules[0].failedAt=mark-7200000
 await m.schedule()
 assert.equal(m.state.modules[0].failedAt,undefined)
 assert(m.state.modules[0].checked>1)
})

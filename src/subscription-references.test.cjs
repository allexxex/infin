'use strict'
// Exercise the actual strategy and subscription editors against an isolated
// model. No network requests, system settings or existing files are used.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','codec','proxy-profile','groups','surge-rules','modules','module-editor','desktop','profile-import','resource-sync','strategy-config','studio-profiles','studio-subs','workspace']
const source=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
const feed=(...tags)=>'[Proxy]\n'+tags.map((tag,i)=>tag+' = socks5,127.0.0.1,'+(9100+i)).join('\n')
const url='https://subscription.invalid/key?token=never-show'
const options=(text,enabled=true)=>({kind:'url',url,name:'Remote',text,minutes:15,enabled,downloaded:text})
function app(){
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,i:()=>'',document:{querySelector:()=>null,createElement:()=>({})},$:()=>null,location:{search:'?console'}}
 return runInNewContext('(()=>{\n'+source+'\n'+[
  'model=blank();token="test";render=save=say=markChanged=()=>{};',
  'let send;openDialog=(name,body,submit)=>{send=submit;return {}};',
  'return { get state(){return model}, get config(){return currentModel()}, get plans(){return selectionPlan()},',
  'add(data,j){model=studioSubCandidate(model.profiles[j],data).candidate},',
  'open(raw){model=spPrepare(model,[{name:"Work.conf",format:"local",raw}],0).next},',
  'async change(code){await dispatch(code);await send()},',
  'async paste(source,response){',
  ' const submit={},form={elements:{file:{}},querySelector:s=>s==="[type=submit]"?submit:{}};',
  ' const data=new Map([["source",source],["label","Fixture"],["period","0"]]);',
  ' openDialog=(name,body,fn)=>{send=fn;return form};dialogBottom=()=>{};',
  ' dohDialog=()=>({reset(){},read:async()=>({text:response})});',
  ' importDialog();await send(data,form,submit);await send(data,form,submit)',
  '},',
  'async refresh(text,auto=true){getRemote=async()=>text;await refresh(model.profiles[0],auto)},',
  'restore(){model=validateProfile(JSON.parse(JSON.stringify(model)))},',
  'detail(){return sourceFailureDetail(model.profiles[0])}}',
  '})()'
 ].join('\n'),ctx)
}
const profile='[Proxy Group]\nOffice = select, East, West\n\n[Rule]\n# hidden note\nDOMAIN-SUFFIX,example.org,East\nFINAL,West'
test('legacy paste and URL previews only import nodes from a Shadowrocket profile',async()=>{
 const raw='[Proxy]\nTokyo = ss, 127.0.0.1, 3081, method=aes-128-gcm, password=example, plugin=none\n[Proxy Group]\nIgnored = select, Tokyo\n[Rule]\nFINAL,Ignored\n[Script]\nscript-path=https://remote.invalid'
 for(const source of [raw,url]){
  const a=app()
  await a.paste(source,raw)
  assert.equal(a.state.profiles[0].nodes[0].tag,'Tokyo')
  assert.equal(a.state.profiles[0].format,'Shadowrocket')
  assert.doesNotMatch(JSON.stringify(a.state),/Ignored|remote\.invalid/)
  assert.equal(a.state.groups.length,0)
  assert.equal(a.state.policy.final,'PROXY')
 }
})
test('rename, disable, profile removal and node removal report the precise fixed references, even outside rule mode',async()=>{
 const a=app()
 a.add(options(feed('East','West')))
 a.open(profile)
 a.state.mode=1
 const before=JSON.stringify(a.state)
 const missing=e=>e.safe&&e.code==='missing_node'&&/Work\.conf/.test(e.message)&&/East.*第 6 行 DOMA[^\s]+ example\.org.*第 2 行 策略组「Office」/.test(e.message)
 assert.throws(()=>a.add(options(feed('New','West')),0),missing)
 assert.throws(()=>a.add(options(feed('East','West'),false),0),e=>missing(e)&&/West.*第 7 行 FINAL/.test(e.message))
 await assert.rejects(a.change('remove:0'),missing)
 await assert.rejects(a.change('delete:0'),missing)
 assert.equal(JSON.stringify(a.state),before)
})
test('failed manual and scheduled refresh preserve working nodes and retain a safe diagnosis until recovery',async()=>{
 const a=app()
 a.add(options(feed('East','West')))
 a.open('[Rule]\nDOMAIN,test.invalid,East,notification-text=never-show,notification-interval=600\nFINAL,DIRECT')
 for(const auto of [true,false]){
  await a.refresh(feed('West'),auto)
  a.restore()
  assert.equal(a.state.profiles[0].nodes[0].tag,'East')
  assert.match(a.detail(),/缺少节点.*East.*第 2 行 DOMAIN test\.invalid/)
  assert.doesNotMatch(a.detail(),/never-show|127\.0\.0\.1|token|https:/)
 }
 await a.refresh(feed('East'))
 assert.equal(a.detail(),'')
 assert.equal(a.state.profiles[0].nodes.length,1)
})
test('another enabled provider of the same name is sufficient, but a disabled one is not',async()=>{
 const a=app()
 a.add(options(feed('East')))
 a.add({kind:'file',name:'Backup',text:feed('East'),enabled:false})
 a.open('[Rule]\nFINAL,East')
 await assert.rejects(a.change('remove:0'),/缺少节点.*East.*第 2 行 FINAL/)
 a.add({kind:'file',name:'Backup',text:feed('East'),enabled:true},1)
 await a.change('remove:0')
 assert.equal(a.config.route.final,'East')
 assert.equal(a.state.profiles[0].name,'Backup')
})
test('importing into a legacy workspace reports unresolved names and preserves matching names',()=>{
 const a=app()
 a.state.policy.rules=[{enabled:true,type:'domain_suffix',value:'test.invalid',target:'East',sourceLine:12}]
 assert.throws(()=>a.add(options(feed('West'))),/缺少节点.*East.*第 12 行 DOMAIN-SUFFIX test\.invalid/)
 assert.equal(a.state.profiles.length,0)
 a.add(options(feed('East')))
 assert.equal(a.config.route.rules.at(-1).outbound,'East')
})
test('nested selector picks keep their derived path when its source remains available',()=>{
 const a=app()
 a.add(options(feed('East','West','Bridge')))
 a.open('[Proxy Group]\nVia = select, include-all-proxies=true, policy-regex-filter=East|West, underlying-proxy=Bridge\nParent = select, include-other-group=Via\n[Rule]\nFINAL,Parent')
 a.state.groups.find(g=>g.tag==='Parent').default='West (via Bridge)'
 a.add(options(feed('Bridge','East','West','New')),0)
 assert.equal(a.config.outbounds.find(g=>g.tag==='Parent').default,'West (via Bridge)')
 a.add(options(feed('Bridge','East')),0)
 assert.equal(a.config.outbounds.find(g=>g.tag==='Parent').default,'East (via Bridge)')
})
test('explicit rule regex and dynamic selector preferences follow renamed members and reject empty results',()=>{
 const a=app()
 a.add(options(feed('日本 1','US 1')))
 a.open('[Proxy Group]\nPick = select, include-all-proxies=true, policy-regex-filter=日本|新加坡\n[Rule]\nDOMAIN,site.test,REGEX(日本|新加坡)\nFINAL,Pick')
 a.state.groups.find(g=>g.tag==='Pick').default='日本 1'
 a.add(options(feed('新加坡 2','US 1')),0)
 assert.equal(a.config.outbounds.find(g=>g.tag==='Pick').default,'新加坡 2')
 assert.deepEqual(Array.from(a.plans.find(g=>g.type==='smart').outbounds),['新加坡 2'])
 const before=a.state
 assert.throws(()=>a.add(options(feed('US 1')),0),/缺少节点.*正则「日本\|新加坡」未匹配到节点.*第 4 行 DOMAIN site\.test/)
 assert.equal(a.state,before)
})
test('enabled module targets report the module and original line, without parsing inactive rules',()=>{
 const a=app()
 a.add(options(feed('East','West')))
 a.open('[Rule]\nFINAL,DIRECT')
 a.state.modules=[{enabled:true,text:'#!name=Meeting\n[Rule]\nDOMAIN,voice.test,East',args:{}}]
 assert.throws(()=>a.add(options(feed('West')),0),/East.*模块「Meeting」第 3 行 DOMAIN voice\.test/)
 a.state.modules[0].enabled=false
 a.state.policy.rules=[{enabled:false,type:'domain',value:'test.invalid',target:'East'}]
 a.add(options(feed('West')),0)
 assert.equal(a.config.route.final,'DIRECT')
})

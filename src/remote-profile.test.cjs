'use strict'
// Offline integration of both import forms. Only the DOM, storage and HTTPS
// transport are stand-ins. Parsers, consent checks and the model are real.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','desktop','codec','proxy-profile','groups','surge-rules','profile-import','resource-sync','strategy-config','workspace']
const source=files.map(name=>readFileSync(join(__dirname,name+'.js'),'utf8')).join('\n').replace('return {active,init}','')
const url='https://feed.example.org/list?key=private'
const policyPath='https://cdn.example.org/edges'
const ruleSet='https://cdn.example.org/rules'
const text=`[Proxy]
one = socks5,127.0.0.1,8811
two = socks5,127.0.0.1,8822
[Proxy Group]
Fixed = select,one,two
SmartA = smart,one,two
SmartB = smart,two,one
[Rule]
DOMAIN,foo.invalid,SmartB
FINAL,SmartA
[Script]
unused = type=event,script-path=https://ignore.example.org/never`
const local='[Proxy]\nlocal = socks5,127.0.0.1,8800'
const primary=()=>new Map([['label','Example'],['source',url],['period','29']])
function fixture(raw=text){
 const calls=[],dialogs=[]
 const responses=new Map([[url,raw],[policyPath,'third = socks5,127.0.0.1,8833'],[ruleSet,'DOMAIN,bar.invalid']])
 async function load(url){
  calls.push(url)
  if(!responses.has(url))throw Error('unexpected URL')
  return responses.get(url)
 }
 function open(title,html,send,label){
  const button={textContent:label,after(b){this.next=b}}
  const dialog={open:true,classList:{add(){}},close(){this.open=false}}
  const summary={replaceChildren(){},querySelector:()=>null}
  const fields={definition:{value:''},groupfile:{},file:{}}
  const form={
   elements:fields,closest:()=>dialog,
   querySelector:s=>({'[type=submit]':button,'#import-summary':summary,'#group-summary':summary,
    footer:{prepend(){}},'.w-import-source':{},'.w-error':{},'[data-example]':{}}[s]),
   requestSubmit:b=>{form.ready=send(new Map(),form,b)}
  }
  dialogs.push({form,dialog,html,button,summary,submit:(data=new Map(),trigger=button)=>send(data,form,trigger)})
  return form
 }
 const app=runInNewContext('(()=>{\n'+source+`
  model=blank()
  let writes=0
  save=markChanged=()=>{writes++}
  say=render=dialogBottom=()=>{}
  openDialog=open
  getRemote=load
  dohDialog=()=>({reset(){},read:async url=>({text:await getRemote(url),subscriptionDoh:true})})
  return {start:importDialog,get state(){return model},get writes(){return writes},
   get plan(){return selectionPlan()},get config(){return currentModel()},
   loadFile:text=>{model=importModel(completeProfile(text))},
   undo:()=>{model=restoredVersion(model,0)},
   reload:(p,text)=>{model=refreshedProfile(p,parse(text))},
   override:(p,n)=>{model=checkedSourceProfile(p,editSourceNode(p,0,n))},
   restore:()=>{model=validateProfile(JSON.parse(JSON.stringify(model)))}
  }
 })()`,{URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,i:()=>'',location:{search:'?console'},
  document:{querySelector:()=>null,createElement:()=>({remove(){}})},load,open})
 const preview=async(data=primary())=>{
  app.start()
  const outer=dialogs.at(-1)
  await outer.submit(data)
  assert.equal(outer.button.textContent,'仅导入节点')
  assert.equal(outer.button.next.textContent,'预览整份配置')
  assert.match(outer.summary.textContent,/策略组或规则/)
  return outer
 }
 const full=async (outer,data=primary())=>{
  await outer.submit(data,outer.button.next)
  const inner=dialogs.at(-1)
  await inner.form.ready
  assert.notEqual(outer,inner)
  assert.match(inner.html,/订阅刷新只更新节点/)
  assert.doesNotMatch(inner.html,/key=private|script-path/)
  return inner
 }
 return {app,calls,dialogs,preview,full}
}

test('a complete HTTPS response still defaults to nodes only; canceling a full preview writes nothing',async()=>{
 const {app,preview,full,calls}=fixture()
 const outer=await preview()
 const inner=await full(outer)
 assert.equal(app.writes,0)
 assert.equal(app.state.profiles.length,0)
 inner.dialog.close()
 assert.equal(outer.dialog.open,true)
 await outer.submit(primary())
 assert.equal(app.writes,1)
 assert.equal(app.state.profiles[0].nodes.length,2)
 assert.equal(app.state.groups.length,0)
 assert.deepEqual(calls,[url])
 assert.doesNotMatch(JSON.stringify(app.state),/script-path|ignore.example.org/)
})
test('legacy import unwraps sub links, keeps the selected client and rejects partial remote responses',async()=>{
 const {app,calls,preview,full}=fixture()
 const data=primary().set('source','sub://'+Buffer.from(url).toString('base64url')).set('subscriptionClient','clash')
 await (await full(await preview(data),data)).submit()
 app.restore()
 assert.equal(app.state.profiles[0].url,url)
 assert.equal(app.state.profiles[0].subscriptionClient,'clash')
 assert.deepEqual(calls,[url])
 const broken=fixture('socks5://127.0.0.1:1080#example\nbad-line')
 broken.app.start()
 await assert.rejects(broken.dialogs.at(-1).submit(data),/第 2 行/)
 assert.equal(broken.app.state.profiles.length,0)
})

const cloud='https://cp.cloudflare.com/generate_204'
const google='https://www.google.com/generate_204'
const probeProfile='[General]\nproxy-test-url = '+google+' ; check\ntest-timeout = 2.5\n'+text
 .replace('8811','8811, test-url="'+cloud+'"')
 .replace('8822','8822, test-timeout=.125')
 .replace('SmartB = smart,two,one','SmartB = smart,two\nFallback = fallback,one,two')
test('Smart probe consent is separate, scoped to the selected source and never copied into core JSON',async()=>{
 const {app,preview,full,calls}=fixture(probeProfile)
 const dialog=await full(await preview())
 assert.equal(app.writes,0)
 assert.match(dialog.summary.innerHTML,/name="withSmartProbe" >/)
 assert.ok(dialog.summary.innerHTML.includes('one · '+cloud+' · 2.5 秒'))
 assert.ok(dialog.summary.innerHTML.includes('two · '+google+' · 0.125 秒'))
 assert.doesNotMatch(dialog.summary.innerHTML,/未导入此选项/)
 await dialog.submit()
 assert.equal(app.state.smartProbe,undefined)
 assert.ok(app.plan.every(g=>!g.smartProbe))
 const confirm=await full(await preview())
 await confirm.submit(new Map([['withSmartProbe','on']]))
 app.restore()
 const expected={url:google,timeoutMS:2500,nodes:{one:{url:cloud},two:{timeoutMS:125}}}
 assert.deepEqual(structuredClone(app.plan[0].smartProbe),expected)
 assert.deepEqual(structuredClone(app.plan[1].smartProbe),{...expected,nodes:{two:{timeoutMS:125}}})
 assert.equal(app.plan[2].smartProbe,undefined)
 assert.doesNotMatch(JSON.stringify(app.config),/test-url|test-timeout|smartProbe|cloudflare\.com|google\.com/)
 app.reload(app.state.profiles[0],probeProfile.replace(cloud,google).replace('2.5','5').replace('.125','.2'))
 assert.deepEqual(structuredClone(app.plan[0].smartProbe),expected)
 assert.deepEqual(calls,[url,url])
 app.undo()
 assert.equal(app.state.smartProbe,undefined)
 assert.ok(app.plan.every(g=>!g.smartProbe))
})

test('Smart node-only settings do not spill into other groups, or into ordinary imports',async()=>{
 const body=probeProfile.slice(probeProfile.indexOf('[Proxy]')).replace(', test-timeout=.125','')
 const {app,preview,full}=fixture(body)
 await (await full(await preview())).submit(new Map([['withSmartProbe','on']]))
 assert.deepEqual(structuredClone(app.plan[0].smartProbe),{nodes:{one:{url:cloud}}})
 assert.equal(app.plan[1].smartProbe,undefined)
 app.loadFile(local)
 assert.deepEqual(structuredClone(app.plan[0].smartProbe),{nodes:{one:{url:cloud}}})
 app.state.smartProbe.nodes.one.url='https://127.0.0.1/'
 assert.throws(app.restore,/Smart/)
})

test('Smart probe previews refuse unsafe URLs and invalid budgets without reflecting values',async()=>{
 const {app}=fixture()
 const invalid=[
  'http://www.google.com/generate_204','https://127.0.0.1/','https://[::1]/',
  'https://user:secret@www.google.com/generate_204',cloud+'?key=secret',cloud+'#fragment',
  'https://cp.cloudflare.com:8080/generate_204','https://www.google.com.invalid/generate_204',
  'https://www.google.com/%2e/generate_204'
 ]
 for(const raw of invalid){
  for(const replaced of [google,cloud]){
   assert.throws(()=>app.loadFile(probeProfile.replace(replaced,raw)),e=>/测速地址/.test(e.message)&&!e.message.includes('secret'))
  }
 }
 for(const timeout of ['.01','1.0001','100','-2','NaN','Infinity','9e0','10.01']){
  assert.throws(()=>app.loadFile(probeProfile.replace('.125',timeout)),/test-timeout/)
 }
 assert.throws(()=>app.loadFile(probeProfile.replace('2.5','2.5\ntest-timeout = 1')),/重复/)
 assert.equal(app.state.profiles.length,0)
})

test('full import preserves the local file, origin permission, period, group rules and node overrides',async()=>{
 const {app,preview,full,calls}=fixture()
 app.loadFile(local)
 const outer=await preview()
 const inner=await full(outer)
 assert.equal(app.state.profiles.length,1)
 assert.equal(app.writes,0)
 await inner.submit()
 assert.equal(outer.dialog.open,false)
 assert.equal(app.writes,1)
 app.restore()
 const [file,feed]=app.state.profiles
 assert.equal(file.importedLocal,true)
 assert.equal(feed.url,url)
 assert.equal(feed.name,'Example')
 assert.equal(feed.period,29)
 assert.equal(feed.subscriptionDohOrigin,'https://feed.example.org')
 assert.equal(feed.importedLocal,undefined)
 assert.equal(app.plan.length,2)
 assert.equal(app.config.route.final,'SmartA')
 assert.equal(app.config.route.rules.at(-1).outbound,'SmartB')
 app.reload(feed,text.replace('8811','8813').replace('FINAL,SmartA','FINAL,DIRECT'))
 assert.equal(app.state.profiles[1].nodes[0].server_port,8813)
 assert.equal(app.config.route.final,'SmartA')
 const previous=app.state.profiles[1]
 app.override(previous,{...previous.nodes[0],server_port:8999})
 const again=await full(await preview())
 await again.submit()
 app.loadFile(local.replace('8800','8801'))
 app.restore()
 assert.equal(app.state.profiles.length,2)
 assert.equal(app.state.profiles.find(p=>p.url===url).nodes[0].server_port,8999)
 assert.equal(app.state.profiles.find(p=>p.importedLocal).nodes[0].server_port,8801)
 assert.deepEqual(calls,[url,url])
 assert.doesNotMatch(JSON.stringify(app.state),/script-path|ignore.example.org/)
})

test('nested policy-path and RULE-SET need separate consent; script locations are never read',async()=>{
 const nested=text.replace('SmartB = smart,two,one','SmartB = smart,two,one,policy-path='+policyPath)
  .replace('FINAL,SmartA','RULE-SET,'+ruleSet+',SmartB\nFINAL,SmartA')
 const {app,preview,full,calls}=fixture(nested)
 const inner=await full(await preview())
 assert.equal(inner.button.textContent,'读取并预览')
 await assert.rejects(inner.submit(),/勾选/)
 assert.deepEqual(calls,[url])
 await inner.submit(new Map([['grantSources','on']]))
 assert.deepEqual(calls,[url,policyPath,ruleSet])
 assert.equal(app.writes,0)
 assert.equal(app.state.groups.length,0)
 await inner.submit()
 assert.equal(app.writes,1)
 assert.equal(app.plan[1].outbounds.join(','),'two,one,third')
 assert.equal(app.state.policy.ruleSets[0].url,ruleSet)
 assert.deepEqual(calls,[url,policyPath,ruleSet])
})

test('network group decisions survive a remote profile round trip alongside both Smart groups',async()=>{
 const body=text.replace('[Rule]','Home = subnet, default=SmartA, TYPE:WIRED=SmartB, SSID:Test*=DIRECT\n[Rule]')
  .replace('FINAL,SmartA','FINAL,Home')
 const {app,preview,full}=fixture(body)
 const inner=await full(await preview())
 await inner.submit()
 app.restore()
 assert.equal(app.plan.length,2)
 assert.equal(app.config.route.final,'Home')
 const home=app.config.outbounds.find(g=>g.tag==='Home')
 assert.equal(home.default,'SmartA')
 assert.deepEqual(structuredClone(home.infin_subnet),[
  {test:'type:ethernet',target:'SmartB'},{test:'ssid:Test*',target:'DIRECT'}
 ])
})

test('malformed rules and ambiguous existing subscriptions leave the previous model untouched',async()=>{
 const broken=fixture(text.replace('FINAL,SmartA','FINAL,Unknown'))
 const first=await broken.preview()
 await assert.rejects(broken.full(first))
 assert.equal(broken.app.writes,0)
 assert.equal(first.dialog.open,true)
 const multiple=fixture()
 for(let n=0;n<2;n++)await (await multiple.preview()).submit(primary())
 const saved=JSON.stringify(multiple.app.state)
 await assert.rejects(multiple.full(await multiple.preview()),/多份同网址/)
 assert.equal(JSON.stringify(multiple.app.state),saved)
 assert.equal(multiple.app.writes,2)
})

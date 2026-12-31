'use strict'
// Offline fixtures. No application, saved user profile or remote endpoint is opened.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','codec','proxy-profile','groups','surge-rules','desktop','profile-import','resource-sync','strategy-config','studio-subs','workspace']
const source=files.map(file=>readFileSync(join(__dirname,file+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
const url='https://feed.invalid/secret?never-show=1'
const origin='[Proxy]\nEast = socks5,127.0.0.1,10100'
const changed='[Proxy]\nWest = socks5,127.0.0.1,10200'
const addURL=(text=origin,hours=1)=>({name:'来源',kind:'url',url,minutes:hours*60,text,downloaded:text,enabled:true})
function work(){
 const called=[],clients=[],responses=new Map([[url,origin]])
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,i:()=>'',location:{search:'?console'},
  document:{querySelector:()=>null},responses,called,clients,$:()=>null,open:fixtureForm,jsyaml:require('../assets/js-yaml.min.js')}
 const api=runInNewContext('(()=>{\n'+source+'\n'+[
  'model=blank();token="local";render=save=markChanged=say=()=>{};',
  'getRemote=async (link,once,client)=>{called.push(link);clients.push(client||"");return responses.get(link)};',
  'openDialog=open;dohDialog=()=>({reset(){},remember(){return false},read:async (url,trigger,client)=>({text:await getRemote(url,false,client)})});',
  'return {get state(){return model},',
  'add(d){const r=studioSubCandidate(null,d);model=r.candidate;return r.next},',
  'edit(p,d){const r=studioSubCandidate(p,d);model=r.candidate;return r.next},',
  'reload(){model=validateProfile(JSON.parse(JSON.stringify(model)))},stamp:sourceStamp,',
  'page:studioSubsPage,frequency:studioSubFrequency,read:studioSubText,decode:studioSubDecode,action:studioSubsAction,',
  'options:studioSubOptions,guard:studioSubGuard,refresh,schedule,scheduled:deskScheduled,plan:selectionPlan}',
  '})()'
 ].join('\n'),ctx)
 return {api,called,responses,clients,ctx}
}
function fixtureForm(title,html,send){
 const selected=html.match(/name="subscriptionClient">.*?<option value="([^"]*)" selected/)
 const fields={source:{value:''},url:{value:''},subscriptionClient:{value:selected?.[1]||''},file:{},frequency:{value:'0'},minutes:{closest:()=>({})},label:{value:''}}
 const elements={},submit={}
 const dialog={open:true,classList:{add(){}},addEventListener(){}}
 const form={elements:fields,closest:()=>dialog,addEventListener(){},querySelectorAll:()=>[],
  querySelector:s=>s==='footer [type=submit]'?submit:elements[s]??={},
  save:()=>send(new Map([['url',fields.url.value],['subscriptionClient',fields.subscriptionClient.value],['label',fields.label.value],['enabled',true],['frequency',fields.frequency.value]]),form,submit)}
 return form
}
test('local files and empty drafts become editable subscriptions and survive vault restore',()=>{
 const {api,called}=work()
 const empty=api.add({kind:'blank',text:'',enabled:true})
 assert.deepEqual(Array.from(empty.nodes),[])
 const other=api.add({kind:'file',text:origin,name:'文件',enabled:true})
 assert.equal(other.period,0)
 assert.equal(api.read(other),origin)
 const first=api.edit(empty,{kind:'blank',text:changed,name:'我的订阅',enabled:true})
 assert.equal(first.nodes[0].tag,'West')
 api.reload()
 assert.equal(api.read(api.state.profiles[0]),changed)
 assert.equal(api.state.profiles[1].nodes[0].tag,'East')
 assert.equal(called.length,0)
})
test('each URL has an independent frequency, including manual and legacy seconds',()=>{
 const {api}=work()
 const first=api.add(addURL()),another=api.add({...addURL(changed,3),url:'https://other.invalid/feed'})
 another.seconds=10799
 assert.match(api.options(another),/10799 秒/)
 api.frequency(first,0)
 assert.equal(api.state.profiles[0].period,0)
 assert.equal(api.state.profiles[1].period,180)
 assert.equal(another.seconds,10799)
 for(const n of ['',-1,'0.5','1e2',43201])assert.throws(()=>api.frequency(another,n),/43200/)
 api.frequency(another,43200)
 assert.equal(api.state.profiles[1].seconds,2592000)
 api.reload()
 assert.equal(api.scheduled(api.state.profiles[0]),false)
 assert.equal(api.scheduled(api.state.profiles[1]),true)
})
test('editing a URL document survives background refresh and failed restores until explicit reset',async()=>{
 const {api,called,responses}=work()
 const feed=api.add(addURL())
 const p=api.edit(feed,{...addURL(changed),downloaded:undefined})
 p.at=0
 assert.equal(api.scheduled(p),false)
 assert.equal(api.guard(p,true,false),true)
 await api.schedule()
 await api.refresh(p)
 assert.equal(called.length,0)
 assert.equal(p.nodes[0].tag,'West')
 assert.equal(api.read(p),changed)
 responses.set(url,'invalid')
 await api.refresh(p,false,null,true)
 assert.equal(p.sourceEdited,true)
 assert.equal(api.read(p),changed)
 responses.set(url,origin)
 await api.refresh(p,false,null,true)
 assert.equal(p.sourceEdited,false)
 assert.equal(p.nodes[0].tag,'East')
 assert.equal(api.scheduled(p),true)
 assert.equal(api.read(p),origin)
 assert.equal(called.length,2)
})
test('automatic refresh keeps the editor in sync without saving unused configuration sections',async()=>{
 const {api,responses}=work()
 const p=api.add(addURL())
 responses.set(url,changed)
 await api.refresh(p,true)
 assert.equal(api.read(p),changed)
 responses.set(url,origin+'\n[Proxy Group]\nEastbound = select, East\n[Rule]\nFINAL,Eastbound\n[Script]\nscript-path=https://unused.invalid')
 await api.refresh(p,true)
 assert.doesNotMatch(JSON.stringify(api.state),/unused\.invalid|Eastbound/)
 assert.equal(api.decode(api.read(p)).outbounds[0].tag,'East')
})
test('untrusted labels use escaped text and secrets are not rendered in the list',()=>{
 const {api}=work()
 api.add({...addURL(),name:'<script>alert("test")</script>'})
 const list=api.page()
 assert.doesNotMatch(list,/never-show|secret|127\.0\.0\.1|<script>/)
 assert.match(list,/&lt;script&gt;/)
 assert.match(list,/编辑源文件/)
 assert.match(list,/空白新建/)
})
test('editor rejects invalid, incomplete, oversized, unverified or unsupported sources atomically',()=>{
 const {api}=work(),p=api.add(addURL())
 assert.throws(()=>api.edit(p,{...addURL(changed),url:'http://offline.invalid'}),/HTTPS/)
 assert.throws(()=>api.edit(p,{...addURL(changed),downloaded:undefined,url:'https://new.invalid'}),/先读取/)
 assert.throws(()=>api.decode(' '.repeat(4194305)),/4 MiB/)
 assert.throws(()=>api.edit(p,{...addURL(''),downloaded:undefined}))
 assert.throws(()=>api.decode('{"outbounds":[{"type":"invalid"}]}'))
 assert.equal(api.read(p),origin)
 assert.equal(p.nodes[0].tag,'East')
})
test('manual preview can keep compatible nodes with consent while automatic refresh stays atomic',async()=>{
 const {api,ctx,called,responses}=work()
 const text=JSON.stringify({outbounds:[
  {tag:'OK',type:'socks',server:'localhost',server_port:1040},
  {tag:'plugin',type:'shadowsocks',server:'localhost',server_port:1041,method:'aes-128-gcm',password:'fake',plugin:'obfs-local',plugin_opts:'obfs=tls'},
  {tag:'unsupported',type:'vmess',server:'localhost',server_port:1042,uuid:'00000000-0000-4000-b000-000000000000',security:'aes-128-ctr'}
 ]})
 responses.set(url,text)
 const f=await api.action('sub-new:url')
 f.elements.url.value=url
 await f.save()
 assert.match(f.querySelector('[data-feedback]').textContent,/跳过 2 项/)
 ctx.window={confirm:()=>false}
 assert.equal(await f.save(),false)
 assert.equal(api.state.profiles.length,0)
 ctx.window.confirm=()=>true
 await f.save()
 const p=api.state.profiles[0]
 assert.deepEqual(Array.from(p.nodes,n=>n.tag),['OK'])
 assert.deepEqual(called,[url])
 responses.set(url,text.replace('1040','1060'))
 await api.refresh(p)
 assert.equal(p.nodes[0].server_port,1040)
})
test('checking an unmodified legacy source offers offline WebSocket repair without redownloading',async()=>{
 const {api,called,ctx}=work()
 const raw=JSON.stringify({proxies:[{type:'trojan',name:'T',server:'localhost',port:443,password:'fake',network:'ws','ws-path':'/fix'}]})
 // The old decoder stored a node with an empty WS transport, but kept the original text.
 const previous=api.add(addURL(raw.replace(',"ws-path":"/fix"','')))
 previous.sourceText=raw
 ctx.window={confirm:()=>true}
 const f=await api.action('sub-edit:0')
 f.querySelector('[data-check]').onclick()
 assert.equal(JSON.parse(f.querySelector('#ss-entry').value).transport.path,'/fix')
 await f.save()
 api.reload()
 assert.equal(api.state.profiles[0].nodes[0].transport.path,'/fix')
 assert.deepEqual(called,[])
})
test('upgrade legacy Clash auto offline by decoded format, keeping overrides and native feeds independent of request headers',async()=>{
 const {api,called,responses}=work()
 const uuid='a996eb31-90a6-4265-b764-e87036054b0d'
 const row={server:'test.invalid',type:'vmess',port:443,cipher:'auto',network:'grpc',uuid,tls:true}
 const text=JSON.stringify({proxies:['Legacy','Edited','Explicit'].map(name=>({...row,name}))})
 const p=api.add({...addURL(text),subscriptionClient:'infin'})
 p.nodes[0].security=p.nodes[1].security='auto'
 p.nodes[2].security='chacha20-poly1305'
 p.sourceNodes=api.stamp(p.nodes)
 p.overrides=[{source:'Edited',node:p.nodes[1]}]
 const native=JSON.stringify({outbounds:[{...p.nodes[0],tag:'Native',transport:{type:'ws'}}]})
 const other='https://other.invalid/feed'
 api.add({...addURL(native),url:other,subscriptionClient:'clash'})
 api.reload()
 const [clash,sing]=api.state.profiles
 assert.deepEqual(Array.from(clash.nodes,n=>n.security),['aes-128-gcm','auto','chacha20-poly1305'])
 assert.equal(sing.nodes[0].security,'auto')
 assert.equal(api.read(clash),text)
 assert.deepEqual(called,[])
 responses.set(url,text)
 responses.set(other,native)
 await api.refresh(clash);await api.refresh(sing)
 api.reload()
 assert.equal(api.state.profiles[0].nodes[0].security,'aes-128-gcm')
 assert.equal(api.state.profiles[0].nodes[1].security,'auto')
 assert.equal(api.state.profiles[1].nodes[0].security,'auto')
 assert.deepEqual(called,[url,other])
})
test('legacy node lists reopen as validated sing-box JSON with detours kept intact',()=>{
 const {api}=work()
 const p={nodes:[{type:'socks',server:'127.0.0.1',server_port:18880,tag:'Hop',version:'5'},
  {type:'socks',server:'127.0.0.1',server_port:18881,tag:'Exit',version:'5',detour:'Hop'}]}
 const raw=api.read(p)
 assert.equal(api.decode(raw).outbounds[1].detour,'Hop')
 assert.throws(()=>api.decode(raw.replace('"detour": "Hop"','"detour": "Exit"')),/前置代理/)
})
test('editor reads a URL for preview before saving, and reacquires the same document after a rename',async()=>{
 const {api,called,responses}=work()
 responses.set(url,origin.replace(/\n/g,'\r\n'))
 const form=await api.action('sub-new:url')
 form.elements.url.value=url
 form.elements.frequency.value='30'
 assert.equal(await form.save(),false)
 assert.equal(api.state.profiles.length,0)
 assert.equal(called.length,1)
 await form.save()
 const edit=await api.action('sub-edit:0')
 assert.equal(edit.elements.source.value,origin)
 edit.elements.frequency.value='30'
 edit.elements.label.value='New title'
 await edit.save()
 assert.equal(api.state.profiles[0].name,'New title')
 assert.equal(api.state.profiles[0].sourceEdited,false)
 assert.equal(called.length,1)
})
test('strategy-owned sources are isolated and subscription commands preserve the real index',async()=>{
 const {api,called}=work()
 const internal=api.add({...addURL(),name:'strategy-only'})
 internal.strategyOwned=true
 api.add({...addURL(changed),url:'https://other.invalid/feed'})
 const page=api.page()
 assert.doesNotMatch(page,/strategy-only|sub-edit:0/)
 assert.match(page,/sub-edit:1/)
 await assert.rejects(api.action('sub-edit:0'),/策略文件/)
 await api.action('sub-sync')
 assert.deepEqual(called,['https://other.invalid/feed'])
})
const wrapped='sub://'+Buffer.from(url).toString('base64url')+'#example'
const uuid='12345678-1111-2222-3333-444455556666'
const nodes=Array.from({length:28},(_,index)=>'Line'+index)
const variants={
 infin:JSON.stringify({outbounds:[{tag:'Only',type:'vless',uuid,server:'a.example.org',server_port:443},...['selector','direct','block','dns','urltest'].map(type=>({type}))]}),
 clash:'proxies:\n'+nodes.map((n,j)=>'  - {name: '+n+', type: vless, server: a.example.org, port: 443, uuid: '+uuid+(j===27?', network: ws, ws-opts: {path: /ws}, flow: null':'')+'}').join('\n'),
 shadowrocket:Buffer.from(['STATUS=demo',...nodes.map(n=>'vless://'+uuid+'@a.example.org:443?type=tcp#'+n)].join('\n')).toString('base64')
}
const encodedNodes=(port=443)=>Buffer.from(['A','B'].map(name=>'vless://'+uuid+'@a.example.org:'+port+'?type=tcp#'+name).join('\n')).toString('base64url')
test('decoded node changes survive reload and refresh without freezing the whole feed',async()=>{
 const {api,called,responses}=work()
 responses.set(url,encodedNodes())
 const f=await api.action('sub-new:url')
 f.elements.url.value=url
 f.elements.frequency.value='60'
 assert.equal(await f.save(),false)
 const entry=f.querySelector('#ss-entry'),picker=f.querySelector('[data-node-picker]')
 assert.equal(f.elements.source.hidden,true)
 assert.equal(f.elements.source.value,encodedNodes())
 assert.equal(JSON.parse(entry.value).tag,'A')
 entry.value=JSON.stringify({...JSON.parse(entry.value),tag:'Custom',server_port:8443})
 picker.value='1';picker.onchange()
 assert.equal(JSON.parse(entry.value).tag,'B')
 picker.value='0';picker.onchange()
 assert.equal(JSON.parse(entry.value).server_port,8443)
 f.querySelector('[data-check]').onclick()
 await f.save()
 api.reload()
 const p=api.state.profiles[0]
 assert.equal(api.scheduled(p),true)
 assert.equal(p.sourceEdited,false)
 assert.equal(p.overrides.length,1)
 assert.equal(p.overrides[0].source,'A')
 assert.equal(p.nodes[0].server_port,8443)
 assert.deepEqual(called,[url])
 responses.set(url,encodedNodes(9443))
 await api.refresh(p,true)
 assert.equal(p.nodes[0].tag,'Custom')
 assert.equal(p.nodes[0].server_port,8443)
 assert.equal(p.nodes[1].server_port,9443)
 api.reload()
 const edit=await api.action('sub-edit:0')
 assert.equal(JSON.parse(edit.querySelector('#ss-entry').value).tag,'Custom')
 edit.querySelector('#ss-entry').value=JSON.stringify({...JSON.parse(edit.querySelector('#ss-entry').value),server_port:11443})
 await edit.save()
 const updated=api.state.profiles[0]
 assert.equal(updated.overrides.length,1)
 assert.equal(updated.nodes[0].server_port,11443)
 assert.deepEqual(called,[url,url])
 await api.refresh(updated,false,null,true)
 assert.equal(updated.overrides,undefined)
 assert.equal(updated.nodes[0].tag,'A')
 assert.equal(updated.nodes[0].server_port,9443)
 assert.deepEqual(called,[url,url,url])
})
test('a pasted Base64 document opens the decoded node picker, rejects broken drafts and saves locally',async()=>{
 const {api,called}=work()
 const f=await api.action('sub-new:blank')
 f.elements.source.value=encodedNodes()
 f.querySelector('[data-check]').onclick()
 const entry=f.querySelector('#ss-entry'),picker=f.querySelector('[data-node-picker]')
 const node=JSON.parse(entry.value)
 entry.value='{'
 picker.value='1';picker.onchange()
 assert.equal(picker.value,'0')
 assert.equal(entry.value,'{')
 await assert.rejects(f.save(),/JSON 格式错误/)
 assert.equal(api.state.profiles.length,0)
 entry.value=JSON.stringify({...node,tag:'B'})
 await assert.rejects(f.save(),/同名节点/)
 entry.value=JSON.stringify({...node,server_port:8443})
 await f.save()
 api.reload()
 const p=api.state.profiles[0]
 assert.equal(p.nodes[0].server_port,8443)
 assert.equal(p.nodes[1].server_port,443)
 assert.equal(p.overrides,undefined)
 assert.equal(JSON.parse((await api.action('sub-edit:0')).querySelector('#ss-entry').value).server_port,8443)
 assert.deepEqual(called,[])
})
test('inspecting Base64 does not rewrite raw data or create a local override',async()=>{
 const {api,called}=work()
 api.add(addURL(encodedNodes()))
 const f=await api.action('sub-edit:0')
 f.querySelector('[data-node-view]').onclick()
 assert.equal(f.elements.source.hidden,false)
 assert.equal(f.elements.source.value,encodedNodes())
 f.querySelector('[data-node-view]').onclick()
 assert.equal(f.elements.source.hidden,true)
 await f.save()
 const p=api.state.profiles[0]
 assert.equal(p.overrides,undefined)
 assert.equal(api.read(p),encodedNodes())
 assert.equal(p.sourceEdited,false)
 assert.deepEqual(called,[])
})
test('one default Clash read accepts JSON, YAML or Base64 without comparing counts or re-fetching on save',async()=>{
 for(const [format,text] of Object.entries(variants)){
  const {api,clients,responses}=work()
  responses.set(url,text)
  const f=await api.action('sub-new:url')
  assert.equal(f.elements.subscriptionClient.value,'clash')
  f.elements.url.value=wrapped
  assert.equal(await f.save(),false)
  f.querySelector('[data-check]').onclick()
  await f.save()
  api.reload()
  const p=api.state.profiles[0]
  assert.equal(p.subscriptionClient,'clash')
  assert.equal(p.nodes.length,format==='infin'?1:28)
  assert.equal(p.period,0)
  assert.deepEqual(clients,['clash'])
 }
})
test('legacy subscriptions with no saved mode keep the same identity, including on scheduled updates',async()=>{
 const {api,clients}=work()
 const old=api.add(addURL())
 delete old.subscriptionClient
 api.reload()
 const f=await api.action('sub-edit:0')
 assert.equal(f.elements.subscriptionClient.value,'infin')
 assert.deepEqual(clients,[])
 const p=api.state.profiles[0]
 await api.refresh(p)
 p.at=0;api.reload()
 await api.schedule()
 assert.deepEqual(clients,['infin','infin'])
})
test('sub imports fetch exactly one selected representation and keep it on restore, manual and scheduled refresh',async()=>{
 for(const [client,text] of Object.entries(variants)){
  const {api,called,clients,responses}=work()
  const expected=client==='infin'?1:28
  responses.set(url,text)
  const f=await api.action('sub-new:url')
  f.elements.url.value=wrapped
  f.elements.subscriptionClient.value=client
  f.elements.frequency.value='30'
  assert.equal(await f.save(),false)
  const feedback=f.querySelector('[data-feedback]').textContent
  assert.match(feedback,new RegExp(expected+' 个节点'))
  if(client!=='clash')assert.match(feedback,/忽略 (1|5) 项/)
  assert.equal(api.state.profiles.length,0)
  await f.save()
  api.reload()
  const p=api.state.profiles[0]
  assert.equal(p.url,url)
  assert.equal(p.subscriptionClient||'',client)
  assert.equal(p.nodes.length,expected)
  assert.equal((await api.action('sub-edit:0')).elements.subscriptionClient.value,client)
  await api.refresh(p)
  p.at=0
  api.reload()
  await api.schedule()
  assert.deepEqual(called,[url,url,url])
  assert.deepEqual(clients,[client,client,client])
  assert.equal(api.state.profiles[0].error,undefined)
  assert.equal(api.state.profiles[0].nodes.length,expected)
 }
})
test('changing the request mode invalidates a preview even at the same URL',async()=>{
 const {api,clients,responses}=work()
 const f=await api.action('sub-new:url')
 f.elements.url.value=url
 f.elements.subscriptionClient.value='infin'
 assert.equal(await f.save(),false)
 f.elements.subscriptionClient.value='clash'
 responses.set(url,variants.clash)
 assert.equal(await f.save(),false)
 assert.equal(api.state.profiles.length,0)
 await f.save()
 assert.deepEqual(clients,['infin','clash'])
 const p=api.state.profiles[0]
 assert.equal(p.nodes.length,28)
 assert.throws(()=>api.edit(p,{...addURL(),subscriptionClient:'other'}))
 assert.throws(()=>api.edit(p,{...addURL(),subscriptionClient:'shadowrocket',downloaded:undefined}),/先读取/)
 p.subscriptionClient='toString'
 assert.throws(()=>api.reload())
})
test('sub from a local file or pasted text requires a deliberate URL read, and a downloaded sub is never followed',async()=>{
 for(const mode of ['file','blank']){
  const {api,called,responses}=work()
  const f=await api.action('sub-new:'+mode)
  if(mode==='file'){
   f.elements.file.files=[{name:'sample.txt',size:wrapped.length,type:'text/plain',text:async()=>wrapped}]
   await f.elements.file.onchange()
  }else{
   f.elements.source.value=wrapped
   await f.save()
  }
  assert.equal(called.length,0)
  assert.equal(f.elements.url.value,url)
  responses.set(url,'sub://'+Buffer.from('https://other.invalid/feed').toString('base64url'))
  await assert.rejects(f.save())
  await assert.rejects(f.save())
  assert.deepEqual(called,[url])
  assert.equal(api.state.profiles.length,0)
 }
})
test('a sudden drop keeps previous nodes across refresh and reopening, until a preview is accepted',async()=>{
 const {api,responses,ctx}=work()
 api.add({...addURL(variants.clash),subscriptionClient:'clash'})
 responses.set(url,variants.infin)
 for(const automatic of [false,true]){
  await api.refresh(api.state.profiles[0],automatic)
  api.reload()
  assert.equal(api.state.profiles[0].nodes.length,28)
  assert.match(api.page(),/28 个.*1 个/)
  assert.doesNotMatch(api.page(),/never-show|secret/)
 }
 const f=await api.action('sub-edit:0')
 f.elements.subscriptionClient.value='infin'
 assert.equal(await f.save(),false)
 ctx.window={confirm:()=>false}
 assert.equal(await f.save(),false)
 assert.equal(api.state.profiles[0].nodes.length,28)
 ctx.window.confirm=()=>true
 await f.save()
 assert.equal(api.state.profiles[0].nodes.length,1)
 assert.equal(api.state.profiles[0].error,undefined)
})

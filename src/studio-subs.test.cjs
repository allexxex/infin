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
 const called=[],responses=new Map([[url,origin]])
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,i:()=>'',location:{search:'?console'},
  document:{querySelector:()=>null},responses,called,$:()=>null,open:fixtureForm}
 const api=runInNewContext('(()=>{\n'+source+'\n'+[
  'model=blank();token="local";render=save=markChanged=say=()=>{};',
  'getRemote=async link=>{called.push(link);return responses.get(link)};',
  'openDialog=open;dohDialog=()=>({reset(){},remember(){return false},read:async url=>({text:await getRemote(url)})});',
  'return {get state(){return model},',
  'add(d){const r=studioSubCandidate(null,d);model=r.candidate;return r.next},',
  'edit(p,d){const r=studioSubCandidate(p,d);model=r.candidate;return r.next},',
  'reload(){model=validateProfile(JSON.parse(JSON.stringify(model)))},',
  'page:studioSubsPage,frequency:studioSubFrequency,read:studioSubText,decode:studioSubDecode,action:studioSubsAction,',
  'options:studioSubOptions,guard:studioSubGuard,refresh,schedule,scheduled:deskScheduled,plan:selectionPlan}',
  '})()'
 ].join('\n'),ctx)
 return {api,called,responses}
}
function fixtureForm(title,html,send){
 const fields={source:{value:''},url:{value:''},file:{},frequency:{value:'0'},minutes:{closest:()=>({})},label:{value:''}}
 const elements={},submit={}
 const dialog={open:true,classList:{add(){}},addEventListener(){}}
 const form={elements:fields,closest:()=>dialog,addEventListener(){},querySelectorAll:()=>[],
  querySelector:s=>s==='footer [type=submit]'?submit:elements[s]??={},
  save:()=>send(new Map([['url',fields.url.value],['label',fields.label.value],['enabled',true],['frequency',fields.frequency.value]]),form,submit)}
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

'use strict'
// Offline Windows WebView actions. No installer, URLs, real credentials or proxy changes.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','desktop','strategy-config','studio','studio-profiles','studio-network','studio-update','workspace']
const code=files.map(file=>readFileSync(join(__dirname,file+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
const current={automatic:true,current:'0.3.6',phase:'current',checkedAt:123000}
const offered={...current,phase:'available',version:'0.3.7',total:1000,msi:false}
const downloading={...offered,phase:'downloading',received:120}
const ready={...offered,phase:'ready',received:1000}
const installed={...ready,phase:'installing'}
const tick=()=>new Promise(resolve=>setImmediate(resolve))
function fixture({running=false,inline=true,hiddenJob=false}={}){
 const calls=[],messages=[],errors=[],dialogs=[],queue=[]
 const win={infinNativeWindows:true,infinInline:inline,infinInitialTab:hiddenJob?-1:11,
  addEventListener(){},chrome:{webview:{postMessage:m=>messages.push(m)}}}
 const ask=async(path,payload)=>{
  calls.push({path,...payload})
  const response=queue.shift()
  return typeof response==='function'?response():response
 }
 const dialog=(title,html,submit,label)=>{
  const form={closest:()=>({addEventListener(_,done){form.closed=done}})}
  dialogs.push({title,html,label,async confirm(){await submit(null,form);form.closed();await tick()}})
 }
 const context={window:win,document:{querySelector:()=>null,querySelectorAll:()=>[]},ask,errors,dialog,
  location:{hostname:'127.0.0.1',protocol:'http:',hash:'#token='+'a'.repeat(64),search:'?desktop=1'},
  status:{running,pid:running?1710:0,versions:{app:'0.3.6'}},URL,URLSearchParams,TextDecoder,TextEncoder,$:()=>null,i:()=>''}
 const api=runInNewContext('(()=>{\n'+code+`
  api=ask;openDialog=dialog;render=poll=()=>{};say=m=>errors.push(m)
  pane.ready=deskWinReady=connected=true;pane.fields='';token='test';stat=status
  model=blank();tab=11;deskBridge()
  return {
   state:appUpdates,act:action=>deskAction('app-update:'+action),sync:studioAppUpdateSync,
   panel:studioAppPanel,read:studioAppRequest,body:deskKernel,
   hide:()=>window.infinVisible(false),show:()=>window.infinVisible(true),
   edit:()=>rev++,switch:()=>{tab=0;studioAppUpdateSync()},pid:()=>stat.pid++,busy:()=>busy=true,
   saving:()=>deskSaving=true,failed:()=>deskWriteError=true,hold:t=>deskWriteTail=t,
   refresh:()=>refreshing.add({}),draft:()=>pane.fields='changed',
   stop:()=>stat.running=false,probe:()=>activeProbe={},share:()=>stat.share=true,
   get leaving(){return pane.leaving}
  }
 })()`,context)
 return {api,dialogs,calls,messages,errors,queue,load:async info=>{queue.push(info);await api.read()}}
}
test('only a visible Windows Studio pane reads status, without triggering checks from the renderer',async()=>{
 for(const flags of [{inline:false},{hiddenJob:true}]){
  const t=fixture(flags)
  t.api.sync()
  assert.deepEqual(t.calls,[])
  assert.doesNotMatch(t.api.body(),/class="st-update"/)
 }
 const t=fixture()
 t.api.hide();t.api.sync()
 assert.deepEqual(t.calls,[])
 t.api.show();t.queue.push(current)
 t.api.sync();t.api.sync();await tick()
 t.api.sync();await tick()
 assert.deepEqual(t.calls,[{path:'desktop/app-update'}])
 assert.match(t.api.body(),/class="st-update"/)
 assert.match(t.api.panel(),/已是最新版/)
 assert.match(t.api.panel(),/自动检查更新/)
 t.queue.push({...current,automatic:false})
 await t.api.act('auto')
 assert.deepEqual(t.calls.at(-1),{path:'desktop/app-update',action:'auto',enabled:false})
 assert.match(t.api.panel(),/aria-checked="false"/)
 t.queue.push({...current,phase:'checking'})
 await t.api.act('check')
 assert.equal(t.calls.at(-1).action,'check')
 assert.match(t.api.panel(),/正在检查/)
})
test('install is user-confirmed, bound to one version and PID, and waits for the final saved write and host approval',async()=>{
 const t=fixture({running:true})
 await t.load(offered)
 await t.api.act('download')
 assert.equal(t.calls.length,1)
 assert.match(t.dialogs[0].html,/保留已保存的配置和订阅/)
 assert.match(t.dialogs[0].html,/断开当前连接/)
 t.queue.push(downloading)
 await t.dialogs[0].confirm()
 assert.deepEqual(t.calls.at(-1),{path:'desktop/app-update',action:'download',version:'0.3.7'})
 assert.match(t.api.panel(),/取消下载/)
 let saved,approved
 t.api.hold(new Promise(done=>{saved=done}))
 t.queue.push(ready,()=>new Promise(done=>{approved=done}))
 const final=t.api.read()
 await tick()
 assert.equal(t.calls.length,3)
 saved();await tick()
 assert.deepEqual(t.calls.at(-1),{path:'desktop/app-update',action:'install',expectedPID:1710,version:'0.3.7'})
 assert.equal(t.api.leaving,false)
 assert.deepEqual(t.messages,[])
 approved(installed)
 await final
 assert.equal(t.api.leaving,true)
 assert.deepEqual(t.messages,['allow:quit'])
})
test('a ready package never causes an unattended restart or a restart after cancellation',async()=>{
 const t=fixture()
 await t.load(ready)
 assert.deepEqual(t.messages,[])
 assert.equal(t.calls.length,1)
 await t.api.act('install')
 assert.equal(t.calls.length,1)
 t.queue.push(installed)
 await t.dialogs[0].confirm()
 assert.equal(t.calls.at(-1).expectedPID,0)
 assert.deepEqual(t.messages,['allow:quit'])
 const u=fixture()
 await u.load(offered)
 await u.api.act('download')
 u.queue.push(downloading,offered)
 await u.dialogs[0].confirm()
 await u.api.act('cancel')
 assert.equal(u.calls.at(-1).action,'cancel')
 await u.load(ready)
 assert.equal(u.api.state.restart,null)
 assert.deepEqual(u.messages,[])
})
test('edits, storage failures, concurrent operations, a changed connection or leaving the page invalidate restart permission',async()=>{
 for(const op of ['failed','saving','refresh','edit','draft','busy','switch','pid','stop','probe','share','hide']){
  const t=fixture({running:true})
  await t.load(offered)
  await t.api.act('download')
  t.queue.push(downloading)
  await t.dialogs[0].confirm()
  t.api[op]()
  if(op==='hide')t.api.show()
  await t.load(ready)
  assert.equal(t.calls.some(c=>c.action==='install'),false,op)
  assert.equal(t.api.state.restart,null,op)
  assert.equal(t.api.leaving,false,op)
  assert.deepEqual(t.messages,[],op)
 }
})
test('a late GET cannot overwrite the requested version, and malformed responses cannot trigger exit',async()=>{
 const t=fixture()
 await t.load(offered)
 let release
 t.queue.push(()=>new Promise(done=>{release=done}),downloading)
 const pending=t.api.read()
 await t.api.act('download')
 await t.dialogs[0].confirm()
 release(ready);await pending
 assert.equal(t.api.state.info.phase,'downloading')
 await t.load({...ready,version:'0.3.8'})
 assert.equal(t.calls.some(c=>c.action==='install'),false)
 assert.deepEqual(t.messages,[])
 const u=fixture()
 await u.load(ready)
 await u.api.act('install')
 u.queue.push({...installed,version:'0.3.9'})
 await u.dialogs[0].confirm()
 assert.deepEqual(u.messages,[])
 assert.equal(u.api.leaving,false)
 await u.load({...current,phase:'error',message:'<img src=x onerror="x()">下载失败'})
 assert.doesNotMatch(u.api.panel(),/<img/)
 assert.match(u.api.panel(),/重新检查/)
})

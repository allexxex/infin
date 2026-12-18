'use strict'
// Run the Windows action handler and config compiler without a browser, network, or user data.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const {webcrypto}=require('node:crypto')
const files=['policy','codec','proxy-profile','groups','desktop','strategy-config','studio','studio-network','studio-profiles','studio-groups','workspace']
const src=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
const off={ok:true,available:true,running:false,tun:false,systemProxy:false}
const live={...off,running:true,systemProxy:true,pid:89,port:2080}
const tunnel={...live,pid:90,tun:true,systemProxy:false}
const missing={ok:true,installed:false,ready:false,elevated:false}
const ready={...missing,installed:true,ready:true,version:'1.0.0'}
const servicePath='desktop/tun-service'
function fixture(status=off,service=ready){
 const calls=[],errors=[],queue=[],dialogs=[]
 const ask=async(path,data,method,timeout)=>{
  calls.push({path,data,method,timeout})
  if(path==='status')return status
  if(path===servicePath&&!data)return typeof service==='function'?service():service
  const fn=queue.shift()
  if(!fn)throw Error('unexpected '+path)
  return fn(data)
 }
 const ctx={ask,errors,dialogs,URL,URLSearchParams,TextEncoder,TextDecoder,structuredClone,crypto:webcrypto,
  setTimeout,setInterval,clearInterval,window:{infinNativeWindows:true,infinInline:true},
  location:{hostname:'127.0.0.1',protocol:'http:',hash:'#token='+'a'.repeat(64),search:'?desktop=1'},
  initial:{...status},document:{querySelector:()=>null,querySelectorAll:()=>[]},$:()=>null,i:()=>''}
 const ui=runInNewContext('(()=>{\n'+src+`
  api=ask;render=deskSync=poll=()=>{};say=m=>errors.push(m)
  openDialog=(title,body,submit,label)=>dialogs.push({title,body,submit,label})
  connected=deskWinReady=pane.ready=true;pane.fields='';token='test';stat=initial
  model=blank();model.system=true;model.picked='A'
  model.profiles=[{name:'test',url:'',period:0,enabled:true,nodes:[{tag:'A',type:'socks',server:'127.0.0.1',server_port:9}]}]
  return {model,act:deskAction,live:studioLiveNetwork,status:studioNetworkStatus,buttons:studioNetworkButtons,notice:studioNetworkNotice,
    get pending(){return !!studioJob||busy||pane.pending>0},get tab(){return tab},service:studioTunPanel,edit(){rev++},
    encrypt(){lockKey={};vaultBlob='locked';save=()=>{}},hold(p){deskWriteTail=p}}
 })()`,ctx)
 return {ui,calls,queue,errors,dialogs}
}
async function settled(ui){
 const until=Date.now()+2500
 while(ui.pending&&Date.now()<until)await new Promise(r=>setTimeout(r,10))
 assert.equal(ui.pending,false)
}
test('a remembered checkbox is not a connection, a single click starts and a second stops the exact PID',async()=>{
 const {ui,calls,queue,errors}=fixture()
 assert.equal(ui.live(),'')
 assert.equal(ui.status(),'未连接')
 assert.doesNotMatch(ui.buttons(),/data-act="start"/)
 queue.push(()=>live,()=>off)
 await ui.act('st-system')
 assert.equal(ui.live(),'system')
 const {path,data}=calls[0]
 assert.equal(path,'desktop/apply')
 assert.match(data.operationID,/^[a-f0-9]{32}$/)
 assert.equal(data.startStopped,true)
 assert.equal(data.allowSystemProxy,true)
 assert.equal(data.allowTun,false)
 assert.equal(data.record.runtime.config.inbounds[0].set_system_proxy,true)
 await ui.act('st-system')
 assert.equal(calls[1].path,'stop')
 assert.equal(calls[1].data.expectedPID,live.pid)
 assert.equal(ui.live(),'')
 assert.deepEqual(errors,[])
})
test('switching to TUN stages exclusive flags, failure and retry leave the editor consistent',async()=>{
 const {ui,calls,queue}=fixture(live)
 queue.push(()=>{throw Object.assign(Error('需要管理员权限'),{safe:true})},()=>({...live,tun:true,systemProxy:false,pid:90}))
 await ui.act('st-tun')
 assert.match(ui.notice(),/需要管理员权限/)
 assert.equal(ui.model.system,true)
 assert.equal(ui.model.policy.tun,false)
 assert.equal(ui.live(),'system')
 assert.equal(ui.pending,false)
 assert.equal(calls[0].path,servicePath)
 const {data}=calls[1]
 assert.equal(data.expectedPID,live.pid)
 assert.equal(data.allowTun,true)
 assert.equal(data.allowSystemProxy,false)
 assert.equal(data.record.runtime.config.inbounds.some(i=>i.type==='tun'),true)
 assert.equal(data.record.runtime.config.inbounds.some(i=>i.set_system_proxy),false)
 await ui.act('st-tun')
 assert.equal(ui.model.system,false)
 assert.equal(ui.model.policy.tun,true)
 assert.equal(ui.live(),'tun')
 assert.equal(ui.notice(),'')
})
test('navigation and cancel remain available, repeated clicks never enqueue a second launch',async()=>{
 const {ui,calls,queue}=fixture()
 const pending=Promise.withResolvers(),sent=Promise.withResolvers()
 queue.push(()=>{sent.resolve();return pending.promise},()=>{
  pending.reject(Object.assign(Error('已取消启动'),{safe:true}))
  return {ok:true,cancelled:true}
 })
 const run=ui.act('st-system')
 await Promise.race([sent.promise,run.then(()=>assert.fail('No request sent'))])
 assert.match(ui.notice(),/st-cancel/)
 await ui.act('st-tun')
 await ui.act('goto:2')
 assert.equal(ui.tab,2)
 await ui.act('st-cancel')
 await run
 assert.equal(ui.pending,false)
 assert.equal(ui.live(),'')
 assert.equal(ui.notice(),'')
 assert.deepEqual(calls.map(c=>c.path),['desktop/apply','start/cancel','status'])
 assert.equal(calls[1].data.id,calls[0].data.operationID)
})
test('cancelling a launch queued behind a save cannot start it later',async()=>{
 const {ui,calls}=fixture()
 const saved=Promise.withResolvers()
 ui.hold(saved.promise)
 const run=ui.act('st-system')
 await new Promise(r=>setTimeout(r,50))
 await ui.act('st-cancel')
 await run
 saved.resolve()
 await new Promise(r=>setImmediate(r))
 assert.equal(ui.pending,false)
 assert.deepEqual(calls,[])
})
test('a live routing change retains its actual network access, not stale stored permissions',async()=>{
 const {ui,calls,queue}=fixture({...live,systemProxy:false})
 queue.push(()=>({...live,systemProxy:false,pid:92}))
 await ui.act('mode:1')
 assert.equal(ui.model.mode,1)
 assert.equal(ui.live(),'local')
 assert.equal(calls[0].data.allowSystemProxy,false)
 assert.equal(calls[0].data.allowTun,false)
 assert.equal(calls[0].data.record.runtime.config.route.final,'PROXY')
})
test('password-protected workspaces only submit the runtime config',async()=>{
 const {ui,calls,queue}=fixture()
 ui.encrypt()
 queue.push(()=>live)
 await ui.act('st-system')
 assert.equal(calls[0].path,'start')
 assert.equal(calls[0].data.allowSystemProxy,true)
 assert.equal(calls[0].data.record,undefined)
 assert.equal(calls[0].data.model,undefined)
 assert.equal(ui.live(),'system')
})
test('local-only launch leaves both Windows network integrations off',async()=>{
 const {ui,calls,queue}=fixture()
 ui.model.policy.tun=true
 queue.push(()=>({...live,systemProxy:false}),()=>off)
 await ui.act('st-local')
 assert.equal(ui.live(),'local')
 const {data}=calls[0]
 assert.equal(data.allowSystemProxy,false)
 assert.equal(data.allowTun,false)
 assert.equal(data.record.model.policy.tun,false)
 assert.equal(data.record.model.system,false)
 assert.deepEqual(Array.from(data.record.runtime.config.inbounds,i=>i.type),['mixed'])
 await ui.act('st-local')
 assert.equal(calls[1].path,'stop')
 assert.equal(ui.live(),'')
})
test('first TUN activation explains UAC, and only confirmation installs then launches',async()=>{
 const {ui,calls,queue,dialogs}=fixture(live,missing)
 await ui.act('st-tun')
 assert.equal(dialogs.length,1)
 assert.match(dialogs[0].body,/Windows 服务/)
 assert.match(dialogs[0].body,/UAC/)
 assert.equal(dialogs[0].label,'安装并开启')
 assert.deepEqual(calls.map(c=>[c.path,c.method]),[[servicePath,'GET']])
 assert.equal(ui.live(),'system')
 queue.push(()=>ready,()=>tunnel)
 dialogs[0].submit()
 await settled(ui)
 assert.equal(calls[1].method,'POST')
 assert.equal(calls[1].timeout,150000)
 assert.equal(calls[1].data.action,'install')
 assert.equal(calls[2].path,'desktop/apply')
 assert.equal(calls[2].data.expectedPID,live.pid)
 assert.equal(ui.live(),'tun')
})
test('cancel during service lookup suppresses late installation prompts',async()=>{
 const sent=Promise.withResolvers(),pending=Promise.withResolvers()
 const {ui,calls,dialogs}=fixture(off,()=>{sent.resolve();return pending.promise})
 const run=ui.act('st-tun')
 await Promise.race([sent.promise,run.then(()=>assert.fail('missing lookup'))])
 await ui.act('st-cancel')
 await run
 pending.resolve(missing)
 await new Promise(r=>setImmediate(r))
 assert.equal(dialogs.length,0)
 assert.equal(calls.length,1)
 assert.equal(ui.pending,false)
 assert.equal(ui.live(),'')
})
test('UAC cancellation, invalid status and unready installation never trigger activation',async()=>{
 for(const fn of [
  ()=>{throw Object.assign(Error('已取消授权'),{safe:true})},
  ()=>({ok:true}),()=>({...missing,detail:'服务未就绪'})
 ]){
  const {ui,calls,queue,dialogs}=fixture(live,missing)
  await ui.act('st-tun')
  queue.push(fn)
  dialogs[0].submit()
  await settled(ui)
  assert.equal(calls.filter(c=>c.method==='POST').length,1)
  assert(calls.every(c=>c.path===servicePath))
  assert.equal(ui.live(),'system')
  assert.match(ui.notice(),/取消授权|未能确认|服务未就绪/)
 }
})
test('management in settings never toggles an active system proxy',async()=>{
 const {ui,calls,queue,dialogs}=fixture(live,{...ready,ready:false,detail:'<broken>'})
 await ui.act('goto:7')
 await ui.act('st-tun-refresh')
 assert.match(ui.service(),/需修复/)
 assert.match(ui.service(),/&lt;broken&gt;/)
 for(const [verb,action,reply] of [['修复','install',ready],['卸载','uninstall',missing]]){
  await ui.act('st-tun-'+action)
  const dialog=dialogs.at(-1)
  assert.equal(dialog.label,verb+'服务')
  assert.match(dialog.body,/当前网络模式保持不变/)
  queue.push(()=>reply)
  dialog.submit()
  await settled(ui)
  assert.equal(calls.at(-1).data.action,action)
  assert.equal(ui.live(),'system')
 }
 assert(calls.every(c=>c.path===servicePath))
 assert.match(ui.service(),/未安装/)
})
test('a running TUN cannot be repaired or removed',async()=>{
 const {ui,calls,dialogs}=fixture(tunnel)
 await ui.act('goto:7')
 await ui.act('st-tun-refresh')
 assert.match(ui.service(),/data-act="st-tun-uninstall" disabled/)
 await ui.act('st-tun-uninstall')
 await ui.act('st-tun-install')
 assert.equal(dialogs.length,0)
 assert.equal(calls.length,1)
})
test('changed launch intent invalidates the setup confirmation and any outstanding activation',async()=>{
 const {ui,calls,queue,dialogs}=fixture(off,missing)
 await ui.act('st-tun')
 ui.edit()
 assert.throws(()=>dialogs[0].submit(),/配置或连接已变化/)
 assert.equal(calls.length,1)
 await ui.act('st-tun')
 const sent=Promise.withResolvers(),done=Promise.withResolvers()
 queue.push(()=>{sent.resolve();return done.promise})
 dialogs[1].submit()
 await sent.promise
 await ui.act('goto:2')
 assert.equal(ui.tab,2)
 ui.edit()
 done.resolve(ready)
 await settled(ui)
 assert.equal(ui.live(),'')
 assert(calls.every(c=>c.path===servicePath))
 assert.match(ui.notice(),/配置或连接已变化/)
})
test('ordinary users are guided to compatible settings, never silently downgraded',async()=>{
 for(const strict of [false,true]){
  const {ui,calls,dialogs}=fixture(off,{...missing,supported:strict})
  ui.model.policy.strictRoute=strict
  await ui.act('st-tun')
  assert.equal(calls.length,1)
  assert.equal(dialogs.length,0)
  assert.equal(ui.model.policy.strictRoute,strict)
  assert.match(ui.notice(),strict?/严格路由/:/随附的增强内核/)
  await ui.act(strict?'st-tun-strict':'st-tun-core')
  assert.equal(ui.tab,strict?7:11)
 }
})
test('an already elevated launch can use TUN directly without installing a service',async()=>{
 const {ui,queue,calls,dialogs}=fixture(off,{...missing,supported:false,elevated:true})
 ui.model.policy.strictRoute=true
 queue.push(()=>tunnel)
 await ui.act('st-tun')
 assert.equal(ui.live(),'tun')
 assert.equal(dialogs.length,0)
 assert.equal(calls.length,2)
 assert.equal(calls[1].path,'desktop/apply')
 assert.equal(calls[1].data.record.runtime.config.inbounds.find(i=>i.type==='tun').strict_route,true)
})
test('a service owned by a different account cannot be used, repaired or removed',async()=>{
 const {ui,calls,dialogs}=fixture(off,{...missing,installed:true,foreign:true,detail:'同名服务由其他账户安装。'})
 await ui.act('st-tun')
 assert.match(ui.notice(),/其他账户/)
 await ui.act('goto:7')
 assert.match(ui.service(),/同名服务由其他账户/)
 assert.doesNotMatch(ui.service(),/st-tun-(install|uninstall)/)
 await ui.act('st-tun-install')
 await ui.act('st-tun-uninstall')
 assert.equal(dialogs.length,0)
 assert.equal(calls.length,1)
 assert.equal(calls[0].method,'GET')
})

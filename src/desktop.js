// The native Windows client needs a DPAPI-protected copy even when this
// editor is not running. Password mode never sends a model to that store.
const deskPasswordKey='infin.desktop.windows.password.v1'
let deskWinReady=false,deskWriteTail=Promise.resolve()
const deskReady=()=>!!(deskDB||deskWinReady)
function deskCanClose(){
 return !document.querySelector('dialog [data-busy]')&&!deskSaving&&!deskWriteError&&(deskReady()||JSON.stringify(model)===JSON.stringify(blank()))
}
async function deskLoadWindows(){
 const encrypted=localStorage.getItem(deskPasswordKey)
 const changes={}
 if(encrypted!==null){
  const value=JSON.parse(encrypted)
  if(value?.type!=='infin-v1'||!value.salt||!value.iv||!value.data)throw new Error()
  vaultBlob=encrypted
  // Never delete an existing native profile at startup. A previous
  // interruption may have left both copies; verify the password first.
 }else{
  const {ok,record,appliedPid}=await api('desktop/state')
  if(ok!==true)throw new Error()
  if(record!==null){
   if(!record?.model||![0,1,2].includes(record.mode)||typeof record.system!=='boolean')throw new Error()
   const next=validateProfile(record.model,changes)
   next.mode=record.mode;next.system=record.system
   model=next
   // A running core alone does not tell us whether this saved model is live.
   if(!changes.clashVMess&&inlineWindows&&stat.running&&Number.isInteger(appliedPid)&&appliedPid>0&&appliedPid===stat.pid){
    runKey=String(appliedPid)
   }
  }
 }
 deskWinReady=true
 // Keep the native tray configuration in sync without restarting a live core.
 if(changes.clashVMess)await deskSave()
}
// Keep navigation, refresh jobs and autosave inactive until the saved model
// has been validated. Only an explicit null record means a new workspace.
async function deskOpenInline(){
 while(!pane.leaving){
  try{await deskOpen();return !pane.leaving}
  catch{
   if(backgroundRefresh){deskPost('sync:retry');return false}
   if(pane.leaving)return false
   $('#app').innerHTML='<div class="w-empty" role="alert"><h3>未能加载本机配置</h3><p>配置和订阅暂时无法显示。已暂停自动保存，原存档未被覆盖。</p><button class="work-btn">重新读取</button></div>'
   if(pane.tab<0){pane.tab=tab;deskPost('tab:'+tab)}
   await new Promise(resolve=>{
    const retry=$('#app button')
    retry.onclick=()=>{retry.disabled=true;retry.textContent='正在读取…';resolve()}
   })
  }
 }
 return false
}
async function deskWriteWindows(record){
 const livePID=record&&inlineWindows&&!dirty&&stat.running&&stat.pid===Number(runKey)?stat.pid:0
 const result=await api('desktop/state',{record,...(livePID?{livePID}:{})})
 if(result.ok!==true)throw new Error()
}
function deskQueueWindows(generation,write){
 // Never race a slow POST with a newer edit or with removing the native copy.
 const current=deskWriteTail.then(()=>{if(generation===rev)return write()})
 deskWriteTail=current.catch(()=>{})
 return current
}
function deskWindowsRecord(state=model){
 // The native selector reuses a validated runtime. Smart DNS follows the
 // selected route even when the WebView is closed during a tray switch.
 const record={model:state,mode:state.mode,system:state.system,runtime:null}
 record.routes=[0,1,2].map(mode=>{
  let config
  try{config=currentModel({...state,mode})}catch{return null}
  if(mode===state.mode||(mode===2&&!record.runtime)){
   try{
    const item={config,plans:selectionPlan(state),probe:state.probe}
    if(mode===state.mode)record.runtime=item
    else record.directRuntime=item
   }catch{} // Keep the editable model when a group has an invalid target.
  }
  return state.policy?.smartDNS===true?{...config.route,infin_mode_dns:config.dns}:config.route
 })
 return record
}
async function deskProtectWindows(blob){
 if(!blob){
  await deskWriteWindows(null)
  localStorage.removeItem(deskPasswordKey)
  return
 }
 localStorage.setItem(deskPasswordKey,blob)
 if(!vaultBlob){
  try{await deskWriteWindows(null)}
  catch{
   // Keep the encrypted backup if the server did clear the old copy but
   // the response was interrupted. Do not silently resume automatic writes.
   deskWinReady=false
   issue('已保存密码副本，但未能确认原存档已清除。请重新打开 infin 检查。')
  }
 }
}
function deskDisablePassword(){
 if(!desktop||!deskReady()||!lockKey)issue('请先解锁本机配置。')
 const detail=nativeWindows?'将使用当前 Windows 账户的 DPAPI 保护配置。':'将使用本机应用密钥加密保存。'
 confirmAction('改用本机自动保存',detail+'之后用此系统账户打开 infin 即可读取配置，不再要求输入密码。',async()=>{
  if(!lockKey||!deskReady())issue('请重新打开配置后重试。')
  const generation=++rev
  deskSaving=true;deskStorageStatus()
  try{
   if(nativeWindows){
    await deskQueueWindows(generation,()=>deskWriteWindows(deskWindowsRecord()))
    if(generation!==rev)issue('配置有更改，请重试。')
    try{localStorage.removeItem(deskPasswordKey)}
    catch{await deskWriteWindows(null);throw new Error()}
   }else{
    const key=await crypto.subtle.generateKey({name:'AES-GCM',length:256},false,['encrypt','decrypt'])
    const s=crypto.getRandomValues(new Uint8Array(16))
    const blob=await protect(key,s,model)
    if(generation!==rev)issue('配置有更改，请重试。')
    await deskStore({type:'device',blob,key})
    deskKey=key;deskSalt=s
   }
   vaultBlob='';lockKey=salt=null;deskWriteError=false
   say('已改用本机自动保存');render()
  }catch(e){
   if(e.safe)throw e
   issue('无法切换为本机自动保存。已保留原密码副本。')
  }finally{deskSaving=false;deskStorageStatus()}
 },'确认切换')
}
function deskInitialTab(){
 const n=window.infinInitialTab
 return desktop&&Number.isInteger(n)&&n>=0&&n<=11?n:0
}

// The embedded Windows pane owns the only editable model. The native rail
// gets navigation and running-state messages, never a copy of form values.
const pane={tab:-1,pages:new Map(),running:null,visible:true,pending:0,ready:false,leaving:false}
const deskPost=message=>window.chrome?.webview?.postMessage(message)
// Both the saved preference and the first-run system default are resolved by the renderer.
function deskTitleTheme(){
 if(inlineWindows&&!backgroundRefresh)deskPost(isNight()?'theme:dark':'theme:light')
}
const deskScheduled=p=>p.enabled&&!p.sourceEdited&&p.url&&p.period>=1
function deskReportRunning(){
 if(connected&&pane.running!==stat.running){
  pane.running=stat.running
  deskPost(stat.running?'running:1':'running:0')
 }
}
function deskResetPages(){
 pane.pages.clear();pane.tab=-1
}
function deskRememberPage(){
 if(pane.tab<0)return
 pane.pages.set(pane.tab,{y:window.scrollY,source:$('.w-source')?.scrollTop,
  search:$('.ip-search')?.value,explain:$('.w-smart-explain')?.open})
}
function deskFields(){
 const root=tab===3?$('#strategy'):[6,7].includes(tab)?$('#w-policy'):null
 return root?JSON.stringify(Array.from(root.querySelectorAll('input,textarea,select'),
  field=>field.type==='checkbox'?field.checked:field.value)):''
}
function deskDraft(){
 if(typeof studioProfilesDirty==='function'&&studioProfilesDirty())return true
 return !!$('.ig-editor:not(:empty),.ip-editor:not(:empty),.ip-set-editor:not(:empty)')||
  (pane.ready&&pane.fields!==deskFields())
}
function deskEditing(){
 return busy||!!$('dialog[open]')||deskDraft()||pane.leaving
}
function deskPageReady(){
 const previous=pane.pages.get(tab)
 if(previous?.search&&$('.ip-search')){
  $('.ip-search').value=previous.search
  $('.ip-search').dispatchEvent(new Event('input'))
 }
 if(previous?.explain&&$('.w-smart-explain'))$('.w-smart-explain').open=true
 if(previous?.source&&$('.w-source'))$('.w-source').scrollTop=previous.source
 window.scrollTo(0,previous?.y||0)
 pane.fields=deskFields()
 pane.ready=true
 if(pane.tab!==tab){pane.tab=tab;deskPost('tab:'+tab)}
 deskReportRunning()
}
function deskStay(msg){
 if(msg)say(msg)
 deskPost('stay')
}
// Keep the draft intact until the user explicitly discards it. The dialog
// lives inside this pane; the OS window and the selected rail item stay put.
function deskDiscard(message,label,proceed){
 let discard=false
 const form=openDialog('尚有未保存的更改',note(message),()=>{discard=true},label)
 form.closest('dialog').addEventListener('close',()=>discard?proceed():deskStay(),{once:true})
}
function deskBlocked(navigation=false){
 if($('dialog[open]')){deskStay();return true}
 const viewing=navigation&&typeof studioJob!=='undefined'&&studioJob
 if((busy&&!viewing)||pane.pending||pane.leaving){deskStay('正在处理，请稍后重试。');return true}
 return false
}
function deskNavigate(next,rail=true,groupTag){
 const full=typeof studioEnabled==='function'&&studioEnabled()
 if(full&&next===1)next=3
 if(!Number.isInteger(next)||next<0||next>=names.length||!pane.ready)return deskStay()
 if(deskBlocked(full))return
 const go=()=>{
  // Moving to a fast page can dispose of the pane. Stay embedded whenever
  // background work or mutable state still needs the JS context.
  if(!full&&rail&&!stat.lab&&!stat.gateway&&!stat.httpsDebug&&!stat.mesh&&!activeProbe&&[0,1,4,8].includes(next)&&connected&&deskReady()&&deskCanClose()&&
    !dirty&&!vaultBlob&&!refreshing.size&&!scheduleActive){
   deskPost('native:'+next)
   return
  }
  if(next===tab){
   if(full&&tab===3&&studioProfilesOpen()){studioProfilesLeave();render()}
   deskPost('tab:'+tab);return
  }
  if(full&&tab===3)studioProfilesLeave()
  tab=next
  render()
  if(groupTag)revealPolicyGroup(groupTag)
  poll()
 }
 if(deskDraft()){
  if(next===tab)return deskPost('tab:'+tab)
  return deskDiscard('切换页面会放弃当前草稿。取消可返回继续编辑。','放弃并切换',go)
 }
 go()
}
function deskLeave(reason){
 if(!['quit','update','leave'].includes(reason))return deskStay()
 if(deskBlocked())return
 if(deskSaving||refreshing.size)return deskStay('正在保存或刷新订阅，请稍后重试。')
 const allow=()=>{pane.leaving=true;deskPost('allow:'+reason)}
 if(!deskCanClose()||deskDraft()){
  const what=reason==='quit'?'退出':'继续'
  return deskDiscard(what+'将丢失未保存的内容。请先保存或导出加密备份。','放弃并'+what,allow)
 }
 allow()
}
async function deskAction(code){
 if(pane.leaving)return
 const studio=typeof studioEnabled==='function'&&studioEnabled()
 if(inlineWindows&&studio&&typeof studioAppUpdateAction==='function'){
  if(appUpdates.command==='install')return
  if(code.startsWith('app-update:')){
   try{await studioAppUpdateAction(code.slice(11))}catch(e){say(problem(e))}
   return
  }
 }
 if(studio&&studioIsNetworkAction(code)){
  try{await studioNetworkAction(code)}catch(e){say(problem(e))}
  return
 }
 if(studio&&studioJob&&!code.startsWith('goto:')&&code!=='theme'){
  say('网络正在切换，稍后可继续编辑。');return
 }
 if(inlineWindows&&tab===11&&!deskBlocked()){
  if(code==='preview-restore'&&stat.versions?.previous&&!recoveryPending&&!previousStaged){
   recoveryPending=true;render();deskPost('preview-restore');return
  }
  if(['core-install','core-bundled','core-rollback'].includes(code)){deskPost(code);return}
 }
 if(code.startsWith('goto:'))return deskNavigate(Number(code.slice(5)),false)
 if(code.startsWith('path-group:'))return deskNavigate(3,false,overviewPolicies()[Number(code.split(':')[1])]?.tag)
 if(code==='retry-save'){
  if(!deskSaving&&deskWriteError&&deskReady())await deskSave()
  return
 }
 if(deskDraft()&&['start','stop','system','unlock','import'].includes(code)){
  say('请先保存或取消当前编辑。')
  return
 }
 // The probe scheduler keeps the pane alive. A slow second HEAD must not
 // hold the navigation lock while the user checks another group's results.
 if(/^(?:sg-ping:\d+|sg-batch|test:\d+)$/.test(code))return dispatch(code).catch(e=>say(problem(e)))
 pane.pending++
 try{await dispatch(code)}catch(e){say(problem(e))}
 finally{pane.pending--}
}
// Linux and macOS call these fixed actions in the top-level editor.
// A tray start never takes over the system proxy or routes.
function deskPlatformBridge(){
 const ready=()=>pane.ready&&window===window.top&&!location.hash&&!pane.leaving
 const canChange=()=>ready()&&window.infinCanClose()&&!scheduleActive&&!activeProbe
 window.infinDesktop=Object.freeze({
  state:()=>!ready()||!connected||readIssues.status||studioJob?'':stat.running?'running':studioLocked()?'locked':stat.available?'stopped':'missing',
  canChange,
  go(page){
   if(!canChange()||!Number.isInteger(page)||![...studioNav,...studioSections,9].includes(page))return false
   deskNavigate(page,false)
   return tab===page
  },
  importLink(link){
   if(!canChange()||typeof link!=='string'||!link.startsWith('infin://'))return false
   try{studioWebOpen(link)}catch(e){say(problem(e))}
   return true
  },
  start(){
   if(!canChange()||!connected||readIssues.status)return false
   if(!stat.running)deskAction('st-local')
   return true
  }
 })
}
function deskBridge(){
 if(typeof studioWebBridge==='function'&&studioEnabled())studioWebBridge()
 window.infinSwitch=deskNavigate
 window.infinProfiles=()=>{
  if(!pane.ready||deskBlocked()||deskDraft()||vaultBlob&&!lockKey)return
  if(tab!==3)deskNavigate(3,false)
  if(tab===3&&!studioProfilesOpen())deskAction('sp-list')
 }
 window.infinRevealGroup=tag=>{
  if(inlineWindows)revealPolicyGroup(tag)
 }
 window.infinLeave=deskLeave
 window.infinRecovered=outcome=>{
  recoveryPending=false;previousStaged=outcome===1
  if(tab===11)render()
  if(outcome<0)say('回退失败。请确认上一版文件、试用工具及 PowerShell 7 完整。快捷方式未变更。')
 }
 window.infinVisible=visible=>{
  pane.visible=visible===true
  if(!pane.visible&&typeof appUpdates!=='undefined')appUpdates.restart=null
  if(pane.ready&&pane.visible)poll()
 }
 window.infinTray=action=>{
  if(!pane.ready)return
  if(action==='st-cancel'&&studioEnabled())return deskAction(action)
  if(!['start','stop','st-system','st-tun'].includes(action)||deskBlocked())return
  deskAction(action)
 }
 window.addEventListener('keydown',e=>{
  if(!e.ctrlKey||e.altKey||e.shiftKey||e.isComposing)return
  const key=e.key.toLowerCase()
  if(!['q','o','1','2','3','4','5'].includes(key))return
  e.preventDefault()
  if(e.repeat)return
  if(key==='q')deskPost('quit')
  else deskNavigate(key==='o'?2:typeof studioEnabled==='function'&&studioEnabled()?[0,3,2,4,5][Number(key)-1]:Number(key)-1)
 })
}
// Private app profile. Password mode atomically replaces both ciphertext and
// the device key. An unreadable profile is never replaced by a blank one.
let deskDB,deskKey,deskSalt,deskSaving=false,deskWriteError=false,deskCompact=false
function deskStore(record){
 return new Promise((resolve,reject)=>{
  const tx=deskDB.transaction('profile','readwrite')
  const target=tx.objectStore('profile')
  if(record)target.put(record,'current')
  else target.delete('current')
  tx.oncomplete=resolve
  tx.onabort=tx.onerror=()=>reject(new Error())
 })
}
async function deskOpen(){
 if(!crypto.subtle)throw new Error()
 if(nativeWindows)return deskLoadWindows()
 const db=await new Promise((resolve,reject)=>{
  const r=indexedDB.open('infin-desktop',1)
  r.onupgradeneeded=()=>r.result.createObjectStore('profile')
  r.onerror=r.onblocked=()=>reject(new Error())
  r.onsuccess=()=>resolve(r.result)
 })
 db.onversionchange=()=>{db.close();deskDB=null;deskStorageStatus()}
 try{
  const record=await new Promise((resolve,reject)=>{
   const r=db.transaction('profile').objectStore('profile').get('current')
   r.onsuccess=()=>resolve(r.result)
   r.onerror=()=>reject(new Error())
  })
  if(record===undefined){
   deskKey=await crypto.subtle.generateKey({name:'AES-GCM',length:256},false,['encrypt','decrypt'])
   deskSalt=crypto.getRandomValues(new Uint8Array(16))
  }else if(record?.type==='password'&&typeof record.blob==='string'&&record.blob){
   vaultBlob=record.blob
  }else{
   if(record?.type!=='device'||!record.key||record.key.extractable!==false)throw new Error()
   const opened=await unlock(record.blob,null,record.key)
   model=opened.next;deskKey=opened.key;deskSalt=opened.s
  }
  deskDB=db
 }catch(e){db.close();throw e}
}
function deskStorageText(){
 if(!deskReady())return '仅本次使用'
 if(deskWriteError)return '未能保存'
 if(deskSaving)return '正在保存'
 if(vaultBlob&&!lockKey)return '配置已锁定'
 return lockKey?'密码保护':'本机自动保存'
}
function deskStorageStatus(){
 const b=$('#desk-save')
 if(b){
  b.classList.toggle('desk-error',!deskReady()||deskWriteError)
  b.innerHTML=i(lockKey||vaultBlob?'lock-keyhole':'hard-drive',15)+'<span>'+deskStorageText()+'</span>'
 }
 const alert=$('#desk-retry')
 if(alert){
  alert.hidden=!deskWriteError||!deskReady()||!!(vaultBlob&&!lockKey)
  alert.querySelector('button').disabled=deskSaving
 }
}
async function deskSave(){
 if(!deskReady()||(!lockKey&&(nativeWindows?vaultBlob:!deskKey)))return
 const generation=++rev
 deskSaving=true;deskStorageStatus()
 try{
  if(nativeWindows&&!lockKey){
   await deskQueueWindows(generation,()=>deskWriteWindows(deskWindowsRecord()))
   if(generation===rev)deskWriteError=false
   return
  }
  const secret=lockKey||deskKey
  const blob=await protect(secret,lockKey?salt:deskSalt,model)
  if(generation!==rev)return
  if(nativeWindows)await deskQueueWindows(generation,()=>deskProtectWindows(blob))
  else await deskStore(lockKey?{type:'password',blob}:{type:'device',key:secret,blob})
  if(generation!==rev)return
  if(lockKey)vaultBlob=blob
  deskWriteError=false
 }catch{
  if(generation!==rev)return
  deskWriteError=true;say('本机自动保存失败，请导出加密备份。')
 }finally{
  if(generation===rev){deskSaving=false;deskStorageStatus()}
 }
}
async function deskVault(blob){
 if(!deskReady())issue('无法读取原配置，已停用本机写入。请先导出备份。')
 const generation=++rev
 deskSaving=true;deskStorageStatus()
 try{
  if(nativeWindows)await deskQueueWindows(generation,()=>deskProtectWindows(blob))
  else await deskStore(blob?{type:'password',blob}:null)
  deskKey=deskSalt=null;deskWriteError=false
  if(!blob){deskDB?.close();deskDB=null;deskWinReady=false}
 }catch(e){deskWriteError=true;if(e.safe)throw e;issue('无法更新本地配置，请先导出加密备份。')}
 finally{deskSaving=false;deskStorageStatus()}
}
function deskBackup(){
 const locked=vaultBlob&&!lockKey
 const detail=!deskReady()?'本次仅在内存中编辑，请在退出前导出加密备份。':locked?'已设置密码。先解锁才能查看或更新配置。':lockKey?'更改将自动加密保存。每次启动客户端时输入密码解锁。':'更改自动保存在此设备的应用数据中。使用当前系统账户打开客户端即可读取。如需每次启动时验证密码，请设置密码保护。'
 const actions=locked?mini('unlock','解锁配置','lock-keyhole','primary'):
  (lockKey?mini('lock','锁定配置','lock-keyhole'):'')+(deskReady()?mini('enable',lockKey?'更换密码':'设置密码保护','shield-check','primary'):'')
 const restoreMode=lockKey&&deskReady()?mini('auto-local','改用本机自动保存','hard-drive'):''
 const erase=deskReady()?mini('forget','清除本机保存','','danger'):''
 const protection=locked||lockKey?(inlineWindows?'解锁后即可启动内核并恢复定时刷新。':'密码保护期间，请在此编辑器中解锁并启动。改用本机自动保存后即可直接从主窗口启动。'):'本机自动保存由 Windows 账户的 DPAPI 保护。'
 return `<div class="w-stack">${snippet('本机存储',note(detail)+(nativeWindows?note(protection):'')+'<div class="w-actions">'+actions+restoreMode+erase+'</div>')}${snippet('加密备份与迁移',note('桌面应用与旧版浏览器的配置分开保存。要迁移，请先从旧版的「安全与备份」导出加密备份，再在此恢复。')+(locked?'':'<div class="w-actions">'+mini('backup','导出备份','download')+mini('restore','恢复备份','upload')+'</div>'))}</div>`
}
let recoveryPending=false,previousStaged=false
function releasePanels(){
 const info=stat.versions||{}
 const protectedState=vaultBlob&&!lockKey
 const feed=model.profiles.filter(p=>p.url)
 const rules=(model.policy?.ruleSets||[]).filter(p=>p.url)
 function line(items,label){
  const valid=items.filter(p=>p.at>0)
  const bad=items.filter(p=>p.failedAt>0).length
  return label+' '+items.length+' 个'+(valid.length?' · 最近成功 '+when(Math.max(...valid.map(p=>p.at))):items.length?' · 尚无成功记录':'')+(bad?' · '+bad+' 个刷新失败，保留旧内容':'')
 }
 const tools=inlineWindows&&info.previous&&!previousStaged?mini('preview-restore',recoveryPending?'正在校验…':'下次启用 '+info.previous,'rotate-ccw'):''
 const app=inlineWindows&&!tools&&!previousStaged?'':snippet(inlineWindows?'本地版本回退':'应用'+(info.app?' · infin '+info.app:''),note(info.verifiedAt?'本地试用版 · 最近校验 '+when(info.verifiedAt):'应用由独立安装包更新。更新内核和刷新订阅都不会替换应用。')+
  (previousStaged?note('快捷方式已恢复到 '+info.previous+'，退出后从桌面打开即可。'):tools?note('恢复只更改桌面快捷方式，不改动当前连接或本机配置。旧版可能不认识新增配置，建议先导出备份。'):''),
  tools+mini('goto:10','备份','shield-check'))
 const sources=snippet('订阅与规则',protectedState?note('解锁后可查看更新时间和还原点。'):
  note(line(feed,'节点来源'))+note(line(rules,'远程规则'))+((model.modules||[]).some(m=>m.url)?note(line(model.modules.filter(m=>m.url),'规则模块')):'')+note('各来源独立刷新。单个来源失败时沿用上次成功的内容。'),
  protectedState?'':mini('resources','来源详情','layers')+mini('versions','配置回退','history'))
 return app+sources
}
function featureNotice(){
 if(!stat.available)return ''
 return note(stat.enhanced?'增强内核支持连接时间线、规则热更新、按网络选择 DNS 和配对接入。':
  '标准内核不提供增强时间线、规则热更新与配对接入。涉及增强功能的配置需要先校验。')
}
function deskLinux(){
 // The marker is set from an isolated WebKit world. There is no callable
 // native bridge in the page's own JavaScript context.
 return desktop&&!inlineWindows&&window===window.top&&document.documentElement?.dataset.infinLinux==='1'
}
function deskKernel(){
 const v=stat.versions||{}
 const title=connected?(stat.available?'sing-box '+stat.version+' · '+(stat.enhanced?'infin 增强版':stat.managed?'受管标准版':'本地标准版'):'尚未安装 sing-box'):'服务连接已中断'
 const menu=deskLinux()||(desktop&&!inlineWindows&&window===window.top&&document.documentElement?.dataset.infinMac==='1')
 const action=inlineWindows||menu?(!stat.enhanced?mini('core-bundled','使用随附内核','package','primary'):'')+
   mini('core-install','安装或更新标准内核','download')+
   (v.managedPrevious?mini('core-rollback','回退到 '+v.managedPrevious,'rotate-ccw'):''):''
 const detail=menu?'切换会停止当前连接，须在本机确认。标准内核从 GitHub 下载并校验，随附内核仅本次生效。':inlineWindows?'切换会停止当前连接。标准内核从 GitHub 下载，校验发布摘要和可执行版本。启动时检查可在托盘设置。':
  '打开托盘或菜单栏，选择「安装或更新受管内核」。客户端会核对官方 sing-box 1.14.x 稳定版的摘要。切换将中断当前连接。'
 const updates=inlineWindows&&typeof studioEnabled==='function'&&studioEnabled()?'<section class="st-update" aria-label="infin 应用更新"></section>':''
 return '<div class="w-stack">'+updates+snippet('当前内核','<p>'+esc(title)+'</p>'+
  (v.coreReadyAt?note('启动校验 '+when(v.coreReadyAt)):'')+featureNotice()+
  (stat.updateInfo?note(stat.updateInfo):'')+(latestStatus?note(latestStatus):''),mini('check-version',queryingRelease?'检查中…':'检查官方内核','refresh-cw'))+
  snippet('内核切换',note(detail)+(v.managedVersion?note('最近切换到受管版本 '+v.managedVersion+' · '+when(v.managedAt)):'')+
  (action?'<div class="w-actions">'+action+'</div>':''))+releasePanels()+'</div>'
}
function deskNav(){
 const tabs=[0,1,2,3,4,5,6,7,8,9,10]
 const entries=tabs.map(j=>`<button class="w-nav ${tab===j?'current':''}" aria-label="${names[j]}" title="${names[j]}" ${tab===j?'aria-current="page"':''} data-act="goto:${j}">${i(symbols[j],17)}<span>${names[j]}</span></button>`)
 return `<nav class="w-side"><button class="w-brand" aria-label="infin" data-act="goto:0">${brandMark('work')}<span>infin</span></button><div class="desk-entries">${entries.slice(0,5).join('')}<hr>${entries.slice(5,8).join('')}<hr>${entries.slice(8).join('')}</div><button class="w-nav desk-engine ${tab===11?'current':''}" data-act="goto:11" title="内核管理" aria-label="内核管理">${i('cpu',18)}<span>内核管理<small id="desk-version">${deskVersion()}</small></span>${i('chevron-right',14)}</button></nav>`
}
function deskVersion(){
 return connected?(stat.version?(deskLinux()?'v':'sing-box ')+esc(stat.version):'未安装'):'未连接'
}
function deskStatus(){
 const state=!connected?'服务已断开':!stat.available?'缺少内核':stat.running?'运行中':'已停止'
 return `<span class="w-led ${stat.running?'running':''}"></span>${state}${stat.mesh?' · 跨网接入':stat.gateway?' · 接入中':''}${stat.httpsDebug?' · HTTPS 调试':stat.lab?' · 调试中':''}`
}
function deskPower(){
 if(vaultBlob&&!lockKey)return (stat.running?mini('stop','停止','power','danger'):'')+mini('unlock','解锁','lock-keyhole','primary')
 if(!connected)return mini('reconnect','重新连接','refresh-cw')
 if(!stat.available)return mini('goto:11','安装内核','cpu','primary')
 if(inlineWindows&&!stat.running&&model.mode!==2&&!model.profiles.some(p=>p.enabled&&p.nodes.length)){
  if(tab===1||tab===2)return ''
  return model.profiles.length?mini('goto:2','管理订阅','layers','primary'):mini('import','添加订阅','plus','primary')
 }
 return stat.running?mini('stop','停止','power','danger')+(dirty?mini('start','应用更改','refresh-cw','primary'):mini('start','重启','refresh-cw')):
  mini('start','启动','power','primary')
}
function deskHead(){
 const menu=inlineWindows?'':`<button class="w-menu ico" data-act="menu" aria-label="菜单">${i('menu')}</button><button type="button" class="ico desk-fold" data-act="fold" aria-label="切换侧栏" title="切换侧栏">${i('panel-left',18)}</button>`
 return `<header class="w-head">${menu}<h1>${names[tab]}</h1><span id="desk-state">${deskStatus()}</span><div class="w-grow"></div><button id="desk-save" type="button" data-act="goto:10" title="安全与备份">${i(lockKey||vaultBlob?'lock-keyhole':'hard-drive',15)}<span>${deskStorageText()}</span></button><button class="ico w-theme" data-act="theme" title="切换深浅主题" aria-label="切换深浅主题">${i(isNight()?'sun':'moon',17)}</button><div class="w-actions" id="desk-power">${deskPower()}</div></header>`
}
function deskSync(){
 const update=(id,value)=>{const box=$(id);if(box&&box.dataset.value!==value){box.innerHTML=value;box.dataset.value=value}}
 update('#desk-version',deskVersion())
 update('#desk-state',deskStatus())
 update('#desk-power',deskPower())
 if(inlineWindows)deskReportRunning()
 if(typeof studioEnabled==='function'&&studioEnabled())studioSync()
}
function deskLink(act,title,icon,value){
 return `<button class="desk-row" data-act="${act}">${i(icon,17)}<span>${title}</span><strong title="${esc(value)}">${esc(value)}</strong>${i('chevron-right',14)}</button>`
}
function deskSwitch(act,title,icon,enabled){
 return `<button class="desk-row" data-act="${act}" role="switch" aria-checked="${enabled}" aria-label="${title}">${i(icon,17)}<span>${title}</span><span class="toggle${enabled?' on':''}"></span></button>`
}
function deskOverview(){
 const all=list(),has=all.length>0
 const modes=`<div class="desk-modes">${['规则','全局','直连'].map((v,k)=>`<button data-act="mode:${k}" aria-pressed="${model.mode===k}">${v}</button>`).join('')}</div>`
 const settings=deskSwitch('system','系统代理','globe',model.system)+deskSwitch('tun','TUN 模式','network',model.policy.tun)+
  deskLink('goto:7','混合端口','ethernet-port',String(model.policy.port))+deskLink('goto:6','DNS','server',model.policy.smartDNS?'智能分流':model.policy.dnsType==='local'?'系统解析':model.policy.dnsType.toUpperCase())
 const routes=modes+policyRows()+deskLink('goto:5','分流规则','route',model.policy.rules.filter(x=>x.enabled).length+' 条')
 const activity=`<div class="desk-chunk"><div class="desk-heading"><h2>实时流量</h2><button data-act="goto:4">连接详情 ${i('chevron-right',15)}</button></div><div id="w-live">${deskTraffic()}</div></div>`
 const first=`<div class="desk-first"><div class="desk-tile">${i('layers',23)}</div><div><b>${model.profiles.length?'订阅分组尚未启用':'添加你的第一个订阅'}</b><small>${model.profiles.length?'在订阅管理中编辑并启用分组':'支持订阅地址、节点链接和配置文件'}</small></div><div class="w-actions">${model.profiles.length?mini('goto:2','订阅管理','layers','primary'):mini('import','导入订阅','plus','primary')}${mini('add','手动添加')}</div></div><div class="desk-migrate"><span>从旧版迁移</span><button data-act="restore">${i('upload',15)}恢复加密备份</button></div>`
 const profile=`<section class="desk-chunk"><div class="desk-heading"><h2>订阅与节点</h2>${has?mini('import','导入','plus'):''}</div>${has?`<div class="desk-counts">${[[2,'订阅分组',model.profiles.length],[1,'启用节点',all.length],[1,'已测延迟',[...delays.values()].filter(Number.isFinite).length]].map(([to,label,n])=>`<button data-act="goto:${to}"><small>${label}</small><b>${n}</b></button>`).join('')}</div>`+deskLink('goto:1','节点测速','signal','延迟与带宽'):first}</section>`
 return `<div class="desk-board"><div class="w-stack">${activity}${profile}</div><div class="w-stack"><section class="desk-chunk"><div class="desk-heading"><h2>代理模式</h2></div>${routes}</section><section class="desk-chunk"><div class="desk-heading"><h2>网络设置</h2><small>${stat.running?(dirty?'应用更改后生效':''):'启动后生效'}</small></div>${settings}</section></div></div>`
}
function deskTraffic(){
 const live=stat.running&&lastTraffic
 const val=series=>live&&series.length?fmt(series.at(-1)).replace(' ',' <em>')+'/s</em>':'—'
 const scale=Math.max(...historyDown,...historyUp,1024)
 const points=series=>series.map((n,k)=>`${(60-series.length+k)*10},${118-114*n/scale}`).join(' ')
 const plot=(series,color)=>series.length>1?`<polyline points="${points(series)}" stroke="${color}" fill="none" stroke-width="1.9" stroke-linejoin="round" vector-effect="non-scaling-stroke"/>`:''
 const grid=Array.from({length:5},(_,j)=>`M0 ${j*29+2}H590`).join(' ')+Array.from({length:7},(_,j)=>`M${j*98.33} 2V118`).join(' ')
 const series=`<svg width="100%" height="100%" viewBox="0 0 590 120" preserveAspectRatio="none" aria-hidden="true"><path d="${grid}" stroke="var(--line)" stroke-dasharray="4 4" vector-effect="non-scaling-stroke"/>${plot(historyUp,'var(--teal)')}${plot(historyDown,'var(--blue)')}</svg>`
 const metric=(n,icon,value)=>`<div><small>${i(icon,15)}${n}</small><b>${value}</b></div>`
 return `<div class="desk-metrics">${metric('下载','arrow-down',val(historyDown))}${metric('上传','arrow-up',val(historyUp))}${metric('连接','cable',live?liveRows().length:'—')}</div><div class="desk-plot">${series}${live?'':`<span>${stat.running?'正在获取流量数据':'启动后显示实时流量'}</span>`}</div><div class="desk-totals"><span>累计下载 <b>${live?fmt(traffic.downloadTotal):'—'}</b></span><span>累计上传 <b>${live?fmt(traffic.uploadTotal):'—'}</b></span></div>`
}
function deskShell(){
 if(deskLinux()){
  // Fields are populated synchronously by render() after replacing the shell.
  let fields
  queueMicrotask(()=>{fields=deskFields()})
  window.infinLinuxCanChange=()=>fields===deskFields()&&!deskEditing()&&!pane.pending&&
   !refreshing.size&&!scheduleActive&&!activeProbe&&deskCanClose()
 }
 const locked=vaultBlob&&!lockKey
 const lockedView=`<div class="w-empty">${i('lock-keyhole',36)}<h3>配置已锁定</h3><p>请输入密码以读取本机保存的配置。</p><div class="w-actions">${mini('unlock','解锁配置','lock-keyhole','primary')}${mini('goto:10','管理备份')}</div></div>`
 const warn=stat.running&&dirty?'<div class="w-dirty">配置有更改，点击「应用更改」后生效。</div>':''
 const nav=inlineWindows?'':deskNav()+'<button class="w-mask" aria-label="关闭菜单" data-act="menu"></button>'
 const retry=inlineWindows?'<div id="desk-retry" role="alert" hidden>本机保存失败，请重试或导出加密备份。'+mini('retry-save','重试保存','refresh-cw')+'</div>':''
 return nav+`<main class="w-main">${deskHead()}${retry}<article>${locked&&tab!==10&&tab!==11?lockedView:warn+body()}</article></main>`
}

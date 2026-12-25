// The saved workspace remembers the last launch. Only the host can say
// which network options the running sing-box instance actually took over.
let studioJob=null,studioNetworkError=''
const studioNetNames={system:'系统代理',tun:'TUN 模式',local:'本机端口'}
const studioStages={queued:'正在准备配置',checking:'正在校验配置',authorizingMacTun:'请在 macOS 授权框中确认创建临时 TUN 网卡',starting:'正在启动内核',restoring:'正在恢复原来的连接',saving:'正在保存配置',cancelling:'正在取消'}
// Service installation is independent of both the saved workspace and the
// running tunnel. Never infer either network state from installation alone.
let studioTunInfo=null,studioTunQuery=null,studioTunError='',studioTunGuide=''
function studioTunStatus(value){
 if(value?.ok!==true||['installed','ready','elevated'].some(k=>typeof value[k]!=='boolean')||
    ['supported','foreign'].some(k=>value[k]!==undefined&&typeof value[k]!=='boolean')||value.ready&&!value.installed)
  issue('未能确认 TUN 服务状态，请刷新后重试。')
 return value
}
function studioTunRequirement(info){
 if(info.supported===false)return 'core'
 if(model.policy.strictRoute)return 'strict'
 return ''
}
const studioTunHints={
 foreign:'本机已有同名服务，但服务归属与当前账户不匹配。请核对 Windows 账户与安装路径。',
 core:'当前内核不支持 TUN 服务。请在内核管理中切换到随附的增强内核。',
 strict:'严格路由需要以管理员身份运行 infin。使用 TUN 服务时，请在网络设置中关闭严格路由并保存。'
}
function studioTunGuideButton(guide){
 return mini(guide==='core'?'st-tun-core':'st-tun-strict',guide==='core'?'内核管理':'查看严格路由')
}
function studioTunPanel(){
 const info=studioTunInfo,working=studioJob?.serviceAction
 const guide=info&&studioTunRequirement(info)
 const label=working?studioJob.label:studioTunQuery?'正在检查':!info?'状态未知':
  info.foreign?'归属不匹配':!info.installed?'未安装':info.ready?'已就绪':'需修复'
 const version=info?.installed&&info.version?' · '+String(info.version).slice(0,48):''
 const active=studioLiveNetwork()==='tun'
 const locked=!connected||readIssues.status||active||!!studioTunQuery||!!studioJob
 const help=working?'请在 Windows 的用户账户控制窗口中确认。':studioTunError||
  (info?.foreign?(info.detail||studioTunHints.foreign):
   active?'请先在概览或托盘关闭 TUN，再更改服务。':
   !info?'正在读取本机 Windows 服务状态。':
   guide?studioTunHints[guide]:
   info.ready?'使用普通权限即可从概览或托盘开启 TUN 模式。':
   info.installed?(info.detail||'修复服务后即可使用普通权限开启 TUN 模式。'):
   info.elevated?'当前以管理员身份运行。安装服务后，普通权限也能开启 TUN 模式。':
   '首次安装需要管理员确认。以后可以用普通权限开启 TUN 模式。')
 const button=(action,label,style='')=>'<button type="button" class="work-btn '+style+'" data-act="st-tun-'+action+'"'+(locked?' disabled':'')+'>'+label+'</button>'
 const tools=info&&!info.foreign?(guide&&!working&&!active?studioTunGuideButton(guide):button('install',info.installed?'修复服务':'安装服务',info.ready?'':'primary'))+
  (info.installed?button('uninstall','卸载'):''):''
 return '<div><header><h2>TUN 服务</h2><span role="status" class="'+(info?.ready&&!info.foreign&&!working&&!studioTunQuery?'st-tun-ready':'')+'">'+esc(label+version)+'</span></header><p>'+esc(help)+'</p></div>'+
  '<div class="st-tun-actions">'+tools+'<button type="button" class="st-tun-refresh" title="刷新服务状态" aria-label="刷新服务状态" data-act="st-tun-refresh"'+(studioTunQuery||studioJob?' disabled':'')+'>'+i('refresh-cw',15)+'</button></div>'
}
function studioSyncTunPanel(){
 if(inlineWindows&&tab===7&&!studioLocked())studioUpdate('.st-tun-service',studioTunPanel())
}
function studioReadTunService(){
 if(studioTunQuery)return studioTunQuery
 studioTunError=''
 studioTunQuery=api('desktop/tun-service',undefined,'GET',5000).then(value=>{
  studioTunInfo=studioTunStatus(value)
  return studioTunInfo
 }).catch(e=>{
  studioTunInfo=null;studioTunError=problem(e);throw e
 }).finally(()=>{studioTunQuery=null;studioSyncTunPanel()})
 studioSyncTunPanel()
 return studioTunQuery
}
function studioRefreshTunService(){
 // The settings panel renders read errors inline; an explicit TUN launch
 // uses the same read but must fail if the state could not be determined.
 return studioReadTunService().catch(()=>{})
}
function studioConfirmTunService(action,mode=null){
 if(studioLocked()||$('dialog[open]')||!studioTunInfo||studioTunQuery)return
 if(studioTunInfo.foreign)issue(studioTunInfo.detail||studioTunHints.foreign)
 if(studioLiveNetwork()==='tun')issue('请先关闭 TUN 模式。')
 const remove=action==='uninstall',start=mode!==null,verb=remove?'卸载':studioTunInfo.installed?'修复':'安装'
 const guide=studioTunRequirement(studioTunInfo)
 if(!remove&&guide)issue(studioTunHints[guide])
 const original=model,generation=rev,pid=stat.running?stat.pid:0
 const body=remove?'将从这台电脑移除 infin 的 TUN 服务。以后使用普通权限开启 TUN 模式时需要重新安装。':
  '将在本机'+verb+' infin 的 Windows 服务，用于配置虚拟网卡和系统路由。以后无需以管理员身份运行 infin。'
 const after=start?verb+'成功后会立即开启 TUN 模式。'+(pid?'切换将中断当前连接。':''):'当前网络模式保持不变。'
 openDialog(verb+' TUN 服务','<p>'+esc(body)+'</p>'+note('Windows 可能弹出用户账户控制（UAC），请确认管理员授权。')+note(after),()=>{
  if(studioJob||busy||pane.leaving||!connected||readIssues.status||studioLiveNetwork()==='tun')issue('运行状态已变化，请关闭弹窗后重试。')
  if(start&&(model!==original||rev!==generation||(stat.running?stat.pid:0)!==pid))issue('配置或连接已变化，请重新开启 TUN。')
  // Close the dialog immediately. The ordinary progress indicator stays
  // accessible during UAC without holding navigation behind a modal.
  void studioRunNetwork(start?'tun':null,start?mode:model.mode,action).catch(e=>say(problem(e)))
 },start?verb+'并开启':verb+'服务')
}
async function studioChangeTunService(job){
 const action=job.serviceAction
 try{
  const result=studioTunStatus(await api('desktop/tun-service',{action},'POST',150000))
  studioTunInfo=result;studioTunError=''
  if(result.foreign)issue(result.detail||studioTunHints.foreign)
  if(action==='uninstall'?result.installed:!result.ready)issue(result.detail||'服务状态未更新，请刷新后重试。')
  if(!job.target)say(action==='uninstall'?'已卸载 TUN 服务':'TUN 服务已就绪')
 }catch(e){
  void studioRefreshTunService()
  throw e
 }
}
function studioCanCancel(job){
 return !!job.target&&!job.serviceAction&&!job.cancelling&&!['saving','restoring','cancelling'].includes(job.stage)
}
function studioLiveNetwork(){
 if(!stat.running)return ''
 return stat.tun?'tun':stat.systemProxy?'system':'local'
}
function studioNetworkStatus(){
 if(studioJob)return studioJob.label
 if(!connected)return '服务未连接'
 if(!stat.available)return '缺少内核'
 const live=studioLiveNetwork()
 if(!live)return '未连接'
 if(live==='local')return '仅本机端口 · '+(stat.port||model.policy.port)
 return studioNetNames[live]+'已开启'
}
function studioNetworkButtons(){
 if(tab!==0||studioLocked())return ''
 if(!connected)return mini('reconnect','重新连接','refresh-cw','primary')
 if(!stat.available)return mini('goto:11','内核管理','cpu','primary')
 if(!stat.running&&model.mode!==2&&!model.profiles.some(p=>p.enabled&&p.nodes.length))
  return model.profiles.length?mini('goto:2','管理订阅','layers','primary'):mini('import','导入订阅','plus','primary')
 return ['system','tun'].map(key=>'<button type="button" class="st-switch" data-act="st-'+key+'" role="switch" aria-checked="false">'+studioNetNames[key]+'<b aria-hidden="true"></b></button>').join('')
}
function studioNetworkNotice(){
 const job=studioJob
 if(job){
  const stage=job.stage==='restoring'?job.stage:job.cancelling?'cancelling':job.stage
  const detail=studioStages[stage]||job.label
  const cancel=studioCanCancel(job)
  return '<div class="st-change st-network-progress" role="status"><span>'+esc(detail)+'<time></time></span>'+(cancel?mini('st-cancel','取消','x'):'')+'</div>'
 }
 if(studioNetworkError)return '<div class="st-change st-network-error" role="alert"><span>'+esc(studioNetworkError)+'</span><div class="w-actions">'+(studioTunGuide?studioTunGuideButton(studioTunGuide):'')+mini('st-dismiss','关闭','x')+'</div></div>'
 const local=tab===0&&studioLiveNetwork()==='local'&&!studioLocked()
 if(stat.running&&dirty&&!studioLocked())return '<div class="st-change"><span>更改已保存，应用后生效</span><div class="w-actions">'+(local?mini('stop','关闭本机端口','power'):'')+mini('start','应用更改','refresh-cw')+'</div></div>'
 if(local)return '<div class="st-change"><span>仅监听 127.0.0.1:'+esc(stat.port)+'，系统代理和虚拟网卡均未开启</span>'+mini('stop','关闭本机端口','power')+'</div>'
 return ''
}
function studioNetworkSync(){
 studioUpdate('.st-power',studioNetworkButtons())
 const live=studioLiveNetwork()
 const tray=!connected?'unknown':!studioJob?live||'off':studioCanCancel(studioJob)?'cancel':'busy'
 if(pane.network!==tray){pane.network=tray;deskPost('network:'+tray)}
 for(const el of document.querySelectorAll('.st-switch')){
  const key=el.dataset.act.slice(3),on=live===key
  el.setAttribute('aria-checked',String(on))
  el.disabled=!!studioJob
  el.title=on?'关闭'+studioNetNames[key]:(live?'切换会中断当前连接。':'')+
   (key==='tun'?(inlineWindows?'通过虚拟网卡接管系统路由。首次安装 TUN 服务需要管理员确认。':'虚拟网卡将接管系统路由，需要系统网络权限。'):'将系统代理指向 infin')
 }
 for(const el of document.querySelectorAll('.studioModes button')){
  el.disabled=!!studioJob
  el.setAttribute('aria-pressed',String(el.dataset.act==='mode:'+model.mode))
 }
 studioUpdate('.st-local',mini('st-local',live==='local'?'关闭本机端口':'仅运行本机端口','ethernet-port'))
 studioUpdate('.st-pending',studioNetworkNotice())
 studioSyncTunPanel()
 if(studioJob){
  const time=$('.st-network-progress time')
  const elapsed=Math.floor((Date.now()-studioJob.since)/1000)
  if(time)time.textContent=elapsed?elapsed+' 秒':''
 }
}
async function studioJobTick(job){
 if(job!==studioJob)return
 studioNetworkSync()
 if(!job.sent||!job.target||job.reading)return
 job.reading=true
 try{
  const snapshot=await api('status',undefined,'GET',3000)
  if(job!==studioJob)return
  // A replacement may have briefly stopped the old PID. Wait for the
  // original request (including any rollback) before publishing a new PID.
  if(Object.hasOwn(studioStages,snapshot.startStage))job.stage=snapshot.startStage
  studioNetworkSync()
 }catch{}finally{job.reading=false}
}
async function studioCancelNetwork(){
 const job=studioJob
 if(!job||!studioCanCancel(job))return
 job.cancelling=true
 studioNetworkSync()
 if(!job.sent){job.unsentCancel();return}
 try{
  // A second HTTP connection can overtake the still-uploading profile.
  // Retry only this exact operation, never issue an unguarded stop.
  for(const delay of [0,120,360,720]){
   if(delay)await new Promise(resolve=>setTimeout(resolve,delay))
   if(job!==studioJob||['saving','restoring','cancelling'].includes(job.stage))break
   const result=await api('start/cancel',{id:job.id},'POST',4000)
   if(result.cancelled)return
  }
  if(job===studioJob){
   job.cancelling=false
   if(!['saving','restoring','cancelling'].includes(job.stage))say('未确认取消，请稍后重试。')
  }
 }catch(e){
  if(job===studioJob){job.cancelling=false;say(problem(e))}
 }finally{if(job===studioJob)studioNetworkSync()}
}
async function studioStartNetwork(job,mode){
 const original=model,generation=rev
 const next={...model,system:job.target==='system',policy:{...model.policy,tun:job.target==='tun'}}
 if(mode!==model.mode){
  studioSwitchMode(mode,next)
  if(next.strategyFiles)next.strategyFiles=structuredClone(next.strategyFiles)
  studioProfilesSync(next)
 }
 const nativeStore=deskWinReady&&!vaultBlob&&!lockKey
 const record=nativeStore?deskWindowsRecord(next):null
 const runtime=record?.runtime||importRuntime(next)
 if(nativeStore&&!record.runtime)issue('请检查策略组和节点配置。')
 const allowTun=next.policy.tun,allowSystemProxy=next.system
 if(runtime.config.inbounds.some(x=>x.type==='tun')!==allowTun||
    runtime.config.inbounds.some(x=>!!x.set_system_proxy)!==allowSystemProxy)
  issue('网络配置与选择的接入方式不一致，请检查配置。')
 const permissions={allowTun,allowSystemProxy,operationID:job.id}
 const launch=()=>{
  if(job.cancelling)return
  if(model!==original||generation!==rev)issue('配置已变化，请重新开启。')
  job.sent=true
  return nativeStore?
   api('desktop/apply',{record,expectedPID:job.pid,startStopped:!job.pid,...permissions}):
   api('start',{...runtime,...permissions,...(job.pid?{expectedPID:job.pid}:{})})
 }
 // Only skip an unsent queued write. Once sent, wait for the server to
 // confirm cancellation, rollback or success. A late cancel can lose a race.
 const result=await Promise.race([nativeStore?deskQueueWindows(generation,launch):launch(),job.unsent])
 if(!result&&job.cancelling&&!job.sent)return
 if(!result?.running||!Number.isSafeInteger(result.pid)||result.pid<=0)issue('未确认启动结果，请核对运行状态。')
 resetRuntime();stat=result;runKey=String(result.pid)
 dirty=model!==original||generation!==rev
 if(!dirty){
  const changed=next.mode!==model.mode
  Object.assign(model,next)
  if(changed)sgReset(sgState())
  if(nativeStore){rev++;deskWriteError=false;deskStorageStatus()}
  else if(lockKey||portableDesktop)await save()
 }
 log(job.pid&&job.pid===stat.pid?'已应用更改':studioNetNames[job.target]+'已开启')
}
async function studioRunNetwork(target,mode=model.mode,serviceAction=''){
 if(studioJob||busy)issue('正在处理上一个操作，请稍后重试。')
 if(serviceAction&&!inlineWindows)return
 if(!connected||readIssues.status)issue('暂时无法确认内核状态，请稍后重试。')
 if(!target&&!stat.running&&!serviceAction)return
 if(target){
  if(studioLocked())return protectDialog('unlock')
  if(!stat.available)return deskNavigate(11,false)
  if(mode!==2&&!model.profiles.some(p=>p.enabled&&p.nodes.length)){
   if(model.profiles.length)return deskNavigate(2,false)
   return studioSubsAction('sub-new:url')
  }
  if(deskDraft()||switchingGroup||refreshing.size||pane.pending)issue('请先完成编辑或等待订阅刷新。')
 }
 const job={target,serviceAction,pid:stat.running?stat.pid:0,since:Date.now(),
  id:Array.from(crypto.getRandomValues(new Uint8Array(16)),v=>v.toString(16).padStart(2,'0')).join(''),
  label:serviceAction?'正在'+(serviceAction==='uninstall'?'卸载':studioTunInfo?.installed?'修复':'安装')+' TUN 服务':
   !target?'正在关闭':mode!==model.mode?'正在切换出站模式':studioLiveNetwork()===target?'正在应用更改':
   (stat.running?'正在切换至':'正在开启')+studioNetNames[target]}
 job.unsent=new Promise(resolve=>{job.unsentCancel=()=>resolve()})
 studioJob=job;busy=true;studioNetworkError='';studioTunGuide='';runtimeGeneration++
 const timer=setInterval(()=>studioJobTick(job),800)
 try{
  studioSync()
  // Yield to WebView before compiling the workspace and serializing large subscriptions.
  await new Promise(resolve=>setTimeout(resolve,20))
  if(job.cancelling)return
  if(serviceAction){
   const original=model,generation=rev
   await studioChangeTunService(job)
   if(!target)return
   if(model!==original||rev!==generation||job.pid!==(stat.running?stat.pid:0)||pane.leaving)
    issue('TUN 服务已就绪。配置或连接已变化，请重新开启 TUN。')
   job.serviceAction='';job.label='正在开启 TUN 模式';studioSync()
  }
  if(target==='tun'&&inlineWindows){
   const info=serviceAction?studioTunInfo:await Promise.race([studioReadTunService(),job.unsent])
   if(job.cancelling)return
   if(!info.elevated){
    if(info.foreign)issue(info.detail||studioTunHints.foreign)
    studioTunGuide=studioTunRequirement(info)
    if(studioTunGuide)issue(studioTunHints[studioTunGuide])
    if(!info.ready)return studioConfirmTunService('install',mode)
   }
  }
  if(target)await studioStartNetwork(job,mode)
  else{
   const result=await api('stop',{expectedPID:job.pid})
   if(result?.running!==false)issue('未确认停止结果，请核对运行状态。')
   resetRuntime();stat=result;runKey='';dirty=false;log('已停止代理')
  }
 }catch(e){
  const message=problem(e)
  if(!job.cancelling||!message.includes('取消')||message.includes('未完成'))studioNetworkError=message
  log(message)
  if(job.sent||target===''){
   try{
    const actual=await api('status',undefined,'GET',3500)
    if(typeof actual.running!=='boolean')throw Error()
    if(actual.pid!==stat.pid){resetRuntime();runKey='';dirty=actual.running}
    stat=actual
   }catch{connected=false;resetRuntime();readIssues.status=true}
  }
 }finally{
  clearInterval(timer);studioJob=null;busy=false
  if(tab===0||tab===11||tab===3&&!studioProfilesOpen()&&!deskDraft())render()
  else deskSync()
  if(inlineWindows&&tab===7&&!studioTunInfo&&!studioTunError)studioRefreshTunService()
  void poll()
 }
}
function studioIsNetworkAction(code){
 return ['st-cancel','st-dismiss','st-system','st-tun','st-local','start','stop','st-tun-refresh','st-tun-install','st-tun-uninstall','st-tun-core','st-tun-strict'].includes(code)||
  (stat.running&&/^mode:[012]$/.test(code))
}
function studioNetworkAction(code){
 if(!inlineWindows&&code.startsWith('st-tun-'))return
 if(code==='st-cancel')return studioCancelNetwork()
 if(code==='st-dismiss'){studioNetworkError='';studioNetworkSync();return}
 if(studioJob)return
 if(code==='st-tun-core'||code==='st-tun-strict'){
  const strict=code==='st-tun-strict'
  studioNetworkError='';studioNetworkSync()
  if(tab!==(strict?7:11))deskNavigate(strict?7:11,false)
  if(strict&&tab===7)$('#st-strict-route')?.focus()
  return
 }
 if(code.startsWith('st-tun-')){
  if(tab!==7||studioLocked())return
  if(code==='st-tun-refresh')return studioRefreshTunService()
  return studioConfirmTunService(code.slice(7))
 }
 if(code==='stop')return studioRunNetwork('')
 const live=studioLiveNetwork()
 if(code==='start')return studioRunNetwork(live||(model.policy.tun?'tun':model.system?'system':'local'))
 if(code.startsWith('mode:')){
  const mode=Number(code.slice(5))
  if(mode!==model.mode)return studioRunNetwork(live,mode)
  return
 }
 const key=code.slice(3)
 return studioRunNetwork(live===key?'':key)
}

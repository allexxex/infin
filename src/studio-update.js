// GitHub requests, release verification and the 24-hour schedule belong to
// the Windows host. The WebView only reads local status and sends fixed actions.
const appUpdates={info:null,command:'',error:'',restart:null,sequence:0,nextRead:0,tab:-1}
const appUpdateVersion=/^(?:0|[1-9]\d{0,6})(?:\.(?:0|[1-9]\d{0,6})){2}$/
function studioAppStatus(value){
 if(!['idle','checking','available','current','downloading','ready','installing','error'].includes(value?.phase)||
    !appUpdateVersion.test(value.current)||typeof value.automatic!=='boolean'||
    (value.version||['available','downloading','ready','installing'].includes(value.phase))&&!appUpdateVersion.test(value.version))
  issue('无法确认应用版本，请重试。')
 return value
}
function studioAppPanel(){
 const {info,command,error,restart}=appUpdates
 const phase=info?.phase||'idle',current=info?.current||stat.versions?.app
 const version=info?.version
 const installing=command==='install'||phase==='installing'
 const downloading=phase==='downloading'||command==='download'
 const checking=command==='check'||phase==='checking'
 const pending=checking||downloading||installing
 const status=installing?'正在准备重启…':downloading?'正在下载并校验…':checking?'正在检查更新…':
  phase==='ready'?'已就绪':phase==='available'?'有新版本':phase==='current'?'已是最新版':phase==='error'?'更新未完成':''
 const message=error||(!command&&info?.message)||''
 const checked=info?.checkedAt?'上次检查 '+when(info.checkedAt):info?'尚未检查':'正在读取更新状态…'
 const showVersion=version&&['available','ready','downloading','installing'].includes(phase)
 const summary=showVersion?'v'+version+' · '+(info.msi?'安装版':'免安装版')+(info.total>0?' · '+fmt(info.total):''):''
 const button=(cmd,label,icon,primary=false)=>'<button type="button" data-act="app-update:'+cmd+'" class="work-btn'+(primary?' primary':'')+'"'+(command?' disabled':'')+'>'+i(icon,15)+esc(label)+'</button>'
 let tools=''
 if(downloading&&!installing)tools=button('cancel',command==='cancel'?'正在取消…':'取消下载','x')
 else if(!pending){
  if(phase==='available')tools=button('download','一键更新','download',true)
  else if(phase==='ready')tools=button('install','重启更新','refresh-cw',true)
  tools+=button('check',error||phase==='error'?'重新检查':'检查更新','refresh-cw')
 }
 const auto=info?'<button class="st-switch" role="switch" type="button" data-act="app-update:auto" aria-checked="'+info.automatic+'"'+(command||pending?' disabled':'')+'>自动检查更新<b aria-hidden="true"></b></button>':''
 const detail=downloading?(restart?'校验通过后自动重启，离开此页将改为手动重启。':'下载完成后请回到此处重启更新。'):
  '从 GitHub 获取 Windows 版。自动检查每天一次，仅在确认后下载。'
 return '<div class="st-update-head"><div><h2>infin'+(current?' · v'+esc(current):'')+'</h2>'+
  '<span role="status">'+esc(status)+'</span></div><div class="w-actions">'+tools+'</div></div>'+
  (summary?'<strong>'+esc(summary)+'</strong>':'')+
  (downloading&&!installing?'<div class="st-update-progress"><progress aria-label="下载进度"></progress><span></span></div>':'')+
  (message?'<p class="'+(error||phase==='error'?'st-update-error':'')+'" role="status">'+esc(message)+'</p>':'')+
  '<div class="st-update-foot"><div><small>'+esc(checked)+'</small><p>'+detail+'</p></div>'+auto+'</div>'
}
function studioAppPaint(){
 const {info}=appUpdates
 const link=$('.st-update-link')
 if(link){
  const label=({available:'有新版本',downloading:'下载中',ready:'重启更新'})[info?.phase]
  link.hidden=tab===11||!label
  if(!link.hidden){
   link.title=label+' · infin v'+info.version
   link.setAttribute('aria-label',link.title)
   link.querySelector('span').textContent=label
  }
 }
 if(tab!==11||!$('.st-update'))return
 studioUpdate('.st-update',studioAppPanel())
 // Keep the button focused and clickable across progress samples.
 const bar=$('.st-update-progress progress')
 if(bar){
  const total=Math.max(0,Number(info?.total)||0)
  const received=Math.max(0,Number(info?.received)||0)
  if(total){bar.max=total;bar.value=Math.min(total,received)}
  bar.nextElementSibling.textContent=total&&received>=total?'正在校验':total?Math.floor(100*received/total)+'%':fmt(received)
 }
}
const studioAppPID=()=>stat.running?stat.pid:0
function studioAppBlock(grant){
 if(!pane.visible||tab!==11||pane.leaving)return '请在应用更新页继续。'
 if(!connected||readIssues.status||!deskReady())return '请先恢复本机服务和配置存储。'
 if(grant&&(model!==grant.owner||rev!==grant.rev||studioAppPID()!==grant.pid||appUpdates.info?.version!==grant.version))
  return '配置、连接或版本已变化，请重新确认。'
 if(!deskCanClose()||deskDraft())return '请先保存当前编辑，确认本机保存成功。'
 if(deskEditing()||pane.pending||studioJob||switchingGroup||activeProbe||refreshing.size||scheduleActive||recoveryPending||previousStaged)
  return '请先完成正在进行的操作。'
 if(stat.lab||stat.gateway||stat.mesh||stat.httpsDebug||stat.share)return '请先关闭共享、网关、跨网互联或调试服务。'
 return ''
}
async function studioAppRequest(action='',details={}){
 const state=appUpdates
 if(!studioEnabled()||pane.leaving||state.command)return
 const sequence=++state.sequence
 state.nextRead=Infinity
 if(action){state.command=action;state.error='';studioAppPaint()}
 const install=action==='install'
 if(install)pane.pending++
 try{
  const info=studioAppStatus(await api('desktop/app-update',action?{action,...details}:undefined))
  if(sequence!==state.sequence)return
  state.info=info
  state.error=''
  if(install){
   if(info.phase!=='installing'||info.version!==details.version)issue(info.message||'更新尚未就绪，请重试。')
   pane.leaving=true
   deskPost('allow:quit')
  }
  // Existing visible-window polling drives local reads. No new timer or
  // traffic is needed while the pane is in the tray or has gone away.
  state.nextRead=Date.now()+(['checking','downloading'].includes(info.phase)?0:
   info.automatic?(info.checkedAt?60000:18000):300000)
 }catch(e){
  if(sequence!==state.sequence)return
  state.error=problem(e)
  state.restart=null
  state.nextRead=Date.now()+15000
 }finally{
  if(install)pane.pending--
  if(sequence===state.sequence){state.command='';studioAppPaint()}
 }
 if(!state.restart)return
 if(state.info?.phase==='ready')await studioAppRestart(state.restart)
 else if(state.info?.phase!=='downloading')state.restart=null
}
async function studioAppRestart(grant){
 await deskWriteTail
 if(grant!==appUpdates.restart)return
 appUpdates.restart=null
 const reason=studioAppBlock(grant)
 if(reason){appUpdates.error=reason;studioAppPaint();return}
 if(appUpdates.info.phase==='ready')await studioAppRequest('install',{version:grant.version,expectedPID:grant.pid})
}
function studioAppUpdateSync(){
 if(!studioEnabled()||pane.leaving)return
 const state=appUpdates
 if(state.restart&&studioAppBlock(state.restart))state.restart=null
 const opened=tab===11&&state.tab!==tab
 state.tab=tab
 studioAppPaint()
 if(!pane.visible||!token||!connected||state.command||state.nextRead===Infinity)return
 if(opened||Date.now()>=state.nextRead)void studioAppRequest()
}
async function studioAppUpdateAction(action){
 const {info,command}=appUpdates
 if(!studioEnabled()||tab!==11||!pane.visible||command||$('dialog[open]'))return
 if(action==='cancel'&&info?.phase==='downloading'){
  appUpdates.restart=null
  return studioAppRequest('cancel')
 }
 if(info&&['checking','downloading','installing'].includes(info.phase))return
 if(action==='check')return studioAppRequest(action)
 if(action==='auto'&&info)return studioAppRequest(action,{enabled:!info.automatic})
 if(!info||!(action==='download'&&info.phase==='available'||action==='install'&&info.phase==='ready'))return
 const reason=studioAppBlock()
 if(reason)issue(reason)
 const grant={owner:model,rev,pid:studioAppPID(),version:info.version}
 const download=action==='download'
 const message=(download?'从 GitHub 下载并校验 Windows 更新包。下载时可继续使用当前连接，停留在此页会在校验后自动重启。':'将重启 infin 完成更新。')+
  '重启会断开当前连接，保留已保存的配置和订阅。'
 confirmAction('更新到 infin v'+info.version,message,(_,form)=>{
  form.closest('dialog').addEventListener('close',()=>{
   const blocked=studioAppBlock(grant)
   if(blocked){say(blocked);return}
   appUpdates.restart=grant
   if(download)void studioAppRequest('download',{version:grant.version})
   else void studioAppRestart(grant)
  },{once:true})
 },download?'下载并重启':'重启更新')
}

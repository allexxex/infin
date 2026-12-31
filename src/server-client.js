// Server credentials live only in this tab's JS context. A new connection
// through the same local SSH port may lead to a different machine.
let serverRevision=0,serverStored='',serverTail=Promise.resolve(),serverWriting=0
let serverError='',serverConflict=false,serverDiscard=false
const serverBlocked=()=>!!(serverWriting||serverError||serverConflict)
const serverUnsaved=()=>!serverDiscard&&(serverWriting>0||!!serverError||busy)
function serverAuthenticate(){
 history.replaceState(null,'',location.pathname)
 return new Promise(resolve=>serverLogin(async value=>{
  token=value
  try{
   const {model:record,...state}=await api('server/state')
   if(!Number.isSafeInteger(state.revision)||typeof state.running!=='boolean')issue('服务器版本不匹配，请重新连接。')
   InfinCodec.setCoreArch(state.coreArch)
   const changes={}
   try{model=record===null?blank():validateProfile(record,changes)}
   catch{issue('服务器上的配置无法读取。已停止登录以保护原存档，请检查 workspace.json 或从备份恢复。')}
   serverRevision=state.revision
   serverStored=changes.clashVMess?'':JSON.stringify(model)
   connected=true;stat=state
   dirty=state.running&&!!(state.serverPending||changes.clashVMess)
   if(state.running)runKey=String(state.pid)
   if(changes.clashVMess)await serverSave()
   resolve()
  }catch(e){token='';throw e}
 }))
}
function serverIndicator(){
 const el=$('#server-save')
 if(!el)return
 el.textContent=serverConflict?'配置已变更':serverWriting?'正在保存…':serverError?'保存失败':'已保存到服务器'
 const warn=$('#server-warning')
 if(!warn)return
 warn.hidden=!serverConflict&&!serverError
 warn.innerHTML=warn.hidden?'':'<span role="alert">'+esc(serverConflict?'另一页面已更新配置。请先导出需要保留的编辑内容，再重新登录。':serverError)+'</span>'+
   '<div class="w-actions">'+mini('backup','导出备份')+(serverConflict?mini('server-logout','重新登录'):mini('server-retry','重试保存'))+'</div>'
}
function serverHeader(){
 document.title=names[tab]+' · infin Server'
 $('.w-head .w-label').outerHTML='<span class="w-label" id="server-save" role="status"></span>'+mini('server-logout','退出')
 $('.w-main article').insertAdjacentHTML('afterbegin','<div id="server-warning" class="w-dirty" hidden></div>')
 serverIndicator()
}
function serverObserve(next){
 if(!serverWriting&&next.revision>serverRevision){
  serverConflict=true
  if(next.running)dirty=true
  serverIndicator()
 }
}
function serverChange(endpoint,data){
 const payload=JSON.stringify(data.model||model)
 const isSave=endpoint==='server/state'
 const fields={...data}
 delete fields.model
 serverWriting++
 serverIndicator()
 const task=serverTail.then(async()=>{
  if(serverConflict)issue('其他页面已保存更改，请重新登录后再操作。','server_conflict')
  if(isSave&&payload===serverStored&&!serverError)return true
  if(endpoint!=='stop')fields.model=JSON.parse(payload)
  fields.revision=serverRevision
  const result=await requestAPI(endpoint,fields,'POST',endpoint==='start'?100000:35000)
  if(!Number.isSafeInteger(result.revision)||result.revision!==serverRevision+1)issue('配置版本无法确认，请重新登录。','server_conflict')
  serverRevision=result.revision
  if(endpoint!=='stop'){serverStored=payload;serverError=''}
  return result
 }).catch(e=>{
  if(e.code==='server_conflict')serverConflict=true
  if(isSave){
   serverError=problem(e)
   return false
  }
  throw e
 }).finally(()=>{serverWriting--;serverIndicator()})
 serverTail=task.catch(()=>{})
 return task
}
function serverSave(){
 rev++
 return serverChange('server/state',stat.running&&!dirty&&stat.pid===Number(runKey)?{unchangedPID:stat.pid}:{})
}
async function serverRetry(){
 if(await save())say('已保存到服务器')
}
function serverSelect(group,name,next){
 studioProfilesSync(next)
 return serverChange('server/selection',{group,name,model:next,expectedPID:stat.pid})
}
function serverLogout(){
 if(serverWriting||busy)issue('操作尚未完成，请稍后退出。')
 const exit=()=>{serverDiscard=true;token='';location.reload()}
 if(serverError)return confirmAction('退出服务器','未保存的编辑内容会丢失，服务器仍会继续运行。',exit,'放弃编辑并退出')
 exit()
}
function serverBackup(){
 return '<div class="w-stack">'+snippet('服务器存档',note('订阅地址、节点凭据和策略保存在服务器的私有目录，文件为明文，仅限服务账号读取。管理令牌只在当前页面使用，退出或刷新后需重新登录。')+
  note('关闭网页后代理继续运行。订阅和远程配置的定时刷新需要保持管理页打开。'))+
  snippet('加密备份',note('下载到当前浏览器，用密码加密。恢复备份会覆盖服务器上的编辑内容，请在应用前检查端口和策略。')+
  '<div class="w-actions">'+mini('backup','导出备份','download')+mini('restore','恢复备份','upload')+'</div>')+'</div>'
}
function serverKernel(){
 const version=stat.versions?.app||'—'
 return '<div class="w-stack">'+snippet('infin Server '+version,
  '<p>'+esc(connected?(stat.available?'sing-box '+stat.version+(stat.enhanced?' · 增强内核':''):'未检测到内核'):'服务器未连接')+'</p>'+
  note('控制台与增强内核使用同一份 Linux Server 发布包，更新时一同校验和切换。'),
  mini('goto:10','备份管理','lock-keyhole'))+
  '<div id="server-updates">'+serverUpdatePanel()+'</div>'+
  snippet('管理连接',note('管理页和代理端口只监听服务器的回环地址。浏览器通过 SSH 隧道连接。'),mini('help','连接说明','circle-help'))+'</div>'
}
function serverUpdatePanel(){
 const u=stat.serverUpdate
 if(!u)return snippet('GitHub 更新',note('请使用安装目录里的 ./infin-server run 启动服务，以启用自动更新。'))
 const stage={checking:'正在检查 GitHub 发布…',downloading:'正在下载新版本…',verifying:'正在校验安装包和现有方案…',restarting:'正在切换版本，请稍后重新登录。'}[u.stage]
 const status=stage||u.message||(u.latest?'可更新至 '+u.latest:'')
 const button=(action,label,icon,style)=>mini('server-update:'+action,label,icon,style)
 const tools=stage||!connected?'':button('check','检查更新','refresh-cw')+(u.latest?button('install','立即更新','download','primary'):'')+
  (u.previous?button('rollback','回退到'+(u.previous==='base'?'初始版本':' '+u.previous)):'')
 return snippet('自动更新'+(u.enabled?'已开启':'已关闭'),
  note('每天从 allexxex/infin 检查 Linux Server 正式版。自动更新会短暂中断连接，然后恢复上次运行方案。关闭管理页后仍会执行。')+
  note(u.checked?'上次检查 · '+when(u.checked):'尚未检查')+
  (status?'<p role="status">'+esc(status)+'</p>':'')+'<div class="w-actions">'+tools+'</div>',
  stage||!connected?'':button(u.enabled?'disable':'enable',u.enabled?'关闭自动更新':'开启自动更新'))
}
function serverRefreshUpdate(){
 const root=$('#server-updates')
 if(!root)return
 const html=serverUpdatePanel()
 if(root.rendered!==html){root.innerHTML=html;root.rendered=html}
}
function serverUpdateAction(action){
 const send=async()=>{
  if(serverBlocked()||busy||!connected)issue('请等保存完成并确认服务连接正常。')
  const result=await api('server/update',{action})
  stat.serverUpdate=result.serverUpdate
  serverRefreshUpdate()
 }
 if(action==='install'||action==='rollback')return confirmAction(action==='rollback'?'回退并关闭自动更新':'更新服务器和内核',
  '切换时当前连接会短暂中断。已保存的配置和管理令牌保留，完成后请刷新页面重新登录。',send,'确认切换')
 return send()
}
function serverHelp(){
 const port=Number(stat.running?stat.port:model.policy.port)
 const addr=esc(location.port)
 openDialog('连接 Linux 服务器',note('在电脑终端建立 SSH 隧道。将 user@host 换成服务器账户和地址，保持窗口打开。')+
  '<pre class="w-source">ssh -N -L 127.0.0.1:'+addr+':127.0.0.1:'+addr+' user@host</pre>'+
  note('浏览器打开 '+location.origin+'。登录令牌可在服务器安装目录运行 ./infin-server token 查看。')+
  note('启动代理后，在服务器上为需要代理的应用指定 HTTP 或 SOCKS5 代理。以下命令仅影响当前终端及它启动的程序。')+
  '<pre class="w-source">export http_proxy=http://127.0.0.1:'+port+'\nexport https_proxy=$http_proxy\nexport no_proxy=localhost,127.0.0.1</pre>'+
  note('退出网页和关闭 SSH 隧道不会停止后台服务。手工前台运行时，请保持运行服务的终端打开。'))
}

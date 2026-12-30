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
   try{model=record===null?blank():validateProfile(record)}
   catch{issue('服务器上的配置无法读取。已停止登录以保护原存档，请检查 workspace.json 或从备份恢复。')}
   serverRevision=state.revision
   serverStored=JSON.stringify(model)
   connected=true;stat=state
   dirty=state.running&&state.serverPending
   if(state.running)runKey=String(state.pid)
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
  note('使用安装目录内的 sing-box。升级前请导出备份，停止服务后再替换同架构的程序和内核。'),
  mini('goto:10','备份管理','lock-keyhole'))+
  snippet('管理连接',note('管理页和代理端口只监听服务器的回环地址。浏览器通过 SSH 隧道连接。'),mini('help','连接说明','circle-help'))+'</div>'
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

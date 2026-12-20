// A protocol activation carries an HTTPS address, never executable content.
// The first dialog authorizes the fetch. The last one commits only its preview.
function webImportSource(input){
 const fail=()=>issue('导入链接无效。请使用 infin://import?url=… 或公网 HTTPS 配置文件。')
 if(typeof input!=='string'||input.length>8192||/[\x00-\x1f\x7f\\#]/.test(input))fail()
 let url=input,name=''
 if(!/^https:\/\//i.test(input)){
  if(!/^infin:\/\/import\/?\?/.test(input)||/%(?![\da-f]{2})/i.test(input))fail()
  const params=new URLSearchParams(input.slice(input.indexOf('?')+1))
  if(params.getAll('url').length!==1||params.getAll('name').length>1||[...params.keys()].some(k=>k!=='url'&&k!=='name'))fail()
  url=params.get('url');name=params.get('name')||''
 }
 if(/[\ufffd\u202a-\u202e\u2066-\u2069]/.test(url+name))fail()
 try{url=InfinPolicy.publicURL(url)}catch{fail()}
 const host=new URL(url).host
 return {url,host,name:spFileName(name||new URL(url).hostname.slice(0,86))}
}
function webImportEntry(source,raw){
 spCheckText(raw)
 if(!/^\s*\[\s*(?:proxy\s+group|rule)\s*\]/im.test(raw))issue('网页导入需要含 [Proxy Group] 或 [Rule] 的完整配置。普通订阅请使用「添加订阅」。')
 const names=new Set(spLibrary().files.map(f=>f.name.toLowerCase()))
 const stem=source.name.replace(/\.(?:txt|conf|ini|json)$/i,'').slice(0,100)
 let name=source.name
 for(let n=2;names.has(name.toLowerCase());n++)name=stem+' '+n+'.conf'
 return spFileList({...spNew('url'),name,url:source.url,raw})
}
function webImportOptions(next,batch,withDNS){
 if(!withDNS||!batch.dnsProfile?.text)return next
 const candidate={...next,policy:{...next.policy,dnsProfile:batch.dnsProfile.text}}
 currentModel(candidate);spSize(candidate)
 return candidate
}
function webImportPreview(source,raw,downloads){
 const {files,index}=webImportEntry(source,raw)
 const {next,batch}=spPrepare(model,files,index,downloads)
 spSize(next)
 const file=files[index],dns=batch.dnsProfile?.text
 const count=next.profiles.filter(p=>p.strategyOwned).reduce((n,p)=>n+p.nodes.length,0)
 const {allowTun,allowSystemProxy}=importRuntime(next)
 const info='<div class="w-stack">'+note(source.host+' · '+file.name)+
  '<strong>文件提供 '+count+' 个节点 · '+next.groups.length+' 个策略组 · '+(next.policy.rules.length+1)+' 条规则</strong>'+
  note('另存为新策略并启用。原策略文件及独立订阅会保留。'+(model.mode===0?'':'当前模式不变，切回规则模式后使用分流规则。'))+
  (batch.ignored?.length?note('未支持的配置段仅保留原文。'):'')+
  (batch.smartProbe?note('保留当前测速设置。'):'')+
  (dns?'<div><pre class="w-source">'+esc(dns)+'</pre>'+checked('dns','同时使用上面的 DNS 和域名映射',true)+
    note('此设置会影响整个工作区，切换策略后仍然生效。取消勾选可保留当前 DNS。')+'</div>':note('未指定 DNS，保留当前解析设置。'))+
  (stat.running?note('应用会重启内核并中断现有连接。')+(allowTun?checked('tun','确认继续使用 TUN'):'')+
   (allowSystemProxy?checked('sys','确认继续使用系统代理'):''):'')+'</div>'
 return {next,batch,info,file}
}
function studioWebOpen(input){
 spGuard()
 if(studioJob||deskDraft()||spPending||pane.leaving||$('dialog[open]'))issue('请先处理当前编辑或对话框，再打开导入链接。')
 const source=webImportSource(input)
 const original=model,generation=rev,active=stat.running?stat.pid:0
 const guard=()=>{
  spGuard()
  if(model!==original||rev!==generation||studioJob||pane.leaving||active!==(stat.running?stat.pid:0))issue('配置或运行状态已变化，请重新打开链接。')
 }
 const intro=note('配置来源 · '+source.host)+note('文件名 · '+source.name)+
  note('仅从信任的来源读取。读取后可预览节点、规则和 DNS，外部订阅和规则集会单独征求确认。')
 openDialog('导入到 infin',intro,async()=>{
  guard()
  const raw=await getRemote(source.url)
  guard()
  spCheckText(raw)
  const {requests}=profileReferences(raw)
  if(!await spReadGrant(requests))return false
  guard()
  const downloads=await downloadSources(requests)
  guard()
  const {next,batch,info,file}=webImportPreview(source,raw,downloads)
  openDialog('确认导入',info,async data=>{
   guard()
   const candidate=webImportOptions(next,batch,data.has('dns'))
   await applyPrepared(candidate,data,active,null,'网页配置「'+file.name+'」')
   if(model===candidate)spShow()
  },active?'导入并应用':'确认导入')
 },'读取并预览')
}
function studioWebBridge(){
 window.chrome?.webview?.addEventListener?.('message',event=>{
  const value=event.data
  if(typeof value!=='string')return
  if(value.startsWith('web:state:')){
   const btn=$('dialog[open] [data-web-toggle]')
   if(!btn)return
   const state=value.slice(10)
   btn.disabled=!['on','off','other'].includes(state)
   btn.dataset.webToggle=state==='on'?'disable':'enable'
   btn.textContent=state==='on'?'关闭网页唤起':state==='other'?'改用当前版本':state==='off'?'开启网页唤起':'协议已被占用'
  }else if(value.startsWith('infin://')){
   try{studioWebOpen(value)}catch(e){say(problem(e))}
  }
 })
}
function studioWebSettings(){
 const form=openDialog('网页导入','<div class="w-stack">'+
  (inlineWindows?'<div class="w-split"><strong>允许从网页打开 infin</strong><button type="button" class="work-btn" data-web-toggle disabled>正在检查</button></div>'+
  note('仅为当前 Windows 用户关联此版本。打开链接后，先确认来源，再预览并导入。移动免安装目录后需重新关联。'):note('浏览器未能打开 infin 时，可在下方粘贴配置地址或完整链接。核对来源后可预览节点、策略、规则和 DNS。'))+
  '<label class="w-field"><span>也可以直接粘贴完整配置地址或唤起链接</span><input name="source" type="password" placeholder="https://… 或 infin://import?…" required autocomplete="off" spellcheck="false"></label></div>',data=>{
   const input=data.get('source').trim()
   webImportSource(input)
   form.closest('dialog').close()
   studioWebOpen(input)
  },'下一步')
 if(!inlineWindows)return
 const btn=form.querySelector('[data-web-toggle]')
 btn.onclick=()=>deskPost('web:'+btn.dataset.webToggle)
 deskPost('web:state')
}

// A protocol activation carries an HTTPS address and optionally a local policy.
// The first dialog authorizes the fetch. The last one commits only its preview.
function webDraftSource(encoded){
 const invalid=()=>issue('订阅导入链接无效。请检查 HTTPS 地址，或在官网重新生成。')
 try{
  const bytes=atob(encoded.replaceAll('-','+').replaceAll('_','/'))
  if(btoa(bytes).replaceAll('+','-').replaceAll('/','_').replace(/=+$/,'')!==encoded)invalid()
  const json=new TextDecoder('utf-8',{fatal:true}).decode(Uint8Array.from(bytes,c=>c.charCodeAt(0)))
  const data=JSON.parse(json)
  if(!Array.isArray(data)||data.length!==3||data[0]!==1||typeof data[1]!=='string'||typeof data[2]!=='string')invalid()
  if(/[\ufffd\u202a-\u202e\u2066-\u2069\p{Cs}]/u.test(data[1]+data[2]))invalid()
  const url=InfinPolicy.publicURL(data[1]),draft=data[2]
  if(url.length>4096||/%(?![\da-f]{2})/i.test(url)||/[\x00-\x09\x0b-\x1f\x7f]/.test(draft))invalid()
  // A draft can only describe the editor's local groups, routing and DNS.
  // No scripts, extra downloads, embedded nodes, interfaces or managed flags.
  const lines=draft.split('\n')
  if(lines.at(-1)==='')lines.pop()
  if(lines[0]==='[General]'){
   const dns=lines[1]||''
   if(!/^dns-server = (?:system|[a-fA-F0-9:.]+(?:, ?[a-fA-F0-9:.]+)*)$/.test(dns)&&
      !/^encrypted-dns-server = (?:https|tls):\/\/[^\s,;#?@"'\\]+$/.test(dns))invalid()
   if(lines[2]!==''||!InfinPolicy.profileDNS(new Map([['general',[{n:2,line:dns}]]])).text)invalid()
   lines.splice(0,3)
  }
  if(lines.shift()!=='[Proxy Group]')invalid()
  const groups=new Set(),keys=new Set()
  while(lines[0]){
   const row=/^([\p{L}\p{N}_-][\p{L}\p{N}\p{M} ._-]{0,63}) = (?:smart|select|url-test|fallback|load-balance), include-all-proxies=true(?:, policy-regex-filter="([\p{L}\p{N}\p{M} _|-]{1,128})")?$/u.exec(lines.shift())
   if(!row||row[1].trim()!==row[1]||row[1].length>64||groups.size>=48)invalid()
   if(row[2]&&(row[2].length>128||row[2].split('|').some(term=>!term||term.trim()!==term)))invalid()
   const key=row[1].normalize('NFKC').toUpperCase()
   if(keys.has(key)||row[1]!=='Global'&&/^(?:PROXY|DIRECT|REJECT|AUTO|GLOBAL|MATCH|BLOCK|REJECT-DROP|REJECT-TINYGIF|REJECT-NO-DROP|PASS|COMPATIBLE|__PROTO__|PROTOTYPE|CONSTRUCTOR)$/.test(key))invalid()
   groups.add(row[1]);keys.add(key)
  }
  if(!groups.size||lines.shift()!==''||lines.shift()!=='[Rule]')invalid()
  if(lines[0]==='RULE-SET,LAN,DIRECT,no-resolve')lines.shift()
  const target=name=>name==='DIRECT'||name==='REJECT'||groups.has(name)
  const last=lines.pop()
  if(!last?.startsWith('FINAL,')||!target(last.slice(6))||lines.length>500)invalid()
  for(const line of lines){
   const [kind,value,name,...options]=line.split(',')
   if(!target(name)||!value||!/^[\p{L}\p{N}\p{M}*?._:/-]+$/u.test(value))invalid()
   if(kind==='IP-CIDR'||kind==='IP-CIDR6'){
    if(options.length!==1||options[0]!=='no-resolve')invalid()
   }else if(options.length||!/^(DOMAIN|DOMAIN-SUFFIX|DOMAIN-KEYWORD|DOMAIN-WILDCARD|DEST-PORT|PROTOCOL)$/.test(kind))invalid()
  }
  InfinSurgeRules.parse(draft,'',groups)
  if(profileReferences(draft).requests.length)invalid()
  const {host,hostname}=new URL(url)
  return {url,host,name:spFileName(hostname.slice(0,86).replaceAll(':','-')),draft}
 }catch{invalid()}
}
function webImportSource(input){
 const fail=()=>issue('导入链接无效。请使用 infin://import?url=… 或公网 HTTPS 配置文件。')
 if(typeof input!=='string'||input.length>8192||/[\x00-\x1f\x7f\\#]/.test(input))fail()
 const draft=/^infin:\/\/import\/?\?draft=([a-zA-Z0-9_-]+)$/.exec(input)
 if(draft)return webDraftSource(draft[1])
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
 return source.draft?spFileList({...spNew('local'),name,raw}):spFileList({...spNew('url'),name,url:source.url,raw})
}
function webImportOptions(next,batch,withDNS){
 if(!withDNS||!batch.dnsProfile?.text)return next
 const candidate={...next,policy:{...next.policy,smartDNS:false,dnsProfile:batch.dnsProfile.text}}
 currentModel(candidate);spSize(candidate)
 return candidate
}
function webImportPreview(source,raw,downloads){
 const {files,index}=webImportEntry(source,raw)
 const {next,batch}=spPrepare(model,files,index,downloads)
 const count=next.profiles.filter(p=>p.strategyOwned).reduce((n,p)=>n+p.nodes.length,0)
 return webPreviewInfo(source,next,batch,files[index],'文件提供 '+count+' 个节点')
}
function webDraftExisting(source){
 const matches=model.profiles.filter(p=>!p.strategyOwned&&!p.sourceID&&!p.proxyScope&&p.url===source.url)
 if(matches.length>1)issue('存在多个相同地址的订阅，请先在订阅管理中核对。')
 if(matches[0]&&!matches[0].enabled)issue('同地址订阅已停用。请先自行核对并启用，现有订阅不会被覆盖。')
 return matches[0]
}
function webDraftPreview(source,text){
 const existing=webDraftExisting(source)
 let base=model,subscription=existing
 if(!existing){
  const result=studioSubCandidate(null,{kind:'url',url:source.url,text,downloaded:text,
   name:new URL(source.url).hostname.slice(0,64),minutes:0,enabled:true})
  base=result.candidate;subscription=result.next
 }
 const {files,index}=webImportEntry(source,source.draft)
 const {next,batch}=spPrepare(base,files,index)
 if(source.draft.startsWith('[General]')&&!batch.dnsProfile?.text)issue('无法应用指定的 DNS，请返回导入器核对。')
 const label=(existing?'沿用原订阅':'新增独立订阅')+' · '+subscription.format+' · '+subscription.nodes.length+' 个节点'
 return webPreviewInfo(source,next,batch,files[index],label)
}
function webPreviewInfo(source,next,batch,file,label){
 spSize(next)
 const dns=batch.dnsProfile?.text
 const {allowTun,allowSystemProxy}=importRuntime(next)
 const info='<div class="w-stack">'+note(source.host+' · '+file.name)+
  '<strong>'+esc(label)+' · '+next.groups.length+' 个策略组 · '+(next.policy.rules.length+1)+' 条规则</strong>'+
  (source.draft?note('策略组从全部已启用的独立订阅中选路。')+
   '<details><summary>查看策略组和规则</summary><pre class="w-source">'+esc(source.draft.slice(source.draft.indexOf('[Proxy Group]')))+'</pre></details>':'')+
  note('另存为新策略并启用。原策略文件及独立订阅会保留。'+(model.mode===0?'':'当前模式不变，切回规则模式后使用分流规则。'))+
  (batch.ignored?.length?note('未支持的配置段仅保留原文。'):'')+
  (batch.smartProbe?note('保留当前测速设置。'):'')+
  (dns?'<div><pre class="w-source">'+esc(dns)+'</pre>'+checked('dns','同时使用上面的 DNS 和域名映射',!model.policy.smartDNS)+
    note('选中会关闭智能 DNS 分流并影响整个工作区，切换策略后仍然生效。不勾选可保留当前 DNS。')+'</div>':note('未指定 DNS，保留当前解析设置。'))+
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
 const existing=source.draft&&webDraftExisting(source)
 const intro=source.draft?note('订阅来源 · '+source.host)+
  note(existing?'将沿用已启用的同地址订阅。不会重新下载或替换本机节点。':'仅从信任的来源读取订阅。只提取节点，默认手动更新。')+
  note('策略组、规则和 DNS 来自唤起链接，请核对后再确认。'):
  note('配置来源 · '+source.host)+note('文件名 · '+source.name)+
  note('仅从信任的来源读取。读取后可预览节点、规则和 DNS，外部订阅和规则集会单独征求确认。')
 openDialog('导入到 infin',intro,async()=>{
  guard()
  const raw=existing?null:await getRemote(source.url,false,source.draft?defaultFeedClient:'infin')
  guard()
  let preview
  if(source.draft)preview=webDraftPreview(source,raw)
  else{
   spCheckText(raw)
   const {requests}=profileReferences(raw)
   if(!await spReadGrant(requests))return false
   guard()
   const downloads=await downloadSources(requests)
   guard()
   preview=webImportPreview(source,raw,downloads)
  }
  const {next,batch,info,file}=preview
  openDialog('确认导入',info,async data=>{
   guard()
   const candidate=webImportOptions(next,batch,data.has('dns'))
   await applyPrepared(candidate,data,active,null,'网页配置「'+file.name+'」')
   if(model===candidate)spShow()
  },active?'导入并应用':'确认导入')
 },existing?'预览配置':'读取并预览')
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

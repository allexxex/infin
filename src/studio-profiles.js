// A strategy file owns the entire group graph and route table. The workspace
// owns subscriptions, DNS, device settings and network permissions. Only
// resources created by a file disappear when another file is activated.
let spOpen=false,spEdit=null,spPending=false
const studioProfilesOpen=()=>spOpen
const studioProfilesDirty=()=>!!(spOpen&&(spPending||spEdit?.dirty))
const studioProfilesTitle=()=>spEdit?(spEdit.copy?'另存副本':spEdit.index<0?'新建配置':'编辑源文件'):'策略配置'
function studioProfilesLeave(){spEdit=null;spOpen=false}
const spDefaultName=state=>spNeedsNative(state)?'原有策略.json':'默认策略.conf'
const studioProfileName=()=>model.strategyFiles?.[model.activeStrategy]?.name||spDefaultName(model)
const spSample='[Proxy Group]\nDefault = select, include-all-proxies=true\nSmart = smart, include-all-proxies=true\nGlobal = select, include-all-proxies=true\n\n[Rule]\nRULE-SET,LAN,DIRECT\nDOMAIN-SUFFIX,example.org,Smart\nFINAL,Default'
function spCheckText(raw){
 if(typeof raw!=='string'||/[\u0000\ufffd]/.test(raw))issue('请使用 UTF-8 编码的文本配置。')
 if(new TextEncoder().encode(raw).length>1048576)issue('单份策略文件不能超过 1 MiB。')
}
function spFileName(name){
 const v=String(name||'').trim()
 if(!v||v.length>120||/[\\/:*?"<>|\u0000-\u001f\u202a-\u202e\u2066-\u2069]/.test(v))issue('请填写有效的文件名。')
 return /\.(conf|txt|ini|json)$/i.test(v)?v:v+'.conf'
}
function studioProfilesValidate(state){
 if(state.strategyFiles===undefined&&state.activeStrategy===undefined)return
 const files=state.strategyFiles,n=state.activeStrategy,names=new Set()
 const invalid=()=>issue('策略文件库格式有误。')
 if(!Array.isArray(files)||!Number.isInteger(n)||!files[n])invalid()
 for(const f of files){
  if(!f||typeof f.name!=='string'||spFileName(f.name)!==f.name||names.has(f.name.toLowerCase())||!['url','file','local'].includes(f.format))invalid()
  names.add(f.name.toLowerCase())
  if(f.format==='url')validateURL(f.url)
  if(f.exits&&(!Array.isArray(f.exits)||!f.exits.every(x=>Array.isArray(x)&&x.length===2&&x.every(k=>typeof k==='string'))))invalid()
  spCheckText(f.raw)
 }
}
const spField=value=>{
 const v=String(value)
 return /[,'"\s=;#]/.test(v)?'"'+v.replaceAll('"','""')+'"':v
}
function spGroupLine(g,state){
 const tag=g.sourceTag||g.tag
 const data=[({selector:'select',urltest:'url-test'})[g.type]||g.type]
 const ref=name=>state.groups.find(x=>x.tag===name)?.sourceTag||name

 const option=(k,v)=>data.push(k+'='+spField(v))
 if(g.type==='chain')data.push(...g.outbounds.map(t=>spField(ref(t))))
 else if(g.type==='subnet'){
  option('default',ref(g.default))
  for(const row of g.subnet)option(spField(InfinGroups.subnetLabel(row.test)),ref(row.target))
 }else{
  for(const t of g.outbounds)data.push(spField(ref(t)))
  if(g.includes?.length)option('include-other-group',g.includes.map(ref).join(','))
  if(g.externalId){
   const p=state.profiles.find(p=>p.sourceID===g.externalId)
   if(p){
    option('policy-path',p.url)
    option('update-interval',p.seconds||-1)
    if(p.externalPrefix)option('external-policy-name-prefix',p.externalPrefix)
    if(p.externalRelay)option('external-policy-modifier','underlying-proxy='+p.externalRelay)
   }
  }
  if(g.includeAll||g.filter&&!g.includes&&!g.externalId)option('include-all-proxies',true)
  if(g.filter&&g.filter!=='.*')option('policy-regex-filter',g.filter)
  if(g.underlyingProxy)option('underlying-proxy',ref(g.underlyingProxy))
  if(g.type!=='selector'){
   if(g.priority)option('policy-priority',g.priority)
   if(g.evaluateBeforeUse)option('evaluate-before-use',true)
   if(g.strategy)option('strategy',g.strategy)
   if(g.timeoutMS)option('timeout',g.timeoutMS/1000)
   if(g.noAlert)option('no-alert',true)
   if(g.interval!==undefined&&g.interval!==(g.type==='smart'?300:600))option('interval',g.interval)
   if(g.tolerance!==undefined&&g.tolerance!==(g.type==='smart'?50:100))option('tolerance',g.tolerance)
  }
 }
 const exit=InfinGroups.exitFields(g)
 if(exit.includeExitCountries)option('include-exit-country',exit.includeExitCountries.join(','))
 if(exit.excludeExitCountries)option('exclude-exit-country',exit.excludeExitCountries.join(','))
 return spField(tag)+' = '+data.join(', ')
}
function spCondition(r,state){
 if(r.invert)return 'NOT,(('+spCondition({...r,invert:false},state)+'))'
 if(r.type==='logical')return r.mode.toUpperCase()+',('+r.conditions.map(t=>'('+spCondition(t,state)+')').join(',')+')'
 const network={network_type:'TYPE',default_interface_address:'IP-CIDR',interface:'INTERFACE',wifi_ssid:'SSID',wifi_bssid:'BSSID',gateway_ip:'ROUTER'}
 const names={port:'DEST-PORT',source_port:'SRC-PORT',source_ip_cidr:'SRC-IP',source_mac_address:'MAC-ADDRESS',source_hostname:'DEVICE-NAME',network:'PROTOCOL',ip_is_private:'RULE-SET'}
 let name=r.type.replace(/_range$/,''),value=r.value
 if(network[name]){value=network[name]+':'+value;name='SUBNET'}
 else if(name==='ip_cidr'&&value.includes(':'))name='IP-CIDR6'
 else if(name==='ip_is_private')value='LAN'
 else if(name==='rule_set'){
  const set=state.policy.ruleSets.find(x=>x.tag===value)
  if(set?.strategyOwned){
   value=set.url||set.inlineName||value
   if(set.format==='domains')name='DOMAIN-SET'
  }
 }
 const result=[names[name]||name.toUpperCase().replaceAll('_','-'),spField(value)]
 if(r.noResolve)result.push('no-resolve')
 if(r.extended)result.push('extended-matching')
 return result.join(',')
}
const spNotice=n=>n?',notification-text='+spField(n.text)+',notification-interval='+n.seconds:''
// Preserve REGEX(...) across visual rule edits. When a user changes the
// generated group or references it elsewhere, serialize the named group.
function spInlineTargets(state){
 const targets=new Set([state.policy.final,...state.policy.rules.map(r=>r.target)])
 for(const g of state.groups){
  for(const name of g.outbounds)targets.delete(name)
  for(const name of g.includes||[])targets.delete(name)
  targets.delete(g.underlyingProxy)
 }
 for(const p of state.profiles)for(const n of p.nodes)targets.delete(n.detour)
 return new Map(state.groups.filter(g=>g.ruleRegex&&targets.has(g.tag)&&g.type==='smart'&&g.scheduled&&
  g.filter&&!g.priority&&!g.underlyingProxy&&!g.includes&&!g.proxyScope&&!g.externalId&&
  !InfinGroups.limited(g)&&!g.outbounds.length&&!g.evaluateBeforeUse&&!g.noAlert).map(g=>[g.tag,'REGEX('+g.filter+')']))
}
function spGroupLines(state,inline){
 return state.groups.filter(g=>!inline.has(g.tag)).map(g=>spGroupLine(g,state))
}
function spRuleLines(state,inline){
 const p=state.policy,alias=state.groups.find(g=>g.sourceTag==='PROXY')?.tag
 const target=t=>spField(alias&&alias===t?'PROXY':inline.get(t)||t)
 const lines=p.rules.map(r=>{
  const flags=[r.noResolve?'no-resolve':'',r.extended?'extended-matching':'',r.preMatch?'pre-matching':''].filter(Boolean)
  const dest=r.rejectMethod==='drop'?'REJECT-DROP':r.rejectMethod==='no-drop'?'REJECT-NO-DROP':target(r.target)
  const match=spCondition({...r,noResolve:false,extended:false},state)
  return (r.enabled?'':'# ')+[match,dest,...flags].join(',')+spNotice(r.notice)
 })
 lines.push('FINAL,'+target(p.final)+(p.dnsFailed?',dns-failed':'')+spNotice(p.finalNotice))
 return lines
}
function spSection(raw,section,rows){
 const lines=raw.split(/\r\n?|\n/)
 const start=lines.findIndex(t=>t.trim().toLowerCase().split(']')[0]==='['+section.toLowerCase())
 if(start<0)return rows.length?(raw.trimEnd()+'\n\n['+section+']\n'+rows.join('\n')).trimStart():raw
 let end=start+1
 const kept=[]
 while(end<lines.length&&!lines[end].trimStart().startsWith('[')){
  const line=lines[end++]
  if(/^\s*(?:;|#|\/\/)/.test(line))kept.push(line)
 }
 if(!rows.length)return [...lines.slice(0,start),...kept,...lines.slice(end)].join('\n')
 return [...lines.slice(0,start+1),...kept,...rows,...(end<lines.length?['']:[]),...lines.slice(end)].join('\n')
}
function spHashes(state){
 const {rules,final,finalNotice,dnsFailed}=state.policy
 const groups=state.groups.map(({externalTags,proxyTags,default:pick,...rest})=>rest.type==='selector'?rest:{...rest,default:pick})
 return {groups:sourceStamp(groups),rules:sourceStamp([rules,final,finalNotice,dnsFailed])}
}
function spSelection(state){
 const {picked,auto,dynamic,studioGlobal,studioRules}=state
 return {pick:{picked,auto,dynamic},global:studioGlobal,rules:studioRules,mode:state.mode,
  exits:state.groups.filter(g=>g.type==='selector'&&g.default).map(g=>[g.tag,g.default])}
}
function spCurrent(state){
 const inline=spInlineTargets(state)
 const raw=spNeedsNative(state)?spNativeRaw(state):
  spSection(spSection('','Proxy Group',spGroupLines(state,inline)),'Rule',spRuleLines(state,inline))
 return {name:spDefaultName(state),format:'local',raw,hash:spHashes(state),...spSelection(state)}
}
function spLibrary(state=model){
 return state.strategyFiles?{files:state.strategyFiles,index:state.activeStrategy}:{files:[spCurrent(state)],index:0}
}
// Only rewrite sections the visual editor actually changed. A node refresh,
// selector pick or appearance change must not reformat imported source text.
function studioProfilesSync(state){
 const file=state.strategyFiles?.[state.activeStrategy]
 if(!file)return
 const hash=spHashes(state)
 if(file.hash&&(file.hash.groups!==hash.groups||file.hash.rules!==hash.rules)){
  if(file.raw.trimStart().startsWith('{'))file.raw=spNativeRaw(state)
  else{
   const inline=spInlineTargets(state),groupsChanged=file.hash.groups!==hash.groups
   const hadRegex=/,\s*["']?REGEX\(/i.test(file.raw)
   if(groupsChanged)file.raw=spSection(file.raw,'Proxy Group',spGroupLines(state,inline))
   if(file.hash.rules!==hash.rules||groupsChanged&&hadRegex)file.raw=spSection(file.raw,'Rule',spRuleLines(state,inline))
  }
 }
 Object.assign(file,{hash},spSelection(state))
}

// Lossless fallback for pre-existing local policies with no Surge equivalent
// (disabled rules or custom scheduling).
function spNativeRaw(state){
 const {rules,final,finalNotice,dnsFailed}=state.policy
 const groups=state.groups.map(({externalTags,proxyTags,...g})=>g)
 return JSON.stringify({kind:'infin-strategy-v1',groups,rules,final,finalNotice,dnsFailed},null,2)
}
function spNeedsNative(state){
 return state.groups.some(g=>g.type==='smart'&&!g.scheduled||
  ['urltest','fallback','load-balance'].includes(g.type)&&!g.onDemand||g.proxyScope||g.externalId)||
   state.policy.rules.some(r=>!r.enabled)
}
function spReadNative(raw,base){
 let body
 try{body=JSON.parse(raw)}catch{issue('请检查策略 JSON 格式。')}
 if(body?.kind!=='infin-strategy-v1'||!Array.isArray(body.groups)||!Array.isArray(body.rules)||typeof body.final!=='string')issue('需要完整的 infin 策略文件。')
 const {groups,rules,final,finalNotice,dnsFailed}=body
 const next=JSON.parse(JSON.stringify({...base,groups,policy:{...base.policy,rules,final,finalNotice,dnsFailed}}))
 try{
  const {configTag,mapReferences}=InfinGroups
  if(next.groups.some(g=>configTag(g.tag)==='Global')){
   for(const g of next.groups){
    g.tag=configTag(g.tag)
    mapReferences(g,configTag)
   }
   for(const r of next.policy.rules)r.target=configTag(r.target)
   next.policy.final=configTag(next.policy.final)
  }
  validateProfile(next)
  next.groups=sourceMembers(next.profiles,next.groups)
  return next
 }catch{issue('请检查策略组、规则及引用的线路。')}
}
function spPrepare(state,files,index,downloads=new Map()){
 const file={...files[index]},raw=file.raw
 spCheckText(raw)
 if(!raw.trim())issue('请先填写策略内容。')
 const {finalNotice,dnsFailed,...policy}=state.policy
 const base={...state,profiles:state.profiles.filter(p=>!p.strategyOwned),groups:[],auto:false,dynamic:'',picked:'',
  policy:{...policy,final:'PROXY',rules:[],ruleSets:policy.ruleSets.filter(s=>!s.strategyOwned)}}
 let next,batch
 if(raw.trimStart().startsWith('{'))next=spReadNative(raw,base)
 else{
  if(!/^\s*\[\s*(?:proxy\s+group|rule)\s*\]/im.test(raw))issue('请提供 [Proxy Group] 或 [Rule] 策略段。')
  batch=completeProfile(raw,downloads,Date.now(),null,base,true)
  for(const p of batch.updates)p.strategyOwned=true
  for(const s of batch.newSets)s.strategyOwned=true
  next=importModel(batch,'',false,false,false,false,false,base)
 }
 // Keep independent per-file selections. Only valid member names may be
 // restored after a subscription has changed.
 const tags=list(next).map(n=>n.tag)
 const exits=new Map(file.exits)
 if(exits.size){
  const built=InfinGroups.build(next.groups,tags,list(next).map(n=>n.node))
  for(const g of next.groups){
   const name=exits.get(g.tag)
   if(g.type==='selector'&&name&&built.find(o=>o.tag===g.tag)?.outbounds?.includes(name))g.default=name
  }
 }
 const global=InfinGroups.globalTag(next.groups)
 const local=next.groups.find(g=>g.sourceTag==='PROXY')?.tag
 const choices=proxyMembers(next,tags)
 function selected(v,fallback){
  const dynamic=Object.hasOwn(dynamicLabels,v?.dynamic)?v.dynamic:''
  return {picked:choices.includes(v?.picked)?v.picked:fallback||tags[0]||'',auto:!dynamic&&v?.auto===true,dynamic}
 }
 next.mode=state.mode
 next.studioRules=selected(file.mode===1?file.rules:file.pick,local)
 next.studioGlobal=global?selected(null,global):selected(file.mode===1?file.pick:file.global,local)
 Object.assign(next,next.mode===1?next.studioGlobal:next.studioRules)
 currentModel(next);selectionPlan(next)
 Object.assign(file,{hash:spHashes(next)},spSelection(next))
 next.strategyFiles=files.slice();next.strategyFiles[index]=file
 next.activeStrategy=index
 studioProfilesValidate(next)
 return {next,batch}
}
function spFileList(draft){
 const {files,index}=spLibrary(),all=files.slice()
 const n=draft.index<0?all.length:draft.index
 spCheckText(draft.raw)
 const name=spFileName(draft.name)
 if(all.some((f,i)=>i!==n&&f.name.toLowerCase()===name.toLowerCase()))issue('已有同名文件，请给这个版本换个名称。')
 const url=draft.format==='url'?validateURL(draft.url):''
 const original=all[n]
 if(original&&original.raw!==draft.baseRaw)issue('文件在编辑期间已改变，请另存副本。')
 all[n]={...(original||draft.selection||{}),name,format:draft.format,url,raw:draft.raw}
 return {files:all,index:n,active:index===n}
}
function spSize(next){
 if(nativeWindows&&!lockKey&&!vaultBlob&&new TextEncoder().encode(JSON.stringify(deskWindowsRecord(next))).length>8*1048576)issue('工作区超过 Windows 本机存储上限，请缩小文件。')
}
function spGuard(){
 if(busy||switchingGroup||refreshing.size||desktop&&deskSaving)issue('正在保存或刷新，请稍后再试。')
 if(vaultBlob&&!lockKey)issue('请先解锁工作区。')
 if(desktop&&!deskReady())issue('本机存储不可用，请先恢复本机配置。')
}
async function spSaveFiles(files,index){
 spGuard()
 const previous=model,next={...model,strategyFiles:files,activeStrategy:index}
 studioProfilesValidate(next);spSize(next)
 const generation=rev
 if(nativeWindows&&!lockKey&&!vaultBlob){
  await deskQueueWindows(generation,()=>deskWriteWindows(deskWindowsRecord(next)))
  if(rev!==generation||model!==previous)issue('工作区已变化，请重新检查。')
  model=next;rev++;deskWriteError=false
 }else{
  model=next
  try{
   const ok=await save()
   if(ok===false||desktop&&deskWriteError)issue('本机保存失败，已保留原有配置。')
  }catch(e){if(model===next)model=previous;throw e}
 }
 spEdit=null;render();if(typeof window!=='undefined')window.scrollTo(0,0)
 say(!desktop&&!lockKey?'已保存到当前会话，当前策略不变':'已保存，当前策略不变')
}
function spCounts(raw){
 if(raw.trimStart().startsWith('{')){
  try{const v=JSON.parse(raw);return {groups:v.groups.length,rules:v.rules.length+1}}catch{return {groups:0,rules:0}}
 }
 let section='',groups=0,rules=0
 for(const t of raw.split(/\r\n?|\n/)){
  const v=t.trim()
  if(!v||/^(#|;|\/\/)/.test(v))continue
  if(v[0]==='['){section=v.toLowerCase().split(']')[0];continue}
  if(section==='[proxy group'&&v.includes('='))groups++
  if(section==='[rule'&&v.includes(','))rules++
 }
 return {groups,rules}
}
function spStats(raw){
 const {groups,rules}=spCounts(raw)
 return groups+' 个策略组 · '+rules+' 条规则'
}

function spBadge(index){
 return '<span class="sp-badge sp-tint'+index%3+'" aria-hidden="true"><svg viewBox="0 0 48 50"><path d="M9 3h19l11 11v29a4 4 0 0 1-4 4H9a4 4 0 0 1-4-4V7a4 4 0 0 1 4-4" fill="var(--paper)" stroke="currentColor" stroke-width="1.2"/><path d="M28 3v8q0 3 3 3h8" stroke="currentColor" fill="currentColor" fill-opacity=".15"/><circle cx="28" cy="24" r="5" fill="var(--sp-sun)"/><path d="M6 35l10-12 10 12 6-4 6 4v8q0 3-3 3H9q-3 0-3-3" fill="currentColor" opacity=".45"/><path d="M6 39l10-4 6 3 8-4 8 5v4q0 3-3 3H9q-3 0-3-3" fill="currentColor"/></svg></span>'
}
function studioProfilesPage(){
 if(spEdit)return spEditorPage(spEdit)
 const {files,index}=spLibrary()
 const rows=files.map((f,n)=>{
  const label=f.format==='url'?'URL 导入':f.format==='file'?'本地导入':'本地编辑'
  const active=n===index
  const button=active?'<span class="sp-on">'+i('check',16)+'使用中</span>':mini('sp-use:'+n,'启用','','sp-switch')
  return '<div class="sp-item">'+spBadge(n)+'<div class="sp-label"><h3>'+esc(f.name)+'</h3><small>'+label+' · '+esc(spStats(f.raw))+'</small></div><div class="sp-status">'+button+'</div><div class="sp-actions">'+mini('sp-copy:'+n,'另存副本','copy','sp-link')+mini('sp-edit:'+n,'编辑源文件','pencil','sp-soft')+'</div></div>'
 }).join('')
 return '<section class="sp-page"><div class="sp-bar">'+mini('sp-back','返回策略组','chevron-left','sp-link')+'<span class="sp-fill"></span>'+
  mini('sp-new:url','URL 导入','globe','sp-link')+mini('sp-new:file','文件导入','file-text','sp-link')+mini('sp-new:local','新建配置','plus','primary')+
  '</div>'+rows+'<div class="sp-foot">'+i('layers',16)+'切换文件会同时切换策略组和分流规则，订阅保持不变。</div></section>'
}
function spEditorPage(d){
 const adding=d.index<0&&!d.copy,on=d.index===spLibrary().index
 const fmt=adding?'<div class="sp-modes">'+[['url','URL 导入'],['file','文件导入'],['local','空白新建']].map(([key,title])=>mini('sp-origin:'+key,title,'',d.format===key?'sp-current':'sp-link')).join('')+'</div>':
  d.copy?'':mini('sp-duplicate','另存副本','copy','sp-link')
 const inputURL=d.format==='url'?'<div class="sp-source"><label><span>来源 URL</span><input name="url" type="url" value="'+esc(d.url)+'" placeholder="https://example.org/policy.conf" autocomplete="off" spellcheck="false"></label>'+mini('sp-load','读取','refresh-cw','sp-soft')+'</div>':''
 const inputFile=d.format==='file'&&adding?'<label class="sp-input"><span>选择文件</span><input name="file" type="file" accept=".conf,.ini,.txt,.json,text/plain"></label>':''
 const status=on?'保存会更新当前策略。':d.copy?'保留原文件，另存为独立版本。':'仅保存不会切换当前策略。'
 return '<section class="sp-page sp-editor"><div class="sp-bar">'+mini('sp-cancel','全部配置','chevron-left','sp-link')+'<span class="sp-fill"></span>'+(adding?'':mini('sp-export','导出文件','download','sp-link'))+fmt+'</div>'+
  '<label class="sp-input"><span>文件名</span><input name="name" type="text" maxlength="115" autocomplete="off" spellcheck="false" value="'+esc(d.name)+'" placeholder="例如 日常分流.conf"></label>'+inputURL+inputFile+
  '<div class="sp-sourcebox"><div class="sp-tools">'+i('file-text',15)+'<b>源文件</b><small data-sp-stats>'+esc(spStats(d.raw))+'</small><span class="sp-fill"></span>'+
  (adding?mini('sp-example','填入示例','','sp-link'):'')+mini('sp-regex','节点正则','','sp-link')+mini('sp-check','检查','check','sp-link')+'</div>'+
  '<textarea name="raw" aria-label="策略源文件" spellcheck="false" autocomplete="off" rows="13" maxlength="1048576" placeholder="'+esc(spSample)+'">'+esc(d.raw)+'</textarea></div>'+
  '<div class="sp-bottom"><span class="sp-note" role="status">'+esc(status)+'</span><button type="button" class="work-btn sp-link" data-act="sp-locate" hidden>定位到行</button>'+mini('sp-cancel','取消','','sp-link')+
  (on?mini('sp-save','保存修改','','primary'):mini('sp-store','仅保存','','sp-soft')+mini('sp-save','保存并启用','','primary'))+'</div></section>'
}
function spMessage(text,error=false){
 const target=$('.sp-note')
 if(!target){say(text);return}
 target.classList.toggle('sp-error',error)
 target.textContent=text
 const locate=$('.sp-editor [data-act=sp-locate]')
 if(locate){
  const line=error&&/^第 (\d+) 行/.exec(text)
  locate.hidden=!line
  if(line)locate.dataset.line=line[1]
 }
}
function spLocate(){
 const n=Number($('.sp-editor [data-act=sp-locate]').dataset.line)
 const area=$('.sp-editor [name=raw]'),lines=area.value.split('\n')
 if(!lines[n-1])return
 const start=lines.slice(0,n-1).reduce((v,s)=>v+s.length+1,0)
 area.focus()
 area.setSelectionRange(start,start+lines[n-1].length)
 area.scrollTop=(n-1)*parseFloat(getComputedStyle(area).lineHeight)-area.clientHeight/3
}
function spInsertRegex(){
 const area=$('.sp-editor [name=raw]')
 if(area.value.trimStart().startsWith('{'))return spMessage('JSON 策略请在组的 filter 字段填写节点名正则。',true)
 const {selectionStart:start,selectionEnd:end}=area
 const selection=area.value.slice(start,end)
 const seed=/^REGEX\((.*)\)$/i.exec(selection)?.[1]||'日本|新加坡|🇯🇵|🇸🇬|^(JP|SG)[- _]'
 const tags=list().map(row=>row.tag)
 const form=openDialog('节点名正则',input('pattern','匹配已启用订阅中的节点',seed,'maxlength="128" spellcheck="false"')+
  note('用 | 分隔多个地区，忽略大小写。Smart 会从匹配节点中选路，订阅更新后自动重新匹配。')+
  '<p class="sp-match" role="status"></p>'+note('在 [Rule] 中选中要替换的节点名，或将光标放在出口位置。示例　FINAL,REGEX(日本|新加坡)'),data=>{
   const pattern=data.get('pattern').trim()
   try{InfinGroups.regexMembers(pattern,tags)}catch(e){issue(e.message)}
   const token=spField('REGEX('+pattern+')')
   area.setRangeText(token,start,end,'end')
   area.dispatchEvent(new Event('input',{bubbles:true}))
   form.closest('dialog').addEventListener('close',()=>area.focus(),{once:true})
  },'插入到光标处')
 const result=form.querySelector('.sp-match')
 const preview=()=>{
  try{
   const matched=InfinGroups.regexMembers(form.elements.pattern.value.trim(),tags)
   result.textContent='匹配 '+matched.length+' 个节点 · '+matched.slice(0,6).join('、')+(matched.length>6?'…':'')
  }catch(e){result.textContent=e.message}
 }
 form.elements.pattern.oninput=preview
 preview()
}
function spDisabled(flag){
 const page=$('.sp-page')
 if(!page)return
 for(const node of page.querySelectorAll('button,input,textarea'))node.disabled=flag
}
function spShow(draft=null){
 spOpen=true;spEdit=draft;tab=3
 render()
 window.scrollTo(0,0)
}
function spNew(format){
 return {index:-1,format,raw:'',name:'',url:'',dirty:false}
}
function spCopy(file){
 const {files}=spLibrary()
 const ext=/\.json$/i.test(file.name)?'.json':'.conf'
 const base=(file.name||'新策略').replace(/\.(conf|txt|ini|json)$/i,'').slice(0,88)
 let count=1,name
 do{name=base+' 副本'+(count===1?'':' '+count)+ext;count++}while(files.some(f=>f.name===name))
 const {exits,pick,global,rules,mode}=file
 spShow({...spNew('local'),copy:true,name,raw:file.raw,dirty:true,selection:{exits,pick,global,rules,mode}})
 const field=$('.sp-editor [name=name]')
 field.focus({preventScroll:true});field.setSelectionRange(0,name.length-ext.length)
}
function spFill(d,raw,name=''){
 spCheckText(raw)
 const update=()=>{
  if(d!==spEdit)return
  d.raw=raw;d.dirty=true
  if(name)d.name=name.slice(0,110)
  spShow(d)
 }
 if(d.raw.trim()&&d.raw!==raw)confirmAction('替换编辑内容','将替换当前输入，已保存的源文件保持不变。',update,'替换')
 else update()
}
function studioProfilesReady(){
 if(tab!==3){studioProfilesLeave();return}
 const page=$('.sp-editor'),d=spEdit
 if(!page||!d)return
 page.querySelector('[name=raw]').value=d.raw
 page.oninput=e=>{
  const el=e.target
  if(!['raw','name','url'].includes(el.name))return
  d[el.name]=el.value;d.dirty=true;spMessage('')
  if(el.name==='raw')page.querySelector('[data-sp-stats]').textContent=spStats(d.raw)
 }
 const file=page.querySelector('[name=file]')
 if(file)file.onchange=async()=>{
  const original=file.files[0]
  if(!original)return
  if(original.size>1048576){spMessage('单份文件不能超过 1 MiB。',true);return}
  spPending=true;spDisabled(true)
  try{
   const raw=await original.text()
   if(spEdit===d)spFill(d,raw,original.name)
  }catch(error){if(spEdit===d)spMessage(problem(error),true)}
  finally{spPending=false;spDisabled(false)}
 }
}

function spReadGrant(requests){
 if(!requests.length)return Promise.resolve(true)
 return new Promise(resolve=>{
  let approved=false
  const form=openDialog('读取外部来源',requestList(requests),data=>{
   if(!data.has('grantSources'))issue('请先确认读取上列外部来源。')
   approved=true
  },'读取')
  form.closest('dialog').addEventListener('close',()=>resolve(approved),{once:true})
 })
}
async function spActivate(files,index,check=false){
 spGuard()
 const previous=model,generation=rev,editor=spEdit
 const active=stat.running?stat.pid:0
 const assertCurrent=()=>{
  if(!spOpen||editor!==spEdit||previous!==model||generation!==rev||active!==(stat.running?stat.pid:0))issue('配置或运行状态已变化，请重新检查。')
 }
 const file=files[index],raw=file.raw
 spCheckText(raw)
 const {requests}=raw.trimStart().startsWith('{')?{requests:[]}:profileReferences(raw)
 if(!await spReadGrant(requests))return
 assertCurrent()
 if(requests.length)spMessage('正在读取外部来源…')
 const downloads=await downloadSources(requests)
 assertCurrent()
 const {next,batch}=spPrepare(previous,files,index,downloads)
 const warnings=[]
 if(batch?.ignored.length)warnings.push('不支持的配置段仅保留原文。')
 if(batch?.dnsProfile?.text||batch?.smartProbe)warnings.push('保留当前 DNS 和测速设置。')
 if(batch?.notes?.length)warnings.push(...batch.notes.slice(0,3))
 const summary='已识别 '+next.groups.length+' 个策略组、'+(next.policy.rules.length+1)+' 条规则'
 if(check){
  const filters=batch?.added.filter(g=>g.filter&&g.filter!=='.*')||[]
  const matched=filters.slice(0,4).map(g=>g.tag+' 匹配 '+batch.resolved.find(v=>v.tag===g.tag).outbounds.length+' 个节点')
  spMessage([summary,...matched,...warnings].join(' · '));return
 }
 spSize(next)
 const commit=async data=>{
  assertCurrent()
  await applyPrepared(next,data,active,null,'策略文件「'+file.name+'」')
  if(model===next)spShow()
 }
 if(active||warnings.length||requests.length){
  const {allowTun,allowSystemProxy}=importRuntime(next)
  const info=note('将启用「'+file.name+'」。'+summary+'。')+warnings.map(note).join('')+
   (active?note('应用时会重新启动内核，当前连接会短暂中断。')+
    (allowTun?checked('tun','确认继续使用 TUN'): '')+(allowSystemProxy?checked('sys','确认继续使用系统代理'):''):'')
  openDialog('启用策略配置',info,commit,active?'确认并应用':'确认启用')
 }else await commit(new FormData())
}
async function studioProfilesAction(action,arg){
 if(spPending)return
 const d=spEdit,index=Number(arg)
 if(action==='sp-export'&&d){
  spCheckText(d.raw)
  if(!d.raw.trim())issue('源文件为空。')
  const raw=d.raw,name=raw.trimStart().startsWith('{')?'infin-strategy.json':'infin-strategy.conf'
  confirmAction('导出策略文件','将导出编辑框中的完整原文，可能包含节点凭据和私有链接。请妥善保管。',()=>download(name,raw),'选择保存位置')
  return
 }
 if(action==='sp-back'){studioProfilesLeave();render();return}
 if(action==='sp-cancel'){
  if(d?.dirty)confirmAction('放弃修改','返回后将放弃尚未保存的编辑。',()=>spShow(),'放弃修改')
  else spShow()
  return
 }
 if(action==='sp-list'){spShow();return}
 if(action==='sp-new'){spShow(spNew(arg));return}
 if(action==='sp-origin'&&d){
  if(arg===d.format)return
  const drafts=d.drafts||{}
  const {drafts:unused,...current}=d
  drafts[d.format]=current
  spShow({...spNew(arg),name:d.name,...drafts[arg],drafts,dirty:d.dirty});return
 }
 if(action==='sp-duplicate'&&d){spCopy(d);return}
 if(action==='sp-example'&&d){spFill(d,spSample,d.name||'分流示例.conf');return}
 if(action==='sp-regex'&&d)return spInsertRegex()
 if(action==='sp-locate'&&d)return spLocate()
 if(action==='sp-edit'||action==='sp-copy'){
  const f=spLibrary().files[index]
  if(!f)return
  if(action==='sp-copy')spCopy(f)
  else spShow({...f,index,baseRaw:f.raw,dirty:false,url:f.url||''})
  return
 }
 spPending=true;spDisabled(true)
 try{
  if(action==='sp-use'){await spActivate(spLibrary().files,index);return}
  if(!d)return
  if(action==='sp-load'){
   const url=validateURL(d.url)
   spMessage('正在读取…')
   const raw=await getRemote(url,false,'infin')
   if(d===spEdit)spFill(d,raw,d.name||new URL(url).hostname+'.conf')
   return
  }
  if(action==='sp-check'){
   const entry=spFileList({...d,format:'local',name:d.name||'未命名策略.conf'})
   await spActivate(entry.files,entry.index,true);return
  }
  if(action==='sp-save'||action==='sp-store'){
   const entry=spFileList(d)
   if(action==='sp-store'&&!entry.active)await spSaveFiles(entry.files,spLibrary().index)
   else await spActivate(entry.files,entry.index)
  }
 }catch(e){spMessage(problem(e),true)}
 finally{spPending=false;spDisabled(false)}
}

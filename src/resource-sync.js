// A refresh operates on an isolated candidate. Any concurrent edit (including
// an edited feed URL or a switch to another vault) invalidates the response.
function scheduledSet(s){
 return !!s?.url&&['surge','domains'].includes(s.format)&&Number.isInteger(s.seconds)&&s.seconds>=60&&s.seconds<=2592000
}
function scheduleInterval(p){return 1000*(Number.isInteger(p.seconds)?p.seconds:p.period*60)}
function nextSourceCheck(p){
 const ok=Number(p.at)||0,failed=Number(p.failedAt)||0
 const wait=scheduleInterval(p)
 // Retry a failed long-period feed at most hourly. Keep the independent
 // backoff of each failing feed across restarts.
 const backoff=Math.min(wait,3600000,60000*(2**Math.min(6,Math.max(0,(p.failures||1)-1))))
 return Math.max(Math.min(ok,Date.now())+wait,Math.min(failed,Date.now())+backoff,(lastFetch.get(p)||0)+Math.min(wait,60000))
}
function failSource(p,reason){
 p.error=reason;p.failedAt=Date.now()
 p.failures=Math.min(20,(p.failures||0)+1)
}
function overridesFor(p,nodes,notes=[]){
 if(!p?.overrides?.length)return nodes
 const byOld=new Map(p.overrides.map(o=>[o.source,o.node]))
 const result=nodes.map(node=>{
  const own=byOld.get(node.tag)
  if(!own)return node
  byOld.delete(node.tag);return own
 })
 result.push(...byOld.values())
 if(new Set(result.map(n=>n.tag)).size!==result.length)issue('刷新后与本机改名节点重名，请先调整本机覆盖。')
 notes.push('保留 '+p.overrides.length+' 个手工编辑的节点。'+(byOld.size?'其中 '+byOld.size+' 个已从来源消失。':''))
 return result
}
function editSourceNode(p,index,node){
 const previous=p.nodes[index]
 if(!previous||!node)issue('节点已变化，请重新打开。')
 if(p.nodes.some((n,i)=>i!==index&&n.tag===node.tag))issue('本组已有同名节点。')
 const next={...p,nodes:p.nodes.map((n,i)=>i===index?node:n)}
 if(p.url||p.importedLocal){
  const rows=[...(p.overrides||[])],i=rows.findIndex(o=>o.node.tag===previous.tag)
  const entry={source:rows[i]?.source||previous.tag,node}
  if(i===-1)rows.push(entry);else rows[i]=entry
  next.overrides=rows
 }
 return next
}
// Map the current strategy text back to its model. A visual edit may have
// moved rows since import, so stored sourceLine alone is not authoritative.
function sourceReferenceLines(file){
 const groups=new Map(),rules=[]
 let final
 if(file?.raw&&!file.raw.trimStart().startsWith('{')){
  const sections=InfinProxyProfile.sections(file.raw)
  for(const {line,n} of sections.get('rule')||[]){
   if(/^FINAL\s*,/i.test(line))final=n
   else rules.push(n)
  }
  for(const {line,n} of sections.get('proxy group')||[]){
   const name=InfinGroups.configFields(line)[0].name
   groups.set(InfinGroups.configTag(name),n)
  }
 }
 return {groups,rules,final}
}
// Subscriptions can be replaced when global or direct mode has temporarily
// bypassed routing. Validate the saved rules too, before any source is changed.
function checkSourceReferences(profiles,state=model){
 const rows=list({profiles}),tags=rows.map(r=>r.tag)
 if(tags.length>5000)issue('启用的节点总数不能超过 5000。')
 const targets=new Set(['PROXY','DIRECT','REJECT',...tags,...state.groups.map(g=>g.tag)])
 const empty=new Map(),missing=new Map()
 for(const g of state.groups)if(g.ruleRegex&&!InfinGroups.filterNodes(g.filter,tags).length)empty.set(g.tag,g.filter)
 const file=state.strategyFiles?.[state.activeStrategy]
 let lines
 const source=()=>lines??=sourceReferenceLines(file)
 const at=n=>Number.isSafeInteger(n)&&n>0?'第 '+n+' 行 ':''
 // Never copy a source URL, raw rule line, notification or proxy parameters
 // into a persisted diagnostic, even when a label looks like a credential.
 const label=v=>/(:\/\/|(?:token|pass(?:word)?|secret|api[_-]?key)\s*[=:])/i.test(v)?'已隐藏':String(v).replace(/[\u0000-\u001f\u007f\u202a-\u202e\u2066-\u2069]/g,'').slice(0,128)
 function reference(name,describe){
  if(!name||targets.has(name)&&!empty.has(name))return
  if(!missing.has(name))missing.set(name,new Set())
  const refs=missing.get(name)
  if(missing.size<=5&&refs.size<3)refs.add(describe())
 }
 function rule(r,index,lineIndex){
  reference(r.target,()=>{
   const mod=r.origin==='module'
   const n=mod?r.sourceLine:source().rules[lineIndex]??(!file?r.sourceLine:0)
   const where=(mod?'模块「'+label(r.moduleName)+'」':'')+(at(n)||'第 '+(index+1)+' 条规则 ')
   const domain=/^domain(?:_suffix|_keyword|_wildcard)?$/.test(r.type)&&/^[\p{L}\p{N}.*_-]+$/u.test(r.value)
   return where+label(r.type).toUpperCase().replaceAll('_','-')+(domain?' '+label(r.value):'')
  })
 }
 let lineIndex=0
 state.policy.rules.forEach((r,index)=>{if(r.enabled)rule(r,index,lineIndex++)})
 reference(state.policy.final,()=>at(source().final)+'FINAL')
 for(const g of state.groups){
  const group=()=>at(source().groups.get(g.sourceTag||g.tag))+'策略组「'+label(g.sourceTag||g.tag)+'」'
  for(const tag of g.outbounds)reference(tag,group)
  reference(g.underlyingProxy,()=>group()+' 前置代理')
 }
 for(const {tag,node} of rows)reference(node.detour,()=>'节点「'+label(tag)+'」的前置代理')
 if(state.modules?.some(m=>m.enabled)){
  // Allow the parser to resolve both removed members and newly restored ones.
  const known=[...targets,...list(state).map(row=>row.tag)]
  const policy=moduleTry(()=>InfinModules.compose(state.policy,state.modules,known,modulePlatform()))
  policy.rules.filter(r=>r.origin==='module').forEach(rule)
 }
 if(missing.size){
  const details=Array.from(missing).slice(0,5).map(([name,refs])=>{
   const what=empty.has(name)?'正则「'+label(empty.get(name))+'」未匹配到节点':'「'+label(name)+'」'
   return what+'（'+Array.from(refs).join('、')+'）'
  })
  const more=missing.size>5?'，另有 '+(missing.size-5)+' 项':''
  const scope=file?'「'+label(file.name)+'」 · ':''
  issue('缺少节点 · '+scope+details.join('、')+more+'。已保留原订阅，请先修改策略或启用含所需节点的订阅。','missing_node')
 }
 return {tags,targets}
}
function checkedSourceProfiles(profiles){
 const {tags,targets}=checkSourceReferences(profiles)
 let origins
 const groups=sourceMembers(profiles,model.groups).map(g=>{
  // A manual selection from a filter is a preference, not a fixed member.
  if(g.type==='selector'&&g.default&&!targets.has(g.default)&&(g.filter||g.includeAll||g.includes||g.externalId)){
   if(g.includes&&g.default.includes(' (via ')){
    origins??=InfinGroups.originTags(model.groups,list().map(row=>row.tag))
    if(targets.has(origins.get(g.default)))return g
   }
   return {...g,default:g.outbounds[0]||''}
  }
  return g
 })
 const candidate={...model,profiles,groups}
 if(tags.length||candidate.mode===2){
  if(!proxyMembers(candidate,tags).includes(candidate.picked))candidate.picked=tags[0]||''
  currentModel(candidate);selectionPlan(candidate)
 }else if(groups.length)issue('策略组仍引用此来源，不能禁用或移除。')
 return candidate
}
function checkedSourceProfile(p,next){
 return checkedSourceProfiles(p?model.profiles.map(old=>old===p?next:old):model.profiles.concat(next))
}
function refreshedProfile(p,decoded,reset=false,source){
 const notes=[],original=decoded
 if(p.externalPrefix||p.externalRelay||p.proxyAlias)decoded=sourceOptions(decoded,p)
 let nodes=decoded.outbounds
 if(p.sourceID){
  const occupied=new Set(list().filter(v=>model.profiles[v.j]!==p).map(v=>v.tag))
  nodes=scopedNodes(decoded,occupied,notes,true)
 }
 const next={...p,format:decoded.format,nodes:reset?nodes:overridesFor(p,nodes,notes)}
 const previous=new Map(p.nodes.filter(n=>n.detour).map(n=>[n.tag,n.detour]))
 if(!reset&&next.nodes.some(n=>previous.has(n.tag)&&n.detour!==previous.get(n.tag)))issue('来源变更了节点的前置代理。请重新预览完整配置。')
 if(reset)delete next.overrides
 // Commit the source and the nodes together, only after a successful refresh.
 // Object.assign in refresh() also needs an explicit false to release a local edit.
 if(typeof studioSubSource==='function'){
  if(reset)next.sourceEdited=false
  studioSubSource(next,source,original)
 }
 resourcesChangedAt(next,p,Date.now(),nodes)
 return checkedSourceProfile(p,next)
}
function sourceRefreshGuard(p,isRule,automatic){
 const owner=model,generation=rev,stored=JSON.stringify(p)
 return ()=>{
  const rows=isRule?model.policy.ruleSets:model.profiles
  if(owner!==model||generation!==rev||!rows.includes(p)||stored!==JSON.stringify(p)||
    automatic&&!(isRule?scheduledSet(p):deskScheduled(p))||studioDesktop&&deskEditing()||
    automatic&&!inlineWindows&&(busy||document.querySelector('dialog[open]'))){
   lastFetch.delete(p)
   if(!automatic)say('配置正在编辑或已变化，请保存后重新刷新。')
   return true
  }
  return false
 }
}
async function checkSourceModel(next){
 const plan=importRuntime(next)
 // Never grant a new desktop permission from a timer. The core's check
 // command validates only and opens no traffic listeners.
 if(token&&stat.available&&!plan.allowTun&&!plan.allowSystemProxy)await api('check',plan)
 return plan
}
function resourceSummary(item){
 let detail=item.changedAt?' · 内容变更 '+when(item.changedAt):''
 if(item.changes)detail+=' · 更新 '+item.changes+' 次'
 if(item.overrides?.length)detail+=' · 本机覆盖 '+item.overrides.length+' 个'
 if(item.failedAt)detail+=' · '+when(item.failedAt)+' 失败，沿用上次结果'
 return detail
}
function sourceFailureDetail(p){
 return typeof p.error==='string'&&/^(?:缺少节点|节点从 \d+ 个减少至 \d+ 个。)/.test(p.error)?p.error:''
}
async function commitRuleUpdate(p,label,next,plan){
  // Only an explicitly imported, safe rules-only delta can go live from a
  // timer. The host enforces the same PID and *forbids* restart on this path.
  const hot=token&&!readIssues.status&&stat.running&&stat.enhanced&&stat.pid&&!dirty&&model.mode===0&&
   !next.policy?.smartDNS&&!plan.allowTun&&!plan.allowSystemProxy&&!busy&&!switchingGroup&&p.live===true
  if(hot){
   const pid=stat.pid
   busy=true
   try{
    const nativeStore=nativeWindows&&!lockKey&&!vaultBlob
    const result=nativeStore?
     await api('desktop/apply',{record:deskWindowsRecord(next),expectedPID:pid,hotOnly:true}):
     await api('start',{...plan,expectedPID:pid,hotOnly:true,...(serverMode?{model:next}:{})})
    if(!result?.running||result.pid!==pid)issue('运行状态已变化。')
    model=next;stat=result;dirty=false
    if(nativeStore){rev++;deskWriteError=false}else await save()
    say('已更新「'+label+'」，现有连接保持原路径。')
   }finally{busy=false}
   render()
  }else{
   model=next;markChanged('「'+label+'」已更新。'+(stat.running?'应用后生效。':'下次启动生效。'))
  }
}
function scheduledModule(rec){
 return !!(rec?.enabled&&rec.url&&Number.isInteger(rec.period)&&rec.period>=1&&rec.period<=43200)
}
async function refreshModule(p){
 if(!scheduledModule(p)||refreshing.has(p))return
 const owner=model,generation=rev,original=JSON.stringify(p),pid=stat.running?stat.pid:0
 const stale=()=>owner!==model||generation!==rev||original!==JSON.stringify(p)||!model.modules?.includes(p)||
  (stat.running?stat.pid:0)!==pid||busy||studioDesktop&&deskEditing()||!inlineWindows&&document.querySelector('dialog[open]')
 const label=InfinModules.scan(p.text).name
 refreshing.add(p);lastFetch.set(p,Date.now())
 let stage='读取失败'
 try{
  const text=await getRemote(p.url,false,'infin')
  if(stale())return
  const now=Date.now()
  if(text.trim()===p.text.trim()){
   resourcesChangedAt(p,p,now,p.text)
   p.checked=now
   await save()
   if(tab===5)render()
   return
  }
  stage='内容变化，需手动核对'
  const tags=[...list(),...model.groups].map(r=>r.tag)
  const candidate=InfinModules.updateRules(model.policy,p,text,tags,modulePlatform())
  const updated=resourcesChangedAt({...candidate,checked:now},p,now,text)
  const next={...model,modules:model.modules.map(m=>m===p?updated:m)}
  stage='校验失败'
  const plan=await checkSourceModel(next)
  if(stale())return
  stage='无法创建还原点'
  if(!rememberVersion(model,next,'自动更新模块「'+label+'」前'))throw Error()
  stage='运行中更新失败'
  await commitRuleUpdate(p,label,next,plan)
 }catch{
  if(stale())return
  failSource(p,stage)
  await save()
  say('「'+label+'」'+stage+'，沿用原模块。')
  if(tab===5)render()
 }finally{refreshing.delete(p);lastFetch.delete(p)}
}
async function refreshRuleSet(p,automatic=false){
 if(!p||!['surge','domains'].includes(p.format)||!p.url||refreshing.has(p))return
 if(studioDesktop&&deskEditing()){if(!automatic)say('请先保存或取消当前规则。');return}
 const stale=sourceRefreshGuard(p,true,automatic)
 refreshing.add(p);lastFetch.set(p,Date.now())
 let stage='读取失败'
 try{
  const raw=await getRemote(p.url,false,'infin')
  if(stale())return
  stage='内容无效'
  const entries=InfinSurgeRules.readSet(raw,p.format==='domains')
  const old=p.entries
  const updated=resourcesChangedAt({...p,entries},p,Date.now(),entries)
  const changed=JSON.stringify(old)!==JSON.stringify(entries)
  if(!changed){
   resourcesChangedAt(p,p,updated.at,entries);await save()
   if(!automatic)say('规则集内容没有变化。')
   if(tab===5)render()
   return
  }
  const ruleSets=model.policy.ruleSets.map(r=>r===p?updated:r)
  const next={...model,policy:{...model.policy,ruleSets}}
  stage='校验失败'
  const plan=await checkSourceModel(next)
  if(stale())return
  rememberVersion(model,next,'更新「'+p.tag+'」前')
  stage='运行中更新失败'
  await commitRuleUpdate(p,p.tag,next,plan)
  lastFetch.delete(p)
 }catch(e){
  if(stale())return
  failSource(p,stage)
  await save()
  say('「'+p.tag+'」'+stage+'，已保留原规则。')
  if(tab===5)render()
 }finally{refreshing.delete(p)}
}

async function showResourceStatus(){
 const items=[]
 const hostOf=url=>{try{return new URL(url).host}catch{return ''}}
 function row(label,summary,detail,bad){
  return '<div class="w-split"><div class="w-grow"><b>'+esc(label)+'</b><small>'+esc(summary)+'</small><small'+(bad?' class="w-bad"':'')+'>'+esc(detail)+'</small></div></div>'
 }
 for(const p of [...model.profiles,...model.policy.ruleSets]){
  if(!p.url||['source','binary'].includes(p.format))continue
  const failed=p.failedAt&&p.error
  const kind=p.nodes?'节点 '+p.nodes.length+' 个':'文本规则 '+p.entries.length+' 条'
  items.push(row(p.name||p.tag,hostOf(p.url)+' · '+kind+' · '+(scheduleInterval(p)?'每 '+scheduleInterval(p)/1000+' 秒':'手动更新'),
   '成功 '+when(p.at)+resourceSummary(p)+(failed?' · '+(sourceFailureDetail(p)||{fake_dns:'模拟地址',doh_failed:'加密 DNS 重试失败'}[p.error]||'请检查内容和网络'):''),failed))
 }
 for(const p of model.modules||[])if(p.url){
  const status=!p.enabled?'已停用':scheduledModule(p)?'每 '+p.period+' 分钟'+(p.live?' · 允许热更新':''):'手动更新'
  items.push(row('模块 · '+InfinModules.scan(p.text).name,hostOf(p.url)+' · '+status,
   '成功 '+when(p.at||p.checked)+resourceSummary(p)+(p.failedAt?' · 请手动检查模块':'') ,!!p.failedAt))
 }
 const view=openDialog('来源与更新记录',items.join('')+note('只显示来源主机。导入的节点和文本规则保存在当前配置中，清理内核缓存不会删除这些内容。')+'<div data-cache></div>',null)
 const cache=view.querySelector('[data-cache]')
 if(!token){cache.textContent='离线模式不读取内核缓存。';return}
 async function load(remove=false){
  const data=await api('resources',undefined,remove?'DELETE':'GET')
  if(!cache.isConnected)return
  const output=[]
  for(const r of data.entries||[]){
   const good=r.at?'成功 '+when(r.at)+' · 变更 '+when(r.changedAt):'尚无有效版本'
   const version=r.sha256?' · SHA-256 '+r.sha256.slice(0,12):''
   const status=r.reason?' · '+r.reason+(r.fallback?'，已用本机缓存':'，没有可用缓存'):r.stored?' · 已缓存':' · 未能保存到磁盘'
   output.push(row(r.tag||r.host,r.host+' · '+(r.format==='source'?'JSON':'SRS')+version,good+status,r.reason||!r.stored))
  }
  const size=Math.ceil(data.bytes/1024)
  cache.innerHTML='<div class="w-import-sub">内核缓存 · '+data.files+' 项 · '+size+' KiB</div>'+
   output.join('')+note('这里列出本次运行检查过的 JSON 与 SRS。每次先校验新内容；来源异常时尝试使用上次通过校验的版本。最多保留 '+data.limit/(1<<20)+' MiB。')+
   (data.files?'<button type="button" class="work-btn danger" data-clear-cache>清空内核缓存</button>':'')
  const button=cache.querySelector('[data-clear-cache]')
  if(button)button.onclick=()=>confirmAction('清空内核缓存','当前连接不变。下次启动若来源不可达，将无法回退到本机副本。',async()=>load(true),'清空')
  if(remove&&data.files)issue('部分文件正在使用，请稍后重试。')
 }
 try{await load()}catch(e){dialogError(view,e)}
}
function dnsResolverLabel(tag){
 const labels={system:'系统解析',internal:'当前内核',cloudflare:'Cloudflare 加密 DNS',custom:'自定义解析',static:'本机地址映射',virtual:'虚拟地址','smart-cn':'国内 DNS','smart-remote':'代理加密 DNS'}
 return Object.hasOwn(labels,tag)?labels[tag]:String(tag||'未报告').replace(/^scope-(\d+)$/,'解析规则 $1')
}
function dnsLeakDialog(){
 if(!token)issue('需要连接本机服务才能检测 DNS 泄露。')
 const body='<label class="w-field"><span>测试域名 · 请选择走代理的后缀</span><select name="suffix"><option>example.org</option><option>google.com</option><option>github.com</option></select></label>'+
  note('用随机子域名对照系统 DNS 记录和内核虚拟地址。外部解析器可能看到测试域名。')+
  '<div data-report role="status"></div>'+note('通过 IPv4 也能查询 AAAA 记录。结果匹配不代表节点支持 IPv6。')+
  note('仅检测本次系统查询，不涵盖浏览器自带的加密 DNS、并行外发或节点端解析。')
 const form=openDialog('DNS 泄露检测',body,async (data,form,button)=>{
  const report=form.querySelector('[data-report]')
  report.textContent='正在对照系统 A 和 AAAA 记录…'
  let answer
  try{answer=await api('dns-check',{kind:'leak',name:data.get('suffix')})}
  finally{report.textContent=''}
  const checks=answer.checks
  const mismatch=checks.some(c=>c.state==='mismatch')
  const unprotected=checks.some(c=>c.state==='not-virtual'&&c.resolver==='system')
  const matched=checks.find(c=>c.state==='match')
  const pending=checks.find(c=>c.state==='inconclusive')
  const verified=['A','AAAA'].every(type=>checks.some(c=>c.type===type&&c.state==='match'))
  const title=mismatch?'有绕过风险，系统与内核结果不一致':
   !answer.tun?'TUN 未开启，系统查询未受本机 TUN 保护':
   unprotected?'测试域名使用系统解析，存在泄露风险':
   verified?'本次系统 A 和 AAAA 查询均命中内核虚拟地址':
   matched&&pending?matched.type+' 记录已匹配，'+pending.type+' 记录未能验证':
   '未能完整验证系统 DNS 接管'
  const info=checks.map(c=>{
   const message={
    match:'系统返回相同地址，内核已确认可还原域名',
    mismatch:c.system==='missing'?'系统未找到域名，可能绕过内核':'系统返回不同地址，可能绕过内核',
    'not-virtual':'未获得虚拟地址，已跳过系统对照',
    'not-restored':'虚拟地址未确认还原，未发起系统查询',
    blocked:'内核拒绝查询，已跳过系统查询',
    inconclusive:c.system==='empty'?'系统未返回此类记录，请重试':'系统查询失败，请重试',
    'core-error':'内核查询失败，请检查网络或规则'
   }[c.state]||'无法判断'
   return '<div class="w-split"><div class="w-grow"><b>'+esc(c.type)+' · '+esc(dnsResolverLabel(c.resolver))+'</b>'+
    (c.lease?'<small>'+esc(c.lease)+'</small>':'')+'<small'+(c.state==='mismatch'?' class="w-bad"':'')+'>'+esc(message)+'</small></div></div>'
  }).join('')
  const hint=!answer.tun?'请开启 TUN 和智能 DNS 分流，应用更改后重测。':
   mismatch?'请检查系统 DNS 接管及其他 VPN。':
   checks.some(c=>c.state==='not-virtual'||c.state==='blocked')?'请确认智能 DNS 分流已应用，并选择走代理的测试后缀。':''
  report.innerHTML='<div class="w-import-sub">'+esc(title)+'</div>'+info+note(answer.name+' · '+Number(answer.ms)+' ms')+(hint?note(hint):'')
  if(button)button.textContent='重新检测'
  dialogBottom(form)
  return false
 },'开始检测')
 form.elements.suffix.onchange=()=>{form.querySelector('[data-report]').textContent=''}
}
function dnsCheckDialog(p=null){
 if(!token)issue('需要连接本机服务才能进行解析诊断。')
 const pinned=p?.url?new URL(p.url).hostname:''
 const body='<label class="w-field"><span>解析范围</span><select name="kind"><option value="business">业务 DNS · 当前内核</option><option value="subscription">订阅 DNS · 本机服务</option></select></label>'+
 input('domain','仅填写域名',pinned,'required autocomplete="off" spellcheck="false" maxlength="253"')+
 '<label class="w-field" data-type><span>记录类型</span><select name="rtype"><option value="A">A · IPv4</option><option value="AAAA">AAAA · IPv6</option></select></label>'+
 '<div data-doh>'+checked('doh','仅本次，系统返回模拟地址时允许用 Cloudflare 加密解析此域名')+'</div>'+
 '<p class="w-note" data-description></p><div role="status" data-report></div>'
 const form=openDialog('解析诊断',body,async data=>{
  const kind=data.get('kind')
  const name=data.get('domain').trim().replace(/\.$/,'')
  const report=form.querySelector('[data-report]')
  report.textContent=''
  if(!/^[a-zA-Z0-9.-]{1,253}$/.test(name))issue('只需输入域名，不要粘贴网址、路径或密钥。')
  const answer=await api('dns-check',{name,kind,...(kind==='business'?{type:data.get('rtype')}:{subscriptionDoH:data.has('doh')})})
  const via=dnsResolverLabel(answer.resolver)
  const status=answer.blocked?'已拒绝连接模拟地址，没有访问订阅。':answer.restored?'已核对虚拟地址，内核可还原到本次查询的域名。':answer.virtual?(kind==='subscription'?'系统返回模拟地址，本次已改用加密解析。':'收到虚拟地址，未确认还原。'):answer.status?'解析返回状态码 '+answer.status:answer.answers?.length?'取得地址。':'没有可用的地址记录。'
  report.innerHTML='<div class="w-import-sub">'+esc(via)+' · '+Number(answer.ms)+' ms</div><pre class="w-source">'+esc(answer.answers?.join('\n')||'无地址')+'</pre>'+note(status+(answer.network?' 网络 '+answer.network:''))
  return false
 },'查询')
 const {kind,doh,domain}=form.elements
 if(pinned)kind.value='subscription'
 const sync=()=>{
  const business=kind.value==='business'
  form.querySelector('[data-type]').hidden=!business
  form.querySelector('[data-doh]').hidden=business
  doh.checked=!business&&pinned&&domain.value===pinned&&dohAllowed(p)
  form.querySelector('[data-description]').textContent=business?'使用已应用的内核 DNS，查询会发送到当前匹配的解析器。未应用的编辑不参与本次查询。':'只解析域名。不会读取订阅、改变授权或保存结果。'
  form.querySelector('[data-report]').textContent=''
 }
 kind.onchange=domain.oninput=sync
 sync()
}

// Import is a transaction: inspect references, let the user approve HTTPS
// sources, build a candidate off-model, then commit the exact preview.
function sourceStamp(value){
 // Change indicator only; never used for authentication, dedup or trust.
 const s=typeof value==='string'?value:JSON.stringify(value)
 let hash=2166136261
 for(let i=0;i<s.length;i++)hash=Math.imul(hash^s.charCodeAt(i),16777619)
 return (hash>>>0).toString(16).padStart(8,'0')
}
function profileReferences(text){
 const sections=InfinProxyProfile.sections(text),requests=new Map()
 const add=entry=>{
  let url
  try{url=InfinPolicy.publicURL(entry.url)}catch{issue('第 '+entry.n+' 行 · 仅允许已确认的公网 HTTPS 列表。请移除凭据、片段和本机地址。')}
  const known=requests.get(entry.url)
  if(known&&known.kind!==entry.kind)issue('同一地址不能同时作为不同类型的资源。')
  if(known&&known.seconds!==entry.seconds)issue('同一地址的刷新间隔不一致，请统一后导入。')
  if(known&&(known.externalPrefix!==entry.externalPrefix||known.externalRelay!==entry.externalRelay))issue('同一外部地址使用了不同的前缀或改写参数，请统一后导入。')
  requests.set(entry.url,{...entry,host:new URL(url).host})
  if(requests.size>24)issue('单份配置最多引用 24 个外部来源。')
 }
 const groups=sections.get('proxy group')||(![...sections.keys()].some(Boolean)?sections.get(''):null)
 for(const {line,n} of groups||[]){
  let fields
  try{fields=InfinGroups.configFields(line)}catch{issue('第 '+n+' 行 · 请检查策略组参数和引号。')}
  const find=name=>fields.slice(1).find(field=>field.name?.toLowerCase()===name)?.value
  const url=find('policy-path'),s=find('update-interval')
  if(!url)continue
  if(s!=null&&(!/^-?\d+$/.test(s)||+s>=0&&(+s<60||+s>2592000)))issue('第 '+n+' 行 · 刷新间隔为 60 至 2592000 秒，负数关闭。')
  let options
  try{options=InfinGroups.externalOptions(fields.slice(1))}catch(e){issue('第 '+n+' 行 · '+e.message)}
  add({kind:'policy-path',url,n,seconds:s==null?86400:Math.max(0,+s),...options})
 }
 try{for(const ref of InfinSurgeRules.sourceList(text))add(ref)}
 catch(e){if(e.safe)throw e;issue(e.message)}
 return {sections,requests:[...requests.values()]}
}
async function downloadSources(requests,loader=getRemote){
 let total=0,at=0
 const fetched=new Map()
 async function worker(){
  while(at<requests.length){
   const ref=requests[at++]
   let text
   try{
    const client=ref.kind==='policy-path'?savedFeedClient(model.profiles.find(p=>p.sourceID&&p.url===ref.url)):'infin'
    text=await loader(ref.url,false,client)
   }
   catch{issue('第 '+ref.n+' 行 · 无法读取 '+ref.host+'。请检查授权和网络。当前配置未更改。')}
   total+=new TextEncoder().encode(text).length
   if(total>6291456)issue('全部外部资源合计超过 6 MiB，请拆分配置。')
   if(!text.trim())issue('第 '+ref.n+' 行 · 来源返回空内容。当前配置未更改。')
   fetched.set(ref.url,text)
  }
 }
 await Promise.all(Array.from({length:Math.min(3,requests.length)},worker))
 return fetched
}
function privateImportSource(text){
 const seen=new Set()
 const {sections,requests}=profileReferences(text)
 for(const name of sections.keys())if(name)seen.add(name.split(' ')[0])
 return '已读取本地配置 · '+seen.size+' 类配置段 · '+requests.length+' 个外部来源\n文件内容已隐藏，提交前可预览节点名称、规则与更改。'
}
function requestList(requests){
 return '<div class="w-import-sub">需要读取的外部资源</div>'+requests.map(r=>'<div class="w-split"><b>'+esc(r.host)+'</b><span>'+esc(r.kind)+' · '+(r.seconds?'每 '+r.seconds+' 秒':'手动')+'</span></div>').join('')+
 note('仅向列出的 HTTPS 地址获取数据。不会运行远程脚本。确认导入后按上列周期刷新，失败保留上一次有效内容。')+
 checked('grantSources','允许本次读取，导入后按上述周期更新')
}
function resourcesChangedAt(item,old,updated,values){
 const hash=sourceStamp(values)
 item.at=updated
 item.stamp=hash
 item.changedAt=old?.stamp===hash&&old?.changedAt||updated
 item.changes=(old?.changes||0)+(old&&old.stamp!==hash?1:0)
 delete item.error
 delete item.failedAt
 delete item.failures
 return item
}
function sourceMembers(profiles,groups){
 const totals=list({profiles}),sources=new Map()
 for(const [j,p] of profiles.entries()){
  if(!(p.sourceID||p.proxyScope)||!p.enabled)continue
  const tags=totals.filter(v=>v.j===j).map(v=>v.tag)
  if(!tags.length)issue('外部节点列表没有可用成员。')
  sources.set(p.sourceID||p.proxyScope,tags)
 }
 return groups.map(g=>{
  if(g.proxyScope){
   const proxyTags=sources.get(g.proxyScope)
   if(!proxyTags)issue('请先移除引用该 [Proxy] 来源的策略组，或重新启用这个来源。')
   if(g.type==='selector'&&g.proxyTags?.includes(g.default)&&!proxyTags.includes(g.default))g={...g,default:g.outbounds[0]||''}
   g={...g,proxyTags}
  }
  if(!g.externalId)return g
  const externalTags=sources.get(g.externalId)
  if(!externalTags)issue('请先移除引用该来源的策略组，或重新启用这个来源。')
  const next={...g,externalTags}
  if(g.type==='selector'&&g.externalTags?.includes(g.default)&&!externalTags.includes(g.default))
   next.default=g.outbounds[0]||''
  return next
 })
}
// Apply the same validated source transformations on import and refresh.
// A prefix must follow the source's internal references, not an unrelated
// local relay with the same text after renaming.
function sourceOptions(decoded,p){
 const {externalPrefix:prefix='',externalRelay:relay,proxyAlias}=p
 const names=new Set(decoded.outbounds.map(n=>n.tag))
 return {...decoded,outbounds:decoded.outbounds.map(n=>{
  const tag=prefix+n.tag
  if(tag.length>120||/^(?:__proto__|constructor|prototype|direct|block|reject|proxy|auto|global|selector|dns)$/i.test(tag))issue('外部节点添加前缀后名称无效或过长。')
  let detour=relay||(prefix&&names.has(n.detour)?prefix+n.detour:n.detour)
  if(detour==='PROXY'&&proxyAlias)detour=proxyAlias
  return InfinProxyProfile.withDetour({...n,tag},detour)
 })}
}
function scopedNodes(result,occupied,notes,source){
 const nodes=[]
 const relays=new Set(result.outbounds.map(n=>n.detour).filter(Boolean))
 for(const n of result.outbounds){
  if(occupied.has(n.tag)){
   if(source&&!n.detour&&!relays.has(n.tag)) {notes.push('外部列表重名，沿用先前的「'+n.tag+'」。');continue}
   issue('节点「'+n.tag+'」与其他本机来源重名。请改名，防止路由指向错误节点。')
  }
  occupied.add(n.tag);nodes.push(n)
 }
 if(!nodes.length)issue('没有可用的新节点，请检查空列表和同名节点。')
 return nodes
}
function completeProfile(text,fetched=new Map(),now=Date.now(),subscription=null,base=model,isolated=false){
 try{
  const {sections,requests}=profileReferences(text)
  const notes=[],used=new Set(['proxy','proxy group','rule'])
  let dnsProfile=null
  if(['general','host','ssid setting'].some(key=>sections.has(key))){
   for(const key of ['general','host','ssid setting'])used.add(key)
   try{
    const dnsSections=new Map(sections)
    if(sections.has('general'))dnsSections.set('general',sections.get('general').filter(({line})=>!/^\s*(?:proxy-test-url|test-timeout)\s*=/i.test(line)))
    dnsProfile=InfinPolicy.profileDNS(dnsSections)
    notes.push(...dnsProfile.ignored.slice(0,8))
    if(dnsProfile.ignored.length>8)notes.push('另外 '+(dnsProfile.ignored.length-8)+' 行不支持，已忽略。')
   }catch(e){notes.push('未导入 DNS 设置。'+e.message)}
  }
  const unrecognized=[...sections.keys()].filter(k=>k&&!used.has(k)&&!k.startsWith('ruleset ')&&!k.startsWith('wireguard ')&&k!=='keystore')
  const ignored=unrecognized.map(k=>/^[a-z][a-z\d _-]{0,40}$/.test(k)?'['+k+']':'其他段')
  const hasProxy=sections.has('proxy'),hasGroups=sections.has('proxy group')||![...sections.keys()].some(Boolean),hasRules=sections.has('rule')
  if(!hasProxy&&!hasGroups&&!hasRules)issue('请提供 [Proxy]、[Proxy Group] 或 [Rule]。')
  if(sections.has('rules')||sections.has('proxy groups'))issue('请使用 [Proxy Group] 和 [Rule] 段名。')
  let profiles=base.profiles.slice()
  // A URL import must never replace the last local file. Match an existing
  // ordinary subscription by its exact URL, not its host or display name.
  const same=subscription?profiles.filter(p=>p.url===subscription.url&&!p.sourceID):[]
  if(same.length>1)issue('本机有多份同网址订阅，请先区分来源，以免覆盖错误的节点。')
  if(same[0]&&!same[0].enabled)issue('本机同网址订阅已停用。请先启用该订阅，再导入策略和规则。')
  const replacement=subscription?same[0]:!isolated&&profiles.find(p=>p.importedLocal===true)
  if(hasProxy&&replacement)profiles=profiles.filter(p=>p!==replacement)
  const sources=new Map(),updates=[]
  const existing=ref=>base.profiles.find(p=>p.sourceID&&p.url===ref.url)
  const replaced=new Set(isolated?[]:requests.filter(r=>r.kind==='policy-path').map(existing).filter(Boolean))
  profiles=profiles.filter(p=>!replaced.has(p))
  const occupied=new Set(list({profiles}).map(r=>r.tag))
  let proxySource
  if(hasProxy){
   const decoded=InfinProxyProfile.decode(text)
   const nodes=overridesFor(replacement,scopedNodes(decoded,occupied,notes,false),notes)
   const origin=subscription?{...(replacement||subscription)}:{name:'Surge 配置节点',period:0,url:'',importedLocal:true}
   if(subscription){
    setDoh(origin,dohAllowed(origin)||dohAllowed(subscription))
    setFeedClient(origin,subscription.subscriptionClient)
   }
   const fresh=resourcesChangedAt({...origin,enabled:true,...(replacement?.overrides?{overrides:replacement.overrides}:{}),nodes,format:decoded.format},replacement,now,nodes)
   let id=replacement?.proxyScope||'proxy-'+(profiles.length+1)
   while(profiles.some(p=>p.proxyScope===id))id+='x'
   fresh.proxyScope=id
   proxySource={id,tags:nodes.map(n=>n.tag)}
   if(same.length)profiles.splice(base.profiles.indexOf(replacement),0,fresh)
   else profiles.push(fresh)
   updates.push(fresh);notes.push(...decoded.warnings)
   if(replacement)notes.push(subscription?'将更新同网址订阅「'+fresh.name+'」，保留原名称、刷新周期和本机节点覆盖。':'此文件将替换上次从 [Proxy] 导入的 '+replacement.nodes.length+' 个节点。')
  }
  const sets=[...(base.policy.ruleSets||[])],newSets=[]
  const definedSets=new Map(),sourceIds=new Set(profiles.map(p=>p.sourceID))
  for(const ref of requests){
   const raw=fetched.get(ref.url)
   if(typeof raw!=='string')issue('第 '+ref.n+' 行 · 请先确认读取外部来源。')
   if(ref.kind==='policy-path'){
    const old=existing(ref)
    if(isolated&&old){
     if(!old.enabled||old.externalPrefix!==ref.externalPrefix||old.externalRelay!==ref.externalRelay)issue('本机存在相同地址的外部来源，请先启用并核对前缀及前置代理。')
     sources.set(ref.url,{id:old.sourceID,tags:list({profiles}).filter(row=>profiles[row.j]===old).map(row=>row.tag),externalPrefix:old.externalPrefix,externalRelay:old.externalRelay})
     notes.push('已沿用本机外部来源及其更新周期。')
     continue
    }
    const result=parse(raw)
    if(unsafeRefresh(result))issue('第 '+ref.n+' 行 · 外部节点为空、缺少安全参数或格式不完整。')
    const transforms={}
    if(ref.externalPrefix)transforms.externalPrefix=ref.externalPrefix
    if(ref.externalRelay)transforms.externalRelay=ref.externalRelay
    const nodes=overridesFor(old,scopedNodes(sourceOptions(result,transforms),occupied,notes,true),notes)
    let id=old?.sourceID||'external-'+(profiles.length+1)
    while(sourceIds.has(id))id+='x'
    sourceIds.add(id)
    const fresh=resourcesChangedAt({name:'策略来源 · '+ref.host,sourceID:id,...transforms,...(old?.overrides?{overrides:old.overrides}:{}),format:result.format,enabled:true,nodes,url:ref.url,period:Math.ceil(ref.seconds/60),seconds:ref.seconds},old,now,nodes)
    setFeedClient(fresh,savedFeedClient(old))
    profiles.push(fresh);updates.push(fresh)
    sources.set(ref.url,{id,tags:nodes.map(n=>n.tag),...transforms})
   }
  }
  const totalTags=list({profiles}).map(r=>r.tag)
  if(!totalTags.length)issue('请先提供有效的节点，或添加 [Proxy] 段。')
  if(totalTags.length>5000)issue('启用的节点总数不能超过 5000。')
  let groups=sourceMembers(profiles,base.groups)
  const clean=hasGroups||hasRules?profileSections(text):''
  const detourTargets=updates.flatMap(p=>p.nodes.map(n=>n.detour).filter(Boolean))
  const batch=hasGroups?InfinGroups.parseBatch(clean,totalTags,groups,{replaceExisting:true,allowDirect:true,scheduled:true,surgeSmart:true,sources,proxySource,detourTargets}):{added:[],merged:groups,alias:''}
  if(batch.alias)for(const p of updates){
   p.proxyAlias=batch.alias
   if(p.nodes.some(n=>n.detour==='PROXY')){
    p.nodes=p.nodes.map(n=>n.detour==='PROXY'?{...n,detour:batch.alias}:n)
    resourcesChangedAt(p,null,now,p.nodes)
   }
  }
  const chained=batch.added.filter(g=>g.underlyingProxy)
  if(chained.length)notes.push(chained.length+' 个组使用前置代理。组内节点按「节点 (via 前置)」独立测速，覆盖节点自身的前置设置。嵌套组和直连成员保持原路径。')
  if(detourTargets.length)notes.push(detourTargets.length+' 个节点使用前置代理，需在内核运行时测试。')
  if(batch.notes)notes.push(...batch.notes)
  function resolveSet(kind,value,seconds){
   if(definedSets.has(value))return definedSets.get(value)
   const url=/^https:\/\//i.test(value)?value:''
   const inline=url?null:sections.get('ruleset '+value.toLowerCase())
   if(!url&&!inline){
    const known=sets.find(s=>s.tag===value)
    if(known)return {tag:known.tag,needsIP:true}
    issue('未找到对应的 [Ruleset 名称] 段或 HTTPS 规则集。')
   }
   const raw=url?fetched.get(url):inline.map(x=>x.line).join('\n')
   const domains=kind==='DOMAIN-SET'
   const entries=InfinSurgeRules.readSet(raw,domains)
   const format=url?domains?'domains':'surge':'inline'
   const index=isolated?-1:sets.findIndex(x=>x.format===format&&(url?x.url===url:x.inlineName===value))
   const old=sets[index]
   let tag=old?.tag||(url?(domains?'域名 · ':'规则 · ')+new URL(url).hostname.slice(0,44):value)
   if(!old){const base=tag.slice(0,54);let suffix=0;while(sets.some(x=>x.tag===tag))tag=base+' '+(++suffix)}
   const set=resourcesChangedAt({tag,format,url,entries,seconds:url?seconds:0,...(!url?{inlineName:value}:{})},old,now,entries)
   if(index<0)sets.push(set);else sets[index]=set
   const compiled=InfinPolicy.compileSet(entries)
   const brief={tag,needsIP:compiled.needsIP}
   definedSets.set(value,brief)
   newSets.push(set)
   return brief
  }
  const resolveRegex=InfinGroups.regexTargets(batch,totalTags)
  const route=InfinSurgeRules.parse(clean,batch.alias,[...totalTags,...batch.merged.map(g=>g.tag)],{resolveSet,resolveRegex,protocols:true,provenance:true})
  const built=InfinGroups.build(batch.merged,totalTags,list({profiles}).map(r=>r.node))
  if(route.rules.some(r=>InfinPolicy.flatConditions(r).some(c=>c.type==='protocol'))||newSets.some(s=>InfinPolicy.compileSet(s.entries).sniff))notes.push('协议条件会启用内核首包识别，部分协议无法识别。')
  if(profiles.some(p=>p.nodes.some(n=>n.infin_dns)))notes.push('WireGuard 专用 DNS 通过指定隧道查询，需要 infin 增强内核。')
  const result={...batch,profiles,sets,updates,newSets,ignored,notes,route,dnsProfile,smartProbe:smartProbeSettings(sections),
   replaced:batch.added.filter(g=>base.groups.some(old=>old.tag===g.tag)).map(g=>g.tag),
   resolved:batch.added.map(g=>built.find(r=>r.tag===g.tag))}
  importModel(result,'',false,false,false,false,false,base)
  return result
 }catch(e){if(e.safe)throw e;issue(String(e.message||'导入内容无效').slice(0,180))}
}

function profileDifference(previous,next){
 const a=previous.policy.rules,b=next.policy.rules
 const clean=r=>JSON.stringify([r.type,r.value,r.mode,r.conditions,!!r.invert,r.noResolve,r.enabled,r.target,!!r.preMatch,!!r.extended,r.rejectMethod,r.notice])
 const compare=(left,right)=>{
  const counts=new Map()
  for(const item of right){const key=clean(item);counts.set(key,(counts.get(key)||0)+1)}
  return left.filter(item=>{const key=clean(item),n=counts.get(key)||0;if(n){counts.set(key,n-1);return false}return true})
 }
 const add=compare(b,a),remove=compare(a,b)
 const order=a.some((r,i)=>b[i]&&clean(r)!==clean(b[i]))
 return {add,remove,order}
}
function diffHTML(previous,next){
 const {add,remove,order}=profileDifference(previous,next)
 const describe=r=>(r.enabled===false?'已停用 · ':'')+InfinPolicy.describeRule(r)+' → '+r.target
 const changes=[]
 if(JSON.stringify(previous.modules||[])!==JSON.stringify(next.modules||[])){
  const count=(next.modules||[]).filter(m=>m.enabled).length
  changes.push('配置模块将恢复到 '+(next.modules||[]).length+' 个，其中 '+count+' 个启用')
 }
 if((previous.policy.dnsProfile||'')!==(next.policy.dnsProfile||''))changes.push(next.policy.dnsProfile?'将使用所选版本的 DNS 覆盖':'移除配置的 DNS 覆盖')
 if(!!previous.policy.smartDNS!==!!next.policy.smartDNS)changes.push(next.policy.smartDNS?'开启智能 DNS 分流':'关闭智能 DNS 分流')
 if(JSON.stringify(previous.policy.rules.map(r=>r.notice||null))!==JSON.stringify(next.policy.rules.map(r=>r.notice||null))&&
    [...previous.policy.rules,...next.policy.rules].some(r=>r.notice))changes.push('规则的提醒内容、间隔或位置有变化')
 if(JSON.stringify(previous.policy.finalNotice)!==JSON.stringify(next.policy.finalNotice))changes.push('默认出口的命中提醒有变化')
 if(!!previous.policy.dnsFailed!==!!next.policy.dnsFailed)changes.push('IP 规则解析失败时使用默认出口  '+(next.policy.dnsFailed?'开启':'关闭'))
 if(previous.policy.final!==next.policy.final)changes.push('默认出口  '+previous.policy.final+' → '+next.policy.final)
 if(order&&!add.length&&!remove.length)changes.push('已有规则的匹配顺序会变化')
 // Compare sources by name and entries. Never put endpoint credentials,
 // private keys or the original URL into a change summary.
 const eq=(a,b)=>a===b||JSON.stringify(a)===JSON.stringify(b)
 if(!eq(previous.smartProbe,next.smartProbe))changes.push('Smart 测速设置已变更')
 function compare(items,updated,key,visit){
  const before=new Map(items.map(v=>[key(v),v]))
  for(const item of updated){const tag=key(item);visit(before.get(tag),item,tag);before.delete(tag)}
  for(const [tag,item] of before)visit(item,null,tag)
 }
 const delta=(left,right)=>!left?'新增':!right?'移除':'更改'
 const count=(left,right)=>String(left?.length||0)+' → '+(right?.length||0)
 compare(previous.policy.ruleSets,next.policy.ruleSets,s=>s.tag,(a,b,tag)=>{
  const meta=s=>s&&[s.format,s.seconds,s.interval,s.url,s.live]
  if(eq(a?.entries,b?.entries)&&eq(meta(a),meta(b)))return
  changes.push(delta(a,b)+'规则集「'+tag+'」'+(a?.entries||b?.entries?' · '+count(a?.entries,b?.entries)+' 条':''))
  if(!a?.entries||!b?.entries||eq(a.entries,b.entries))return
  const prior=new Set(a.entries.map(InfinPolicy.ruleIdentity)),latest=new Set(b.entries.map(InfinPolicy.ruleIdentity))
  const show=(items,other,sign)=>{
   let n=0
   for(const item of items)if(!other.has(InfinPolicy.ruleIdentity(item))){
    if(++n>3){changes.push('  …');break}
    changes.push('  '+sign+' '+InfinPolicy.describeRule(item))
   }
  }
  show(a.entries,latest,'−');show(b.entries,prior,'+')
 })
 compare(previous.groups,next.groups,s=>s.tag,(a,b,tag)=>{
  if(!eq(a,b))changes.push(delta(a,b)+'策略组「'+tag+'」')
 })
 const profileKey=p=>p.sourceID||p.url||p.name
 compare(previous.profiles,next.profiles,profileKey,(a,b)=>{
  if(eq(a?.nodes,b?.nodes)&&a?.enabled===b?.enabled&&a?.url===b?.url)return
  const name=(b||a).name
  changes.push(delta(a,b)+'节点来源「'+(/^https?:/i.test(name)?'订阅':name)+'」 · '+count(a?.nodes,b?.nodes)+' 个')
 })
 for(const r of remove)changes.push('− '+describe(r))
 for(const r of add)changes.push('+ '+describe(r))
 if(!changes.length)return note('节点、组、规则和默认出口未变化。')
 return '<details class="w-revision"><summary>查看变化 · '+changes.length+' 项</summary>'+
  '<pre class="w-source">'+esc(changes.slice(0,100).join('\n'))+'</pre>'+(changes.length>100?note('仅列出前 100 项。'):'')+'</details>'
}
function versionScope(state){
 const {profiles,groups,picked,auto,dynamic,evaluateBeforeUse,priority,mode,smartProbe}=state
 const {rules,ruleSets,final,finalNotice,dnsFailed}=state.policy
 return {profiles,groups,picked,auto,dynamic,evaluateBeforeUse,priority,mode,smartProbe,rules,ruleSets,final,...(finalNotice?{finalNotice}:{}),...(dnsFailed!==undefined?{dnsFailed}:{}),...(state.modules?{modules:state.modules}:{}),smartDNS:state.policy.smartDNS,dnsProfile:state.policy.dnsProfile??null}
}
function rememberVersion(state,next,reason){
 const text=JSON.stringify(versionScope(state))
 if(text===JSON.stringify(versionScope(next)))return true
 const record={at:Date.now(),reason,before:JSON.parse(text)}
 const kept=[]
 let bytes=0
 for(const rev of [record,...(state.versions||[])].slice(0,5)){
  const size=new TextEncoder().encode(JSON.stringify(rev)).length
  if(bytes+size>2097152)break
  kept.push(rev);bytes+=size
 }
 if(!kept.length){next.versions=state.versions||[];return false}
 next.versions=kept
 return true
}
function restoredVersion(state,index){
 const item=state.versions?.[index]
 if(!item?.before)issue('找不到此版本。')
 const old=JSON.parse(JSON.stringify(item.before))
 const next={...state,policy:{...state.policy,rules:old.rules,ruleSets:old.ruleSets,final:old.final}}
 // Snapshots made before these features existed have neither field.
 // Retaining the current fields would silently change an older FINAL.
 if(old.finalNotice===undefined)delete next.policy.finalNotice
 else next.policy.finalNotice=old.finalNotice
 if(old.dnsFailed===undefined)delete next.policy.dnsFailed
 else next.policy.dnsFailed=old.dnsFailed
 if(old.modules||state.modules)next.modules=old.modules||[]
 if(old.smartProbe===undefined)delete next.smartProbe
 else next.smartProbe=old.smartProbe
 if(typeof old.smartDNS==='boolean')next.policy.smartDNS=old.smartDNS
 if(old.dnsProfile===null)delete next.policy.dnsProfile
 else if(typeof old.dnsProfile==='string')next.policy.dnsProfile=old.dnsProfile
 for(const k of ['profiles','groups','picked','auto','dynamic','evaluateBeforeUse','priority','mode'])if(Object.hasOwn(old,k))next[k]=old[k]
 validateProfile(next)
 if(list(next).length||next.mode===2||next.groups.length){currentModel(next);selectionPlan(next)}
 return next
}
function showVersions(){
 if(studioDesktop&&deskDraft())issue('请先保存或取消当前编辑。')
 const list=model.versions||[],owner=model,generation=rev
 const content=list.map((item,index)=>{
  const old=item.before
  return '<div class="w-split"><span class="w-grow"><b>'+esc(item.reason)+'</b><small>'+esc(when(item.at))+' · '+old.groups.length+' 组 · '+old.rules.length+' 条规则</small></span><button type="button" class="work-btn" data-preview-version="'+index+'">对比和恢复</button></div>'
 }).join('')
 const form=openDialog('配置版本',note('导入或手工修改前，按当前存储方式保留节点、策略组、规则和默认出口。最多 5 版，合计上限 2 MiB，可能含订阅和私钥。恢复含导入的 DNS 覆盖。系统代理、TUN 和本机手工 DNS 设置保持原样。')+(content||note('暂无可恢复版本。'))+
 (list.length?'<button type="button" class="work-btn danger" data-erase>清空版本</button>':''),null)
 const changed=()=>{if(generation!==rev||owner!==model||busy||refreshing.size)issue('配置已变化，请重新查看历史版本。')}
 for(const button of form.querySelectorAll('[data-preview-version]')){
  button.onclick=()=>{
   try{
    changed()
    const next=restoredVersion(model,Number(button.dataset.previewVersion))
    const info=diffHTML(model,next)+note('恢复到 '+next.groups.length+' 个策略组、'+next.profiles.length+' 个节点来源。当前连接不变，运行中请手动应用。')
    const restoreDNS=(next.modules?.length?layeredPolicy(next):next.policy).dnsProfile||''
    let currentDNS
    try{currentDNS=(model.modules?.length?layeredPolicy(model):model.policy).dnsProfile||''}catch{currentDNS=null}
    const dnsChange=restoreDNS!==currentDNS||!!next.policy.smartDNS!==!!model.policy.smartDNS
    const probeChange=JSON.stringify(next.smartProbe)!==JSON.stringify(model.smartProbe)
    const restoreProbe=probeChange?smartProbeDetails(next.smartProbe)+checked('probe','同意恢复以上 Smart 测速设置'):''
    openDialog('恢复此版本',info+restoreProbe+(next.modules?.length?moduleSummary(next).text:'')+(dnsChange?'<pre class="w-source">'+esc(restoreDNS||'恢复本机 DNS 设置')+'</pre>'+checked('dns','同意恢复上方 DNS 服务器与域名映射'):''),async data=>{
     changed()
     if(probeChange&&!data.has('probe'))issue('请先核对 Smart 测速设置。')
     if(dnsChange&&!data.has('dns'))issue('请先核对 DNS 覆盖设置。')
     rememberVersion(model,next,'恢复之前')
     model=next;form.closest('dialog').close();filter='';groupFilter=-1;lastFetch.clear()
     markChanged('已恢复配置版本。',true)
    },'确认恢复')
   }catch(err){dialogError(form,err)}
  }
 }
 const erase=form.querySelector('[data-erase]')
 if(erase)erase.onclick=()=>confirmAction('清空版本','将移除可撤销快照并保留当前配置。',async()=>{
  changed();model.versions=[];await save();form.closest('dialog').close();say('已清空配置版本。')
 },'清空')
}
function resourcesPreview(batch){
 const notes=[]
 for(const p of batch.updates||[]){
  notes.push('<div class="w-import-sub">'+esc(p.name)+' · '+p.nodes.length+' 个节点</div><div class="w-import-list">'+p.nodes.slice(0,40).map(n=>'<div><b>'+esc(n.tag)+'</b><span>'+esc(n.type)+'</span></div>').join('')+'</div>')
 }
 if(batch.ignored?.length)notes.push(note('以下配置段不参与分流导入，未运行其中的代码。'+batch.ignored.slice(0,12).join('、')))
 for(const item of batch.newSets||[])notes.push(note(item.tag+' · '+item.entries.length+' 条 · '+(item.seconds?'每 '+item.seconds+' 秒检查':'手动管理')))
 for(const item of [...new Set(batch.notes||[])].slice(0,12))notes.push(note(item))
 if(batch.updates?.length||batch.route.present||batch.added.length){
  const size=new TextEncoder().encode(JSON.stringify(versionScope(model))).length
  notes.push(note(size>2070000?'现有配置较大，可能无法创建撤销版本。请先进行加密备份。':'替换前会按当前存储方式保留一个可恢复版本，可能含原节点凭据。'))
 }
 return notes.join('')
}

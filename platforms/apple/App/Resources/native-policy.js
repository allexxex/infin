// The local JavaScriptCore parser returns data only. Only approved probe
// URLs can enter a Smart plan, subject to opt-in in the native preview.
const InfinApplePolicy=(()=>{
 'use strict'
 const need=(ok,why)=>{if(!ok)throw Error(why)}
 function decode(text,currentNames){
  // Reusing an existing profile is explicit. Only names cross into the
  // JavaScript context. Swift keeps the validated endpoints in their order.
  const reuse=currentNames!==undefined
  let sections=InfinProxyProfile.sections(text)
  if(reuse&&sections.has('')&&!sections.has('proxy group')){
   text='[Proxy Group]\n'+text
   sections=InfinProxyProfile.sections(text)
  }
  need(sections.has('proxy')!==reuse,'请只选用一种节点来源。')
  need(!sections.has('proxy groups')&&!sections.has('rules'),'请使用 [Proxy Group] 和 [Rule]。')
  const parsed=reuse?{warnings:[],skipped:0}:InfinProxyProfile.decode(text)
  const nodes=parsed.outbounds||[],tags=reuse?currentNames:nodes.map(n=>n.tag)
  need(sections.has('rule')||sections.has('proxy group')||nodes.some(n=>n.detour),'未找到策略或代理链。')
  need(Array.isArray(tags)&&tags.length&&tags.length<=64&&!parsed.skipped,'整份配置最多 64 个节点，请检查节点完整性。')
  const group=sections.has('proxy group')?
    InfinGroups.parseBatch(text,tags,[],{allowDirect:true,scheduled:true,surgeSmart:true,
      detourTargets:nodes.map(n=>n.detour).filter(Boolean)}):{merged:[],alias:''}
  const all=group.merged
  need(all.length<=24,'最多 24 个策略组。')
  const base=nodes.map(n=>n.detour==='PROXY'&&group.alias?{...n,detour:group.alias}:n)
  const built=InfinGroups.build(all,tags,base)
  // The compiler inserts one outbound for every hop. Only selectors and
  // URL-test groups go into the group table. Keep the other hops as edges.
  const isGroup=n=>n.type==='selector'||n.type==='urltest'
  const controls=built.filter(isGroup),extras=built.filter(n=>!isGroup(n))
  need(!reuse||!extras.length,'前置代理和链式代理需要同一文件内的节点。')
  const plansByTag=new Map(InfinGroups.plan(all,tags).map(plan=>[plan.tag,plan]))
  const specs=controls.map(g=>{
    const declared=all.find(spec=>spec.tag===g.tag&&spec.type!=='chain')
    return declared||plansByTag.get(g.tag)
  })
  need(controls.length<=24&&specs.every(Boolean),'展开链路后策略组无效或超过 24 个。')
  const edges=base.concat(extras)
  need(edges.length<=64,'含前置代理的派生节点总数不能超过 64。')
  const refs=new Map([['DIRECT','direct'],['PROXY','edge-0']])
  for(const [i,t] of tags.entries())refs.set(t,'edge-'+i)
  for(const [i,n] of extras.entries())refs.set(n.tag,'edge-'+(tags.length+i))
  for(const [i,g] of controls.entries())refs.set(g.tag,'group-'+i)
  function ref(tag){
   if(tag==='REJECT')return 'reject'
   need(refs.has(tag),'配置里有无法识别的出口。')
   return refs.get(tag)
  }
  // Preserve original display names in the app. Only opaque edge/group
  // identifiers are allowed in the configuration crossing the VPN boundary.
  if(!reuse)parsed.outbounds=edges.map(n=>n.detour?{...n,detour:ref(n.detour)}:n)
  const groups=controls.map((g,i)=>({
    title:specs[i].sourceTag||g.tag,tag:ref(g.tag),kind:specs[i].type,
    nativeTest:g.type==='urltest',members:[...new Set(g.outbounds.map(ref))],
    ...(g.infin_subnet?{subnet:g.infin_subnet.map(r=>({test:r.test,target:ref(r.target)}))}:{}),
    selection:ref(g.default||g.outbounds[0]),interval:specs[i].interval??300,tolerance:specs[i].tolerance??0
  }))
  const probe=InfinAppleProbe.settings(sections)
  const origins=InfinGroups.originTags(all,tags)
  const plans=Array.from(plansByTag.values()).map(({default:ignored,...plan})=>{
    if(plan.type==='smart'&&probe){
      const {nodes,...settings}=probe,selected={}
      for(const tag of plan.outbounds){
        const option=nodes?.[origins.get(tag)||tag]
        if(option)selected[ref(tag)]=option
      }
      if(Object.keys(selected).length)settings.nodes=selected
      if(Object.keys(settings).length)plan.smartProbe=settings
    }
    return {...plan,...(plan.type==="chain"?{interval:300,tolerance:0}:{}),...(plan.exitSources?{exitSources:plan.exitSources.map(ref)}:{}),tag:ref(plan.tag),outbounds:plan.outbounds.map(ref)}
  })
  const {table,sets}=parseRules(text,sections,group.alias,[...tags,...all.map(g=>g.tag)])
  const final=table.final||group.alias||all[0]?.tag||tags[0]
  const {config,early,rules}=compile(table,sets,refs,ref,final)
  const policy={groups,plans:JSON.stringify(plans),rules:JSON.stringify(rules),final:ref(final),count:table.rules.length,...(table.dnsFailed?{dnsFailed:true}:{}),...(config.route.infin_final_notice?{finalNotice:config.route.infin_final_notice}:{})}
  if(plans.some(p=>p.smartProbe))policy.probeSummary=InfinAppleProbe.summary(probe)
  need(new TextEncoder().encode(JSON.stringify(policy)).length<=160*1024,'策略过大，请减少组或规则数量。')
  const warnings=[...parsed.warnings,...(group.notes||[]).slice(0,12)]
  if(edges.some(n=>n.detour))warnings.push('已配置前置代理。请保持文件策略模式，链路测速需先连接当前隧道。')
  if([...table.rules,...sets.flatMap(s=>s.entries)].some(r=>InfinPolicy.flatConditions(r).some(c=>['url_regex','user_agent'].includes(c.type))))warnings.push('HTTP 规则按可见的明文首个请求匹配。不会解密 HTTPS。')
  if(table.finalNotice||table.rules.some(r=>r.notice))warnings.push('配置包含命中提醒。连接后到「命中提醒」查看最近 32 条记录。')
  if(final==='REJECT')warnings.push('未命中的连接会被拒绝。经默认出口解析的 DNS 也会被拒绝。')
  if(early)warnings.push('提前拒绝优先于一般规则。纯域名拒绝也用于隧道内的 DNS 查询。')
  if(table.dnsFailed)warnings.push('IP 规则解析失败时，原域名将交给默认出口。')
  if([...sections.keys()].some(k=>k&&!['proxy','proxy group','rule','keystore'].includes(k)&&!k.startsWith('ruleset ')&&!k.startsWith('wireguard ')))
    warnings.push('已忽略其他配置段。全局 DNS 与接入方式不变。')
  if(!group.alias&&(table.rules.some(r=>r.target==='PROXY')||all.some(g=>g.outbounds.includes('PROXY'))||final==='PROXY'))
    warnings.push('文件未声明 PROXY，使用第一个节点作为 PROXY。')
  return {...parsed,format:'Surge 本地配置',warnings,policy}
 }
 function parseRules(text,sections,alias,targets){
  const sets=[]
  function resolveSet(kind,value){
    const lines=sections.get('ruleset '+value.toLowerCase())
    need(lines&&!value.includes('://'),'Apple 端请将外部规则放入同一文件的 [Ruleset 名称]。')
    const existing=sets.find(s=>s.tag===value)
    if(!existing)sets.push({tag:value,format:'inline',entries:InfinSurgeRules.readSet(lines.map(v=>v.line).join('\n'),kind==='DOMAIN-SET')})
    return {tag:value}
  }
  const table=InfinSurgeRules.parse(text,alias,targets,{resolveSet,protocols:true})
  need(table.rules.length<=512,'路由规则不能超过 512 条。')
  const allowed=new Set(['logical','domain','domain_suffix','domain_keyword','domain_wildcard','hostname_type','user_agent','url_regex','protocol','source_ip_cidr','source_port','source_port_range','ip_cidr','ip_is_private','ip_asn','geoip','port','port_range','network','network_type','interface','default_interface_address','gateway_ip','rule_set'])
  for(const row of [...table.rules,...sets.flatMap(s=>s.entries)]){
    need(InfinPolicy.flatConditions(row).every(c=>allowed.has(c.type)),'此条件需要桌面网络信息，Apple 隧道未导入。')
  }
  return {table,sets}
 }
 function compile(table,sets,refs,ref,final){
  const config=InfinPolicy.apply({outbounds:[...refs.keys()].map(tag=>({tag}))},{
    ...InfinPolicy.defaults(),sniff:true,final,finalNotice:table.finalNotice,dnsFailed:!!table.dnsFailed,rules:table.rules,ruleSets:sets
  },0)
  const early=InfinPolicy.routeOrder({rules:table.rules,ruleSets:sets}).early.length
  const rules=config.route.rules.filter(r=>r.action!=='sniff').map((r,i)=>i<early?{...r,infin_pre:true}:r.outbound?{...r,outbound:ref(r.outbound)}:r)
  need(rules.length<=513,'含提前匹配步骤的规则总数过多，请简化规则。')
  return {config,early,rules}
 }
 // Keep parser errors free of subscription bodies and parser-internal text.
 function parse(text,currentNames){
  try{return decode(text,currentNames)}
  catch(e){
   if(/链式代理|链内 Smart|Smart 组.*候选/.test(e?.message||''))return {error:'请核对代理链首尾的 Smart 组、固定节点及可用候选。需要在同一文件内提供节点。'}
   if(/underlying-proxy|前置代理|代理链|测速地址仅支持|test-timeout 须为/.test(e?.message||''))
    return {error:'请核对前置代理的目标、循环引用与测速参数。使用前置代理时，请在同一文件提供 [Proxy] 和相关策略。'}
   if(currentNames!==undefined&&/^\s*\[\s*Proxy\s*\]/im.test(text))
    return {error:'文件中已有 [Proxy]。请关闭「使用当前配置的节点」，或移除文件中的节点段。'}
   const n=/^第 \d+ 行/.exec(e?.message||'')?.[0]
   const hint=currentNames===undefined?'请提供 [Proxy] 或选择使用当前配置的节点。':'请核对当前配置中的节点名称。'
   return {error:(n?n+' · ':'')+hint+'支持 [Proxy Group]、[Rule] 和内联规则集，不下载外部列表。'}
  }
 }
 // Unlike a complete document, a module must be entirely understood. The
 // only input supplied from the profile is the names of existing targets.
 function localModule(text,nodes,titles){
  let why='请检查模块格式。'
  try{
   need(typeof text==='string'&&new TextEncoder().encode(text).length<=65536&&
    !/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f\u2028\u2029\u202a-\u202e\u2066-\u2069]/.test(text))
   need(Array.isArray(nodes)&&nodes.length>0&&nodes.length<=64&&Array.isArray(titles)&&titles.length<=24)
   const refs=new Map([['DIRECT','direct']])
   function put(name,tag){
    need(typeof name==='string'&&name&&name!=='REJECT'&&!refs.has(name))
    refs.set(name,tag)
   }
   nodes.forEach((s,i)=>put(s,'edge-'+i))
   titles.forEach((s,i)=>put(s,'group-'+i))
   const sections=new Map(),meta=new Set()
   let segment='',name=''
   for(const [i,row] of text.replace(/^\uFEFF/,'').split(/\r\n?|\n/).entries()){
    const line=row.trim()
    if(!line)continue
    why='第 '+(i+1)+' 行 · 只支持本地规则、内联规则集和名称等说明。'
    need(i<4096&&line.length<=4096&&!/^#\s*(?:include|managed-config)\b/i.test(line)&&!line.includes('{{{'))
    if(line.startsWith('#!')){
     const item=/^#!(name|desc|author|version)\s*=\s*(.+)$/i.exec(line)
     need(!segment&&item&&!meta.has(item[1].toLowerCase())&&item[2].length<=256&&!item[2].includes('://'))
     meta.add(item[1].toLowerCase())
     if(item[1].toLowerCase()==='name'){
      name=item[2].trim()
      need(name&&name.length<=80&&!/[\p{Cc}\p{Cf}]/u.test(name))
     }
     continue
    }
    if(/^(?:#|;|\/\/)/.test(line))continue
    if(line.startsWith('[')){
     const header=/^\[\s*(Rule|Ruleset\s+([^\[\]{}\/\\,:]{1,64}))\s*\]$/i.exec(line)
     need(header)
     segment=header[2]?'ruleset '+header[2].trim().toLowerCase():'rule'
     need(segment!=='ruleset '&&!sections.has(segment)&&sections.size<17)
     sections.set(segment,[])
     continue
    }
    if(!segment){segment='rule';sections.set(segment,[])}
    sections.get(segment).push({line})
   }
   why='请添加规则，出口可用现有节点、策略组原名、DIRECT 或 REJECT。规则集须在同一模块内。'
   const rows=sections.get('rule')
   need(rows?.length&&rows.length<=256)
   const {table,sets}=parseRules('[Rule]\n'+rows.map(r=>r.line).join('\n'),sections,'',[...refs.keys()])
   why='模块不能替换 FINAL，不能保留未引用的规则集。'
   need(!table.final&&table.rules.length&&new Set(sets.map(s=>s.tag.toLowerCase())).size===sections.size-1)
   const bindings={}
   why='出口无效或规则无法编译。PROXY 需要同名策略组。'
   function ref(tag){
    const key=refs.get(tag)
    need(key)
    if(key!=='direct')bindings[key]=tag
    return key
   }
   const {rules}=compile(table,sets,refs,ref,'DIRECT')
   const encoded=JSON.stringify(rules)
   why='展开后的模块过大，请减少规则。'
   need(new TextEncoder().encode(encoded).length<=128*1024)
   return {name:name||'本地模块',bindings,rules:encoded,count:table.rules.length}
  }catch(_){return {error:why}}
 }
 return {parse,localModule}
})()

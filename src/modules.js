// Local, data-only overlays. Never mutate the imported profile or fetch an
// embedded resource while compiling a module. First enabled module wins.
;(()=>{
 'use strict'
 const check=(ok,text)=>{if(!ok)throw new Error(text)}
 const bytes=text=>new TextEncoder().encode(text).length
 const plain=obj=>obj!==null&&typeof obj==='object'&&!Array.isArray(obj)
 const invalid=/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f\u202a-\u202e\u2066-\u2069]/
 const allowed=new Set(['name','desc','author','homepage','version','icon','arguments','arguments-desc','system','requirement','category','date','update-url','url'])
 const argumentName=/^[A-Za-z0-9_]{1,48}$/
 const forbidden=new Set(['__proto__','prototype','constructor'])
 const paramValue=s=>typeof s==='string'&&s.length<=300&&!/[\r\n\x00-\x1f{},\u2028\u2029]/.test(s)&&!invalid.test(s)
 const lab=new Set(['url rewrite','header rewrite','body rewrite','map local','panel'])
 const fields=new Set(['general','host','ssid setting','rule'])
 const generalKeys=new Set(['always-real-ip','dns-server','encrypted-dns-server'])
 const kv=(s,desc)=>{
  const i=s.indexOf('=')
  check(i>0&&i<s.length-1,desc+'请使用 名称 = 值')
  return [s.slice(0,i).trim().toLowerCase(),s.slice(i+1).trim()]
 }
 function scan(text){
  check(typeof text==='string'&&text.trim()&&bytes(text)<=262144,'模块文件应在 256 KiB 以内')
  check(!invalid.test(text),'模块含有控制字符')
  const meta=Object.create(null),items=[],params=[],names=new Set()
  let section=''
  for(const [i,raw] of text.replace(/^\uFEFF/,'').split(/\r\n?|\n/).entries()){
   const line=raw.trim(),at='第 '+(i+1)+' 行 · '
   if(!line)continue
   check(i<10000&&line.length<=4096,at+'模块行数或行长超出上限')
   if(line.startsWith('#!')){
    check(!section,at+'模块说明和参数应写在第一段前')
    const [key,value]=kv(line.slice(2),at)
    check(allowed.has(key)&&!Object.hasOwn(meta,key),at+'未支持或重复的模块元数据')
    check(value&&value.length<=(key==='name'?80:2048),at+'说明过长或为空')
    meta[key]=value
    continue
   }
   check(!/^#\s*(?:include|managed-config)\b/i.test(line),at+'模块不能引入其他文件')
   if(/^(?:#|;|\/\/)/.test(line))continue
   const header=/^\[([^\[\]]+)\]$/.exec(line)
   if(header){
    section=header[1].trim().replace(/\s+/g,' ')
    const k=section.toLowerCase()
    check(!/^proxy( group)?$/.test(k),at+'模块只允许引用已有节点或策略组')
    check(fields.has(k)||lab.has(k)||/^ruleset [^,:{}]{1,64}$/i.test(section),at+'支持规则、DNS、主机映射和独立 HTTP 调试段。脚本须另行检查，解密段不导入')
    section=k.startsWith('ruleset ')?'ruleset '+section.slice(8):k
    continue
   }
   check(section,at+'请先填写段名，如 [Rule]')
   items.push({section,line,n:i+1})
  }
  check(items.length,'没有可用的模块内容')
  if(meta.arguments){
   for(const decl of meta.arguments.split(',')){
    const idx=decl.indexOf(':'),key=(idx===-1?decl:decl.slice(0,idx)).trim()
    const value=idx===-1?'':decl.slice(idx+1).trim()
    check(argumentName.test(key)&&!forbidden.has(key)&&!names.has(key)&&paramValue(value)&&names.size<32,'参数名称、默认值无效或重复，最多 32 个')
    names.add(key);params.push({key,value})
   }
  }
  for(const {line,n} of items){
   const rest=line.replace(/\{\{\{([a-zA-Z0-9_]+)\}\}\}/g,(_,key)=>{
    check(names.has(key),'第 '+n+' 行 · 引用了未声明的模块参数')
    return ''
   })
   check(!rest.includes('{{{')&&!rest.includes('}}}'),'第 '+n+' 行 · 参数占位符应使用三层花括号')
  }
  return {name:meta.name||'未命名模块',meta,params,items,hasLab:items.some(row=>lab.has(row.section)),hasPolicy:items.some(row=>!lab.has(row.section))}
 }
 function expand(source,values,platform){
  const info=scan(source)
  const {meta,params,items}=info
  check(plain(values)&&Object.keys(values).every(k=>params.some(p=>p.key===k)&&paramValue(values[k])),'请核对模块参数，值不能包含换行、逗号或花括号')
  if(meta.system){
   const system=meta.system.trim().toLowerCase()
   check(system===platform||system==='mac'&&platform==='macos','此模块指定了其他操作系统，未启用')
  }
  if(meta.requirement){
   // Do not pretend infin has a Surge core version or execute expressions.
   const m=/^\s*SYSTEM\s*={1,2}\s*['"]([a-z]+)['"]\s*$/i.exec(meta.requirement)
   check(m&&m[1].toLowerCase()===platform,'无法满足此模块声明的系统或内核条件，未启用')
  }
  const table=new Map(params.map(({key,value})=>[key,Object.hasOwn(values,key)?values[key]:value]))
  const sections=new Map()
  let size=0
  for(const row of items){
   const value=row.line.replace(/\{\{\{([a-zA-Z0-9_]+)\}\}\}/g,(_,key)=>{
    const text=table.get(key)
    check(text?.trim(),'请填写参数 '+key)
    return text.trim()
   })
   size+=value.length
   check(value.length<=4096&&size<=524288&&!/^(?:\[|#|;|\/\/)/.test(value),'第 '+row.n+' 行 · 参数展开后长度或格式无效')
   if(!sections.has(row.section))sections.set(row.section,[])
   sections.get(row.section).push({n:row.n,line:value})
  }
  return {...info,sections}
 }
 // Copy only the data sections into a fresh, reviewable draft. Expanding
 // parameters must never introduce a new section, URL include or trigger.
 function httpDraft(record,platform=''){
  const expanded=expand(record.text,record.args||{},platform)
  check(expanded.hasLab,'此模块没有 HTTP 调试段')
  const out=[]
  let section='',cursor=new Map()
  // Keep interleaved sections in file order, including repeated headers.
  for(const {section:key,n} of expanded.items){
   if(!lab.has(key))continue
   const j=cursor.get(key)||0
   const line=expanded.sections.get(key)[j].line
   cursor.set(key,j+1)
   check(!/[\r\n]/.test(line)&&!line.startsWith('['),'第 '+n+' 行 · 调试段含有额外指令')
   if(key==='panel')check(!/(?:^|[,\s])script(?:-name|-path)?\s*=/i.test(line),'混合模块只导入静态面板。需要脚本时请在独立调试页手工载入本机文件。')
   if(key!==section){section=key;out.push('['+key.replace(/\b\w/g,c=>c.toUpperCase()).replace('Url','URL')+']')}
   out.push(line)
  }
  return {origin:'http://echo.invalid',listen:false,scripts:{},modules:[{label:expanded.name,enabled:true,content:out.join('\n')}]}
 }
 function validate(records){
  check(Array.isArray(records)&&records.length<=32,'最多保存 32 个模块')
  let size=0
  for(const rec of records){
   check(plain(rec)&&rec.seconds===undefined&&typeof rec.enabled==='boolean'&&typeof rec.text==='string'&&plain(rec.args),'模块存档格式错误')
   size+=bytes(rec.text)
   check(size<=1048576,'全部模块的原文合计不能超过 1 MiB')
   const info=scan(rec.text)
   const {params,hasPolicy}=info
   if(rec.period!==undefined)check(Number.isInteger(rec.period)&&rec.period>=0&&rec.period<=43200&&(!rec.period||rec.url&&ruleUpdatesOnly(info)),'定时更新只适用于 HTTPS 纯规则模块，周期为 1 至 43200 分钟')
   if(rec.live!==undefined)check(typeof rec.live==='boolean'&&(!rec.live||rec.period>0),'模块热更新需先开启定时更新')
   for(const key of ['at','changedAt','changes','failedAt','failures'])if(rec[key]!==undefined)check(Number.isSafeInteger(rec[key])&&rec[key]>=0,'模块更新时间或次数无效')
   check(hasPolicy,'纯 HTTP 文件请在「HTTP 调试」中打开')
   check(Object.keys(rec.args).every(k=>params.some(p=>p.key===k)&&paramValue(rec.args[k])),'模块存档的参数无效')
   if(rec.url)InfinPolicy.publicURL(rec.url)
   check(rec.url===undefined||typeof rec.url==='string','模块来源格式无效')
   if(rec.checked!==undefined)check(Number.isSafeInteger(rec.checked)&&rec.checked>=0,'检查时间无效')
  }
  return true
 }
 function dnsLayers(original,active){
  const general=new Map(),hosts=[],network=[]
  let section=''
  for(const raw of String(original||'').split(/\r\n?|\n/)){
   const line=raw.trim()
   if(!line||/^(?:#|;|\/\/)/.test(line))continue
   if(/^\[(general|host|ssid setting)\]$/i.test(line)){section=line.slice(1,-1).toLowerCase();continue}
   if(section==='general'){
    const [key,value]=kv(line,'主配置 · ')
    check(!general.has(key)&&generalKeys.has(key),'主配置的 General 选项重复或无效')
    general.set(key,value)
   }else if(section==='host')hosts.push({line,n:0})
   else if(section==='ssid setting')network.push({line,n:0})
   else throw new Error('请先检查主配置的 DNS 选项')
  }
  for(const mod of [...active].reverse()){
   const used=new Set()
   for(const {n,line} of mod.sections.get('general')||[]){
    const [k,v]=kv(line,'第 '+n+' 行 · ')
    check(generalKeys.has(k)&&!used.has(k),'第 '+n+' 行 · General 仅支持 dns-server、encrypted-dns-server、always-real-ip，每项只可写一次')
    used.add(k)
    const m=/^%(APPEND|INSERT)%\s+(.+)$/i.exec(v)
    check(m||!v.startsWith('%'),'第 '+n+' 行 · 请使用 %INSERT% 或 %APPEND%')
    let val=m?m[2].trim():v
    const prior=general.get(k)
    if(m&&prior&&prior.toLowerCase()!=='off'){
     val=m[1].toUpperCase()==='INSERT'?val+', '+prior:prior+', '+val
    }
    general.set(k,val)
   }
   hosts.unshift(...(mod.sections.get('host')||[]))
   network.unshift(...(mod.sections.get('ssid setting')||[]))
  }
  const sections=new Map([['general',[...general].map(([k,v])=>({n:0,line:k+' = '+v}))],['host',hosts],['ssid setting',network]])
  const dns=InfinPolicy.profileDNS(sections)
  check(!dns.ignored.length,'包含未支持的 DNS 选项或脚本，请先移除')
  return dns.text
 }
 function compose(policy,records,targets,platform=''){
  if(records===undefined||Array.isArray(records)&&records.length===0)return policy
  validate(records)
  const mods=records.filter(r=>r.enabled).map(r=>expand(r.text,r.args,platform))
  if(!mods.length)return policy
  const sets=[...policy.ruleSets]
  for(const {sections} of mods){
   for(const [key,rows] of sections){
    if(!key.startsWith('ruleset '))continue
    const name=key.slice(8)
    check(name.toUpperCase()!=='LAN','LAN 是保留的内置规则集名称')
    const index=sets.findIndex(s=>s.tag===name||s.format==='inline'&&s.inlineName===name)
    const base=sets[index]
    check(!base||base.format==='inline','不能将模块里的内联规则合并到远程规则集')
    const more=InfinSurgeRules.readSet(rows.map(r=>r.line).join('\n'))
    const entries=[...(base?.entries||[]),...more]
    const item={...(base||{tag:name,format:'inline',url:'',inlineName:name,seconds:0}),entries}
    if(base)sets[index]=item;else sets.push(item)
   }
  }
  const known=new Map()
  for(const set of sets){
   known.set(set.tag,set)
   if(set.format==='inline'&&set.inlineName)known.set(set.inlineName,set)
  }
  function resolveSet(kind,value){
   const set=known.get(value)
   check(set&&!/[:/]/.test(value),'模块只能引用本机已存在的规则集或内联规则集')
   return {tag:set.tag}
  }
  const rules=[]
  let dns=false
  for(const {name,sections} of mods){
   if(['host','general','ssid setting'].some(k=>sections.has(k)))dns=true
   const rows=sections.get('rule')
   if(!rows)continue
   const text='[Rule]\n'+rows.map(r=>r.line).join('\n')
   const table=InfinSurgeRules.parse(text,'',targets,{resolveSet,protocols:true,provenance:true})
   check(!table.final,'模块不能覆盖 FINAL，请在主配置里设置默认出口')
   for(const row of table.rules)rules.push({...row,origin:'module',moduleName:name,sourceLine:rows[row.sourceLine-2].n})
  }
  const result={...policy,rules:rules.concat(policy.rules),ruleSets:sets}
  if(dns)result.dnsProfile=dnsLayers(policy.dnsProfile,mods)
  return result
 }
 function ruleUpdatesOnly(info){
  return info.items.every(r=>r.section==='rule'||r.section.startsWith('ruleset '))
 }
 // A timer may refresh data within an already approved rule scope only.
 // Additions to allowed exits, DNS, module arguments or system requirements
 // are reviewed interactively. Metadata can never redirect the source.
 function updateRules(policy,rec,newText,targets,platform){
  const before=scan(rec.text),after=scan(newText)
  const signature=info=>JSON.stringify([
   info.name,info.meta.requirement||'',info.meta.system||'',
   info.params.map(p=>p.key).sort(),[...new Set(info.items.map(r=>r.section))].sort()
  ])
  check(ruleUpdatesOnly(before)&&ruleUpdatesOnly(after)&&signature(before)===signature(after),'模块类型或参数已变化，请手动预览')
  const next={...rec,text:newText}
  const view=r=>compose({...policy,rules:[]},[{...r,enabled:true}],targets,platform).rules
  const scope=r=>JSON.stringify([r.target,r.rejectMethod||'',!!r.preMatch,r.notice||null])
  const allowed=new Set(view(rec).map(scope))
  check(view(next).every(r=>allowed.has(scope(r))),'模块声明了新的出口或通知，请手动预览')
  return next
 }
 globalThis.InfinModules=Object.freeze({scan,expand,validate,compose,httpDraft,ruleUpdatesOnly,updateRules})
})()

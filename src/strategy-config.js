// Group configuration uses the same validated model as the visual editor.
// PROXY may select a managed group, but a Smart relay itself receives only nodes.
function proxyGroups(m){
 return m.groups.filter(g=>['smart','selector','fallback','load-balance','urltest','chain','subnet'].includes(g.type))
}
function proxyMembers(m,tags){
 return m.dynamic?tags:tags.concat(proxyGroups(m).map(g=>g.tag))
}
function selectedPath(m,tags){
 const path=['PROXY']
 if(m.dynamic||m.auto)return path
 const names=new Map(m.groups.map(g=>[g.tag,g]))
 let name=m.picked||tags[0]
 while(name&&!path.includes(name)&&path.length<=65){
  path.push(name)
  const g=names.get(name)
  if(g?.type!=='selector')break
  name=g.default||g.outbounds[0]
  if(g.underlyingProxy||!name&&(g.filter||g.includes||g.externalId||g.includeAll)){
   try{name=InfinGroups.build(m.groups,tags,list(m).map(n=>n.node)).find(row=>row.tag===g.tag)?.default}
   catch{break}
  }
 }
 return path
}
function selectedSmart(m){
 if(m.dynamic==='smart')return 'PROXY'
 if(m.auto||m.dynamic)return ''
 const last=selectedPath(m,list(m).map(n=>n.tag)).at(-1)
 return m.groups.some(g=>g.tag===last&&g.type==='smart')?last:''
}
function nextSmartName(){
 const names=new Set([...list(),...model.groups].map(g=>g.tag.normalize('NFKC').toUpperCase()))
 if(!names.has('SMART'))return 'Smart'
 let n=2
 while(names.has('SMART '+n))n++
 return 'Smart '+n
}
function smartExample(){
 return '[Proxy Group]\n'+nextSmartName()+' = smart, include-all-proxies=true'
}
// PROXY is a selectable destination. A rule file can send unmatched flows
// to a different policy, so never label PROXY as the active path for those.
function overviewPolicies(){
 const direct=model.mode===2,final=model.mode===0?model.policy.final:''
 const distinct=final&&final!=='PROXY'
 const picked=model.picked||''
 const group=tag=>model.groups?.find(g=>g.tag===tag)
 const target=group(final)
 function label(g,name){
  if(name==='DIRECT')return '本地直连'
  if(name==='REJECT')return '拒绝连接'
  if(!g)return name
  if(g.type==='smart')return g.tag+' · Smart'
  const current=g.type==='subnet'?networkState(g)?.name:
    stat.running&&!dirty&&!readIssues.status&&!readIssues.proxies&&g.type==='selector'&&
    g.outbounds?.includes(runtime[g.tag]?.now)?runtime[g.tag].now:''
  if(current)return g.tag+' → '+current
  if(g.type==='subnet')return g.tag+' · 按网络选择'
  return g.tag
 }
 const policy=distinct?label(target,final):direct?'直连':model.dynamic?dynamicLabels[model.dynamic]:model.auto?'自动优选':group(picked)?label(group(picked),picked):'手动选择'
 const chosen=!direct&&(model.dynamic?'PROXY':model.auto?'':group(picked)?.tag)||''
 const destination=distinct?target?.tag||'':chosen
 const node=direct?'本地直连':model.dynamic?distinct?dynamicLabels[model.dynamic]:'按连接选择':model.auto?'自动优选':picked?label(group(picked),picked):'未选择'
 return [
  {caption:distinct?'未命中规则':'默认策略',action:destination?'path-group:0':distinct?'goto:5':'goto:3',tag:destination,icon:'waypoints',value:policy},
  {caption:distinct?'PROXY 选择':group(picked)?'所选策略组':'所选节点',action:chosen?'path-group:1':direct?'goto:5':'goto:1',tag:chosen,icon:'globe',value:node}
 ]
}
// Keep untrusted policy tags out of selector strings, HTML and action codes.
// A manual picker and its editable definition have the same displayed name.
// Navigating here may only reveal or expand controls, never submit a choice.
function revealPolicyGroup(tag){
 if(tab!==3||typeof tag!=='string'||!tag||document.querySelector('dialog[open]'))return
 const index=(model.groups||[]).findIndex(g=>g.type==='selector'&&g.tag===tag)
 const picker=index!==-1?document.getElementById('route-choice-'+index):null
 const find=()=>Array.from(document.querySelectorAll('[data-policy]')).find(n=>n.dataset.policy===tag)
 let selected=picker||find()
 if(!selected&&tag==='PROXY')selected=document.getElementById('route-choice--1')||document.querySelector('#strategy select')
 if(!selected)return
 const folded=selected.querySelector('.w-sm-fold[aria-expanded="false"]')
 if(folded){
  smartPanelAction(folded.dataset.act)
  selected=find()
  if(!selected)return
 }
 const focus=selected.matches('select')?selected:selected.querySelector('.w-sm-fold,button:enabled')||selected
 if(focus===selected&&!selected.matches('select'))selected.tabIndex=-1
 focus.classList.add('w-policy-anchor')
 focus.scrollIntoView({block:'center',inline:'nearest'})
 focus.focus({preventScroll:true})
}
function policyRows(){
 return overviewPolicies().map(({caption,action,icon,value},index)=>{
  if(desktop)return deskLink(action,caption,icon,value).replace('<button ','<button data-path-row="'+index+'" ')
  return '<div data-path-row="'+index+'" class="w-pref"><span>'+caption+'</span><button type="button" class="work-btn" data-act="'+action+'">'+i(icon,16)+'<span title="'+esc(value)+'">'+esc(value)+'</span></button></div>'
 }).join('')
}
function refreshPolicyRows(){
 if(tab!==0||!document.querySelector('[data-path-row]'))return
 overviewPolicies().forEach(({value},index)=>{
  const output=document.querySelector('[data-path-row="'+index+'"] '+(desktop?'strong':'button span[title]'))
  if(output&&output.textContent!==value){output.textContent=value;output.title=value}
 })
}
function strategyTools(){
 const ready=list().length>0
 const hasSmart=model.dynamic==='smart'||model.groups.some(g=>g.type==='smart')
 const tools=mini('config-groups','从配置添加','file-text')+
    (!hasSmart&&ready?mini('add-smart','使用 Smart','plus','primary'):'')
 const tags=list().map(n=>n.tag)
 const path=selectedPath(model,tags)
 const current=model.dynamic?dynamicLabels[model.dynamic]:model.auto?'自动优选':path.slice(1).join(' → ')
 let description=''
 if(!ready)description=note('先导入并启用代理节点，再配置策略组。')+mini('goto:2','订阅管理')
 else if(!hasSmart)description=note('「使用 Smart」会创建智能组并设为默认，包含当前 '+tags.length+' 个节点，随订阅更新。')
 const route=model.mode===2?'当前为直连模式，代理组暂不接管流量。':model.mode===0?'规则模式 · 未命中时走 '+model.policy.final:''
 const head='<div class="w-route-line"><span class="w-label">PROXY</span><b>'+esc(current||'未选择')+'</b>'+(route?'<small>'+esc(route)+'</small>':'')+'</div>'
 const manual=model.groups.filter(g=>g.type==='selector')
 let choices=''
 if(ready&&proxyGroups(model).length){
  try{
   const resolved=InfinGroups.build(model.groups,tags,list().map(n=>n.node))
   const options=(target,members,value,index)=>{
    const names=new Map(model.groups.map(g=>[g.tag,g.type]))
    const html=members.map(n=>'<option value="'+esc(n)+'"'+(value===n?' selected':'')+'>'+esc(n)+(names.get(n)==='smart'?' · Smart':names.get(n)==='selector'?' · 手动组':names.get(n)==='subnet'?' · 按网络选择':'')+'</option>').join('')
    return '<div class="w-route-picker"><label class="w-field w-grow"><span>'+esc(target)+'</span><select id="route-choice-'+index+'">'+(!value?'<option value="" disabled selected>选择策略或节点</option>':'')+html+'</select></label>'+mini('group-choose:'+index,'选用')+'</div>'
   }
   choices=options('默认出口',[...proxyGroups(model).map(g=>g.tag),...tags],!model.auto&&!model.dynamic?model.picked||tags[0]:'',-1)
   for(const g of manual){
    const row=resolved.find(r=>r.tag===g.tag)
    if(row)choices+=options(g.tag,row.outbounds,row.default,model.groups.indexOf(g))
   }
  }catch{choices=note('部分成员已失效。请在下方编辑策略组，检查成员或筛选条件。')}
 }
 return snippet('默认策略',head+description+(choices?'<div class="w-route-pickers">'+choices+'</div>':''),tools)
}
// Network selection is a per-flow kernel decision. Never infer a live
// selection from the group's fallback, stale stats or a configured SSID.
function networkState(g){
 if(!g||g.type!=='subnet'||!stat.running||dirty||readIssues.status||readIssues.proxies)return
 const live=runtime[g.tag]?.infin_subnet
 if(!live||!Number.isInteger(live.rule)||!g.outbounds?.includes(live.name))return
 if(live.rule===-1){
  if(!Number.isSafeInteger(live.until)||live.until<=0)return
 }else if((live.rule===0?g.default:g.subnet?.[live.rule-1]?.target)!==live.name)return
 return live
}
function subnetCards(){
 return (model.groups||[]).map((g,j)=>{
  if(g.type!=='subnet')return ''
  const live=networkState(g)
  let summary=readIssues.status?'正在重新读取内核状态':!stat.running?'启动后显示当前出口':dirty?'应用更改后显示当前出口':readIssues.proxies?'暂时无法读取出口，正在重试':'等待增强内核返回选路结果'
  const pin=live?.rule===-1
  if(live)summary=pin?'临时固定至 '+new Date(live.until).toLocaleString('zh-CN',{hour12:false}):
   live.rule?'命中第 '+live.rule+' 条 · '+InfinGroups.subnetLabel(g.subnet[live.rule-1].test):'当前使用默认出口'
  const tools=live?mini('subnet-choose:'+j,'临时选择')+(pin?mini('subnet-auto:'+j,'恢复自动'):''):''
  return '<section data-policy="'+esc(g.tag)+'" class="w-monitor w-subnet"><div class="w-title"><b>'+esc(g.tag)+' · 按网络选择'+(live?' → '+esc(live.name):'')+'</b><div class="w-actions">'+tools+'</div></div>'+
    note(summary+' · 默认走 '+g.default)+
    (g.subnet?.some(x=>/^(?:legacy|bssid|ssid):/.test(x.test))?note('无线网络信息受系统权限限制。条件无法读取时继续匹配下一条，均未命中时使用默认出口。'):'')+'</section>'
 }).join('')
}
function adjustSubnet(index,restore){
 const g=model.groups[index],live=networkState(g),pid=stat.pid
 if(!live||!pid)issue('请等待网络策略实况刷新。')
 const apply=async (name,seconds)=>{
  if(!networkState(g)||model.groups[index]!==g||stat.pid!==pid)issue('内核或策略组已变化，请刷新后重试。')
  await api('select',{group:g.tag,name,seconds,pid},'PUT')
  if(model.groups[index]!==g||stat.pid!==pid)return
  // Invalidate a GET that started before this selection.
  runtimeGeneration++
  runtime={...runtime,[g.tag]:undefined}
  try{
   const version=runtimeGeneration
   const result=await api('proxies')
   if(version===runtimeGeneration&&stat.pid===pid&&result.proxies?.[g.tag]?.infin_subnet){
    runtime=result.proxies
    readIssues.proxies=false
   }
  }catch{}
  const stats=$('#w-stats')
  if(stats)stats.innerHTML=stats.rendered=statusPanel()
  say(seconds?'本组已临时固定到 '+name:'已恢复按网络自动选择')
 }
 if(restore){
  if(live.rule!==-1)issue('本组已经恢复自动选择。')
  return confirmAction('恢复按网络选择','将解除「'+g.tag+'」的临时固定，现有连接不受影响。',()=>apply('',0),'恢复自动')
 }
 const options=g.outbounds.map(n=>'<option value="'+esc(n)+'"'+(n===live.name?' selected':'')+'>'+esc(n)+'</option>').join('')
 const form=openDialog('临时选择出口','<label class="w-field"><span>'+esc(g.tag)+'</span><select name="member">'+options+'</select></label>'+
  '<label class="w-field"><span>有效期</span><select name="seconds"><option value="900">15 分钟</option><option value="3600">1 小时</option><option value="21600">6 小时</option><option value="86400">24 小时</option></select></label>'+
  '<p class="w-note" aria-live="polite"></p>',data=>apply(data.get('member'),Number(data.get('seconds'))),'确认选择')
 const member=form.elements.member
 member.onchange=()=>{form.querySelector('p.w-note').textContent=(
  member.value==='DIRECT'?'本组的新连接将直接访问目标。':member.value==='REJECT'?'本组的新连接将被拒绝。':'本组的新连接会使用选定出口。')+'切网后仍然有效，到期或重启内核后恢复自动。'}
 member.onchange()
}
function strategyPage(){
 return '<div class="w-stack">'+strategyTools()+'<div id="w-stats">'+statusPanel()+'</div>'+
  '<div class="w-strategies">'+groupPage()+'<div id="w-groups"></div></div></div>'
}
function saveEditedGroups(next){
 // The single-row editor keeps its index when a group is renamed.
 if(next.length===model.groups.length){
  const index=model.groups.findIndex((g,j)=>g.tag!==next[j].tag)
  if(index!==-1){
   const old=model.groups[index].tag,name=next[index].tag
   if(model.picked===old)model.picked=name
   if(model.policy.final===old)model.policy.final=name
   for(const rule of model.policy.rules)if(rule.target===old)rule.target=name
  }
 }
 model.groups=next
 markChanged('策略组已保存')
}
let switchingGroup=false
async function useStrategyChoice(index,name){
 if(switchingGroup)issue('正在切换策略，请稍候。')
 if(studioDesktop&&deskDraft())issue('请先保存或取消正在编辑的策略。')
 const previous=model
 const root=index===-1
 const source=root?null:model.groups[index]
 if(!root&&source?.type!=='selector')issue('请选择有效的手动组。')
 if(!name)issue('请先选择一个节点或策略组。')
 const target=root?'PROXY':source.tag
 const next=root?{...model,auto:false,dynamic:'',picked:name}:
  {...model,groups:model.groups.map(g=>g===source?{...g,default:name}:g)}
 const selector=currentModel(next).outbounds.find(g=>g.tag===target&&g.type==='selector')
 if(!selector?.outbounds.includes(name)||selector.default!==name)issue('该选项已失效，请检查组成员。')
 const requiresApply=root&&!!(model.auto||model.dynamic)
 const live=stat.running&&!dirty&&!requiresApply
 const pid=stat.pid
 switchingGroup=true
 try{
  if(live){
   if(serverMode)await serverSelect(target,name,next)
   else await api('select',{group:target,name},'PUT')
   if(model!==previous||stat.pid!==pid||!stat.running||dirty||(!root&&source!==model.groups[index])){
    dirty=true
    issue('运行状态已变化，请重新核对并应用策略。')
   }
  }
  if(root){model.dynamic='';model.auto=false;model.picked=name}
  else source.default=name
  if(live)runtime[target]={...runtime[target],now:name}
  if(stat.running&&requiresApply)dirty=true
  save()
  say(target+' 已选「'+name+'」'+(stat.running&&dirty?'，请应用更改':''))
  render()
 }finally{switchingGroup=false}
}
// Keep source line numbers for errors without putting proxy passwords, scripts or
// unrelated profile sections into the strategy editor or the saved model.
function profileSections(text){
 if(typeof text!=='string'||new TextEncoder().encode(text).length>1048576)issue('请提供 1 MiB 以内的配置。')
 const lines=text.replace(/^\uFEFF/,'').split(/\r\n?|\n/)
 let active=false,sections=false,found=false
 const clean=lines.map((s,j)=>{
  if(!s.trimStart().startsWith('['))return active?s:''
  const m=/^\[([^\]]+)\]\s*(?:(?:#|;|\/\/).*)?$/.exec(s.trim())
  if(!m)issue('第 '+(j+1)+' 行 · 配置段标题格式有误。')
  sections=true
  const key=m[1].trim().replace(/\s+/g,' ').toLowerCase()
  if(key==='rules'||key==='proxy groups')issue('第 '+(j+1)+' 行 · 请使用 [Proxy Group] 或 [Rule]。')
  active=key==='proxy group'||key==='rule'
  if(active)found=true
  return active?(key==='rule'?'[Rule]':'[Proxy Group]'):''
 })
 if(sections&&!found)issue('未找到 [Proxy Group] 或 [Rule]。')
 if(sections&&lines.slice(0,lines.findIndex(s=>s.trimStart().startsWith('['))).some(s=>/^[^#;=\r\n]+=\s*(smart|select)\s*,/i.test(s)))issue('请在策略组定义前加上 [Proxy Group]。')
 return sections?clean.join('\n').trimEnd():text
}
// The rule editor stages its generated Smart groups together with the edited
// rule. A failed preview, a collision or a bad filter never edits the live graph.
function editedRuleModel(state,policy){
 const batch={merged:state.groups.slice(),added:[]}
 const tags=list(state).map(r=>r.tag)
 const names=new Set([...tags,...state.groups.map(g=>g.tag)])
 const resolve=InfinGroups.regexTargets(batch,tags)
 function target(name){
  if(names.has(name)||!/^REGEX\(.*\)$/i.test(name))return name
  return resolve(name.slice(6,-1))
 }
 const rules=policy.rules.map(r=>{
  const name=target(r.target)
  return name===r.target?r:{...r,target:name}
 })
 const final=target(policy.final)
 const used=new Set([final,...rules.map(r=>r.target),state.picked,state.studioGlobal?.picked,state.studioRules?.picked])
 for(const g of batch.merged){
  for(const t of g.outbounds)used.add(t)
  for(const t of g.includes||[])used.add(t)
  used.add(g.underlyingProxy)
 }
 for(const p of state.profiles)for(const n of p.nodes)used.add(n.detour)
 const groups=batch.merged.filter(g=>!g.ruleRegex||g.type!=='smart'||used.has(g.tag)||state.modules?.length)
 const candidate={...state,groups,policy:{...policy,rules,final}}
 if(batch.added.length||groups.length!==state.groups.length){
  currentModel(candidate)
  selectionPlan(candidate)
 }
 return candidate
}
function groupBatch(text){
 const nodes=list(),tags=nodes.map(n=>n.tag)
 if(!tags.length)issue('请先导入并启用要使用的节点。')
 const source=profileSections(text)
 const rulesOnly=/^\[Rule\]$/m.test(source)&&!/^\[Proxy Group\]$/m.test(source)
 try{
  const batch=rulesOnly?{added:[],merged:model.groups.slice(),alias:''}:
   InfinGroups.parseBatch(source,tags,model.groups,{replaceExisting:true,allowDirect:true,scheduled:true,surgeSmart:true})
  const {added,merged,alias}=batch
  const route=InfinSurgeRules.parse(source,alias,[...tags,...merged.map(g=>g.tag)],{resolveRegex:InfinGroups.regexTargets(batch,tags)})
  const replaced=added.filter(g=>model.groups.some(old=>old.tag===g.tag)).map(g=>g.tag)
  const resolved=InfinGroups.build(merged,tags,nodes.map(n=>n.node))
  const result={added,merged,route,replaced,notes:batch.notes||[],resolved:added.map(g=>resolved.find(r=>r.tag===g.tag))}
  importModel(result)
  return result
 }catch(e){issue(String(e.message||'请检查策略组和规则配置。').slice(0,200))}
}
// Probe options live outside node credentials and the exported core config.
// The proxy resolves these hostnames remotely. Match the complete HTTPS URL
// here and in the relay, never accept credentials, custom paths or redirects.
const smartProbeURLs=['www.gstatic.com','connectivitycheck.gstatic.com','www.google.com','cp.cloudflare.com'].map(host=>'https://'+host+'/generate_204')
function smartProbeSettings(sections){
 const general={},nodes=Object.create(null)
 function assign(out,key,value,n){
  const label='第 '+n+' 行 · '
  const field=key==='test-timeout'?'timeoutMS':'url'
  if(Object.hasOwn(out,field))issue(label+'测速参数重复。')
  if(field==='url'){
   if(!smartProbeURLs.includes(value))issue(label+'测速地址仅支持 '+smartProbeURLs.join('、')+'。')
   out.url=value
  }else{
   if(!/^(?:\d{1,2}(?:\.\d{1,3})?|\.\d{1,3})$/.test(value)||Number(value)<0.1||Number(value)>10)issue(label+'test-timeout 须为 0.1 至 10 秒，最多 3 位小数。')
   out.timeoutMS=Math.round(Number(value)*1000)
  }
 }
 for(const {line,n} of sections.get('general')||[]){
  const match=/^(proxy-test-url|test-timeout)\s*=(.*)$/i.exec(line)
  if(!match)continue
  const values=InfinProxyProfile.split(match[2])
  if(values.length!==1)issue('第 '+n+' 行 · 每行只能指定一个测速参数。')
  assign(general,match[1].toLowerCase(),values[0],n)
 }
 for(const {line,n} of sections.get('proxy')||[]){
  if(!/\btest-(?:url|timeout)\s*=/i.test(line))continue
  const [tag,raw]=InfinProxyProfile.pair(line)
  const parts=InfinProxyProfile.split(raw)
  for(const part of parts.slice(parts[0].toLowerCase()==='wireguard'?1:3)){
   const match=/^(test-url|test-timeout)\s*=(.*)$/i.exec(part)
   if(match)assign(nodes[tag]??={},match[1].toLowerCase(),match[2].trim(),n)
  }
 }
 if(Object.keys(nodes).length)general.nodes=nodes
 if(Object.keys(general).length)return general
}
function validateSmartProbe(settings){
 const object=v=>!!v&&typeof v==='object'&&!Array.isArray(v)
 const valid=(v,extra=[])=>object(v)&&Object.keys(v).length&&Object.keys(v).every(key=>['url','timeoutMS',...extra].includes(key))&&
  (!Object.hasOwn(v,'url')||smartProbeURLs.includes(v.url))&&
  (!Object.hasOwn(v,'timeoutMS')||Number.isInteger(v.timeoutMS)&&v.timeoutMS>=100&&v.timeoutMS<=10000)
 if(!valid(settings,['nodes','source']))issue('Smart 测速设置无效。')
 if(settings.nodes!==undefined){
  if(!object(settings.nodes)||!Object.keys(settings.nodes).length||Object.keys(settings.nodes).length>5000||
   !Object.entries(settings.nodes).every(([tag,v])=>tag.length&&tag.length<=120&&!/[\x00-\x1f]/.test(tag)&&valid(v))||
   typeof settings.source!=='string'||!/^proxy-\d+x*$/.test(settings.source))issue('Smart 节点测速设置无效。')
 }else if(settings.source!==undefined)issue('Smart 测速来源无效。')
}
function attachSmartProbes(entries,m,tags){
 const settings=m.smartProbe
 validateSmartProbe(settings)
 const {nodes,source,...general}=settings
 const options=new Map(),origins=nodes?InfinGroups.originTags(m.groups,tags):new Map()
 if(nodes){
  const profile=m.profiles.find(p=>p.enabled&&p.proxyScope===source)
  const aliases=new Map((profile?.overrides||[]).map(o=>[o.node.tag,o.source]))
  for(const {tag,j,k} of list(m)){
   if(m.profiles[j]!==profile)continue
   const name=profile.nodes[k].tag,original=aliases.get(name)||name
   if(Object.hasOwn(nodes,original))options.set(tag,nodes[original])
  }
 }
 for(const plan of entries){
  if(plan.type!=='smart')continue
  const selected=Object.create(null)
  for(const [index,tag] of plan.outbounds.entries()){
   const v=options.get(plan.exitSources?.[index]||origins.get(tag)||tag)
   if(v)selected[tag]=v
  }
  if(Object.keys(selected).length)plan.smartProbe={...general,nodes:selected}
  else if(Object.keys(general).length)plan.smartProbe=general
 }
}
function smartProbeSummary(settings){
 const describe=v=>(v?.url||settings?.url||smartProbeURLs[0])+' · '+((v?.timeoutMS||settings?.timeoutMS)?(v?.timeoutMS||settings.timeoutMS)/1000+' 秒':'自动 5 秒，组内手测 6 秒')
 const rows=['Smart 默认 · '+describe(settings)]
 for(const [name,v] of Object.entries(settings?.nodes||{}))rows.push(name+' · '+describe(v))
 return rows.join('\n')
}
function smartProbeDetails(settings){
 return '<pre class="w-source">'+esc(smartProbeSummary(settings))+'</pre>'
}
function importModel(batch,choice='',keep=false,localFirst=false,skipSchedule=false,withDNS=false,withSmartProbe=false,base=model){
 const {added,merged,route}=batch
 if(choice&&!added.some(g=>g.tag===choice))issue('请选择有效的策略组。')
 const next={...base,groups:merged,...(batch.profiles?{profiles:batch.profiles}:{}),policy:{...base.policy,...(batch.sets?{ruleSets:batch.sets}:{})}}
 if(withDNS&&batch.dnsProfile?.text){next.policy.smartDNS=false;next.policy.dnsProfile=batch.dnsProfile.text}
 if(withSmartProbe&&batch.smartProbe){
  next.smartProbe={...batch.smartProbe}
  if(batch.smartProbe.nodes)next.smartProbe.source=batch.updates.find(p=>p.proxyScope)?.proxyScope
 }
 if(skipSchedule){
  const imported=new Set(added.filter(g=>g.type==='smart').map(g=>g.tag))
  next.groups=merged.map(g=>imported.has(g.tag)?{...g,scheduled:false}:g)
 }
 if(batch.profiles){const tags=list(next).map(x=>x.tag);if(!proxyMembers(next,tags).includes(next.picked))next.picked=tags[0]||''}
 if(choice)Object.assign(next,{picked:choice,dynamic:'',auto:false})
 if(route.present){
  // A complete rule table follows file order. Local rules can optionally
  // follow it. Reimport replaces previously imported rows, never stacks them.
  const tail=keep?base.policy.rules.filter(r=>r.origin!=='surge'):[]
  next.mode=0
  const held=new Set(tail.map(r=>r.overridesRule).filter(Boolean))
  const fresh=route.rules.filter(r=>!held.size||!held.has(InfinPolicy.ruleIdentity(r))).map(r=>({...r,origin:'surge'}))
  next.policy={...next.policy,final:route.final||base.policy.final,finalNotice:route.final?route.finalNotice:base.policy.finalNotice,dnsFailed:route.final?route.dnsFailed===true:base.policy.dnsFailed===true,rules:localFirst?tail.concat(fresh):fresh.concat(tail)}
 }
 selectionPlan(next)
 currentModel(next)
 return next
}
function addGroupBatch(batch,choice){
 const next=importModel(batch,choice)
 Object.assign(model,next)
 tab=3
 markChanged('已添加 '+batch.added.length+' 个策略组'+(stat.running?'，请应用更改':''))
}
function quickSmart(){
 if(studioDesktop&&deskDraft())issue('请先保存或取消正在编辑的策略。')
 const batch=groupBatch(smartExample())
 addGroupBatch(batch,batch.added[0].tag)
}
function importRuntime(next){
 const config=currentModel(next),plans=selectionPlan(next)
 const allowTun=config.inbounds.some(x=>x.type==='tun')
 const allowSystemProxy=config.inbounds.some(x=>x.set_system_proxy)
 return {config,plans,probe:next.probe,allowTun,allowSystemProxy}
}
async function applyProfile(batch,data,expectedPID){
 if(busy||switchingGroup||refreshing.size||desktop&&deskSaving)issue('正在保存或刷新，请稍后再确认。')
 if(desktop&&!deskReady())issue('本机存储暂不可用，已保留当前配置。')
 const next=importModel(batch,String(data.get('primary')||''),data.has('keep'),data.has('localFirst'),data.has('skipSchedule'),data.has('withDNS'),data.has('withSmartProbe'))
 for(const set of batch.newSets||[])if(set.url)set.live=data.has('liveSources')
 if(typeof rememberVersion==='function')rememberVersion(model,next,'导入配置之前')
 return applyPrepared(next,data,expectedPID,batch)
}
async function applyPrepared(next,data,expectedPID,batch,description){
 if(busy||switchingGroup||refreshing.size||desktop&&deskSaving)issue('正在保存或刷新，请稍后再确认。')
 if(desktop&&!deskReady())issue('本机存储暂不可用，已保留当前配置。')
 const runtimePlan=importRuntime(next)
 const {allowTun,allowSystemProxy}=runtimePlan
 const running=expectedPID>0
 if(running&&((allowTun&&!data.has('tun'))||(allowSystemProxy&&!data.has('sys'))))issue('请确认已了解所选网络设置的影响。')
 if(running&&token==='android'&&(allowTun||allowSystemProxy))issue('请先关闭桌面系统代理和 TUN。')
 const nativeStore=nativeWindows&&!lockKey&&!vaultBlob
 const previous=model
 const savedRev=rev
 busy=true
 try{
  const status=token?await api('status'):stat
  if((status.running?status.pid:0)!==expectedPID||model!==previous||savedRev!==rev)issue('运行状态或配置已变化，请重新预览。')
  let result=null
  if(running){
   if(nativeStore){
    const record=deskWindowsRecord(next)
    if(!record.runtime)issue('无法生成运行方案，请检查配置。')
    await deskWriteTail
    result=await api('desktop/apply',{record,expectedPID,allowTun,allowSystemProxy})
   }else result=await api('start',{...runtimePlan,expectedPID,...(serverMode?{model:next}:{})})
   if(!result?.running||!result.pid)issue('没有收到新内核的运行确认，请刷新状态。')
  }else if(token&&status.available&&!allowTun&&!allowSystemProxy){
   // A stopped core stays stopped. Check without granting desktop permissions.
   await api('check',runtimePlan)
  }
  if(nativeStore){
   if(!running)await deskQueueWindows(savedRev,()=>deskWriteWindows(deskWindowsRecord(next)))
   if(rev!==savedRev)issue('工作区已更新，请重新读取本机配置。')
   rev++;deskWriteError=false
  }
  model=next
  if(result){
   resetRuntime();stat=result;runKey=String(result.pid);dirty=false
  }
  if(!nativeStore)await save()
  if(batch&&tab!==5)tab=batch.added.length?3:5
  const detail=description||[batch.updates?.length?batch.updates.reduce((n,p)=>n+p.nodes.length,0)+' 个节点':'',batch.added.length?batch.added.length+' 个策略组':'',batch.route.present?batch.route.rules.length+' 条规则':''].filter(Boolean).join('、')
  say(desktop&&deskWriteError?'本机保存失败，请重试保存。':detail+(running?'已应用':'已导入，下次启动生效'))
  render()
 }finally{
  busy=false
  if(token)poll()
 }
}
function importPreview(batch){
 const {route,added,resolved,replaced}=batch
 const body=importRuntime(importModel(batch))
 const lines=[typeof resourcesPreview==='function'?resourcesPreview(batch):'']
 if(added.length){
  lines.push('<div class="w-import-sub">策略组 · '+added.length+'</div>')
  lines.push('<div class="w-import-list">'+resolved.map((g,j)=>{
   const label=({smart:'Smart',selector:'手动',subnet:'按网络选择',urltest:'自动优选',fallback:'故障转移','load-balance':'负载均衡'})[added[j].type]||'策略组'
   const count=g.outbounds.length+' 个成员'
   return '<div><b>'+esc(g.tag)+'</b><span>'+label+' · '+count+(replaced.includes(g.tag)?' · 更新':'')+'</span></div>'
  }).join('')+'</div>')
  const options=added.map(g=>'<option value="'+esc(g.tag)+'">'+esc(g.tag)+'</option>').join('')
  lines.push('<label class="w-field"><span>导入后 PROXY 使用</span><select name="primary"><option value="">保留现有选择</option>'+options+'</select></label>')
 }
 if(batch.route?.final==='REJECT')lines.push(note('未命中的连接将被拒绝。请检查是否为常用服务保留了可用规则。'))
 if(batch.route?.rules?.some(r=>InfinPolicy.flatConditions(r).some(c=>['url_regex','user_agent'].includes(c.type))))lines.push(note('HTTP 规则需要增强内核。只匹配可见的 HTTP 网址或 User-Agent，不解密 HTTPS。'))
 if(batch.route?.finalNotice||batch.route?.rules?.some(r=>r.notice))lines.push(note('配置含命中提醒，文字来自配置文件。只在本机应用内显示，默认同一条规则每 300 秒最多一次。'))
 if(batch.route?.dnsFailed)lines.push(note('IP 规则解析失败时，将原域名交给默认出口。需使用增强内核。'))
 if(batch.route?.rules?.some(r=>r.preMatch))lines.push(note('标为提前匹配的拒绝规则排在其他规则之前。纯域名拒绝也用于内核收到的 DNS 查询。'))
 if(batch.route?.rules?.some(r=>InfinPolicy.flatConditions(r).some(c=>c.extended)))lines.push(note('指定规则还会匹配 TLS SNI 或 HTTP Host。需要增强内核，仅识别首包里的可见信息。'))
 if(batch.dnsProfile?.text){
  lines.push('<div class="w-import-sub">业务 DNS · '+batch.dnsProfile.count+' 条域名映射与例外 · '+batch.dnsProfile.networks+' 个网络</div><pre class="w-source">'+esc(batch.dnsProfile.text)+'</pre>')
  lines.push(note('选中后会关闭智能 DNS 分流，由这些解析器处理业务域名。[Host] 和 [SSID Setting] 也会影响代理服务器的地址。多服务器会并行查询。订阅下载的 DNS 设置不受影响。'+(batch.dnsProfile.extra?'此配置需要增强内核。':'')))
  lines.push(checked('withDNS','信任并使用上述 DNS 覆盖',false))
 }
 if(batch.newSets?.some(s=>s.url))lines.push(checked('liveSources','刷新后自动应用兼容的规则更新。不会启动或重启内核，不修改系统代理或 TUN。',true))
 if(added.some(g=>g.scheduled)){
  lines.push(note('Smart 在内核启动时预热，随后每 5 分钟复测。勾选首次使用前测速的组会在首次选路前等待首轮检测完成。'))
  if(model.probe)lines.push(note('高级设置已为其他动态组开启定时检测。要完全停止定时检测，请先关闭该开关。'))
  else lines.push(checked('skipSchedule','关闭本次导入的 Smart 组定时检测',added.filter(g=>g.scheduled).some(g=>model.groups.some(old=>old.tag===g.tag&&old.type==='smart'&&!old.scheduled))))
 }
 if(batch.smartProbe){
  lines.push('<div class="w-import-sub">Smart 测速地址与超时</div>'+smartProbeDetails(batch.smartProbe))
  lines.push(note('勾选后替换所有 Smart 组的测速设置。节点单独指定的地址或超时优先，首次检测整轮最多 8 秒。仅通过节点发起 HTTPS HEAD，校验证书，要求返回 204，不跟随跳转。'))
  lines.push(checked('withSmartProbe','同意使用以上 Smart 测速设置',false))
 }
 if(added.some(g=>g.onDemand||g.scheduled||g.evaluateBeforeUse)||batch.smartProbe){
  lines.push(note('默认检测目标为 gstatic。按需检测与首次使用前测速独立生效。'+(batch.smartProbe?'不勾选则保留当前设置。':'')))
  if(model.smartProbe)lines.push('<details><summary>当前 Smart 测速设置</summary>'+smartProbeDetails(model.smartProbe)+'</details>')
 }
 if(route.present){
  const rows=route.rules.slice(0,80).map(r=>'<div><span>'+esc(InfinPolicy.describeRule(r))+'</span><b>→ '+esc(r.target)+'</b></div>').join('')
  lines.push('<div class="w-import-sub">路由规则 · '+route.rules.length+'</div><div class="w-import-list">'+rows+
   (route.rules.length>80?note('仅预览前 80 条，确认后导入全部规则。'):'')+
   '<div><span>未命中时 · '+(route.final?'FINAL':'沿用默认出口')+'</span><b>→ '+esc(route.final||model.policy.final)+'</b></div></div>')
  const local=model.policy.rules.filter(r=>r.origin!=='surge').length
  lines.push(note('切换到规则模式，按文件顺序替换现有 '+model.policy.rules.length+' 条规则。'+(replaced.length?'同名策略组将更新。':'')))
  if(local)lines.push(checked('keep','保留 '+local+' 条本机规则',true)+checked('localFirst','保留时让本机规则优先',true))
  lines.push('<div data-diff></div>')
 }else if(replaced.length)lines.push(note('更新同名策略组，保留现有路由规则。'))
 if(stat.running){
  lines.push(note((stat.enhanced?'只改兼容的路由规则可保留现有连接。更改节点或策略组等配置会重启并中断连接。':'确认后将重启内核并自动应用，现有连接会中断。')+(dirty?'本机尚未应用的更改也将生效。':'')))
  if(body.allowTun)lines.push(checked('tun','确认继续使用 TUN，允许调整系统路由。'))
  if(body.allowSystemProxy)lines.push(checked('sys','确认继续设置系统代理。'))
  if(body.config.route.rule_set?.length)lines.push(note('将加载本机已有的远程规则集。'))
  if(body.plans.some(p=>p.evaluateBeforeUse||p.scheduled||p.onDemand)||body.probe||model.auto||model.groups.some(g=>g.type==='urltest'))
   lines.push(note('启用的测速会通过节点请求测速地址，未自定义时使用 gstatic。'))
 }else lines.push(note('内核已停止。确认后导入配置，下次启动时生效。'))
 return lines.join('')
}
function strategyImport(text=list().length?smartExample():'',previewOnOpen=false,subscription=null){
 if(studioDesktop&&deskDraft())issue('请先保存或取消正在编辑的策略。')
 let preview=null,loading=false,original=text,granted=false
 const label='预览配置'
 const form=openDialog('导入节点、策略组和规则',
  (subscription?note('订阅来自 '+new URL(subscription.profile.url).host+'。订阅刷新只更新节点。策略组和规则仅在本次确认后导入，后续不会自动替换。取消可返回节点预览。'):'')+
  '<section class="w-import-source"><label class="w-field"><span>Surge 配置 · 支持粘贴或选择本机文件</span><textarea name="definition" placeholder="在这里粘贴含 [Proxy]、[Proxy Group] 或 [Rule] 的配置" spellcheck="false" autocomplete="off" rows="10" maxlength="1048576">'+(subscription?'':esc(text.trimStart()))+'</textarea></label>'+
  '<label class="w-field"><input aria-label="读取本地配置" name="groupfile" type="file" accept=".conf,.ini,.txt"></label>'+
  '<button type="button" class="work-btn" data-example>填入分流示例</button>'+
  note('可直接导入 [Proxy]、[Proxy Group]、[Rule]、[Ruleset] 和被引用的 WireGuard、Keystore。外部来源须先确认。不会执行脚本或启用系统代理。')+'</section>'+
  '<section id="group-summary" aria-live="polite" hidden></section>',async data=>{
   if(loading)issue('正在读取文件，请稍候。')
   const text=original||String(data.get('definition'))
   const pid=stat.running?stat.pid:0,owner=model
   const key=JSON.stringify([rev,pid,dirty,model.mode,model.system,model.policy.tun])
   if(preview){
    if(preview.key!==key||preview.owner!==model||preview.text!==text){reset();issue('配置或内核运行状态已变化，请重新预览。')}
    await applyProfile(preview.batch,data,pid)
    subscription?.done()
    return
   }
   const {requests}=profileReferences(text)
   if(requests.length&&!granted){
    summary.innerHTML=requestList(requests)
    source.hidden=true;summary.hidden=false;back.hidden=!!subscription;granted=true
    submit.textContent='读取并预览'
    dialog.scrollTop=0
    return false
   }
   if(requests.length&&!data.has('grantSources'))issue('请先勾选同意读取列出的外部资源。')
   const downloads=await downloadSources(requests)
   if(!dialog.open||owner!==model||key!==JSON.stringify([rev,stat.running?stat.pid:0,dirty,model.mode,model.system,model.policy.tun]))issue('状态已变化，请重新预览。')
   const batch=completeProfile(text,downloads,Date.now(),subscription?.profile)
   summary.innerHTML=importPreview(batch)
   summary.hidden=false
   source.hidden=true
   back.hidden=!!subscription
   function compare(){
    const box=summary.querySelector('[data-diff]')
    if(!box)return
    if(form.elements.localFirst)form.elements.localFirst.disabled=!form.elements.keep?.checked
    try{box.innerHTML=diffHTML(model,importModel(batch,form.elements.primary?.value||'',!!form.elements.keep?.checked,!!form.elements.localFirst?.checked,!!form.elements.skipSchedule?.checked,!!form.elements.withDNS?.checked,!!form.elements.withSmartProbe?.checked))}
    catch(e){box.textContent=problem(e)}
   }
   summary.onchange=compare
   compare()
   preview={batch,text,key,owner}
   submit.textContent=pid?'确认导入并应用':'确认导入'
   dialog.scrollTop=0
   return false
  },label)
 const dialog=form.closest('dialog'),submit=form.querySelector('[type=submit]')
 dialog.classList.add('w-import-dialog')
 const source=form.querySelector('.w-import-source'),summary=form.querySelector('#group-summary')
 const example=form.querySelector('[data-example]'),back=document.createElement('button')
 back.type='button';back.className='work-btn';back.textContent='返回编辑';back.hidden=true
 form.querySelector('footer').prepend(back)
 const reset=()=>{
  preview=null;granted=false;summary.onchange=null
  summary.replaceChildren();summary.hidden=back.hidden=true;source.hidden=!!subscription
  submit.textContent=label
  form.querySelector('.w-error').hidden=true
  const value=form.elements.definition.value.trim()
  example.hidden=!list().length||!!value&&value!==smartExample()
  dialog.scrollTop=0
 }
 back.onclick=reset
 example.onclick=()=>{
  original=''
  const name=nextSmartName()
  form.elements.definition.value=smartExample()+'\n\n[Rule]\nDOMAIN-SUFFIX,example.com,'+name+'\nFINAL,PROXY'
  reset()
 }
 form.elements.definition.oninput=()=>{original='';form.elements.groupfile.value='';loading=false;reset()}
 form.elements.groupfile.onchange=async()=>{
  const file=form.elements.groupfile.files[0]
  if(!file)return
  loading=true;original=''
  form.elements.definition.value=''
  reset()
  try{
   if(file.size>1048576)issue('配置文件不能超过 1 MiB。')
   const value=await file.text()
   if(form.elements.groupfile.files[0]!==file)return
   if(value.includes('\uFFFD')||value.includes('\u0000'))issue('请使用 UTF-8 编码的文本配置。')
   const info=privateImportSource(value)
   original=value
   form.elements.definition.value=info
   reset()
  }catch(e){if(form.elements.groupfile.files[0]===file)dialogError(form,e)}
  finally{if(form.elements.groupfile.files[0]===file)loading=false}
 }
 reset()
 // A hand-off from the regular import dialog already requested a
 // preview. The request list and commit still require explicit consent.
 if(previewOnOpen)form.requestSubmit(submit)
}
function strategyConfigPanel(){
 const tags=list().map(n=>n.tag)
 let rows=[]
 try{
  const filters=new Map(model.groups.map(g=>[g.tag,g.filter]))
  rows=selectionPlan().map(g=>({...g,filter:filters.get(g.tag)||undefined}))
 }catch{ /* Group errors are reported alongside the regular configuration. */ }
 const groups=model.groups.filter(g=>g.type==='selector')
 const summary=rows.concat(groups.map(g=>({tag:g.tag,type:g.type,outbounds:g.outbounds,default:g.default,filter:g.filter||undefined})))
 return snippet('策略组和规则',(summary.length?'<pre class="w-source">'+esc(JSON.stringify(summary,null,2))+'</pre>':note('导入同一文件里的节点、策略组和规则，或使用本机已启用的 '+tags.length+' 个节点。'))+
  note('完整选路方案请使用「导出运行方案」。独立 sing-box JSON 不含 infin 的 Smart 逻辑。'),mini('config-groups','从配置添加','plus','primary'))
}

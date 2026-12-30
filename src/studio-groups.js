// Desktop Studio. The view projects real workspaces, sing-box selectors, and
// host-managed strategy snapshots. Live health and saved latency history are
// independent. Rendering a snapshot must never create a persistent sample.
const sgNames={selector:'手动选择',smart:'Smart 选路',urltest:'自动测速',fallback:'故障转移','load-balance':'负载均衡',chain:'链式代理',subnet:'按网络选择'}
const sgMethods={delay:'延迟测速',udp:'UDP 检测',bandwidth:'下载测速',upload:'上传测速'}
const sgOwners=new WeakMap()
function sgState(){
 if(!sgOwners.has(model))sgOwners.set(model,{tag:'',search:'',sort:0,favorites:false,page:0,live:true,advanced:false,history:new Map()})
 return sgOwners.get(model)
}
function studioClearTrends(){
 if(!model)return
 const state=sgState()
 state.history.clear();state.historySince=Date.now()
}
function sgReset(state,tag=''){
 Object.assign(state,{tag,search:'',page:0,favorites:false,live:true,advanced:false})
}
// The actual outbound in global mode is always PROXY. A named Global group is
// reached by a selector edge, not by editing any rule's destination.
function studioSwitchMode(mode,state=model){
 if(![0,1,2].includes(mode))issue('无效的出站模式')
 if(mode===state.mode)return
 const current={picked:state.picked,auto:state.auto,dynamic:state.dynamic}
 if(state.mode===1)state.studioGlobal=current
 if(state.mode===0)state.studioRules=current
 if(mode!==2){
  const names=list(state).map(n=>n.tag),saved=mode===1?state.studioGlobal:state.studioRules??(state.mode===2?current:null)
  const explicit=mode===1&&InfinGroups.globalTag(state.groups)
  const picked=saved?.picked||current.picked
  const available=mode===1?names:proxyMembers({...state,dynamic:''},names)
  state.picked=explicit||(available.includes(picked)?picked:names[0]||'')
  state.dynamic=!explicit&&Object.hasOwn(dynamicLabels,saved?.dynamic)?saved.dynamic:''
  state.auto=!explicit&&!state.dynamic&&saved?.auto===true
 }
 state.mode=mode
 if(state===model)sgReset(sgState())
}
function sgGraph(){
 const state=sgState()
 const rows=list(),tags=rows.map(r=>r.tag)
 const targets=new Set([model.policy.final,...model.policy.rules.filter(r=>r.enabled).map(r=>r.target)])
 const needsRoot=targets.has('PROXY')||model.modules?.some(m=>m.enabled)
 const global=InfinGroups.globalTag(model.groups)
 const key=JSON.stringify([model.groups,model.auto,model.dynamic,model.picked,model.mode,needsRoot,targets.has(global),rows.map(r=>[r.j,r.k,r.tag,r.node.detour])])
 if(state.graph&&key===state.key&&state.rev===rev)return state.graph
 const sources=new Map(rows.map((r,index)=>[r.tag,{...r,index}]))
 const type=model.dynamic||(model.auto?'urltest':'selector')
 const hasGlobal=global&&type==='selector'&&model.picked===global
 const allowGroups=model.mode===0&&type==='selector'
 const members=allowGroups?proxyMembers(model,tags):tags
 const root={tag:'PROXY',index:-1,type,members,default:members.includes(model.picked)?model.picked:tags[0]}
 // Keep an already-applied pre-Studio selector visible until the next change.
 if(model.mode===1&&type==='selector'&&model.groups.some(g=>g.tag===model.picked)){
  root.members=[model.picked,...tags]
  root.default=model.picked
 }
 let error='',built=new Map(),origins=new Map()
 try{
  const resolved=InfinGroups.build(model.groups,tags,rows.map(r=>r.node))
  built=new Map(resolved.map(r=>[r.tag,r]))
  origins=InfinGroups.originTags(model.groups,tags)
  for(const [tag,source] of origins){
   const node=built.get(tag)
   if(node)sources.set(tag,{tag,source:sources.get(source)?.source||'前置代理',node})
  }
 }catch(ex){error=ex.message||'请检查策略组成员。'}
 const groups=model.groups.map((g,index)=>{
  const spec=built.get(g.tag)
  // For a Smart exit the compiled selector lists private exit replicas.
  // The chain editor always represents the original, ordered hops.
  const members=g.type==='chain'?g.outbounds:spec?.outbounds||g.outbounds
  return {tag:g.tag,index,type:g.type,onDemand:g.onDemand,members,default:spec?.default||g.default}
 })
 const all=[root,...groups],byTag=new Map(all.map(g=>[g.tag,g]))
 // A complete file may route directly to a named default. Do not offer
 // a redundant PROXY selector or an unreferenced global group in that view.
 const visible=model.mode===1?[hasGlobal?byTag.get(global):root]:
  all.filter(g=>g.index===-1?needsRoot:g.tag!==global||targets.has(global))
 if(!visible.length)visible.push(root)
 const graph={sources,root,visible,byTag,origins,error,built}
 state.key=key;state.rev=rev;state.graph=graph
 return graph
}
function sgGroup(graph){
 const state=sgState()
 return graph.visible.find(g=>g.tag===state.tag)||graph.visible.find(g=>g.tag===model.policy.final)||graph.visible[0]
}
function sgLabel(g){
 return model.mode===1?'全局':g.index===-1?'默认出口':g.tag
}
function sgSnapshot(g){
 const live=stat.running&&!dirty&&!readIssues.status
 const managed=!!(g.onDemand||Object.hasOwn(dynamicLabels,g.type))
 const stats=live&&managed&&!readIssues.strategies&&strategyStats.find(x=>x.tag===g.tag&&x.type===g.type&&
  x.members?.length===g.members.length&&x.members.every((n,k)=>n.name===g.members[k]))
 const runtimeName=g.index===-1&&g.type==='urltest'?'AUTO':g.tag
 const reported=live&&!managed&&!readIssues.proxies&&runtime[runtimeName]?.now
 const network=g.type==='subnet'&&networkState(model.groups[g.index])
 const candidate=managed?(stats?.pinned||(g.type==='smart'?stats?.last:stats?.selected)):network?network.name:reported
 const current=g.members.includes(candidate)?candidate:''
 const selected=current||(g.type==='selector'?g.default:'')
 const pending=readIssues.status?'内核状态暂不可用':!stat.running?'未启动':dirty?'待应用':
  (managed?readIssues.strategies:readIssues.proxies)?'实况暂不可用':''
 return {stats,network,current,selected,pending,managed}
}
function sgCaption(name){
 return name==='DIRECT'?'直连':name==='REJECT'?'拒绝连接':name
}
function sgHeader(graph,g,eye,home=false){
 if(graph.error)return {eye,title:'检查策略配置',detail:'部分成员或引用无效'}
 if(!g.members.length)return {eye,title:'暂无线路',detail:'请添加并启用订阅'}
 const snap=sgSnapshot(g)
 if(stat.running&&!dirty&&!readIssues.status&&!readIssues.strategies&&strategyStats.some(r=>r.tag===g.tag&&r.eligibleExits===0))return {eye,title:g.tag,detail:'无合格出口 · 请查看实测出口详情'}
 let title=sgCaption(snap.selected),detail=sgNames[g.type]
 if(g.type==='chain')return {eye,title:g.tag,detail:'链式代理 · '+g.members.length+' 跳'}
 if(snap.stats?.pinned)detail+=' · 临时固定'
 else if(g.type==='smart')detail+=snap.current?' · 最近成功':' · 按站点与协议选择'
 else if(g.type==='load-balance'&&snap.current)detail+=' · 最近选中'
 else if(g.type==='urltest'&&snap.current)detail+=' · 当前优选'
 else if(g.type==='selector'&&graph.byTag.has(snap.selected)){
  const child=graph.byTag.get(snap.selected),sub=sgSnapshot(child)
  if(sub.current){title=sgCaption(sub.current);detail=child.tag+' · '+(child.type==='smart'?'最近成功':sgNames[child.type])}
  else detail=sgNames[child.type]||detail
 }
 const ms=delays.get(snap.selected)
 if(Number.isFinite(ms))detail+=' · 首响 '+ms+' ms'
 // The overview has its own status line. Keep Smart stable until it has a real selection.
 if(home&&!title&&g.type==='smart'){title=sgNames.smart;detail='按站点与协议选择'}
 if(snap.pending&&(!home||stat.running))detail+=' · '+snap.pending
 if(!title)title=snap.pending?sgNames[g.type]:g.type==='smart'?'等待新连接':'等待内核选路'
 return {eye,title,detail}
}
function studioGroupHeader(){
 const file=typeof studioProfileName==='function'?studioProfileName():''
 if(model.mode===2)return {eye:'出站模式',title:'直连',detail:'不使用代理线路'}
 const graph=sgGraph(),g=sgGroup(graph)
 const eye=model.mode===1?'全局策略组':'规则模式 / '+sgLabel(g)
 const info=sgHeader(graph,g,eye+(file?' · '+file:''))
 if(model.mode===1)info.detail+=' · 分流规则已暂停'
 return info
}
function studioMainRoute(){
 if(model.mode===2)return {eye:'直连模式',title:'直连',detail:'本地网络'}
 const graph=sgGraph(),final=model.policy.final
 if(model.mode===1)return sgHeader(graph,graph.visible[0],'全局策略组',true)
 const g=graph.byTag.get(final)
 if(!g)return {eye:'规则模式',title:sgCaption(final),detail:'未命中规则时使用'}
 return sgHeader(graph,g,'规则模式 / '+sgLabel(g),true)
}
function sgDefault(){
 return Object.hasOwn(sgMethods,model.probeDefault)?model.probeDefault:'delay'
}
function studioGroupSettings(){
 return mini('sg-default','默认测速 · '+sgMethods[sgDefault()],'gauge')+mini('sg-delay-settings','延迟设置','sliders-horizontal')+mini('probe-settings','传输设置','sliders-horizontal')
}
function sgTestTarget(target){
 return target.url+' · '+target.timeoutMS+' ms 超时'
}
function sgDelaySettings(){
 const initial=model,options=delayOptions()
 const targets=smartProbeURLs.map(url=>'<option value="'+esc(url)+'"'+(url===options.url?' selected':'')+'>'+esc(url)+'</option>').join('')
 const field=(key,label,min,max)=>input(key,label,options[key],'type="number" min="'+min+'" max="'+max+'" required')
 const form=openDialog('延迟设置','<label class="w-field"><span>检测目标 · HTTPS 204</span><select name="url">'+targets+'</select></label>'+
  '<div class="probe-grid">'+field('timeoutMS','超时（100–10000 毫秒）',100,10000)+field('count','每个节点测试次数（1–5）',1,5)+
  field('parallel','同时测速节点数（1–4）',1,4)+field('interval','失败复测（0 关闭，15–300 秒）',0,300)+'</div>'+
  note('连续点测和一键测速共用并发设置。每测完一个节点，就开始下一个。1 秒未收到首响时先提示，达到超时时间才算超时。首响先显示，复用耗时随后补充。')+
  note('只把首次请求返回 204 计为成功。整组测试优先使用 Smart 组的专用目标和超时。')+
  note('启用后，本次会话内失败的节点最多自动复测两轮，第二轮等待时间翻倍。直连和旧版接口不自动复测。')+
  '<div class="w-actions"><button type="button" class="work-btn danger" data-clear-all>清空所有延迟历史</button></div>',data=>{
   if(model!==initial)issue('工作区已变化，请重新打开。')
   if(activeProbe)issue('请等当前测试结束。')
   const url=data.get('url')
   if(!smartProbeURLs.includes(url))issue('请选择列表中的检测目标。')
   const read=key=>Number(data.get(key))
   const timeoutMS=read('timeoutMS'),count=read('count'),parallel=read('parallel'),interval=read('interval')
   if(![timeoutMS,count,parallel,interval].every(Number.isInteger)||timeoutMS<100||timeoutMS>10000||count<1||count>5||parallel<1||parallel>4)
    issue('请按标注的范围填写整数。')
   if(interval!==0&&(interval<15||interval>300))issue('复测间隔为 15 至 300 秒，填 0 关闭。')
   model.delayOptions={url,timeoutMS,count,parallel,interval}
   clearMeasurements();save();render();say('延迟设置已更新')
  })
 form.querySelector('[data-clear-all]').onclick=()=>sgClearHistory(form,initial)
}
function sgClearHistory(form,initial,item){
 const scope=item?'「'+item.tag+'」在所有网络和目标上的':'所有节点的'
 confirmAction('清空延迟历史','将清空'+scope+'延迟记录。此操作无法撤销。',async()=>{
  if(initial!==model)issue('工作区已变化，请重新打开。')
  await clearDelayHistory(item)
  if(initial!==model)return
  if(item){sgState().history.delete(item.tag);form.closest('dialog').close()}
  else studioClearTrends()
  refreshNodes();say('延迟历史已清空')
 },'确认清空')
}
function sgPreset(){
 const options=Object.entries(sgMethods).map(([k,v])=>'<option value="'+k+'" '+(k===sgDefault()?'selected':'')+'>'+v+'</option>').join('')
 openDialog('默认测速类型','<label class="w-field"><span>一键测速</span><select name="method">'+options+'</select></label>'+
  note('单击线路的延迟始终单测延迟。右键可选其他方式。上传和下载会先确认流量。'),data=>{
   if(!Object.hasOwn(sgMethods,data.get('method')))issue('请选择测速类型。')
   model.probeDefault=data.get('method')
   save();render();say('默认测速已更新')
  })
}
function sgCanEdit(){
 if(studioDesktop&&deskDraft())issue('请先保存或取消待编辑的策略。')
}
function sgChainRole(index,count){
 return index===0?'入口':index===count-1?'出口':'中转'
}
function sgChainName(base,groups=model.groups){
 const used=new Set([...groups,...list()].map(row=>row.tag.normalize('NFKC').toUpperCase()))
 let tag=base
 for(let j=2;used.has(tag.normalize('NFKC').toUpperCase());j++)tag=base+' '+j
 return tag
}
function sgChainCandidate(index,name,hops,use,newSmart='',regions){
 const original=model.groups[index]
 if(index!==-1&&original?.type!=='chain')issue('代理链已变更，请重新打开。')
 const tag=original?.tag||name.trim()
 if(!tag||tag.length>64||tag.includes('://'))issue('请填写 1 至 64 个字符的代理链名称。')
 if(!original&&['global','全局'].includes(tag.toLowerCase()))issue('请使用独立的链名，再选择「用作全局出口」。')
 if(hops.length<2||hops.length>64||hops.some(x=>!x))issue('请按顺序选择入口和出口节点。')
 if(new Set(hops).size!==hops.length)issue('每一跳需要使用不同的节点。')
 const chain={...original,type:'chain',tag,outbounds:hops.slice()}
 if(regions){delete chain.includeExitCountries;delete chain.excludeExitCountries;Object.assign(chain,regions)}
 const groups=model.groups.slice()
 if(original)groups[index]=chain
 else groups.push(chain)
 if(newSmart&&hops.includes(newSmart)){
  groups.push({tag:newSmart,type:'smart',outbounds:[],filter:'.*',interval:300,tolerance:50,scheduled:true})
 }
 const next={...model,groups}
 if(use==='final')next.policy={...model.policy,final:tag}
 else if(use==='global'){
  const global=InfinGroups.globalTag(groups)||'Global'
  const k=groups.findIndex(row=>row.tag===global)
  const previous=groups[k]
  if(k<0)groups.push({tag:global,type:'selector',outbounds:[tag],default:tag,filter:'.*'})
  else if(global!==tag){
   if(previous.type==='selector'){
    groups[k]={...previous,default:tag,outbounds:[tag,...previous.outbounds.filter(n=>n!==tag)]}
   }else{
    // Keep the former strategy selectable, including all of its Smart settings.
    const backup=sgChainName(global+' · 原策略',groups)
    if(previous.type==='smart')groups.forEach((g,j)=>{
     if(g.type==='chain'&&g.outbounds.includes(global))groups[j]={...g,outbounds:g.outbounds.map(n=>n===global?backup:n)}
    })
    groups[k]={tag:global,type:'selector',outbounds:[tag,backup],default:tag}
    groups.push({...previous,tag:backup})
   }
  }
  next.studioGlobal={picked:global,auto:false,dynamic:''}
  if(next.mode===1)Object.assign(next,next.studioGlobal)
 }
 try{
  currentModel(next);selectionPlan(next)
  if(next.strategyFiles){
   next.strategyFiles=next.strategyFiles.map(f=>({...f}))
   studioProfilesSync(next);studioProfilesValidate(next)
  }
  if(typeof spSize==='function')spSize(next)
 }catch(e){issue(e.message||'请检查节点顺序和协议。')}
 return {next,tag}
}
function sgChainEditor(index=-1){
 if(typeof spGuard==='function')spGuard()
 const initial=model,version=rev,rows=list()
 const all=model.groups.map((g,k)=>({g,k})).filter(x=>x.g.type==='chain')
 const graph=sgGraph()
 const smart=new Map(model.groups.filter(g=>g.type==='smart'&&!g.underlyingProxy&&!g.ruleRegex).map(g=>[g.tag,graph.byTag.get(g.tag).members]))
 const newSmart=[...smart.values()].some(names=>names.length===rows.length&&names.every(n=>graph.sources.has(n)&&!graph.origins.has(n)))?'':sgChainName('Smart')
 if(newSmart)smart.set(newSmart,rows.map(r=>r.tag))
 if(rows.length<2)issue('链式代理需要至少两个已启用的节点，请先添加订阅。')
 if(index!==-1&&model.groups[index]?.type!=='chain')issue('请重新选择代理链。')
 const header=all.length?'<label class="w-field"><span>管理代理链</span><select name="chain"><option value="-1">＋ 新建代理链</option>'+
  all.map(({g,k})=>'<option value="'+k+'" '+(k===index?'selected':'')+'>'+esc(g.tag)+'</option>').join('')+'</select></label>':''
 const prev=model.groups.find(g=>g.tag===InfinGroups.globalTag(model.groups))
 const form=openDialog('链式代理',header+'<div class="sg-compose"></div>',data=>{
  if(typeof spGuard==='function')spGuard()
  if(initial!==model||version!==rev)issue('配置有变化，请重新打开代理链。')
  const {next,tag}=sgChainCandidate(index,data.get('name'),data.getAll('hop'),data.get('use'),newSmart,picker.read())
  Object.assign(model,next)
  sgReset(sgState(),tag)
  delays.delete(tag);measured.delete(tag)
  markChanged('代理链已保存'+(stat.running?'，请在概览应用更改':''))
 },'保存代理链')
 const box=form.querySelector('.sg-compose')
 const drafts=new Map()
 let picker
 const pickers=new Map()
 function smartHint(){
  const hops=new FormData(form).getAll('hop')
  const index=hops.findIndex(h=>smart.has(h))
  const status=box.querySelector('.sg-smart-hint')
  const selected=hops[index]
  const count=index<0?0:smart.get(selected).filter(n=>!hops.includes(n)).length
  status.textContent=index<0?'入口或出口可选 Smart 自动选路，另一端固定。':
   hops.filter(h=>smart.has(h)).length>1?'每条代理链只能有一端使用 Smart。':
   index!==0&&index!==hops.length-1?'请把 Smart 移到入口或出口。':
   (selected===newSmart?'将新建「'+selected+'」组。':'')+sgChainRole(index,hops.length)+'自动选路 · 排除固定节点后剩余 '+count+' 个候选。'
  for(const [j,sel] of [...box.querySelectorAll('[name=hop]')].entries()){
   const automatic=sel.querySelector('optgroup[data-smart]')
   if(automatic)automatic.disabled=index>=0&&j!==index&&!smart.has(hops[j])
  }
 }
 function draw(hops){
  const options=hops.map((hop,j)=>{
   const button=(action,icon,label,disabled)=>'<button type="button" class="ico" data-step="'+j+'" data-move="'+action+'" title="'+label+'" aria-label="'+label+'第 '+(j+1)+' 跳"'+(disabled?' disabled':'')+'>'+i(icon,16)+'</button>'
   const missing=hop&&!smart.has(hop)&&!rows.some(x=>x.tag===hop)
   const automatic=j===0||j===hops.length-1||smart.has(hop)?
    '<optgroup data-smart label="Smart 自动选路">'+[...smart.keys()].map(tag=>'<option value="'+esc(tag)+'"'+(tag===hop?' selected':'')+'>'+esc(tag)+(tag===newSmart?' · 全部节点（新建组）':' · 自动选择')+'</option>').join('')+'</optgroup>':''
   return '<div class="sg-hop"><b>'+(j+1)+'</b><span>'+sgChainRole(j,hops.length)+'</span><select name="hop" aria-label="第 '+(j+1)+' 跳" required><option value="">选择节点</option>'+
    (missing?'<option value="" selected>不可用 · '+esc(hop)+'</option>':'')+automatic+'<optgroup label="固定节点">'+
    rows.map(row=>'<option value="'+esc(row.tag)+'"'+(row.tag===hop?' selected':'')+'>'+esc(row.tag)+' · '+esc(row.source)+'</option>').join('')+
    '</optgroup></select>'+button('up','arrow-up','上移',!j)+button('down','arrow-down','下移',j===hops.length-1)+button('remove','x','移除',hops.length===2)+'</div>'
  })
  box.querySelector('.sg-steps').innerHTML=options.join('')
  box.querySelector('[data-move=add]').disabled=hops.length>=Math.min(64,rows.length)
  smartHint()
 }
 function show(){
  const source=model.groups[index],draft=drafts.get(index)
  const name=source?.tag||draft?.get('name')||sgChainName('Relay')
  box.innerHTML='<label class="w-field"><span>代理链名称</span><input name="name" required maxlength="64" value="'+esc(name)+'"'+(source?' readonly':'')+'></label>'+
   '<p class="sg-smart-hint sg-purpose" role="status"></p><div class="sg-steps"></div><button type="button" data-move="add" class="work-btn">'+i('plus',15)+'添加一跳</button>'+
   '<label class="w-field"><span>用途</span><select name="use"><option value="keep">'+(source?'保留当前用途':'仅添加到策略组')+'</option><option value="final">用作规则默认出口 · FINAL</option><option value="global">用作全局出口 · Global</option></select></label><p class="sg-purpose"></p>'
  if(!pickers.has(index))pickers.set(index,InfinGroups.exitPicker(source))
  picker=pickers.get(index);box.append(picker.box)
  if(draft)form.elements.use.value=draft.get('use')
  draw(draft?.getAll('hop')||source?.outbounds||['',''])
  purpose()
 }
 function purpose(){
  const use=form.elements.use.value
  box.querySelector('.sg-purpose').textContent=use==='global'?
   (prev&&prev.type!=='selector'&&prev!==model.groups[index]?'Global 将切为手动选择，原策略会保留为候选组。':'全局模式下使用这条代理链。')+'不会切换当前模式。':
   use==='final'?'仅未命中其他规则的连接会使用这条代理链。':'按从上到下的顺序连接，最后一跳是网站看到的出口。可在路由规则中引用链名。'
 }
 form.onchange=e=>{
  if(e.target.name==='chain'){
   drafts.set(index,new FormData(form))
   index=Number(e.target.value);show()
  }else if(e.target.name==='use')purpose()
  else if(e.target.name==='hop')smartHint()
 }
 box.onclick=e=>{
  const b=e.target.closest('[data-move]')
  if(!b||b.disabled)return
  const hops=new FormData(form).getAll('hop'),k=Number(b.dataset.step),action=b.dataset.move
  if(action==='add')hops.splice(smart.has(hops.at(-1))?hops.length-1:hops.length,0,'')
  else if(action==='remove')hops.splice(k,1)
  else{
   const other=k+(action==='up'?-1:1)
   ;[hops[k],hops[other]]=[hops[other],hops[k]]
  }
  draw(hops)
 }
 show()
}
function sgChainView(graph,g){
 const ms=delays.get(g.tag)
 const delay=Number.isFinite(ms)?ms+' ms':typeof ms==='string'?ms:''
 const usage=[]
 if(model.policy.final===g.tag)usage.push('规则默认出口')
 const global=graph.byTag.get(InfinGroups.globalTag(model.groups))
 if(global===g||global?.default===g.tag)usage.push('全局出口')
 return '<div class="sg-tools"><strong>'+esc(g.tag)+'</strong><small>'+esc(usage.join(' · ')||g.members.length+' 跳')+'</small><span class="sg-space"></span>'+
  (delay?'<span>'+esc(delay)+'</span>':'')+mini('sg-chain-test','整链测速','gauge')+mini('sg-chain-edit','编辑代理链','pencil')+'</div>'+
  '<ol class="sg-path">'+g.members.map((name,j)=>{
   if(graph.byTag.get(name)?.type==='smart'){
    let hop=graph.built.get(g.tag)
    for(let k=g.members.length-1;k>j;k--)hop=graph.built.get(hop?.detour)
    const snap=sgSnapshot({tag:hop?.tag,type:'smart',members:hop?.outbounds||[]})
    const current=graph.origins.get(snap.current)||snap.current
    const detail=current?'最近成功 · '+current:(hop?.outbounds?.length||0)+' 个候选 · '+(snap.pending||'等待新连接')
    return '<li><b>'+(j+1)+'</b><span>'+sgChainRole(j,g.members.length)+'</span><div><strong>'+esc(name)+' · 自动选择</strong><small>'+esc(detail)+'</small></div></li>'
   }
   const row=graph.sources.get(name)
   return '<li><b>'+(j+1)+'</b><span>'+sgChainRole(j,g.members.length)+'</span><div><strong>'+esc(name)+'</strong><small>'+esc(row?row.source+' · '+InfinCodec.protocolName(row.node):'节点不可用')+'</small></div></li>'
  }).join('')+'</ol>'
}
function sgType(g,type,pick=''){
 if(type!==g.type&&InfinGroups.limited(model.groups[g.index]))issue('请先在出口地区编辑器中明确移除限制。')
 if(!['selector','smart','urltest','fallback','load-balance'].includes(type))issue('请选择有效策略。')
 if(type===g.type&&!pick)return
 if(!g.members.length)issue('请先导入线路。')
 if(pick&&!g.members.includes(pick))issue('组内线路已变更，请重新选择。')
 const graph=sgGraph()
 const selected=pick||sgSnapshot(g).selected||g.members[0]
 const next={...model}
 if(g.index===-1){
  next.auto=type==='urltest'
  next.dynamic=Object.hasOwn(dynamicLabels,type)?type:''
  if(type==='selector')next.picked=selected
 }else{
  const source=model.groups[g.index]
  if(['chain','subnet'].includes(source.type))issue('请在高级编辑中调整链路或网络条件。')
  const row={...source,type}
  if(type==='selector'){
   row.default=source.underlyingProxy?graph.origins.get(selected)||selected:selected
   delete row.noAlert
  }else{
   delete row.default
   row.interval??=model.interval;row.tolerance??=model.tolerance
  }
  if(type!=='smart')for(const key of ['priority','scheduled','physicalOnly'])delete row[key]
  if(type!=='load-balance')delete row.strategy
  if(type==='smart'||type==='selector')for(const key of ['onDemand','timeoutMS'])delete row[key]
  if(type!=='smart'&&!row.onDemand)delete row.evaluateBeforeUse
  next.groups=model.groups.map((v,k)=>g.index===k?row:v)
 }
 try{
  currentModel(next);selectionPlan(next)
 }catch(ex){issue(ex.message||'此策略与组成员不兼容，请在高级编辑中调整。')}
 model.groups=next.groups;model.picked=next.picked;model.auto=next.auto;model.dynamic=next.dynamic
 sgReset(sgState(),g.tag)
 markChanged('已保存'+sgNames[type]+(stat.running?'，请应用更改':''))
}
function sgChooseType(g){
 const options=['selector','smart','urltest','fallback','load-balance'].map(k=>'<option value="'+k+'" '+(g.type===k?'selected':'')+'>'+sgNames[k]+'</option>').join('')
 const form=openDialog('调整策略','<label class="w-field"><span>'+esc(sgLabel(g))+'</span><select name="kind">'+options+'</select></label>'+
  note('切换类型会移除不适用的专属参数。Smart 仅支持直接引用线路。')+
  '<button type="button" class="work-btn" data-advanced>高级编辑</button>',data=>sgType(g,data.get('kind')))
 form.querySelector('[data-advanced]').onclick=()=>{
  form.closest('dialog').close()
  sgState().advanced=true;render()
 }
}
function sgFavoriteSet(){
 return new Set(Array.isArray(model.studioFavorites)?model.studioFavorites.filter(v=>typeof v==='string'):[])
}
function sgRows(graph,g,snap){
 const state=sgState(),stars=sgFavoriteSet(),term=state.search.trim().toLowerCase(),now=Date.now()
 if(state.epoch!==probeRevision){state.history.clear();state.epoch=probeRevision}
 const rows=g.members.map((name,index)=>{
  const item=graph.sources.get(name),group=graph.byTag.get(name),star=stars.has(name)
  const stats=snap.stats?.members?.[index]
  const data=measured.get(name),ping=delays.get(name)
  const detail=group?sgNames[group.type]+' · '+group.members.length+' 项':item?
   [item.source,InfinCodec.protocolName(item.node),item.node.detour?'经 '+item.node.detour:''].filter(Boolean).join(' · '):'本地出口'
  // The miniature trend only reflects manual measurements in this session.
  // A Smart score or core snapshot may be reused across many polls.
  const samples=state.history.get(name)||[],at=data?.delay?.measuredAt
  if(at>=(state.historySince||0)&&at>(samples.at(-1)?.at||0)&&Number.isFinite(ping)){
   samples.push({at,value:ping})
   if(samples.length>22)samples.shift()
   state.history.set(name,samples)
  }
  let automatic
  if(stat.running&&!dirty&&!readIssues.proxies&&!readIssues.status&&item){
   const history=runtime[name]?.history
   if(Array.isArray(history)&&history.length){
    const row=history.at(-1)
    if(row?.delay>0)automatic={at:Date.parse(row.time),ms:row.delay,source:'内核'}
   }
  }
  if(stats?.testedAt&&stats.testedAt>=(automatic?.at||0))automatic={at:stats.testedAt,ms:stats.available?stats.testMs:null,source:g.type==='smart'?'Smart':'组内'}
  const fresh=automatic&&automatic.at>now-delayTTL&&automatic.at>=(state.historySince||0)
  const recovered=fresh&&Number.isFinite(automatic.ms)&&automatic.at>at&&typeof ping==='string'
  const current=fresh&&(ping===undefined||recovered)?automatic.ms??'未通过':ping
  const ms=Number.isFinite(current)?current:null
  const expired=delayExpired(name)||automatic&&!fresh
  const label=typeof current==='string'?current:ms!==null?ms+' ms':expired?'已过期':'未测'
  const memo=[
   !recovered&&typeof ping==='string'&&data?.delay?'204 检测未通过'+(data.delay.failure?' · '+delayFailures[data.delay.failure]:''):'',
   fresh&&(automatic.at>=at||!at)?automatic.source+(Number.isFinite(automatic.ms)?' 检测 '+automatic.ms+' ms':' 检测未通过'):'',
   stats?.tcp?.good?'TCP '+stats.tcp.ms+' ms':'',
   delayRetries.has(name)?'等待复测':'',
   udpChecks.get(name),rates.has(name)?'↓ '+rates.get(name):'',uploads.has(name)?'↑ '+uploads.get(name):''
  ].filter(Boolean).join(' · ')
  return {name,index,item,group,detail,memo,ms,label,samples,star}
 })
 const result=rows.filter(r=>(!state.favorites||r.star)&&(!term||[r.name,r.detail,r.item?.node.server].join(' ').toLowerCase().includes(term)))
 if(state.sort)result.sort((a,b)=>!Number.isFinite(a.ms)?Number.isFinite(b.ms)?1:0:!Number.isFinite(b.ms)?-1:(state.sort===1?1:-1)*(a.ms-b.ms))
 return result
}
function sgBtn(action,label,cls='',attrs=''){
 return '<button type="button" data-act="sg-'+action+'" class="'+cls+'" '+attrs+'>'+label+'</button>'
}
function sgIcon(action,icon,caption,cls=''){
 const attr='aria-label="'+esc(caption)+'" title="'+esc(caption)+'"'
 return sgBtn(action,i(icon,17),cls,attr)
}
const sgPressed=v=>'aria-pressed="'+!!v+'"'
function sgTabs(graph,g){
 if(model.mode!==0)return ''
 const tabs=graph.visible
 if(tabs.length>4||tabs.reduce((n,x)=>n+sgLabel(x).length,0)>21){
  return '<select id="sg-tabs" aria-label="策略组">'+tabs.map((x,k)=>'<option value="'+k+'" '+(g===x?'selected':'')+'>'+esc(sgLabel(x))+'</option>').join('')+'</select>'
 }
 return '<div class="sg-tabs">'+tabs.map((x,k)=>sgBtn('tab:'+k,esc(sgLabel(x)),'',sgPressed(g===x))).join('')+'</div>'
}
function sgSwitch(g,state){
 if(g.type!=='smart')return ''
 return '<div class="sg-view">'+sgBtn('live','选路实况','',sgPressed(state.live))+sgBtn('members','组内线路 <small>'+g.members.length+'</small>','',sgPressed(!state.live))+'</div>'
}
function sgMonitor(g,snap){
 const stats=snap.stats
 const fact=(label,value)=>'<div><small>'+label+'</small><strong>'+esc(value||snap.pending||'暂无样本')+'</strong></div>'
 const facts=fact(stats?.pinned?'临时固定':'最近成功',stats?.pinned||stats?.last)+fact(stats?.recentSeconds===300?'近 5 分钟最常用':'近期最常用',stats?.recent)
 const tools=stats?mini('sg-log','选路记录','history')+mini('sg-explain','选路推演','route'):''
 const decisions=(stats?.decisions||[]).slice(0,8).map((d,k)=>{
  const sub=[String(d.network).toUpperCase(),new Date(d.at).toLocaleTimeString('zh-CN',{hour12:false}),d.reason].filter(Boolean)
  return sgBtn('decision:'+k,'<span><b>'+esc(d.site)+'</b><small>'+esc(sub.join(' · '))+'</small></span><span>'+esc(d.to)+'</span>'+i('chevron-right',15),'sg-record')
 }).join('')
 const quiet=readIssues.status||readIssues.strategies?'等待内核实况恢复':!stat.running?'启动后显示各站点的选路记录':dirty?'应用更改后显示当前组的选路记录':'等待新连接'
 return '<div class="sg-facts">'+facts+'</div><div class="sg-tools"><b>按站点选路</b><span class="sg-space"></span>'+tools+'</div>'+(decisions||'<div class="sg-empty">'+quiet+'</div>')
}
function sgToolbar(g){
 const state=sgState(),stars=sgFavoriteSet(),count=g.members.filter(name=>stars.has(name)).length
 const options=delayOptions()
 return '<div class="sg-tools sg-actions">'+sgBtn('all','全部 <small>'+g.members.length+'</small>','sg-chip',sgPressed(!state.favorites))+
  sgBtn('fav','收藏 <small id="sg-stars">'+count+'</small>','sg-chip',sgPressed(state.favorites))+
  '<span class="sg-space"></span><label class="sg-search">'+i('search',15)+'<input id="sg-query" type="search" value="'+esc(state.search)+'" maxlength="100" autocomplete="off" aria-label="搜索组内线路" placeholder="搜索组内线路"></label>'+
  sgBtn('delay-settings',i('sliders-horizontal',15)+'延迟设置','sg-chip','title="'+esc(sgTestTarget(options)+' · 每节点 '+options.count+' 次')+'"')+
  '<div class="sg-test">'+sgBtn('batch',i('gauge',16)+'一键测速','','title="按当前筛选测试 · '+sgMethods[sgDefault()]+'"')+
  sgIcon('batch-menu','ellipsis','更多测速方式')+'</div></div>'
}
function sgTrend(row){
 const history=row.samples
 const bars=history.map(s=>'<i style="height:'+Math.round(3+16*s.value/(s.value+80))+'px"></i>').join('')
 const hint='查看延迟历史与分布'+(history.length?' · 本次会话最近 '+history.length+' 次首响 · '+history.map(s=>s.value).join(' / ')+' ms':'')
 return sgBtn('detail:'+row.index,'<span>'+bars+'</span>','sg-wave','aria-label="'+esc(row.name+' '+hint)+'" title="'+esc(hint)+'"')
}
function sgLine(g,snap,row){
 const {name,index:k,item,group,detail,memo,label,ms,star}=row
 const manual=g.type==='selector',selected=name===snap.selected,pinned=snap.stats?.pinned===name,avoided=snap.stats?.avoided?.includes(name)
 const live=pinned?'临时固定':avoided?'暂时避开':selected&&!manual?g.type==='smart'?'最近成功':g.type==='urltest'?'当前优选':'当前出口':''
 const mark=manual?i(selected?'circle-check':'circle',17):i('chevron-right',15)
 const glyph=group?i('waypoints',17):item?i('globe',17):i('ethernet-port',17)
 const title='<span class="sg-mark">'+mark+'</span><span class="sg-glyph">'+glyph+'</span><span class="sg-text"><b>'+esc(sgCaption(name))+'</b><small>'+esc(detail)+'</small>'+(memo?'<small>'+esc(memo)+'</small>':'')+'</span>'
 const line=sgBtn('member:'+k,title+(live?'<span class="sg-status">'+live+'</span>':''),'sg-pick',manual?sgPressed(selected):'aria-haspopup="dialog"')
 const reading=listDelay(name),value=reading?.value??ms
 const strength=!Number.isFinite(value)?'':value<90?' good':value<160?' fair':' slow'
 const hint=item?esc(['单测延迟',name,reading?.title,sgTestTarget(delayTarget(item))].filter(Boolean).join(' · ')):''
 const delay=item?sgBtn('ping:'+k,reading?.html??(i('signal',15)+esc(label)),'sg-latency'+(label==='1s 内无返回'?' sg-waiting':''),'title="'+hint+'"'+(reading?' aria-label="'+hint+'"':'')):'<span></span>'
 const favorite=item?sgBtn('star:'+k,i('star',17),'sg-star',sgPressed(star)+' aria-label="'+esc((star?'取消收藏 ':'收藏 ')+name)+'"'):'<span></span>'
 const more=item?sgIcon('menu:'+k,'ellipsis','更多操作 · '+name,'sg-extra'):group&&model.mode===0?sgIcon('open:'+k,'chevron-right','进入 '+name,'sg-extra'):'<span></span>'
 return '<div class="sg-line'+strength+(selected?' sg-chosen':'')+'" '+(item?'data-sg-item="'+k+'"':'')+'>'+line+(item?sgTrend(row):'<span></span>')+delay+favorite+more+'</div>'
}
function sgContents(graph,g){
 if(g.type==='chain')return sgChainView(graph,g)
 const snap=sgSnapshot(g),state=sgState()
 const canReset=snap.stats?.pinned||snap.stats?.avoided?.length
 let pre=canReset?'<div class="sg-tools"><span>'+esc(snap.stats.pinned?'已临时固定 · '+snap.stats.pinned:'已暂避 '+snap.stats.avoided.length+' 条线路')+'</span><span class="sg-space"></span>'+mini('sg-reset','恢复自动','rotate-ccw')+'</div>':''
 if(g.type==='smart'&&state.live)return pre+sgMonitor(g,snap)
 if(g.type==='subnet'&&snap.network)pre+='<div class="sg-tools">按网络选择<span class="sg-space"></span>'+mini('subnet-choose:'+g.index,'临时选择')+(snap.network.rule===-1?mini('subnet-auto:'+g.index,'恢复自动'):'')+'</div>'
 const rows=sgRows(graph,g,snap)
 const order=['arrow-up-down','arrow-up','arrow-down'][state.sort]
 const heading='<div class="sg-line sg-head"><span>组内线路</span><span>延迟历史</span>'+sgBtn('sort','延迟'+i(order,14),'','title="按首响延迟排序"')+'</div>'
 const span=60,max=Math.ceil(rows.length/span)
 state.page=Math.max(0,Math.min(state.page,max-1))
 const pager=max<=1?'':'<div class="sg-tools sg-pager">'+(state.page?mini('sg-prev','上一页'):'')+(state.page+1)+' / '+max+(state.page+1<max?mini('sg-next','下一页'):'')+'</div>'
 return pre+heading+(rows.slice(state.page*span,(state.page+1)*span).map(row=>sgLine(g,snap,row)).join('')||'<div class="sg-empty">没有匹配的线路</div>')+pager
}
function studioGroupPage(){
 const state=sgState(),graph=sgGraph(),g=sgGroup(graph)
 if(state.advanced&&model.mode!==2)return '<div class="sg-page"><div class="sg-tools">'+mini('sg-back','返回策略组','chevron-left')+'</div>'+
  (model.mode===1?'<div class="w-stack">'+groupPage()+'<div id="w-groups"></div></div>':strategyPage())+'</div>'
 const quick=g.members.length&&!graph.error&&!['chain','subnet'].includes(g.type)
 const tools=model.mode===2?'':quick?mini('sg-type','调整策略','sliders-horizontal'):mini('sg-advanced','高级编辑','sliders-horizontal')
 const header='<div class="sg-nav">'+studioModes()+sgTabs(graph,g)+'<span class="sg-space"></span>'+tools+(model.mode!==2&&g.index>=0&&['smart','chain'].includes(g.type)?mini('sg-exit','出口地区','globe'):'')+mini('sg-chain','链式代理','link-2')+mini('sp-list','策略配置','file-text')+'</div>'
 let body
 if(model.mode===2)body='<div class="sg-empty">'+i('globe',25)+'<h3>当前使用直连</h3>'+mini('goto:4','查看连接','chevron-right')+'</div>'
 else if(graph.error)body='<div class="sg-empty">'+note(graph.error)+mini('sg-advanced','检查策略组','pencil')+'</div>'
 else if(!g.members.length)body='<div class="sg-empty">'+i('layers',27)+'<h3>暂无可用线路</h3>'+mini('goto:2','管理订阅','layers')+mini('add','手动添加','plus')+'</div>'
 else body=sgSwitch(g,state)+'<div id="sg-controls">'+(g.type==='chain'||g.type==='smart'&&state.live?'':sgToolbar(g))+'</div><div id="w-probe-status" role="status">'+probeStatus()+'</div><div id="sg-exits">'+sgExits(graph,g)+'</div><div id="sg-list">'+sgContents(graph,g)+'</div>'
 return '<section id="sg-root" class="sg-page">'+header+body+'</section>'
}
function sgExitPolicy(g){
 const source=model.groups[g.index]
 if(!source||!['smart','chain'].includes(source.type))return null
 const nested=source.type==='chain'&&model.groups.find(x=>x.type==='smart'&&source.outbounds.includes(x.tag))
 if(!InfinGroups.limited(source)&&!InfinGroups.limited(nested))return null
 return selectionPlan().find(p=>p.tag===g.tag&&InfinGroups.limited(p))
}
function sgExitRows(g,plan){
 if(!plan||dirty||!stat.running||readIssues.strategies||readIssues.status)return
 const rows=strategyStats.find(x=>x.tag===g.tag)?.members
 if(rows?.length===plan.outbounds.length&&rows.every((r,k)=>r.name===plan.outbounds[k]&&r.exit))return rows
}
function sgExitInfo(x){
 if(!x)return '应用配置后检测'
 const family=(key,f)=>key+' '+(f.country||'未知')+' · '+(f.checking?'检测中':f.eligible?'通过':f.reason||'未通过')+
  (f.checkedAt?' · '+when(f.checkedAt):'')+(f.expiresAt?' · 有效至 '+when(f.expiresAt):'')
 return (x.family||(x.eligible?'合格':'无合格出口'))+' · '+family('IPv4',x.v4)+' / '+family('IPv6',x.v6)
}
function sgExits(graph,g){
 const plan=sgExitPolicy(g)
 if(!plan)return ''
 const rows=sgExitRows(g,plan),count=rows?.filter(r=>r.exit.eligible).length||0
 const title=!rows?'待应用或等待检测结果':count?'合格 '+count+' / '+rows.length:'无合格出口'
 const policy=[plan.includeExitCountries&&'允许 '+plan.includeExitCountries.join('、'),plan.excludeExitCountries&&'排除 '+plan.excludeExitCountries.join('、')].filter(Boolean).join(' · ')
 const paths=plan.outbounds.map((name,k)=>{
  const parts=[],seen=new Set()
  for(let n=name;n&&!seen.has(n);n=(graph.built.get(n)||graph.sources.get(n)?.node)?.detour){
   seen.add(n);parts.unshift(graph.origins.get(n)||n)
  }
  return '<div class="sg-path"><div>'+esc(parts.join(' → '))+'<small>'+esc(sgExitInfo(rows?.[k].exit))+'</small></div>'+
   (rows?mini('sg-recheck:'+k,'复检','refresh-cw'):'')+'</div>'
 }).join('')
 return '<section class="sg-exit"><details><summary>实测出口 · '+esc(title)+' · '+esc(policy)+'</summary>'+
  note('IPv4 和 IPv6 分别判断。域名由内核 DNS 解析，仅连接通过检测的地址族。UDP 未验证，已拒绝。ipify 会看到查询的出口 IP。目标分流、轮换出口或地区库差异可能使实际地区不同。')+paths+'</details></section>'
}
function sgEditExit(g){
 const original=model.groups[g.index],initial=model,version=rev
 if(!original||!['smart','chain'].includes(g.type))issue('请重新选择策略组。')
 const picker=InfinGroups.exitPicker(original)
 const form=openDialog('出口地区 · '+original.tag,'',()=>{
  spGuard()
  if(initial!==model||version!==rev)issue('配置已变化，请重新打开。')
  const row={...original}
  delete row.includeExitCountries;delete row.excludeExitCountries
  Object.assign(row,picker.read())
  const next={...model,groups:model.groups.slice()}
  next.groups[g.index]=row
  currentModel(next);selectionPlan(next)
  model.groups=next.groups
  markChanged('出口地区已保存'+(stat.running?'，请在概览应用更改':''))
 })
 form.querySelector('.w-body').append(picker.box)
}
function sgUpdate(node,html){
 if(!node||node.sgHtml===html)return
 const focused=node.contains(document.activeElement)&&document.activeElement.dataset.act
 node.innerHTML=node.sgHtml=html
 if(focused)Array.from(node.querySelectorAll('[data-act]')).find(b=>b.dataset.act===focused)?.focus({preventScroll:true})
}
function studioGroupRefresh(){
 const box=$('#sg-list')
 if(!box)return
 const graph=sgGraph(),g=sgGroup(graph)
 if(model.mode===2||graph.error||!g.members.length)return
 const stars=$('#sg-stars')
 if(stars){
  const saved=sgFavoriteSet()
  stars.textContent=g.members.filter(n=>saved.has(n)).length
 }
 const exits=$('#sg-exits'),expanded=exits?.querySelector('details')?.open
 sgUpdate(exits,sgExits(graph,g))
 if(expanded&&exits?.querySelector('details'))exits.querySelector('details').open=true
 sgUpdate(box,sgContents(graph,g))
}
function studioGroupReady(){
 const root=$('#sg-root')
 if(!root)return
 const search=$('#sg-query'),tabs=$('#sg-tabs')
 const state=sgState()
 if(search)search.oninput=()=>{state.page=0;state.search=search.value;studioGroupRefresh()}
 if(tabs)tabs.onchange=()=>sgDispatch('sg-tab:'+tabs.value)
 root.oncontextmenu=e=>{
  const row=e.target.closest('[data-sg-item]'),batch=e.target.closest('.sg-test')
  if(!row&&!batch)return
  e.preventDefault()
  sgDispatch(batch?'sg-batch-menu':'sg-menu:'+row.dataset.sgItem)
 }
}
function sgDispatch(code){
 if(studioDesktop)return deskAction(code)
 return dispatch(code).catch(ex=>say(problem(ex)))
}
function sgMore(g,rows,item){
 const items=item?[item]:rows.filter(r=>r.item).map(r=>r.item)
 if(!items.length)issue('没有可测的线路。')
 const group=item?'':sgProbeGroup(g,items)
 const target=group&&model.smartProbe?'整组测试会在确认时列出 Smart 目标和超时。':'延迟目标 · '+sgTestTarget(delayTarget(items[0],group))
 const commands=Object.entries(sgMethods).map(([kind,text])=>'<button type="button" class="work-btn" data-kind="'+kind+'">'+esc(text)+'</button>').join('')
 const actions=item&&Number.isInteger(item.index)?'<div class="w-actions">'+mini('edit:'+item.index,'编辑线路','pencil')+mini('share:'+item.index,'分享','square-arrow-out-up-right')+mini('delete:'+item.index,'删除','trash-2','danger')+'</div>':''
 const tools=item?mini('sg-detail:'+rows.find(r=>r.item===item).index,'延迟历史','history')+mini('sg-delay-settings','延迟设置','sliders-horizontal'):studioGroupSettings()+mini('add','手动添加线路','plus')
 const form=openDialog(item?item.tag:'测速方式 · '+items.length+' 条线路','<div class="w-actions">'+commands+mini('direct-test','直连对照','globe')+'</div>'+
  note(target)+'<div class="w-actions">'+tools+'</div>'+(item?probeSummary(item.tag)+actions:''))
 for(const b of form.querySelectorAll('[data-kind],[data-act]'))b.onclick=()=>{
  form.closest('dialog').close()
  if(b.dataset.act)return sgDispatch(b.dataset.act)
  try{
   Promise.resolve(requestProbe(b.dataset.kind,items,!item,group)).catch(e=>say(problem(e)))
  }catch(e){say(problem(e))}
 }
}
function sgProbeGroup(g,items){
 // A custom Smart endpoint is only valid for a real managed group. The
 // standard confirmation text describes a whole group only for a full batch.
 return g.type==='smart'&&items.length===g.members.length?g.tag:''
}
function sgInspect(g,snap,k){
 const name=g.members[k]
 const member=snap.stats?.members?.find(n=>n.name===name)
 const maySelect=!['chain','subnet'].includes(g.type)&&!InfinGroups.limited(model.groups[g.index])
 let body=note(sgLabel(g)+' · '+sgNames[g.type])
 if(member)body+=note('TCP　'+smartStat(member.tcp))+note('UDP　'+smartStat(member.udp))+note(smartMetrics(member))
 if(snap.selected===name)body+=note(snap.stats?.pinned?'临时固定':g.type==='smart'?'最近成功':'当前出口')
 if(member?.exit)body+=note(sgExitInfo(member.exit))+'<button class="work-btn" type="button" data-verify>复检出口</button>'
 if(member)body+='<button class="work-btn" type="button" data-temp>临时固定或避开</button>'
 if(maySelect)body+=note('切换到手动选择后，本组将固定使用这条线路。'+(stat.running?'应用更改后生效。':''))
 body+=probeSummary(name)
 const form=openDialog(name,body,maySelect?()=>sgType(g,'selector',name):null,'改为手动选择')
 if(member){
  const dialog=form.closest('dialog')
  dialog.dataset.smartPid=stat.pid
  if(member.exit)form.querySelector('[data-verify]').onclick=()=>{dialog.close();sgDispatch('sg-recheck:'+k)}
  form.querySelector('[data-temp]').onclick=()=>{dialog.close();smartControl(snap.stats,member)}
 }
}
function sgHistorySummary(samples,{hours=24,network,url,now=Date.now()}){
 const rows=samples.filter(s=>s.at>=now-hours*3600000&&s.at<=now&&
  (network===undefined||(s.network||'')===network)&&(!url||s.url===url)).sort((a,b)=>a.at-b.at)
 if(!rows.length)return note(samples.length?'此范围暂无延迟记录。请尝试切换网络、目标或时间范围。':'暂无延迟记录。单击线路的延迟按钮可开始测试。')
 const ok=s=>!s.error&&Number.isFinite(s.ms)&&s.ms>=0
 const passed=rows.filter(ok),values=passed.map(s=>s.ms).sort((a,b)=>a-b)
 const n=values.length,timeouts=rows.filter(s=>s.error==='timeout').length
 const median=n?(values[Math.floor((n-1)/2)]+values[Math.floor(n/2)])/2:null
 const p95=values[Math.ceil(.95*n)-1]
 const ms=value=>Number.isFinite(value)?value+' ms':'—'
 const metric=(label,value)=>'<div><small>'+label+'</small><strong>'+value+'</strong></div>'
 const rate=Math.round(10000*n/rows.length)/100+'%'
 const metrics='<div class="sg-metrics">'+metric('尝试',rows.length+' 次')+metric('成功率',rate)+metric('中位数',ms(median))+metric('P95',ms(p95))+'</div>'+
  '<div class="sg-counts"><span>通过 '+n+' · 超时 '+timeouts+' · 失败 '+(rows.length-n-timeouts)+'</span><span>最近成功 '+(n?esc(when(passed.at(-1).at)):'—')+'</span></div>'
 const status=s=>ok(s)?ms(s.ms):delayFailures[s.error]||delayFailures.failed
 const recent=rows.slice(-40),peak=Math.max(1,...recent.filter(ok).map(s=>s.ms))
 const bars=recent.map(s=>{
  const text=esc(when(s.at)+' · '+status(s))
  return '<span title="'+text+'" aria-label="'+text+'">'+(ok(s)?'<i style="height:'+Math.max(3,Math.round(100*s.ms/peak))+'%"></i>':'<b>×</b>')+'</span>'
 }).join('')
 const trend='<h3>延迟趋势 <small>最近 '+recent.length+' 次 · 按测试顺序</small></h3><div class="sg-timeline">'+bars+'</div>'+
  '<div class="sg-counts"><span>'+esc(when(recent[0].at))+'</span><span>'+(recent.length>1?esc(when(recent.at(-1).at)):'')+'</span></div>'
 const bounds=[50,100,200,400,800,Infinity],bins=bounds.map(()=>0)
 for(const value of values)bins[bounds.findIndex(limit=>value<limit)]++
 const labels=['&lt;50','50–99','100–199','200–399','400–799','≥800']
 const histogram='<h3>延迟分布 <small>成功首响 · 毫秒</small></h3>'+(n?
  '<div class="sg-distribution">'+bins.map((count,k)=>'<div><b>'+count+'</b><span><i style="height:'+100*count/Math.max(...bins)+'%"></i></span><small>'+labels[k]+'</small></div>').join('')+'</div>':
  note('暂无成功样本。'))
 const records=rows.slice(-50).reverse().map(s=>{
  const extra=[s.network?'网络 '+s.network.slice(0,6):'网络未识别',s.url?.split('/')[2],s.timeoutMS?'超时 '+s.timeoutMS+' ms':''].filter(Boolean)
  const warm=ok(s)&&Number.isFinite(s.warmMS)?' · 复用 '+ms(s.warmMS):''
  return '<div><span>'+esc(when(s.at))+'</span><b>'+esc(status(s)+warm)+'</b><small>'+esc(extra.join(' · '))+'</small></div>'
 }).join('')
 return metrics+trend+histogram+'<details class="sg-samples"><summary>测试明细'+(rows.length>50?' · 最近 50 次':'')+'</summary>'+records+'</details>'
}
async function sgHistory(row){
 const initial=model,item=row.item||row,version=probeRevision,samples=await delayHistory(item)
 if(model!==initial||version!==probeRevision)return
 const networks=[...new Set(samples.map(s=>s.network||''))],urls=[...new Set(samples.map(s=>s.url))]
 const network=networks.includes(stat.network)?stat.network:networks.at(-1)
 const latest=samples.filter(s=>(s.network||'')===network).at(-1)
 const filters={hours:24,network,url:latest?.url}
 const field=(label,key,options)=>'<label class="w-field"><span>'+label+'</span><select name="'+key+'">'+
  options.map(([value,text])=>'<option value="'+esc(value)+'"'+(value===filters[key]?' selected':'')+'>'+esc(text)+'</option>').join('')+'</select></label>'
 const duration=field('时间范围','hours',[[1,'近 1 小时'],[24,'近 24 小时'],[168,'近 7 天']])
 const source=networks.length?field('网络','network',networks.map(key=>[key,key?(key===stat.network?'当前 · ':'')+key.slice(0,6):'网络未识别'])):''
 const target=urls.length?field('检测目标','url',urls.map(url=>[url,url.split('/')[2]])):''
 const current=probeSummary(item.tag)
 const form=openDialog('延迟历史 · '+item.tag,'<section class="sg-history"><div class="sg-filters">'+duration+source+target+'</div>'+
  '<div data-chart aria-live="polite">'+sgHistorySummary(samples,filters)+'</div>'+
  (current?'<details class="sg-samples"><summary>当前测速详情</summary>'+current+'</details>':'')+
  note('仅统计手动延迟测试和失败复测。复用耗时单独列出。保留近 7 天记录，全部节点合计最多 8192 条。')+
  (samples.length?'<div class="w-actions"><button type="button" class="work-btn danger" data-clear>清空此节点历史</button></div>':'')+'</section>')
 form.onchange=()=>{
  const data=new FormData(form)
  form.querySelector('[data-chart]').innerHTML=sgHistorySummary(samples,{hours:Number(data.get('hours')),network:data.get('network')??undefined,url:data.get('url')})
 }
 if(samples.length)form.querySelector('[data-clear]').onclick=()=>sgClearHistory(form,initial,item)
}
async function studioGroupAction(code){
 const [action,arg]=code.slice(3).split(':'),k=Number(arg)
 if(action==='default')return sgPreset()
 sgCanEdit()
 if(action==='delay-settings')return sgDelaySettings()
 const state=sgState(),graph=sgGraph(),g=sgGroup(graph),snap=sgSnapshot(g)
 if(action==='exit')return sgEditExit(g)
 if(action==='recheck'){
  const rows=sgExitRows(g,sgExitPolicy(g))
  if(!rows?.[k])issue('请先应用配置并等待实况更新。')
  await api('smart',{group:g.tag,node:rows[k].name,action:'exit-recheck',seconds:0})
  say('已请求复检完整出口路径')
  void poll()
  return
 }
 if(action==='chain')return sgChainEditor()
 if(action==='chain-edit'&&g.type==='chain')return sgChainEditor(g.index)
 if(action==='chain-test'&&g.type==='chain'){
  const node=graph.built.get(g.tag)
  if(node?.type==='selector'){
   if(!stat.running||dirty)issue('请先启动并应用配置，再进行整链测速。')
   return requestProbe('delay',[{tag:g.tag,node,chainSelector:true}])
  }
  if(!node?.detour)issue('请先检查链式代理配置。')
  return requestProbe('delay',[{tag:g.tag,node}])
 }
 if(action==='advanced'||action==='back'){state.advanced=action==='advanced';return render()}
 if(action==='tab'&&graph.visible[k]){sgReset(state,graph.visible[k].tag);return render()}
 if(action==='type')return sgChooseType(g)
 if(action==='members'||action==='live'){state.live=action==='live';return render()}
 if(action==='log'||action==='explain'||action==='reset'||action==='decision'){
  const stats=snap.stats
  if(!stats)issue('策略实况已更新，请稍后重试。')
  if(action==='log')return showDecisions(stats)
  if(action==='explain')return showSmartExplain(stats)
  if(action==='reset')return resetSmart(stats)
  const site=decisionHost(stats.decisions?.[k]?.site)
  return site?showSmartExplain(stats,site):showDecisions(stats)
 }
 if(action==='fav'||action==='all'){state.favorites=action==='fav';state.page=0;state.search='';return render()}
 if(action==='sort'||action==='prev'||action==='next'){
  if(action==='sort'){state.sort=(state.sort+1)%3;state.page=0}
  else state.page+=action==='next'?1:-1
  studioGroupRefresh()
  if(action!=='sort')$('#sg-controls')?.scrollIntoView({block:'start'})
  return
 }
 const rows=sgRows(graph,g,snap)
 if(action==='batch'||action==='batch-menu'){
  if(action==='batch-menu')return sgMore(g,rows)
  const items=rows.filter(row=>row.item).map(row=>row.item)
  if(!items.length)issue('没有可测的线路。')
  const kind=sgDefault(),tag=sgProbeGroup(g,items)
  return requestProbe(kind,items,kind!=='delay'||!!(tag&&model.smartProbe),tag)
 }
 const row=rows.find(r=>r.index===k)
 if(!row)issue('线路列表已变化，请重新选择。')
 if(action==='open'&&row.group){sgReset(state,row.name);return render()}
 if(action==='member'){
  if(g.type!=='selector')return sgInspect(g,snap,k)
  if(snap.selected===row.name&&row.group&&model.mode===0){sgReset(state,row.name);return render()}
  return useStrategyChoice(g.index,row.name)
 }
 if(!row.item)issue('请选择组内线路。')
 if(action==='star'){
  const saved=sgFavoriteSet()
  if(saved.has(row.name))saved.delete(row.name)
  else saved.add(row.name)
  model.studioFavorites=[...saved]
  save();return studioGroupRefresh()
 }
 if(action==='menu')return sgMore(g,rows,row.item)
 if(action==='ping')return requestProbe('delay',[row.item])
 if(action==='detail')return sgHistory(row)
}

// Enclosed in InfinConsole at build time. The preview has a separate data model.
const query=new URLSearchParams(location.search)
const serverMode=location.protocol==='http:'&&location.hostname==='127.0.0.1'&&globalThis.document?.body?.dataset?.server!==undefined
const hosted=location.protocol==='http:'&&location.hostname==='127.0.0.1'&&(serverMode||
 /^#token=[\da-f]{64}$/i.test(location.hash)||(()=>{try{return !!sessionStorage.getItem('infin-session')}catch{return false}})())
const active=hosted||query.has('console')||(document.body.dataset.start==='auto'&&!query.has('demo')&&!query.has('logo')&&!family(location.hash.slice(1)))
const desktop=hosted&&query.get('desktop')==='1'
const nativeWindows=desktop&&window.infinNativeWindows===true
const inlineWindows=nativeWindows&&window.infinInline===true
// Only the desktop host accepts ?desktop=1. Keep native Windows APIs separate.
const portableDesktop=desktop&&!nativeWindows&&window===window.top
const studioDesktop=inlineWindows||portableDesktop
const backgroundRefresh=inlineWindows&&window.infinInitialTab===-1
let token=''
const vaultKey='infin.workspace.v1',uiKey=desktop?'infin.desktop.appearance':'infin.appearance'
const names=['概览','代理节点','订阅管理','策略组','连接','路由规则','DNS','网络设置','运行日志','配置文件','安全与备份',serverMode?'版本与更新':inlineWindows?'应用更新':'内核管理']
const symbols=['layout-dashboard','globe','layers','waypoints','activity','route','server','network','scroll-text','file-text','lock-keyhole',inlineWindows?'download':'cpu']
const esc=v=>String(v??'').replace(/[&<>"']/g,k=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[k]))
const mini=(act,label,icon='',cls='')=>`<button type="button" data-act="${esc(act)}" class="work-btn ${cls}">${icon?i(icon,16):''}${esc(label)}</button>`
const input=(key,title,value='',attrs='')=>`<label class="w-field"><span>${esc(title)}</span><input name="${key}" value="${esc(value)}" ${attrs}></label>`
const checked=(key,title,value=false)=>`<label class="w-check"><input type="checkbox" name="${key}" ${value?'checked':''}>${esc(title)}</label>`
const snippet=(label,body,tools='')=>`<section class="w-block"><div class="w-title"><h2>${esc(label)}</h2><div class="w-actions">${tools}</div></div>${body}</section>`
const note=text=>`<p class="w-note">${esc(text)}</p>`
const when=v=>v?new Date(v).toLocaleString('zh-CN',{hour12:false}):'从未更新'
function parse(txt){
 const result=InfinCodec.parse(txt)
 // The console rejects external plugins in both saved and isolated configs.
 // Never remove just the plugin and attempt an unprotected connection.
 const nodes=result.outbounds.filter(n=>!n.plugin&&!n.plugin_opts)
 const count=result.outbounds.length-nodes.length
 if(!count)return result
 return {...result,outbounds:nodes,skipped:(result.skipped||0)+count,
  warnings:['当前客户端不加载 Shadowsocks 外部插件，已跳过 '+count+' 个插件节点。',...result.warnings]}
}
const blank=()=>({schema:1,profiles:[],groups:[],policy:{...InfinPolicy.defaults(),smartDNS:inlineWindows},picked:'',auto:false,dynamic:'',priority:'',evaluateBeforeUse:false,probe:false,interval:180,tolerance:50,mode:0,system:false})
const dynamicLabels={smart:'Smart 智能选路',fallback:'按序故障转移','load-balance':'轮询负载均衡'}
const rates=new Map(),warmDelays=new Map()
const probeTimingHelp='首响包含建连、TLS 握手和首次响应。复用是沿用同一 TLS 连接再发一次 HEAD 请求的耗时。'
function delayLabel(tag){
 const first=delays.get(tag),warm=warmDelays.get(tag)
 if(typeof first!=='number')return first??(delayExpired(tag)?'已过期':undefined)
 return warm===undefined?first+' ms':'首响 '+first+' ms / 复用 '+warm+' ms'
}
function listDelay(tag){
 const first=delays.get(tag)
 if(!Number.isFinite(first))return null
 const warm=warmDelays.get(tag),ready=Number.isFinite(warm)&&warm>=0
 const value=ready?warm:first
 const caption=ready?'首响 '+first+' ms':pendingReuse.has(tag)?'首响 · 复用中':'首响'
 const title=ready?'复用 '+warm+' ms · '+caption:'首响 '+first+' ms'+(pendingReuse.has(tag)?' · 复用测速中':'')
 return {value,title,html:'<span class="probe-reading"><strong>'+value+' ms</strong><small>'+caption+'</small></span>'}
}
let strategyStats=[],shownStats=[],smartRevision=0
// The process and its optional telemetry have independent lifetimes. Never
// infer a stopped core or an empty connection table from an unreadable API.
let runtimeGeneration=0,readIssues={}
const strategyUnavailable=()=>!!(readIssues.status||readIssues.strategies)
function logReport(){
 return readIssues.status||readIssues.logs?'本机服务日志暂时无法读取，将自动重试。':logs.join('\n')||'尚无服务记录'
}
let activeProbe=null,probeRevision=0,probeSequence=0
const pendingReuse=new Set()
function selectionPlan(m=model){
 const tags=list(m).map(x=>x.tag)
 const entries=InfinGroups.plan(m.groups,tags).map(({default:ignored,...plan})=>plan)
 const priority=m.dynamic==='smart'&&InfinGroups.priority(m.priority)
 if(m.dynamic&&tags.length)entries.unshift({tag:'PROXY',type:m.dynamic,outbounds:tags,interval:m.interval,tolerance:m.tolerance,...(priority?{priority}:{}),...(m.dynamic==='smart'&&m.evaluateBeforeUse?{evaluateBeforeUse:true}:{})})
 if(entries.length>48||entries.some(x=>x.outbounds.length>1024))issue('最多使用 48 个动态组，每组最多 1024 个节点。可用筛选缩小范围。')
 if(m.smartProbe!==undefined)attachSmartProbes(entries,m,tags)
 return entries
}
// A locked or replaced workspace must never inherit another profile's filter.
const smartViews=new WeakMap(),smartPageSize=12
function smartView(){
 const owner=model||strategyStats
 if(!smartViews.has(owner))smartViews.set(owner,{groups:new Map()})
 return smartViews.get(owner)
}
function configuredSmart(view){
 if(!model)return []
 // The regex filters can be more expensive than rendering the visible page.
 // Recompute membership only when the configuration or node names change.
 const key=JSON.stringify([model.dynamic,model.priority,model.groups,model.smartProbe,
  model.profiles.map(p=>p.enabled?p.nodes.map(n=>n.tag):null)])
 if(view.key===key)return view.plans
 let plans
 try{plans=selectionPlan().filter(g=>g.type==='smart')}
 catch{
  // An unrelated stale group must not hide every valid saved Smart group.
  plans=[]
  if(model.dynamic==='smart')plans.push({tag:'PROXY',outbounds:list().map(n=>n.tag),priority:model.priority})
  for(const g of model.groups.filter(g=>g.type==='smart')){
   try{plans.push(...selectionPlan({...model,groups:[g],dynamic:''}))}
   catch{plans.push({tag:g.tag,outbounds:[],invalid:true})}
  }
 }
 if(model.dynamic==='smart'&&!plans.some(g=>g.tag==='PROXY'))plans.unshift({tag:'PROXY',outbounds:[]})
 view.key=key;view.plans=plans
 return plans
}
function smartPanelAction(code){
 const [action,key,op]=code.split(':'),state=smartView().groups.get(key)
 if(!state)return
 const paint=()=>{
  const stats=$('#w-stats')
  if(!stats)return
  stats.innerHTML=stats.rendered=statusPanel()
  const buttons=Array.from(stats.querySelectorAll('[data-act]'))
  const target=buttons.find(b=>b.dataset.act===code&&!b.disabled)||buttons.find(b=>b.dataset.act==='smart-fold:'+key)
  target?.focus({preventScroll:true})
 }
 if(action==='smart-fold'){
  if(op==='metrics')state.metrics=!state.metrics
  else state.folded=!state.folded
 }else if(op==='find'){
  const form=openDialog('筛选节点',input('term','节点名称',state.query,'type="search" placeholder="输入名称的一部分" autocomplete="off" maxlength="128"')+
   note('仅筛选显示的节点，不改变 Smart 的选择范围。'),data=>{
    state.query=data.get('term').trim()
    state.page=0;paint()
   },'筛选')
  form.elements.term.select()
  return
 }else if(op==='clear'){state.query='';state.page=0}
 else if(op==='next'||op==='prev')state.page=Math.max(0,state.page+(op==='next'?1:-1))
 paint()
}
const smartStat=m=>m&&(m.good||m.failed)?(m.good?m.ms+' ms · ':'')+(m.good||0)+' 次成功 / '+(m.failed||0)+' 次失败'+(m.paused?' · 暂避':''):'等待样本'
function smartMetrics(n){
 const details=[],tcp=n.tcp||{}
 if(tcp.bps>0)details.push('手测 '+(tcp.bps/1048576).toFixed(2)+' MiB/s')
 if(n.priority&&n.priority!==1)details.push('权重 ×'+n.priority)
 if(tcp.silences>0)details.push('等待首响超过 3 秒 '+tcp.silences+' 次')
 if(tcp.firstMiBMs>0)details.push('首 MiB '+tcp.firstMiBMs+' ms')
 if(Number.isFinite(tcp.lossRatio))details.push('TCP 重传 '+(tcp.lossRatio*100).toFixed(2)+'%')
 else if(tcp.lossUnavailable&&!n.quic)details.push(tcp.lossUnavailable)
 const q=n.quic
 if(q&&q.sent>0){
  const info=['QUIC'+(q.active===false?' 上次会话':'')]
  if(q.rttMs>0)info.push('往返 '+q.rttMs.toFixed(1)+' ms')
  if(q.deviationMs>=0)info.push('波动 '+q.deviationMs.toFixed(1)+' ms')
  info.push(Number.isFinite(q.lossRatio)?'判丢 '+q.lost+'/'+q.sent+' 包（'+(q.lossRatio*100).toFixed(2)+'%）':'已发 '+q.sent+' 包，未达 64 包')
  details.push(info.join(' · '))
 }
 if(Number.isFinite(tcp.score)&&(tcp.good||tcp.failed))details.push('评分 '+Math.round(tcp.score)+' ms')
 return details.join(' · ')
}
function smartMembers(group,j,live,key,state,avoided,period){
 const all=live?group.members:group.outbounds
 const name=k=>live?all[k].name:all[k]
 const term=state.query.toLowerCase()
 const indices=[]
 for(let k=0;k<all.length;k++)if(!term||name(k).toLowerCase().includes(term))indices.push(k)
 const count=indices.length,pages=Math.ceil(count/smartPageSize)
 state.page=Math.max(0,Math.min(state.page,pages-1))
 const start=state.page*smartPageSize
 const latency=m=>m?.paused?'暂避':m?.good?m.ms+' ms':m?.failed?'失败':'—'
 const cards=indices.slice(start,start+smartPageSize).map(k=>{
  const tag=name(k),n=live?all[k]:{},pin=live&&group.pinned===tag,skip=avoided.has(tag)
  const last=live&&group.last===tag,recent=live&&group.recent===tag
  const badges=[]
  if(pin)badges.push('固定')
  if(skip)badges.push('避开')
  if(recent)badges.push('最常用')
  if(last)badges.push('最近成功')
  const until=pin?group.pinnedUntil:group.avoidUntil?.[tag]
  const flag=pin||skip?(pin?'临时固定':'暂时避开')+' · '+(until?'至 '+when(until):'至重启'):''
  const more=[smartMetrics(n),n.recentCount>0?period+' '+n.recentCount+' 次':''].filter(Boolean).join(' · ')
  const stats=live?['TCP　'+smartStat(n.tcp),'UDP　'+smartStat(n.udp),more,flag].filter(Boolean):[]
  const delay=delayLabel(tag),reading=listDelay(tag),rate=rates.get(tag)
  const manual=[delay?'手测延迟 '+delay:'',rate?'手测下载 '+rate:''].filter(Boolean).join(' · ')
  const title=[tag,...stats,manual,live?'点击调整固定或避开。避开及取消避开会同步到含该节点的自动组':'启动并应用此组后可调整'].filter(Boolean).join('\n')
  const info=['TCP '+latency(n.tcp),'UDP '+latency(n.udp)]
  if(n.priority&&n.priority!==1)info.push('权重 ×'+n.priority)
  const control=live?'data-act="smart-control:'+j+':'+k+'" aria-pressed="'+pin+'"':'disabled'
  const marker=skip?' w-sm-avoided':recent&&!group.pinned?' w-sm-frequent':''
  return '<button type="button" class="w-sm-node'+marker+'" '+control+' title="'+esc(title)+'">'+
   '<span class="w-sm-line"><span class="w-sm-dot"></span><b dir="auto">'+esc(tag)+'</b>'+
    (badges.length?'<span class="w-sm-badges">'+badges.map(b=>'<em>'+b+'</em>').join('')+'</span>':'')+'</span>'+
    (live?'<small class="w-sm-latency">'+esc(info.join(' · '))+'</small><span class="w-sm-metrics">'+stats.map(s=>'<small>'+esc(s)+'</small>').join('')+'</span>':'')+
    (reading?'<span class="w-sm-measured">'+reading.html+(rate?'<small>手测下载 '+esc(rate)+'</small>':'')+'</span>':
     manual?'<small class="w-sm-measured">'+esc(manual)+'</small>':'')+'</button>'
 }).join('')
 const prefix='smart-page:'+key+':'
 const arrow=(op,label,disabled)=>'<button type="button" data-act="'+prefix+op+'" '+(disabled?'disabled':'')+'>'+label+'</button>'
 const filter=state.query?'<button type="button" class="w-sm-clear" data-act="'+prefix+'clear" title="清除筛选">'+esc(state.query)+' · '+count+' 个 ×</button>':''
 const paging=pages>1?'<span class="w-sm-pager">'+arrow('prev','上一页',!state.page)+'<span>'+(state.page+1)+' / '+pages+'</span>'+arrow('next','下一页',state.page===pages-1)+'</span>':''
 const controls=(all.length>smartPageSize||term?'<button type="button" data-act="'+prefix+'find">筛选节点</button>'+filter:'')+
  (live&&all.length?'<button type="button" data-act="smart-fold:'+key+':metrics" aria-pressed="'+state.metrics+'">'+(state.metrics?'精简显示':'详细数据')+'</button>':'')+paging
 return '<div class="w-sm-grid'+(state.metrics?' detailed':'')+'">'+cards+'</div>'+
  (!cards&&term?note('没有匹配的节点。'):'')+(controls?'<div class="w-sm-controls">'+controls+'</div>':'')
}
function smartCard(entry,position,view){
 const {group:g,j,live,configured,changed}=entry
 const size=live?g.members.length:g.outbounds.length
 const tag=encodeURIComponent(g.tag),key=(live||!changed?'g':'p')+tag
 if(!view.groups.has(key))view.groups.set(key,{folded:position>=2,metrics:false,query:'',page:0})
 const state=view.groups.get(key),avoided=new Set(g.avoided||[])
 const pin=live&&g.pinned,reset=pin||avoided.size
 const period=g.recentSeconds>0?(g.recentSeconds%60?'近 '+g.recentSeconds+' 秒':'近 '+g.recentSeconds/60+' 分钟'):'近期'
 const mark=strategyUnavailable()?'实况暂不可用':live?changed?'当前运行':'运行中':g.invalid?'需检查':stat.running?'待应用':'未启动'
 const active=model&&model.dynamic===''&&!model.auto&&model.picked===g.tag
 const use=readIssues.status||g.tag==='PROXY'?'':active?'<span class="w-sm-used">PROXY 已选</span>':configured&&!g.invalid?mini('smart-use:'+tag,'设为默认'):''
 const canTest=!strategyUnavailable()&&configured&&!g.invalid&&size&&!changed&&(!stat.running||live&&!dirty)
 const test=canTest?mini('smart-test:'+tag,'测本组延迟')+mini('smart-more:'+tag,'更多测速'):''
 const tools=use+test+(live?mini('smart-log:'+j,'选路记录')+mini('smart-explain:'+j,'选路推演'):'')
 const header='<div class="w-sm-head"><button type="button" class="w-sm-fold" data-act="smart-fold:'+key+'" aria-expanded="'+!state.folded+'">'+
  '<b dir="auto">'+esc(g.tag)+'</b><small>Smart · '+size+' 个节点</small></button>'+
  '<span class="w-sm-state">'+mark+'</span><div class="w-actions">'+tools+'</div></div>'
 const auto='<button type="button" class="w-sm-auto" '+(live?'data-act="'+(reset?'smart-reset:':'smart-auto:')+j+'" aria-pressed="'+!pin+'"':'disabled')+
  ' title="'+(live?reset?'恢复自动并取消本组的全部固定和避开':'按站点和协议自动选路':'启动并应用此组后可调整')+'"><span class="w-sm-dot"></span>Smart 自动</button>'
 const fact=(key,value)=>'<span class="w-sm-fact"><small>'+esc(key)+'</small><b title="'+esc(value)+'" dir="auto">'+esc(value)+'</b></span>'
 let info
 if(live){
  const current=pin?fact('手动固定',pin):fact('当前模式','按站点自动选路')
  const count=g.recent&&g.members.find(n=>n.name===g.recent)?.recentCount
  const frequent=g.recent?g.recent+(count>0?' · '+count+' 次':''):'暂无样本'
  info=current+fact(period+'最常用',frequent)+fact('最近成功',g.last||'暂无记录')
 }else{
  const hint=strategyUnavailable()?'等待实况恢复，配置仍保留。':g.invalid?'请先检查成员和筛选条件。':!size?'请先启用代理节点。':
   !hosted?'请在本机控制台启动 Smart，再调整节点或使用选路推演。':
   (stat.running?'应用配置后可调整本组。':'可独立测延迟。启动内核后可固定、避开节点或推演选路。')
  info='<small class="w-sm-idle">'+hint+'</small>'
 }
 const overview='<div class="w-sm-now">'+auto+info+'</div>'
 const summary=[]
 if(live){
  if(pin)summary.push('已固定到 '+pin+' · '+(g.pinnedUntil?'至 '+when(g.pinnedUntil):'至重启'))
  if(avoided.size)summary.push('已避开 '+avoided.size+' 个节点')
  if(reset)summary.push('点「Smart 自动」恢复自动并清除本组固定和避开')
  else summary.push('点节点可临时固定或避开，仅影响新连接')
  const first=({waiting:'首轮测速待触发',checking:'首轮测速中',ready:'首轮测速通过',retry:'首轮测速未通过，新连接时重试'})[g.initialCheck]
  if(first)summary.push(first)
  if(g.sites>0)summary.push('已记住 '+g.sites+' 个站点与协议组合')
  if(g.probeCount>0)summary.push('上轮探测 '+g.probeCount+' / '+size)
  if(g.slowSites>0)summary.push(g.slowSites+' 个站点尝试换线')
  if(g.siteLimited>0)summary.push(g.siteLimited+' 个站点多线均慢')
 }else if(g.priority)summary.push('权重规则 '+g.priority)
 const body=state.folded?'':(summary.length?note(summary.join(' · ')):'')+smartMembers(g,j,live,key,state,avoided,period)
 const progress=activeProbe?.group===g.tag?probeStatus():''
 return '<section data-policy="'+esc(g.tag)+'" class="w-sm-card'+(live?' w-sm-live':'')+'">'+header+overview+progress+body+'</section>'
}
function statusPanel(){
 shownStats=stat.running&&!strategyUnavailable()?strategyStats:[]
 const view=smartView(),plans=configuredSmart(view)
 const running=new Map(),others=[]
 shownStats.forEach((g,j)=>{
  if(g.type==='smart')running.set(g.tag,{group:g,j,live:true})
  else others.push(g)
 })
 const entries=[]
 for(const plan of plans){
  const current=running.get(plan.tag)
  const changed=!!current&&(current.group.members.length!==plan.outbounds.length||
   current.group.members.some((n,k)=>n.name!==plan.outbounds[k]))
  if(current)entries.push({...current,configured:true,changed})
  if(!current||changed)entries.push({group:plan,live:false,configured:true,changed})
  running.delete(plan.tag)
 }
 entries.push(...running.values())
 const html=(typeof subnetCards==='function'?subnetCards():'')+entries.map((entry,pos)=>smartCard(entry,pos,view)).join('')
 const other=others.map(g=>{
  const j=shownStats.indexOf(g)
  const mode=g.type==='load-balance'?({random:'随机分配',persistent:'同一主机固定出口'})[g.strategy]||'顺序轮询':g.type==='urltest'?'URLTest 自动优选':'按序故障转移'
  const summary=[g.pinned?'已固定到 '+g.pinned:g.selected?'最近选中 '+g.selected:'等待新连接',g.checking?'测速中':g.testedAt?'上次检测 '+when(g.testedAt):'']
  if(g.probeCount>0)summary.push('上轮探测 '+g.probeCount+' / '+g.members.length)
  const last=g.changes?.at(-1)
  if(last)summary.push(when(last.at)+' 从 '+last.from+' 切换到 '+last.to)
  const rows=g.members.map((n,k)=>{
   const info=[n.testedAt?(n.available?'可用':'未通过')+(n.testMs?' · '+n.testMs+' ms':''):'未测试',g.pinned===n.name?'已固定':'',g.avoided?.includes(n.name)?'已避开':'',g.selected===n.name?'最近选中':''].filter(Boolean).join(' · ')
   return '<div class="w-split"><div class="w-grow"><b>'+esc(n.name)+'</b><small>'+esc(info)+'</small><small>TCP　'+esc(smartStat(n.tcp))+'</small><small>UDP　'+esc(smartStat(n.udp))+'</small></div>'+mini('smart-control:'+j+':'+k,'临时调整')+'</div>'
  }).join('')
  const tools=mini('smart-test:'+encodeURIComponent(g.tag),'测本组延迟')+mini('smart-more:'+encodeURIComponent(g.tag),'更多测速')+((g.pinned||g.avoided?.length)?mini('smart-reset:'+j,'恢复自动'):'')
  return '<section data-policy="'+esc(g.tag)+'" class="w-monitor"><div class="w-title"><b>'+esc(g.tag)+' · '+esc(mode)+'</b><div class="w-actions">'+tools+'</div></div>'+note(summary.filter(Boolean).join(' · '))+(activeProbe?.group===g.tag?probeStatus():'')+rows+'</section>'
 }).join('')
 if(strategyUnavailable())return note(readIssues.status?'暂时无法确认内核状态，将自动重试。':'主代理仍在运行，策略实况暂时无法读取，将自动重试。')+html
 if(!html&&!other&&!stat.running&&strategyStats.some(g=>g.type==='smart'))return note('启动并应用 Smart 后可使用选路推演。')
 return html+other
}
// A history snapshot is disclosed only inside the dialog and is not exported.
function showDecisions(group,filter='',scroll=0){
 const rows=group?.decisions||[]
 const form=openDialog('选路记录',note(group.tag+' · 最近 '+rows.length+' 条。仅保存在内存，含访问站点，请勿公开截图。')+
  (rows.length?input('search','筛选记录',filter,'type="search" placeholder="站点、节点、原因或协议" autocomplete="off"')+'<div class="w-decisions"></div>':note('出现新连接后，可在这里查看选路及换线原因。')))
 const dialog=form.closest('dialog'),pid=stat.pid
 dialog.dataset.smartPid=pid
 if(!rows.length)return
 const search=form.elements.search,box=form.querySelector('.w-decisions')
 const draw=()=>{
  const q=search.value.trim().toLowerCase()
  const matches=rows.filter(x=>[x.site,x.network,x.from,x.to,x.reason].join(' ').toLowerCase().includes(q))
  box.innerHTML=matches.map((x,j)=>{
   const member=x.from&&x.from!==x.to?x.from+' → '+x.to:x.to
   const preview=decisionHost(x.site)?'<button type="button" class="work-btn" data-preview="'+j+'">推演此站点</button>':''
   return '<div class="w-decision" tabindex="0"><div class="w-decision-head"><span class="w-grow"><b>'+esc(x.site)+'</b> · '+esc(String(x.network).toUpperCase())+'</span>'+preview+'</div>'+
    '<small>'+esc(when(x.at))+(x.ms>0?' · '+esc(Math.round(x.ms))+' ms':'')+'</small><div>'+esc(member)+'</div><small>'+esc(x.reason)+'</small></div>'
  }).join('')||note('没有匹配的记录。')
  box.onclick=e=>{
   const button=e.target.closest('[data-preview]')
   if(!button||!dialog.open||!stat.running||stat.pid!==pid)return
   const site=matches[button.dataset.preview].site
   const back={filter:search.value,scroll:dialog.scrollTop}
   dialog.close()
   showSmartExplain(group,site,back)
  }
 }
 search.oninput=draw
 search.onkeydown=e=>{if(e.key==='Enter')e.preventDefault()}
 draw()
 dialog.scrollTop=scroll
}
// Parse a single host locally. Never treat pasted links or credentials as a
// destination, or let URL's legacy IPv4 shorthand silently change an address.
function explainHost(value){
 const name=String(value??'').trim().toLowerCase()
 if(!name||name.length>1024)return ''
 try{
  if(name.includes(':')){
   if(!/^[a-f0-9:.]+$/.test(name))return ''
   return new URL('http://['+name+']/').hostname.slice(1,-1)
  }
  if(!/^[\p{L}\p{N}\p{M}.-]+$/u.test(name))return ''
  const host=new URL('http://'+name+'/').hostname.replace(/\.$/,'')
  if(/^[0-9.]+$/.test(host))return host===name?host:''
  if(host.length>253||host.split('.').some(s=>!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(s)))return ''
  return host
 }catch{return ''}
}
function decisionHost(site){
 // The log retains only the shared service key, never the original subdomain.
 const shared={'@google':'google.com','@ms':'microsoft.com','@openai':'openai.com'}
 return Object.hasOwn(shared,site)?shared[site]:explainHost(site)
}
function explainRescue({rescue,chosen,network}){
 // The server owns timing and eligibility. A row at rank 2 alone does not
 // imply that a second attempt is allowed, or that it could run in parallel.
 const {mode,next,delayMs,alternatives}=rescue||{}
 if(mode==='pinned')return '仅用固定节点，连接失败也不会换线。'
 if(mode==='single')return '组内只有一个节点，没有备用线路。'
 if(mode==='explore'&&Number.isInteger(alternatives)&&alternatives>0){
  return '将从 '+alternatives+' 条评分接近的备选线路中尝试一条，接替顺序未定。'
 }
 if(!next||typeof next!=='string')return ''
 if(network==='udp'&&mode==='udp')return '建流失败才尝试「'+next+'」，已发报文不重放。'
 if(network==='tcp'&&mode==='serial')return '「'+chosen+'」连接失败后，才尝试「'+next+'」。'
 if(network==='tcp'&&mode==='parallel'&&Number.isFinite(delayMs)&&delayMs>0){
  return '若「'+chosen+'」约 '+Math.round(delayMs)+' ms 仍未连上，同时尝试「'+next+'」。'
 }
 return ''
}
function explainResult(r,request){
 if(!r||r.ok!==true||r.pid!==request.pid||r.group!==request.group||r.network!==request.network||
    !r.site||!r.chosen||!Array.isArray(r.candidates)||r.candidates[0]?.name!==r.chosen||
    !Number.isInteger(r.total)||r.total<r.candidates.length)issue('推演结果与当前请求不符，请重新打开选路推演。')
 const rows=r.candidates.slice(0,64)
 const count=rows.length<r.total?'前 '+rows.length+' / '+r.total+' 个节点':'共 '+r.total+' 个节点'
 const fmt=n=>Number(n.toFixed(1)).toString()
 const udp=r.network==='udp'
 // For ranking, "known" can include a previous TCP success. Only tcpHint
 // tells us that this particular UDP score actually borrowed its delay.
 const sample=n=>{
  if(udp&&n.tcpHint===true)return '暂无 UDP 成功样本，暂参考 TCP 延迟'
  if((n.protocolKnown??n.known)===false)return udp?'暂无 UDP 成功样本':'暂无成功样本'
  return ''
 }
 const row=n=>{
  const facts=[],source=sample(n)
  if(n.eligible===false)facts.push('已固定其他节点，本次不选')
  else if(n.level===3)facts.push('临时避开，仅作兜底')
  else if(n.reason)facts.push(n.reason)
  if(source)facts.push(source)
  if(n.siteMs>0&&!(udp&&source))facts.push('站点延迟 '+fmt(n.siteMs)+' ms')
  if(n.lossMs>0)facts.push('重传惩罚 +'+fmt(n.lossMs)+' ms')
  if(n.quicMs>0)facts.push('QUIC 判丢 +'+fmt(n.quicMs)+' ms')
  if(n.priority>0&&n.priority!==1)facts.push('权重 ×'+n.priority)
  return '<li><div class="w-rank"><span class="w-grow">'+esc(n.name)+'</span><span>评分 '+esc(fmt(n.score))+'</span></div>'+
   (facts.length?'<small>'+esc(facts.join(' · '))+'</small>':'')+'</li>'
 }
 const warnings=[]
 const rescue=explainRescue(r),uncertain=r.uncertain||r.rescue?.mode==='explore'
 const source=udp&&sample(rows[0])
 if(source)warnings.push(source+'。')
 if(r.evaluateBeforeUse&&r.initialCheck!=='ready')warnings.push('首轮测速尚未通过，实连时可能重新排序。')
 if(r.limited)warnings.push('多条线路均慢，已暂停为此站点换线。')
 const more=rows.length>3?'<details><summary>再看 '+(rows.length-3)+' 个节点</summary><ol start="4">'+rows.slice(3).map(row).join('')+'</ol></details>':''
 return '<div class="w-choice"><small>'+esc(r.site)+' · '+(uncertain?'排序基准':'预计首选')+'</small><b>'+esc(r.chosen)+'</b>'+
  '<div>'+esc(r.reason)+(uncertain&&!rescue?'，实际首选可能不同。':'')+'</div>'+
  (rescue?'<small class="w-rescue">'+esc(rescue)+'</small>':'')+
  warnings.map(s=>'<small>'+esc(s)+'</small>').join('')+'</div><small>候选顺序 · '+count+'</small>'+
  '<ol>'+rows.slice(0,3).map(row).join('')+'</ol>'+more
}
function showSmartExplain(group,site='',back=null){
 const pid=stat.pid,host=decisionHost(site)
 const form=openDialog('选路推演',
  (back?'<button class="link" type="button" data-back>返回选路记录</button>':'')+
  '<div class="w-explain-query">'+input('host',group.tag+' · 主机名或 IP',host,'placeholder="例如 www.example.com" autocomplete="off" autocapitalize="none" spellcheck="false"')+
  '<button type="submit" class="work-btn primary">开始推演</button></div>'+
  (site.startsWith('@')?'<small class="w-shared">记录只保留了共享站点 '+esc(site)+'，已填入该组代表域名。</small>':'')+
  note('假设新连接已进入这个 Smart 组。仅用当前运行数据推演，不访问目标、不测速、不写入选路记录。')+
  '<div class="w-explain-output" aria-live="polite"></div>')
 const dialog=form.closest('dialog'),field=form.elements.host,output=form.querySelector('.w-explain-output')
 dialog.classList.add('w-explain')
 dialog.dataset.smartPid=pid
 // Read-only lookups must remain dismissible and allow editing while pending.
 form.querySelector('footer').remove()
 const button=form.querySelector('[type=submit]')
 let version=0
 const clear=()=>{
  version++
  output.replaceChildren()
  field.removeAttribute('aria-invalid')
  button.disabled=false
  button.textContent='开始推演'
 }
 const run=async()=>{
  if(button.disabled||!dialog.open)return
  clear()
  const id=version,host=explainHost(field.value)
  if(!stat.running||pid!==stat.pid||!Number.isSafeInteger(pid)||pid<=0){
   output.textContent='内核状态已变化，请重新打开选路推演。'
   return
  }
  if(!host){
   field.setAttribute('aria-invalid','true')
   output.innerHTML='<p class="w-error">请输入主机名或 IP，不含协议、端口、路径或方括号。</p>'
   field.focus()
   return
  }
  const current=()=>dialog.open&&version===id&&stat.running&&stat.pid===pid
  const networks=['tcp','udp']
  button.disabled=true
  button.textContent='推演中…'
  output.innerHTML='<div class="w-explain-pair">'+networks.map(n=>'<section><h3>'+n.toUpperCase()+'</h3><div class="w-'+n+'">推演中…</div></section>').join('')+'</div>'+
   note(new Date().toLocaleTimeString('zh-CN',{hour12:false})+' · 同等条件下评分越低越好。实连时，测速结果、临时设置或连接失败都可能改变选择。')
  await Promise.all(networks.map(async network=>{
   const request={pid,group:group.tag,host,network}
   const pane=output.querySelector('.w-'+network)
   try{
    const r=await api('smart/explain',request)
    if(current())pane.innerHTML=explainResult(r,request)
   }catch(e){
    if(current())pane.innerHTML='<p class="w-error">'+esc(problem(e))+'</p>'
   }
  }))
  if(current()){button.disabled=false;button.textContent='重新推演'}
 }
 field.oninput=()=>{clear();form.querySelector('.w-shared')?.remove()}
 form.onsubmit=e=>{e.preventDefault();run()}
 if(back)form.querySelector('[data-back]').onclick=()=>{
  dialog.close()
  if(stat.running&&pid===stat.pid)showDecisions(group,back.filter,back.scroll)
 }
 if(host)run()
 else field.focus()
}
function checkSmartDialog(){
 const dialog=$('dialog[open][data-smart-pid]')
 if(dialog&&(strategyUnavailable()||!stat.running||Number(dialog.dataset.smartPid)!==stat.pid)){
  dialog.close()
  say(strategyUnavailable()?'策略实况暂时无法读取，请恢复后重试。':'内核已停止或重启，请重新查看动态策略实况。')
 }
}
async function smartCommand(pid,group,action,node='',seconds=0){
 if(strategyUnavailable())issue('请等待策略实况恢复后再调整。')
 if(!['pin','avoid','unavoid','reset'].includes(action)||!Number.isInteger(seconds)||seconds<0||seconds>86400||
    (action==='reset'?node!==''||seconds!==0:!node))issue('请检查 Smart 操作、节点及有效期。')
 if(!stat.running||pid!==stat.pid)issue('内核状态已变化，请刷新后重试。')
 await api('smart',{group,action,node,seconds})
 const rev=++smartRevision
 say(({pin:'已临时固定',avoid:'已暂时避开',unavoid:'已取消避开',reset:'已恢复自动选路'})[action])
 try{
  const {groups}=await api('strategies')
  if(rev===smartRevision&&stat.pid===pid){
   strategyStats=groups||[];readIssues.strategies=false
   const stats=$('#w-stats')
   if(stats)stats.innerHTML=stats.rendered=statusPanel()
  }
 }catch{say('调整已提交，请稍后查看策略实况。')}
}
function resetSmart(group){
 const pid=stat.pid
 confirmAction('恢复自动选路','将取消「'+group.tag+'」的临时固定和全部避开标记，已有连接不受影响。',()=>smartCommand(pid,group.tag,'reset'),'恢复自动')
}
function smartControl(group,member,manual){
 const pid=stat.pid,node=member.name
 const avoided=group.avoided?.includes(node)
 const options=(avoided?'<option value="unavoid">取消避开</option>':'')+
  '<option value="pin">'+(group.pinned===node?'更新固定时长':'临时固定')+'</option><option value="avoid">'+(avoided?'更新避开时长':'暂时避开')+'</option>'
 const form=openDialog(group.type==='smart'?'调整 Smart 选路':'调整自动选路','<div class="w-smart-name">'+esc(group.tag)+' · '+esc(node)+'</div>'+
  '<label class="w-field"><span>操作</span><select name="action">'+options+(manual?'<option value="manual">退出 Smart，改为手动选择</option>':'')+'</select></label>'+
  '<label class="w-field"><span>有效期</span><select name="seconds"><option value="900">15 分钟</option><option value="3600">1 小时</option><option value="21600">6 小时</option><option value="86400">24 小时</option><option value="0">至内核重启</option></select></label>'+
  '<p class="w-note"></p>',async data=>{
   const action=data.get('action')
   if(action==='manual'&&manual){await manual();return}
   await smartCommand(pid,group.tag,action,node,action==='unavoid'?0:Number(data.get('seconds')))
  },'确认调整')
 const action=form.elements.action
 action.onchange=()=>{
  form.elements.seconds.parentElement.hidden=['manual','unavoid'].includes(action.value)
  form.querySelector('.w-note').textContent=({
   pin:'本组的新连接只用此节点，连接失败也不会自动换线。到期或重启后解除。',
   avoid:(group.pinned===node?'将取消当前固定。':'')+'本组优先尝试其他节点，全部失败时仍可能使用此节点。',
   unavoid:'允许本组再次正常选择此节点。',manual:'默认策略将保存为手动选择，需应用更改才能生效。'
  })[action.value]
 }
 action.onchange()
}
function probeSmartGroup(tag,options=false){
 if(strategyUnavailable())issue('策略实况暂时无法读取，请稍后重试。')
 const group=configuredSmart(smartView()).find(g=>g.tag===tag)||selectionPlan().find(g=>g.tag===tag)
 if(!group?.outbounds.length||group.invalid)issue('策略组成员已变化，请检查当前配置。')
 const rows=list(),available=new Map(rows.map(r=>[r.tag,r]))
 if(group.outbounds.some(name=>!available.has(name))){
  const derived=InfinGroups.build(model.groups,[...available.keys()],rows.map(r=>r.node))
  for(const node of derived)if(node.detour)available.set(node.tag,{tag:node.tag,node})
 }
 const items=group.outbounds.map(name=>available.get(name))
 if(items.some(r=>!r))issue('有节点已失效，请检查组成员。')
 if(options)return transferMenu(null,items,tag)
 return requestProbe('delay',items,true,tag)
}
const uploads=new Map(),udpChecks=new Map(),measured=new Map()
const probeNames={delay:'延迟',bandwidth:'下载',upload:'上传',udp:'UDP 应答'}
const delayTTL=5*60*1000,delayRetention=7*86400000,delayLimit=8192
const expiredDelays=new Set(),delayRetries=new Map()
const delayFailures={timeout:'超时',connect:'连接未建立',tls:'TLS 握手未通过',closed:'握手时连接被关闭',certificate:'测速站证书验证失败',response:'未取得有效响应',status:'目标站未返回 204',failed:'检测未通过'}
const delayExpired=tag=>expiredDelays.has(tag)
function removeDelay(tag){
 delays.delete(tag);warmDelays.delete(tag);expiredDelays.delete(tag);pendingReuse.delete(tag)
 const rec=measured.get(tag)
 if(rec){delete rec.delay;if(!Object.keys(rec).length)measured.delete(tag)}
}
function expireDelays(now=Date.now()){
 let changed=false
 for(const [tag,rec] of measured)if(rec.delay&&now-rec.delay.measuredAt>=delayTTL){
  removeDelay(tag);expiredDelays.add(tag);changed=true
 }
 return changed
}
function delayOptions(state=model){
 const o=state.delayOptions||{}
 const num=(v,min,max,def)=>Number.isInteger(v)&&v>=min&&v<=max?v:def
 return {url:smartProbeURLs.includes(o.url)?o.url:smartProbeURLs[0],timeoutMS:num(o.timeoutMS,100,10000,6000),
  count:num(o.count,1,5,1),parallel:num(o.parallel,1,4,4),interval:num(o.interval,15,300,0)}
}
function delayTarget(item,group='',options=delayOptions(),smart){
 if(stat.network===undefined||item?.chainSelector||item?.tag==='DIRECT')return {url:smartProbeURLs[0],timeoutMS:6000}
 if(smart===undefined&&group&&stat.running&&model.smartProbe)smart=selectionPlan().find(p=>p.tag===group)?.smartProbe
 if(!smart)return {url:options.url,timeoutMS:options.timeoutMS}
 const override=smart.nodes?.[item.tag]
 return {url:override?.url||smart.url||smartProbeURLs[0],timeoutMS:override?.timeoutMS||smart.timeoutMS||6000}
}
// Only the opaque key, short network ID, time, approved target index, timeout
// and result are saved. Never serialize a node, feed address or transport error.
// Give even identical copies of a subscription their own workspace-local ID.
async function delayKey(item,create=false,cache=new Map()){
 if(!globalThis.crypto?.subtle||!item?.node)return ''
 let source=item
 if(item.j===undefined||item.node.detour){
  if(!cache.has('graph')){
   const rows=list(),tags=rows.map(r=>r.tag),nodes=new Map(rows.map(r=>[r.tag,r]))
   const origins=InfinGroups.originTags(model.groups,tags)
   for(const node of InfinGroups.build(model.groups,tags,rows.map(r=>r.node))){
    nodes.set(node.tag,{...nodes.get(origins.get(node.tag)),node,tag:node.tag})
   }
   cache.set('graph',nodes)
  }
  source=cache.get('graph').get(item.tag)||item
 }
 const profile=model.profiles[source.j]
 if(!profile)return ''
 if(!profile.delayID){
  if(!create)return ''
  profile.delayID=crypto.randomUUID()
 }
 const path=node=>JSON.stringify(InfinCodec.canonical({...node,tag:undefined}))
 if(!cache.has(profile)){
  const counts=new Map()
  cache.set(profile,profile.nodes.map(n=>{
   const value=path(n),rank=counts.get(value)||0
   counts.set(value,rank+1)
   return rank
  }))
 }
 const parts=[profile.delayID,profile.url||'',cache.get(profile)[source.k],path(item.node)]
 const seen=new Set()
 let hop=item.node.detour
 while(hop&&!seen.has(hop)){
  seen.add(hop)
  const node=cache.get('graph')?.get(hop)?.node
  if(!node)break
  parts.push(path(node));hop=node.detour
 }
 const data=encoder.encode(JSON.stringify(parts))
 const hash=await crypto.subtle.digest('SHA-256',data)
 return Array.from(new Uint8Array(hash,0,16),n=>n.toString(16).padStart(2,'0')).join('')
}
function pruneDelays(state,restore=false){
 const log=state.delayLog
 if(!Array.isArray(log)){delete state.delayLog;return}
 const now=Date.now(),ms=n=>Number.isSafeInteger(n)&&n>=0&&n<=60000
 state.delayLog=log.slice(-delayLimit).filter(row=>{
  if(!Array.isArray(row)||!Number.isSafeInteger(row[1])||row[1]<now-delayRetention||row[1]>now+60000)return false
  if(!restore)return true
  const [key,,network,index,timeout,value,warm]=row
  return typeof key==='string'&&/^[0-9a-f]{32}$/.test(key)&&typeof network==='string'&&/^[\w-]{0,32}$/.test(network)&&
   Number.isInteger(index)&&!!smartProbeURLs[index]&&Number.isInteger(timeout)&&timeout>=100&&timeout<=10000&&
   (row.length===6&&(ms(value)||typeof value==='string'&&Object.hasOwn(delayFailures,value))||row.length===7&&ms(value)&&ms(warm))
 })
}
async function delayHistory(item){
 const owner=model,key=await delayKey(item)
 if(!key||owner!==model)return []
 const rows=[]
 for(const [id,at,network,index,timeoutMS,result,warmMS] of model.delayLog||[]){
  if(key!==id||at<Date.now()-delayRetention)continue
  rows.push({at,network,url:smartProbeURLs[index],kind:'delay',timeoutMS,
   ...(typeof result==='number'?{ms:result,...(warmMS!==undefined?{warmMS}:{})}:{error:result})})
 }
 return rows
}
async function clearDelayHistory(item){
 const owner=model,version=probeRevision,key=item?await delayKey(item):''
 if(owner!==model||version!==probeRevision||activeProbe)issue('正在测速或工作区已变化，请稍后重试。')
 if(item){
  model.delayLog=(model.delayLog||[]).filter(row=>row[0]!==key)
  removeDelay(item.tag);delayRetries.delete(item.tag)
 }else{
  delete model.delayLog
  for(const tag of delays.keys())removeDelay(tag)
  expiredDelays.clear();delayRetries.clear()
 }
 if(await save()===false)issue('已清空当前会话的历史，本机保存失败。')
 return true
}
// Retry only a failed user-initiated node check, on the same applied path.
// A poll drives one bounded batch. Nothing in the saved history starts traffic.
function retryDelays(now=Date.now()){
 if(!delayRetries.size||busy||activeProbe||readIssues.status||!token||document.querySelector('dialog[open]'))return
 let first
 const items=[]
 for(const [tag,row] of delayRetries){
  const job=row.job
  if(job.owner!==model||job.version!==probeRevision||job.network!==stat.network||job.running!==stat.running||job.running&&(dirty||job.pid!==stat.pid)){
   delayRetries.delete(tag);continue
  }
  if(now<row.at)continue
  first??=row
  if(job!==first.job)continue
  delayRetries.delete(tag);items.push(row.item)
  if(items.length>=job.delay.parallel)break
 }
 if(first){
  const job={...first.job,items,done:0,aborted:false,cancelled:false,id:'',retry:first.job.retry+1}
  return runProbe(job).catch(e=>say(problem(e)))
 }
}
function clearMeasurements(){
 if(typeof studioClearTrends==='function')studioClearTrends()
 probeRevision++
 for(const map of [rates,warmDelays,delays,uploads,udpChecks,measured,expiredDelays,delayRetries,pendingReuse])map.clear()
 if(activeProbe)abortProbe()
}
function transferOptions(){
 const o=model.probeOptions||{}
 const num=(v,min,max,def)=>Number.isInteger(v)&&v>=min&&v<=max?v:def
 return {down:num(o.down,1,64,4),up:num(o.up,1,64,4),streams:num(o.streams,1,8,1),budget:num(o.budget,1,4096,64),seconds:num(o.seconds,1,23,20)}
}
function setupProbes(){
 const options=transferOptions()
 const field=(key,label,max)=>input(key,label,options[key],'type="number" min="1" max="'+max+'" required')
 openDialog('传输设置','<div class="probe-grid">'+field('down','每个节点下载量（MiB）',64)+field('up','每个节点上传量（MiB）',64)+
  field('streams','并发连接数（1–8）',8)+field('seconds','每项时限（秒）',23)+'</div>'+field('budget','单次批量总预算（MiB）',4096)+
  note('并发连接共享传输量。预算按有效数据计算，套餐另计协议开销。上传只发送临时生成的随机数据。直连对照会单独确认。'),data=>{
    if(activeProbe)issue('请等当前测试结束。')
    model.probeOptions=Object.fromEntries(Object.keys(options).map(k=>[k,Number(data.get(k))]))
    save()
    refreshNodes();say('测速设置已更新。')
  })
}
function probeSummary(tag){
 const records=measured.get(tag)
 if(!records)return ''
 return Object.entries(records).map(([kind,row])=>{
   const label=probeNames[kind],st=row.stages
   const tm=when(row.measuredAt)+' · '+(row.network?'网络 '+row.network.slice(0,6):'网络未识别')
   let lines=[]
   if(kind==='delay'&&row.url)lines.push(row.url+' · 超时 '+row.timeoutMS+' ms')
   if(row.error)lines.push(kind==='delay'?delayFailures[row.failure]||delayFailures.failed:row.error)
   else if(kind==='udp')lines.push(udpLabel(row)+'。只验证经此出口向 1.1.1.1 发送 UDP 查询并收到匹配应答的能力。')
   else if(kind==='delay'){
    lines.push(delayLabel(tag))
    if(st){
      const ms=n=>Number.isFinite(n)?n+' ms':'不可见'
      lines.push('DNS '+(st.direct?ms(st.dnsMs):'由代理侧处理，不能单独计时')+' · '+(st.direct?'TCP 建连 ':'代理通道 ')+ms(st.connectMs)+' · TLS 握手 '+ms(st.tlsMs)+' · 请求发出到首字节 '+ms(st.waitMs))
      lines.push(({closed:'服务端关闭了连接',lost:'原连接未能复用',timeout:'复用请求超时',status:'复用请求未返回 204',ok:'使用同一条 TLS 连接，第二次 HEAD 成功'})[st.reuse]||'没有复用信息')
    }
   }else lines.push((row.bps/1048576).toFixed(2)+' MiB/s · '+(row.bytes/1048576).toFixed(2)+' MiB · '+row.streams+' 路 · '+row.ms+' ms')
   return '<div class="probe-entry"><b>'+esc(label)+'</b><small>'+esc(tm)+'</small>'+lines.map(note).join('')+'</div>'
 }).join('')
}
function udpLabel(row){
 return ({unsupported:'不支持 UDP',timeout:'UDP 无回包',setup:'UDP 建连失败',ok:'UDP '+row.udpMs+' ms'})[row.udp]||'UDP 未通过'
}
function probeDetails(item){
 const main=probeSummary(item.tag)
 openDialog(item.tag,main+note('测速反映到测试站的当前表现。UDP 无回包也可能是解析器不可达或限制了 53 端口。'))
}
function transferMenu(item,items=null,group=''){
 const scope=items||(item?[item]:visibleNodes())
 if(!scope.length)issue('当前列表没有节点。')
 const title=item?item.tag:(group||'筛选结果')+' · '+scope.length+' 个节点'
 const choose=(kind,label)=>'<button type="button" class="work-btn" data-kind="'+kind+'">'+esc(label)+'</button>'
 const target=delayTarget(scope[0],group)
 const form=openDialog(title,'<div class="w-actions">'+choose('delay','测延迟')+choose('udp','测 UDP')+choose('bandwidth','下载测速')+choose('upload','上传测速')+
  (item?choose('history','延迟历史'):'')+'</div>'+note('延迟目标 · '+target.url+' · 超时 '+target.timeoutMS+' ms')+
  note('下载和上传会先显示预计流量。UDP 测试只查询 example.com。')+(item?probeSummary(item.tag):''))
 for(const button of form.querySelectorAll('[data-kind]'))button.onclick=()=>{
    form.closest('dialog').close()
    if(button.dataset.kind==='history')return sgHistory(item)
    try{Promise.resolve(requestProbe(button.dataset.kind,scope,!item,group)).catch(e=>say(problem(e)))}catch(e){say(problem(e))}
 }
}
function directMenu(){
 const form=openDialog('直连对照',note('直连延迟固定使用 www.gstatic.com，超时 6 秒。只测试本机直接发往测速站的路径，不使用 infin 所选节点。操作系统的 VPN 和 TUN 仍可能接管流量。测速站可看到该出口地址。')+
 '<div class="w-actions">'+['delay','bandwidth','upload'].map(k=>'<button type="button" data-direct="'+k+'" class="work-btn">'+probeNames[k]+'</button>').join('')+'</div>'+probeSummary('DIRECT'))
 for(const b of form.querySelectorAll('[data-direct]'))b.onclick=()=>{
    form.closest('dialog').close()
    try{requestProbe(b.dataset.direct,[{tag:'DIRECT'}],false,'',true)}catch(e){say(problem(e))}
 }
}
function requestProbe(kind,items,batch=false,group='',direct=false){
 if(!token)return showHelp()
 if(readIssues.status)issue('暂时无法确认运行状态，请稍后重试。')
 if(!items.length||!items[0])issue('当前列表没有可测节点。')
 const point=kind==='delay'&&!batch&&!direct&&!group&&items.length===1&&!items[0].chainSelector
 if(activeProbe&&(!point||!activeProbe.points||activeProbe.batch||activeProbe.cancelled||!probeCurrent(activeProbe)))issue('正在测试节点，请稍后重试。')
 if(!stat.running&&items.some(r=>r.node?.detour))issue('包含前置代理的节点需要在内核运行时测速。请先启动并应用配置。')
 if(!direct&&stat.running&&dirty)issue('已启用的节点与当前运行配置可能不同，请先应用更改。')
 const transfer=kind==='bandwidth'||kind==='upload',options=transferOptions()
 const size=kind==='upload'?options.up:options.down
 if(transfer&&size*items.length>options.budget)issue('需要 '+(size*items.length)+' MiB，超出总预算 '+options.budget+' MiB。请缩小范围或修改测速设置。')
 const job={kind,items,group,direct,transfer,options,size,owner:model,version:probeRevision,running:stat.running,pid:stat.pid,network:stat.network,done:0,cancelled:false}
 if(kind==='delay'&&group&&!direct&&stat.running&&job.network!==undefined&&model.smartProbe)
  job.smartProbe=selectionPlan().find(p=>p.tag===group)?.smartProbe
 if(kind==='delay'){
  job.delay=delayOptions()
  job.retry=0
  if(direct||job.network===undefined||items.some(r=>r.chainSelector))Object.assign(job.delay,{url:smartProbeURLs[0],timeoutMS:6000,count:1,interval:0})
 }
 if(point)return runPointProbe(job)
 if(!batch&&!transfer&&!direct&&kind!=='udp')return runProbe(job)
 const title=transfer?'测试'+probeNames[kind]+'速度':batch?'批量测试'+probeNames[kind]:'测试'+probeNames[kind]
 const scope=direct?'直接使用系统网络访问测试站。':group?'将测试「'+group+'」内全部 '+items.length+' 个节点，不更改固定或避开设置。':'将测试当前列表中的 '+items.length+' 个节点。'
 const detail=transfer?(kind==='upload'?'向 speed.cloudflare.com 各上传 ':'依次从 speed.cloudflare.com 各下载 ')+size+' MiB，合计约 '+(items.length*size)+' MiB，'+options.streams+' 路并发共享传输量，另计协议开销。'+(kind==='upload'?'只上传随机测试数据。':''):
  kind==='udp'?'通过节点向 1.1.1.1:53 发送 example.com 查询，只认匹配的 UDP 应答。':
  (direct?'访问 www.gstatic.com，超时 6 秒。':'每个节点测 '+job.delay.count+' 次，最多同时测试 '+job.delay.parallel+' 个节点。'+
   (job.smartProbe?'\n'+smartProbeSummary(job.smartProbe)+'\n':'目标 '+job.delay.url+' · 超时 '+job.delay.timeoutMS+' ms。')+
   (job.delay.interval?'失败时最多复测两轮。':''))
 const mode=direct?'不会自动回退到节点。':job.running?(['delay','bandwidth'].includes(kind)?'有效样本会反馈给测速设置匹配的 Smart 组。':''):'独立测试不会启动主代理、更改系统网络设置或计入 Smart 评分。'
 confirmAction(title,scope+detail+mode,()=>{
   runProbe(job).catch(e=>say(problem(e)))
 },'开始测试')
}
function probeCurrent(job){
 return !readIssues.status&&job.owner===model&&job.version===probeRevision&&stat.running===job.running&&job.network===stat.network&&
  (!job.running||stat.pid===job.pid&&(job.direct||!dirty))
}
// Point clicks share progress and a bounded queue, but own separate requests.
// A queued row acquires its timer and request ID only when a slot opens.
async function runPointProbe(job){
 const tag=job.items[0].tag
 const pool=activeProbe??={kind:'delay',owner:job.owner,version:job.version,running:job.running,pid:job.pid,network:job.network,
  points:new Map(),waiting:[],start:Date.now(),parallel:job.delay.parallel,total:0,done:0}
 if(pool.points.has(tag))return
 const queued=pool.points.size>=pool.parallel
 pool.points.set(tag,job)
 pool.total+=job.delay.count
 delayRetries.delete(tag)
 try{
  if(queued){
   removeDelay(tag);delays.set(tag,'排队中')
   const slot=new Promise(resolve=>pool.waiting.push(resolve))
   refreshNodes()
   await slot
  }
  if(pool.cancelled||!probeCurrent(job)){
   if(delays.get(tag)==='排队中')removeDelay(tag)
   return
  }
  await runProbe(job,pool)
 }finally{
  pool.points.delete(tag)
  if(!pool.points.size&&activeProbe===pool)activeProbe=null
  pool.waiting.shift()?.()
  refreshNodes()
 }
}
// Each worker owns a single host request. Reuse the slot after the checked
// final response, not an early HEAD preview. Repeats rejoin the queue at the
// tail so a slow node never blocks the next pass over other nodes.
async function runDelayBatch(job){
 const rounds=job.retry?1:job.delay.count
 const queue=job.items.map(item=>({item,left:rounds}))
 const pool={...job,batch:job,points:new Map(),identities:new Map(),parallel:job.delay.parallel,
  start:Date.now(),total:queue.length*rounds,done:0,passed:0,unsaved:false}
 pool.lastSave=pool.start
 activeProbe=pool
 let next=0,error
 async function worker(){
  while(!pool.cancelled&&probeCurrent(pool)&&next<queue.length){
   const task=queue[next++],item=task.item
   const child={...job,items:[item],delay:{...job.delay,count:1},lastAttempt:task.left===1}
   pool.points.set(item.tag,child)
   try{
    await runProbe(child,pool)
    if(--task.left>0)queue.push(task)
   }catch(e){
    if(!error){error=e;stopProbes(true)}
   }finally{
    pool.points.delete(item.tag)
   }
   if(next>=queue.length||pool.cancelled)refreshNodes()
  }
 }
 try{
  await Promise.all(Array.from({length:Math.min(pool.parallel,queue.length)},worker))
  if(error)throw error
  if(!probeCurrent(pool))say('节点或运行状态已变化，已停止测速。')
  else if(pool.aborted)say('已取消。保留 '+pool.done+' 条已完成结果。')
  else if(!job.retry||pool.passed)say((pool.cancelled?'已停止后续测试。':'')+(job.retry?'复测':'测试')+'通过 '+pool.passed+' / '+pool.done+(rounds>1?' 次。':' 个节点。'))
 }finally{
  activeProbe=null
  if(pool.unsaved&&model===pool.owner)save()
  refreshNodes()
 }
}
function stopProbes(immediate){
 const pool=activeProbe
 if(!pool)return
 pool.cancelled=true
 if(immediate)pool.aborted=true
 for(const job of pool.points?.values()||[pool]){
  job.cancelled=true
  if(!immediate)continue
  job.aborted=true
  for(const [tag,row] of delayRetries)if(row.job===(pool.batch||job))delayRetries.delete(tag)
  if(job.id)api('probe/cancel',{id:job.id}).catch(()=>{})
 }
 for(const resolve of pool.waiting?.splice(0)||[])resolve()
 refreshNodes()
}
function abortProbe(){stopProbes(true)}
async function probeChunk(job,chunk,progress){
 const modern=job.network!==undefined
 // A Smart chain exit is a live selector, not an isolated physical node.
 // Address the whole managed path through the controller's delay endpoint.
 if(job.running&&!job.direct&&(!modern&&['delay','bandwidth'].includes(job.kind)||job.kind==='delay'&&chunk.length===1&&chunk[0].chainSelector)){
  return Promise.all(chunk.map(r=>api(job.kind,{name:r.tag}).catch(()=>null)))
 }
 const names=chunk.map(r=>r.tag)
 const req={kind:job.kind,names}
 if(job.smartProbe)req.group=job.group
 else if(modern&&job.delay&&!job.direct){
  const {url,timeoutMS}=job.delay
  if(url!==smartProbeURLs[0]||timeoutMS!==6000)req.target={url,...(timeoutMS===6000?{}:{timeoutMS})}
 }
 if(job.direct)req.direct=true
 else if(job.running)req.pid=job.pid
 else req.nodes=chunk.map(r=>r.node)
 if(modern){
  job.id='job-'+Date.now()+'-'+(++probeSequence)
  req.id=job.id
  req.network=job.network
  if(job.transfer)Object.assign(req,{streams:job.options.streams,seconds:job.options.seconds,bytes:job.size*1048576})
 }
 if(modern&&job.delay)req.stream=true
 const data=await api('probe',req,'POST',35000,req.stream?progress:undefined)
 if(modern&&data.network!==undefined&&job.network!==data.network)issue('网络已改变，未采用旧结果。')
 if(!Array.isArray(data.results)||data.results.length!==chunk.length)issue('测速结果不完整，请重试。')
 return data.results.map((result,j)=>result?.name===names[j]?result:null)
}
// A partial line is provisional. Only the host's final, generation-checked
// result can enter measurements, retry scheduling or persistent history.
async function progressiveDelays(job,chunk){
 const names=new Set(chunk.map(r=>r.tag)),waiting=new Set(names)
 job.shown=0
 const valid=()=>!job.aborted&&probeCurrent(job)
 const timer=globalThis.setTimeout?.(()=>{
  if(!valid()||!waiting.size)return
  for(const tag of waiting)delays.set(tag,'1s 内无返回')
  refreshNodes()
 },1000)
 try{
  return await probeChunk(job,chunk,frame=>{
   if(!valid())return
   if(frame.network!==job.network)issue('网络已改变，未采用旧结果。')
   const r=frame.result,tag=r?.name
   if(!names.has(tag)||r.network!==undefined&&r.network!==job.network)issue('测速结果与请求不符。')
   if(frame.phase==='first'){
    if(!waiting.has(tag)||!Number.isFinite(r.delay)||r.delay<0||r.error)return
    if(r.stages?.reuse!=='closed')pendingReuse.add(tag)
   }else if(frame.phase==='result'){
    pendingReuse.delete(tag)
    if(!r.error&&Number.isFinite(r.warmDelay)&&r.warmDelay>=0)warmDelays.set(tag,r.warmDelay)
   }else return
   if(waiting.delete(tag))job.shown++
   delays.set(tag,!r.error&&Number.isFinite(r.delay)&&r.delay>=0?r.delay:r.failure==='timeout'?'超时':'未通过')
   refreshNodes()
  })
 }finally{
  if(timer!==undefined)globalThis.clearTimeout(timer)
  job.id=''
 }
}
async function runProbe(job,pool=null){
 const {kind,items,transfer}=job,size=transfer?1:job.delay?.parallel||4,isDelay=kind==='delay'
 const total=items.length*(job.retry?1:job.delay?.count||1)
 const values=({bandwidth:rates,upload:uploads,udp:udpChecks,delay:delays})[kind]
 const clear=tag=>{if(isDelay)return removeDelay(tag);values.delete(tag);const m=measured.get(tag);if(m){delete m[kind];if(!Object.keys(m).length)measured.delete(tag)}}
 const current=()=>probeCurrent(job)
 if(activeProbe!==pool||!current())issue('节点或运行状态已变化，请重新测试。')
 // Old stopped hosts accept only one request at a time. Current hosts
 // advertise a network generation and support independent delay streams.
 if(!pool&&isDelay&&items.length>1&&(job.network!==undefined||job.running))return runDelayBatch(job)
 if(!pool)activeProbe=job
 job.start=Date.now()
 job.total=total;job.parallel=size
 const identities=pool?.identities||new Map()
 if(isDelay)for(const r of items)delayRetries.delete(r.tag)
 let passed=0,pending=[],unsaved=false,lastSave=job.start
 try{
  while(job.done<total&&!job.cancelled&&current()){
   const offset=job.done%items.length
   const chunk=items.slice(offset,offset+size)
   pending=chunk
   for(const r of chunk){clear(r.tag);values.set(r.tag,'测试中…')}
   refreshNodes()
   const results=isDelay?await progressiveDelays(job,chunk):await probeChunk(job,chunk)
   if(!current()||job.aborted)break
   const keys=isDelay&&!job.direct?await Promise.all(chunk.map(r=>delayKey(r,true,identities))):[]
   if(!current()||job.aborted)break
   chunk.forEach((r,j)=>{
    const result=results[j],value=transfer?result?.bps:result?.delay
    const ok=!result?.error&&(kind==='udp'?result?.udp==='ok':Number.isFinite(value)&&(transfer?value>0:value>=0))
    if(ok)passed++
    if(ok&&isDelay&&Number.isFinite(result.warmDelay)&&result.warmDelay>=0)warmDelays.set(r.tag,result.warmDelay)
    const sample=result||{error:'未取得有效响应'}
    values.set(r.tag,kind==='udp'?udpLabel(sample):ok?(transfer?(value/1048576).toFixed(2)+' MiB/s':value):(transfer?probeNames[kind]+'失败':'未通过'))
    const record=measured.get(r.tag)||{}
    const measuredAt=Number.isSafeInteger(sample.measuredAt)?sample.measuredAt:Date.now()
    record[kind]={...sample,measuredAt,network:sample.network||job.network}
    if(isDelay){
     pendingReuse.delete(r.tag)
     const {url,timeoutMS}=delayTarget(r,job.group,job.delay,job.smartProbe||null)
     const failure=Object.hasOwn(delayFailures,sample.failure)?sample.failure:'failed'
     if(!ok&&failure==='timeout')values.set(r.tag,'超时')
     Object.assign(record.delay,{url,timeoutMS,...(!ok?{failure,error:delayFailures[failure]}:{})})
     if(keys[j]&&result){
      const network=typeof job.network==='string'&&/^[\w-]{0,32}$/.test(job.network)?job.network:''
      const row=[keys[j],measuredAt,network,smartProbeURLs.indexOf(url),timeoutMS,ok?value:failure]
      if(ok&&warmDelays.has(r.tag))row.push(warmDelays.get(r.tag))
      ;(model.delayLog??=[]).push(row)
      unsaved=true
     }
     if(!ok&&result&&job.delay.interval&&job.retry<2&&!job.cancelled&&job.lastAttempt!==false&&job.done+j>=total-items.length)
      delayRetries.set(r.tag,{job:pool?.batch||job,item:r,at:Date.now()+job.delay.interval*1000*(job.retry+1)})
    }
    measured.set(r.tag,record)
   })
   job.done+=chunk.length
   job.shown=0
   if(pool)pool.done+=chunk.length
   pending=[]
   if(unsaved&&Date.now()-lastSave>=15000){save();unsaved=false;lastSave=Date.now()}
  }
  if(pool?.batch)pool.passed+=passed
  else if(!current())say('节点或运行状态已变化，已丢弃本次测试结果。')
  else if(job.retry){if(passed)say('复测通过 '+passed+' / '+job.done+' 个节点。')}
  else if(job.direct&&!job.cancelled)probeDetails(items[0])
  else if(!pool&&(total>1||!passed||job.cancelled))say((job.cancelled?'已停止后续测试。':'')+'测试通过 '+passed+' / '+job.done+(total>items.length?' 次。':' 个节点。'))
 }catch(e){
  if(!job.aborted)throw e
  if(!pool)say('已取消。保留 '+job.done+' 条已完成结果。')
 }finally{
  for(const item of pending)clear(item.tag)
  if(!pool)activeProbe=null
  if(unsaved&&model===job.owner){
   if(!pool?.batch)save()
   else{
    pool.unsaved=true
    if(Date.now()-pool.lastSave>=15000){save();pool.unsaved=false;pool.lastSave=Date.now()}
   }
  }
  if(!pool)refreshNodes()
 }
}
function probeStatus(){
 const job=activeProbe
 if(!job||job.owner!==model||job.version!==probeRevision)return ''
 const queued=job.batch?Math.max(0,job.total-job.done-job.points.size):job.waiting?.length
 const more=job.points?queued>0||[...job.points.values()].some(child=>child.done+1<child.delay.count):
  job.done+Math.min(job.parallel,job.items.length-job.done%job.items.length)<job.total
 const spent=Math.floor((Date.now()-job.start)/1000)
 const waiting=queued&&!job.cancelled?' · 排队 '+queued:''
 const warm=pendingReuse.size?' · 复用测速中 '+pendingReuse.size:''
 const shown=job.points?[...job.points.values()].reduce((n,r)=>n+(r.shown||0),0):job.shown||0
 const count=shown?'已出结果 '+(job.done+shown):'已完成 '+job.done
 return '<div class="w-actions">'+(job.retry?'复测':'测试')+probeNames[job.kind]+' · '+count+' / '+job.total+waiting+warm+' · '+spent+' 秒 '+
  (job.aborted?'正在取消…':(job.cancelled?'，当前测试结束后停止':more?mini('probe-stop','停止后续测试'):'')+mini('probe-abort','立即取消'))+'</div>'
}
let model,tab=0,drawer=false,filter='',groupFilter=-1,sortLatency=false,delays=new Map(),busy=false,dirty=false,runKey='',lockKey=null,salt=null,vaultBlob='',rev=0,checking=false
let stat={running:false,available:false},connected=false,traffic={connections:[]},runtime={},logs=[],events=[],refreshing=new Set(),lastFetch=new Map(),lastTraffic=null,historyDown=[],historyUp=[]
const storeGet=key=>{try{return localStorage.getItem(key)||''}catch{return ''}}
const localWrite=(key,val)=>{try{if(val)localStorage.setItem(key,val);else localStorage.removeItem(key);return true}catch{return false}}
function log(msg){events.unshift([new Date().toLocaleTimeString('zh-CN'),msg]);events=events.slice(0,80)}
function say(msg){log(msg);notifyUI(msg)}
function issue(message,code){throw Object.assign(new Error(message),{safe:true,code})}
const problem=e=>e?.safe?e.message:'操作未完成，请核对输入和运行状态。'
async function api(endpoint,data,method=data?'POST':'GET',timeout=['start','desktop/apply'].includes(endpoint)?100000:35000,progress){
 if(serverMode&&['start','stop'].includes(endpoint))return serverChange(endpoint,data)
 return requestAPI(endpoint,data,method,timeout,progress)
}
async function readProbeStream(response,progress){
 const reader=response.body.getReader(),decoder=new TextDecoder()
 let text='',done
 try{
  for(;;){
   const part=await reader.read()
   text+=decoder.decode(part.value,{stream:!part.done})
   const lines=text.split('\n')
   text=part.done?'':lines.pop()
   if(text.length>65536)issue('测速响应过长。')
   for(const line of lines){
    if(!line.trim())continue
    if(done||line.length>65536)issue('测速响应格式错误。')
    const frame=JSON.parse(line)
    if(frame.ok===false)issue(String(frame.error||'测速未完成。').slice(0,150),frame.code)
    if(frame.phase==='done')done=frame
    else progress(frame)
   }
   if(part.done)break
  }
  if(!done)issue('测速连接中断，未采用不完整的结果。')
  return done
 }catch(e){
  await reader.cancel().catch(()=>{})
  throw e
 }finally{reader.releaseLock()}
}
async function requestAPI(endpoint,data,method,timeout,progress){
 if(!token)issue('请使用 infin-console 输出的本机地址。')
 const ctrl=new AbortController(),timer=setTimeout(()=>ctrl.abort(),timeout)
 try{
  const response=await fetch('/api/'+endpoint,{method,credentials:'omit',redirect:'error',cache:'no-store',referrerPolicy:'no-referrer',signal:ctrl.signal,headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},body:data?JSON.stringify(data):undefined})
  const stream=progress&&response.ok&&response.headers?.get('content-type')?.includes('application/x-ndjson')
  const result=stream?await readProbeStream(response,progress):await response.json()
  if(!response.ok||result.ok===false)issue(String(result.error||'本地服务没有完成请求').slice(0,150),result.code)
  return result
 }catch(e){if(e.safe)throw e;if(ctrl.signal.aborted)issue('本机服务响应超时，请核对运行状态。','timeout');issue(inlineWindows?'本机服务暂时不可用，请稍后重试。':desktop?'服务已断开，请重新启动 infin。':'无法访问本机服务，请确认控制台仍在运行。')}finally{clearTimeout(timer)}
}
function list(state=model){
 const used=new Set(['PROXY','DIRECT','REJECT','AUTO','GLOBAL','MATCH','BLOCK'])
 const all=[]
 state.profiles.forEach((p,j)=>{
  if(!p.enabled)return
  p.nodes.forEach((node,k)=>{
   const base=String(node.tag||'').trim()||'节点 '+(all.length+1)
   let tag=base,num=1
   while(used.has(tag))tag=base+' ('+(++num)+')'
   used.add(tag);all.push({j,k,tag,source:p.name,node:{...node,tag}})
  })
 })
 return all
}
function currentModel(m=model){
 const all=list(m),tags=all.map(x=>x.tag)
 const members=proxyMembers(m,tags)
 const chosen=members.includes(m.picked)?m.picked:tags[0]
 if(!chosen&&m.mode!==2)issue('先在订阅管理中导入并启用节点，或明确选择直连模式。')
 const outbounds=[]
 if(m.auto&&tags.length)outbounds.push({type:'urltest',tag:'AUTO',outbounds:tags,url:'https://www.gstatic.com/generate_204',interval:m.interval+'s',tolerance:m.tolerance,...(m.interval>1800?{idle_timeout:(m.interval*2)+'s'}:{})})
 outbounds.unshift({type:'selector',tag:'PROXY',outbounds:tags.length?(m.auto?['AUTO',...members]:members):['DIRECT'],default:chosen?(m.auto?'AUTO':chosen):'DIRECT'})
 outbounds.push({type:'direct',tag:'DIRECT'},...all.map(x=>x.node))
 try{
  outbounds.push(...InfinGroups.build(m.groups,tags,all.map(x=>x.node)))
  const config=InfinPolicy.apply({log:{level:'warn'},outbounds},m.modules?.length?layeredPolicy(m):m.policy,m.mode)
  const endpoints=config.outbounds.filter(n=>n.type==='wireguard')
  if(endpoints.length){config.endpoints=endpoints;config.outbounds=config.outbounds.filter(n=>n.type!=='wireguard')}
  const mixed=config.inbounds.find(x=>x.type==='mixed')
  if(m.system&&mixed)mixed.set_system_proxy=true
  return config
 }catch(e){issue(String(e.message||'请核对规则和网络设置').slice(0,150))}
}
function markChanged(msg,resetDelay=false){
 if(resetDelay)clearMeasurements()
 if(stat.running)dirty=true
 const all=list()
 if(!proxyMembers(model,all.map(x=>x.tag)).includes(model.picked))model.picked=all[0]?.tag||''
 save();if(msg)say(msg)
 render()
}
function dialogBottom(form){
 const dialog=form.closest('dialog')
 dialog.scrollTop=dialog.scrollHeight
}
function dialogError(form,ex){
 const err=form.querySelector('.w-error')
 err.textContent=problem(ex);err.hidden=false
 dialogBottom(form)
}
function openDialog(title,body,submit,submitText='保存'){
 const dialog=document.createElement('dialog')
 dialog.className='w-dialog'
 dialog.innerHTML=`<form><div class="w-title"><h2>${esc(title)}</h2><button class="ico" aria-label="关闭" type="button" data-cancel>${i('x')}</button></div><div class="w-body">${body}</div><p role="alert" class="w-error" hidden></p><footer>${submit?'<button type="button" class="work-btn" data-cancel>取消</button>':''}<button type="submit" class="work-btn primary">${esc(submit?submitText:'完成')}</button></footer></form>`
 const form=dialog.firstElementChild
 dialog.querySelectorAll('[data-cancel]').forEach(b=>b.onclick=()=>dialog.close())
 dialog.onclose=()=>dialog.remove()
 dialog.oncancel=e=>{if(form.dataset.busy)e.preventDefault()}
 form.onsubmit=async e=>{
  e.preventDefault()
  if(form.dataset.busy)return
  if(!submit){dialog.close();return}
  const err=dialog.querySelector('.w-error')
  err.hidden=true;form.dataset.busy='1'
  const data=new FormData(form)
  const buttons=[...dialog.querySelectorAll('button:enabled,input:enabled,textarea:enabled,select:enabled')]
  buttons.forEach(b=>b.disabled=true)
  try{
   const ok=await submit(data,form,e.submitter)
   if(ok!==false)dialog.close()
  }catch(ex){dialogError(form,ex)}
  finally{delete form.dataset.busy;buttons.forEach(b=>b.disabled=false)}
 }
 document.body.append(dialog);dialog.showModal()
 return form
}
const confirmAction=(title,what,fn,label='确定')=>openDialog(title,`<p>${esc(what)}</p>`,fn,label)
function download(file,text){
 const a=document.createElement('a')
 a.href=URL.createObjectURL(new Blob([text],{type:'application/octet-stream'}));a.download=file;a.click()
 setTimeout(()=>URL.revokeObjectURL(a.href),15000)
}


const encoder=new TextEncoder(),decoder=new TextDecoder()
const encode64=d=>{let s='';for(let o=0;o<d.length;o+=0x4000)s+=String.fromCharCode(...d.subarray(o,o+0x4000));return btoa(s)}
const decode64=s=>Uint8Array.from(atob(s),c=>c.charCodeAt(0))
async function derive(pass,s){
 const base=await crypto.subtle.importKey('raw',encoder.encode(pass),'PBKDF2',false,['deriveKey'])
 return crypto.subtle.deriveKey({name:'PBKDF2',salt:s,iterations:600000,hash:'SHA-256'},base,{name:'AES-GCM',length:256},false,['encrypt','decrypt'])
}
async function protect(key,s,state){
 const iv=crypto.getRandomValues(new Uint8Array(12))
 const cipher=await crypto.subtle.encrypt({name:'AES-GCM',iv},key,encoder.encode(JSON.stringify(state)))
 return JSON.stringify({type:'infin-v1',salt:encode64(s),iv:encode64(iv),data:encode64(new Uint8Array(cipher))})
}
function save(){
 if(model.delayLog)pruneDelays(model)
 if(typeof studioProfilesSync==='function')studioProfilesSync(model)
 if(serverMode)return serverSave()
 if(desktop)return deskSave()
 if(!lockKey)return
 const generation=++rev
 return protect(lockKey,salt,model).then(blob=>{
  if(generation!==rev)return false
  if(!localWrite(vaultKey,blob)){say('加密保存失败，请导出备份。');return false}
  vaultBlob=blob
  return true
 }).catch(()=>{say('无法保存，请导出备份。');return false})
}
function validateProfile(next,changes){
 const ensure=ok=>{if(!ok)throw Error()}
 const range=(v,min,max)=>Number.isInteger(v)&&v>=min&&v<=max
 ensure(next.schema===1&&Array.isArray(next.profiles)&&[0,1,2].includes(next.mode)&&next.policy)
 ensure(typeof next.picked==='string'&&typeof next.auto==='boolean'&&typeof next.system==='boolean')
 ensure(range(next.interval,30,86400)&&range(next.tolerance,0,10000))
 if(next.delayLog!==undefined)pruneDelays(next,true)
 if(next.delayOptions!==undefined)next.delayOptions=delayOptions(next)
 const delayIDs=new Set()
 for(const profile of next.profiles){
  if(typeof profile.delayID!=='string'||!/^[a-f0-9-]{36}$/.test(profile.delayID)||delayIDs.has(profile.delayID))delete profile.delayID
  if(profile.delayID)delayIDs.add(profile.delayID)
  ensure(Array.isArray(profile.nodes)&&typeof profile.name==='string'&&typeof profile.enabled==='boolean')
  ensure(typeof profile.url==='string'&&typeof profile.format==='string'&&range(profile.period,0,43200))
  if(profile.url)validateURL(profile.url)
  if(profile.subscriptionClient!==undefined){ensure(!!profile.url);savedFeedClient(profile)}
  if(profile.sourceID!==undefined)ensure(typeof profile.sourceID==='string'&&/^external-\d+x*$/.test(profile.sourceID)&&!!profile.url)
  if(profile.seconds!==undefined)ensure((profile.seconds===0||range(profile.seconds,60,2592000))&&Math.ceil(profile.seconds/60)===profile.period)
  if(profile.overrides!==undefined){
   ensure(Array.isArray(profile.overrides)&&profile.overrides.length<=profile.nodes.length)
   const names=new Set()
   for(const item of profile.overrides){
    ensure(typeof item.source==='string'&&item.source&&!names.has(item.source)&&item.node?.tag)
    names.add(item.source)
    const saved=profile.nodes.find(n=>n.tag===item.node.tag)
    ensure(saved&&JSON.stringify(item.node)===JSON.stringify(saved))
   }
  }
  // An older editor may have changed the URL while keeping unknown fields.
  if(!dohAllowed(profile))setDoh(profile,false)
  // The stored format records the decoded content. A Clash request header
  // can also return native JSON, Xray profiles or Base64 share links.
  const oldClash=profile.format==='Clash YAML'&&profile.nodes.some(n=>n?.type==='vmess'&&n.security==='auto')
  const edited=oldClash&&new Set(profile.overrides?.map(o=>o.node.tag))
  const sourceMatches=oldClash&&profile.sourceText&&typeof sourceStamp==='function'&&profile.sourceNodes===sourceStamp(profile.nodes)
  let upgraded=false
  profile.nodes=profile.nodes.map(node=>{
   ensure(node&&typeof node.tag==='string'&&typeof node.type==='string')
   // The standalone importer must still reject outbounds with dependencies.
   // Only a workspace can restore a detour and validate its complete graph.
   const {detour,...independent}=node
   // Keep formerly accepted nodes editable in old backups even when the
   // installed core cannot use them. New imports still use strict validation.
   const parsed=InfinCodec.parse(JSON.stringify({outbounds:[independent]}),{restore:true})
   ensure(parsed.outbounds.length===1&&!parsed.skipped)
   if(oldClash&&!edited.has(node.tag)&&InfinCodec.resolveClashVMess(parsed.outbounds[0]))upgraded=true
   return detour===undefined?parsed.outbounds[0]:InfinProxyProfile.withDetour(parsed.outbounds[0],detour)
  })
  if(upgraded){
   if(sourceMatches)profile.sourceNodes=sourceStamp(profile.nodes)
   if(changes)changes.clashVMess=true
  }
 }
 next.dynamic??='';next.probe??=false;next.policy.ruleSets??=[]
 if(next.smartProbe!==undefined)validateSmartProbe(next.smartProbe)
 if(next.evaluateBeforeUse===undefined)next.evaluateBeforeUse=false
 ensure(typeof next.evaluateBeforeUse==='boolean')
 next.priority=InfinGroups.priority(next.priority)
 ensure((next.dynamic===''||Object.hasOwn(dynamicLabels,next.dynamic))&&typeof next.probe==='boolean')
 if(next.modules!==undefined)InfinModules.validate(next.modules)
 if(next.lab!==undefined)next.lab=validateLabSpec(next.lab)
 if(next.labArchive!==undefined)next.labArchive=labArchive(next.labArchive)
 if(next.versions!==undefined)ensure(Array.isArray(next.versions)&&next.versions.length<=5&&next.versions.every(x=>x?.before&&Array.isArray(x.before.groups)&&Array.isArray(x.before.rules)&&typeof x.reason==='string'))
 next.groups??=[]
 ensure(Array.isArray(next.groups))
 for(const group of next.groups){
  ensure(group&&typeof group.tag==='string'&&Array.isArray(group.outbounds)&&group.outbounds.every(n=>typeof n==='string')&&['selector','urltest','smart','fallback','load-balance','chain','subnet'].includes(group.type))
  Object.assign(group,InfinGroups.exitFields(group))
  if(group.type==='subnet')InfinGroups.subnetEntries(group)
  else ensure(group.subnet===undefined)
  ensure(!InfinGroups.priority(group.priority)||group.type==='smart')
  ensure(group.evaluateBeforeUse===undefined||group.evaluateBeforeUse===false||(group.type==='smart'||group.onDemand)&&group.evaluateBeforeUse===true)
 }
 const policy=next.policy
 // Older workspaces predate the TUN domain-routing preference.
 if(policy.tunDomains===undefined)policy.tunDomains=InfinPolicy.defaults().tunDomains
 // Upgrade only uncustomized Windows system DNS. An explicit off stays off.
 if(policy.smartDNS===undefined)policy.smartDNS=inlineWindows&&policy.dnsType==='local'&&
  !policy.fakeIP&&!policy.dnsProfile&&!policy.dnsPolicies?.length&&!policy.lookupByRule&&
  !policy.dnsHosts&&!policy.dnsSystemSuffixes&&!next.modules?.some(x=>x.enabled&&/^\s*\[(?:general|host|ssid setting)\]/im.test(x.text))
 ensure(Array.isArray(policy.ruleSets))
 for(const s of policy.ruleSets)if(['surge','domains'].includes(s.format)){
  ensure(s.seconds===0||range(s.seconds,60,2592000))
  ensure(s.live===undefined||typeof s.live==='boolean')
 }
 for(const p of next.profiles)if(p.overrides)for(const o of p.overrides)o.node=p.nodes.find(n=>n.tag===o.node.tag)
 for(const [key,sample] of Object.entries(InfinPolicy.defaults()))ensure(typeof policy[key]===typeof sample)
 ensure(Array.isArray(policy.rules)&&policy.rules.every(r=>r&&typeof r.enabled==='boolean'&&typeof r.target==='string'&&typeof r.type==='string'&&typeof r.value==='string'))
 // Expired subscriptions can leave missing targets. Preserve the rules so they can be repaired.
 const targets=new Set(['PROXY','DIRECT',policy.final,...policy.rules.map(r=>r.target)])
 targets.delete('REJECT')
 InfinPolicy.apply({outbounds:[...targets].map(tag=>({tag}))},policy,0)
 if(typeof studioProfilesValidate==='function')studioProfilesValidate(next)
 return next
}
async function unlock(blob,password,deviceKey){
 try{
  const file=JSON.parse(blob)
  if(file.type!=='infin-v1')throw Error()
  const s=decode64(file.salt),key=deviceKey||await derive(password,s)
  const text=decoder.decode(await crypto.subtle.decrypt({name:'AES-GCM',iv:decode64(file.iv)},key,decode64(file.data)))
  const next=validateProfile(JSON.parse(text))
  return {next,key,s}
 }catch{issue('密码错误或备份文件无效。原工作区保持不变。')}
}
function protectDialog(action){
 if(!desktop&&action==='enable'&&vaultBlob&&!lockKey)action='unlock'
 const field=input('pass','工作区密码','','type="password" required minlength="8" autocomplete="off"')
 if(action==='enable'||action==='backup'){
  openDialog(action==='enable'?'加密保存到本机':'导出加密备份',field+input('repeat','再输入一次','','type="password" required autocomplete="off"')+note('至少 8 个字符。遗失密码将无法找回。加密内容包括订阅地址、节点、凭据与规则。'+(desktop?'':action==='enable'&&vaultBlob?'保存将覆盖此浏览器上的已有工作区。':'')),async data=>{
   if(data.get('pass')!==data.get('repeat'))issue('两次密码不一致。')
   const s=crypto.getRandomValues(new Uint8Array(16)),key=await derive(data.get('pass'),s)
   const blob=await protect(key,s,model)
   if(action==='backup'){download('infin-backup.json',blob);return}
   if(desktop)await deskVault(blob)
   else if(!localWrite(vaultKey,blob))issue('无法写入当前浏览器，建议导出加密备份。')
   vaultBlob=blob;lockKey=key;salt=s;rev++;say('已启用加密保存');render()
  })
 }else{
  const restore=action==='restore'
  openDialog(restore?'恢复加密备份':'打开本机工作区',(restore?input('file','备份文件','','required type="file"'):'')+field+note(desktop&&restore?'确认恢复后，备份将替换当前配置。'+(deskReady()?'本机自动保存将同步更新。':'本次仅在内存中使用。')+'不会自动启动或重启内核。':serverMode?'恢复会替换服务器上的编辑内容，自动关闭备份中的系统代理和 TUN。正在运行的方案不变。':'验证成功后替换当前编辑内容，不会自动启动或重启内核。'),async (data,form)=>{
   let blob=vaultBlob
   if(restore){
    const f=data.get('file')
    if(!f?.size||f.size>16*1024*1024)issue('请选择小于 16 MB 的备份文件。')
    blob=await f.text()
   }
   const {next,key,s}=await unlock(blob,data.get('pass'))
   if(!restore&&nativeWindows&&deskWinReady){
    const result=await api('desktop/state')
    if(result.ok!==true||result.record===undefined)issue('无法验证当前 Windows 存档，请重试。')
    if(result.record!==null){
     // A previous save may have been interrupted between the two stores.
     // Only remove a valid, conflicting record on explicit confirmation.
     try{validateProfile(result.record.model)}catch{issue('现有 Windows 存档无法读取，已停止写入。')}
     if(!data.has('resolveConflict')){
      if(!form.elements.resolveConflict)form.querySelector('.w-body').insertAdjacentHTML('beforeend',checked('resolveConflict','保留密码副本并清除另一份 Windows 自动存档'))
      issue('检测到两份配置。请核对并备份后再确认。取消将保留原存档。')
     }
     await deskWriteWindows(null)
    }
   }
   if(serverMode){next.system=false;next.policy.tun=false}
   model=next;rev++
   if(!restore){lockKey=key;salt=s}
   else if(!desktop)lockKey=salt=null
   lastFetch.clear();groupFilter=-1;filter=''
   if(studioDesktop)deskResetPages()
   tab=desktop&&!restore?(studioDesktop?tab:deskInitialTab()):0
   markChanged(restore?desktop||serverMode?'已恢复备份':vaultBlob?'已恢复到临时会话，原加密存档仍保留。':'已恢复到当前会话，可开启加密保存。':'已解锁',true)
  },restore?'恢复':'解锁')
 }
}
function validateURL(text){
 let u
 try{u=new URL(text)}catch{issue('请输入有效的 HTTPS 订阅地址。')}
 if(u.protocol!=='https:'||u.username||u.password)issue('仅接受不含用户名和密码的 HTTPS 订阅地址。')
 return u.href
}
// Unwrap only deliberate subscription input. Rules, modules and downloaded
// bodies cannot turn a sub:// string into a second network request.
function subscriptionAddress(value){
 return validateURL(InfinCodec.subscriptionURL(value))
}
const defaultFeedClient='clash'
const feedClients={clash:'Clash（默认）',infin:'infin（sing-box）',shadowrocket:'Shadowrocket 兼容'}
function feedClient(client=defaultFeedClient){
 if(typeof client!=='string'||!Object.hasOwn(feedClients,client))issue('不支持此订阅兼容模式。')
 return client
}
// Earlier profiles omitted the mode for infin. Do not change a provider's
// view of an existing device on the first scheduled refresh after upgrading.
function savedFeedClient(p){
 if(!p?.url)return defaultFeedClient
 const mode=p.subscriptionClient
 return mode===undefined||mode===''?'infin':feedClient(mode)
}
function feedClientField(p){
 const selected=savedFeedClient(p)
 return '<label class="w-field"><span>订阅兼容模式</span><select name="subscriptionClient">'+
  Object.entries(feedClients).map(([id,label])=>'<option value="'+id+'"'+(id===selected?' selected':'')+'>'+label+'</option>').join('')+'</select></label>'
}
function setFeedClient(p,client){
 if(client!=='')p.subscriptionClient=feedClient(client)
 else delete p.subscriptionClient
}
async function getRemote(url,subscriptionDoh=false,client=''){
 if(!token)issue('网址更新需要本机控制台。离线时请导入订阅文件或粘贴节点内容。')
 const request={url:validateURL(url)}
 if(subscriptionDoh===true)request.subscriptionDoh=true
 setFeedClient(request,client)
 return (await api('fetch',request)).text
}
function subscriptionOrigin(url){
 try{return new URL(/^\s*sub:/i.test(url)?subscriptionAddress(url):validateURL(url)).origin}catch{return ''}
}
const dohAllowed=p=>p.subscriptionDoh===true&&!!p.subscriptionDohOrigin&&p.subscriptionDohOrigin===subscriptionOrigin(p.url)
function setDoh(p,enabled){
 const origin=enabled===true&&subscriptionOrigin(p.url)
 if(origin){p.subscriptionDoh=true;p.subscriptionDohOrigin=origin}
 else{delete p.subscriptionDoh;delete p.subscriptionDohOrigin}
}
const dohRetryText='用加密 DNS 重试'
function dohPanel(host='',enabled=false,edit=false){
 return '<div class="w-sub-dns" '+(host?'':'hidden')+'><b role="alert" '+(edit?'hidden':'')+'>当前 DNS 返回了模拟地址，无法读取订阅。</b>'+
  '<small>使用加密 DNS 时，只向 Cloudflare 查询订阅域名 <span>'+esc(host)+'</span>，不发送路径或密钥。</small>'+
  checked('subscriptionDoh',edit?'此订阅遇到模拟地址时使用加密 DNS':'以后此订阅遇到模拟地址时也使用',enabled)+'</div>'
}
function dohDialog(form,profile){
 const panel=form.querySelector('.w-sub-dns'),check=form.elements.subscriptionDoh
 const submit=form.querySelector('[type=submit]'),label=submit.textContent
 const retry=document.createElement('button')
 retry.type='submit';retry.className='work-btn primary';retry.textContent=dohRetryText
 let origin=profile?subscriptionOrigin(profile.url):'',prompt=''
 const dialog=form.closest('dialog')
 const resize=new ResizeObserver(()=>{
  if(prompt||!form.querySelector('.w-error').hidden||form.querySelector('#import-summary')?.textContent)dialogBottom(form)
 })
 resize.observe(dialog)
 dialog.addEventListener('close',()=>resize.disconnect(),{once:true})
 const reset=url=>{
  const next=subscriptionOrigin(url)
  if(next!==origin||!next)check.checked=false
  origin=next;prompt=''
  panel.hidden=!profile
  panel.querySelector('b').hidden=true
  panel.querySelector('span').textContent=origin?new URL(origin).hostname:''
  retry.remove()
  submit.classList.add('primary');submit.textContent=label
  form.querySelector('.w-error').hidden=true
 }
 const remember=url=>check.checked&&!!origin&&origin===subscriptionOrigin(url)
 const read=async(url,trigger,client='')=>{
  const target=subscriptionOrigin(url)
  // Keep Enter on the ordinary action. Only the explicit retry button may
  // grant a one-off lookup, and it is valid solely for the displayed host.
  const once=trigger===retry&&!!prompt&&prompt===target
  const enabled=once||!!profile&&!prompt&&remember(url)
  try{
   const text=await getRemote(url,enabled,client)
   return {text,subscriptionDoh:remember(url)}
  }catch(e){
   if(e.code!=='fake_dns'||enabled)throw e
   if(target!==origin)check.checked=false
   origin=prompt=target
   panel.querySelector('span').textContent=new URL(origin).hostname
   panel.hidden=false;panel.querySelector('b').hidden=false
   submit.classList.remove('primary');submit.textContent='普通重试'
   submit.after(retry)
   dialogBottom(form)
   return null
  }
 }
 return {read,reset,remember}
}
// A complete YAML profile can include rules that the node importer deliberately does not use.
const unsafeRefresh=r=>!r.outbounds.length||r.skipped||r.warnings.some(x=>!x.startsWith('仅提取独立节点')&&!x.startsWith('已略过内置出站'))
function subscriptionSummary(r){
 return [r.format+' · '+r.outbounds.length+' 个节点',r.ignored?'忽略 '+r.ignored+' 项非节点内容':'',r.skipped?'跳过 '+r.skipped+' 项':''].filter(Boolean).join(' · ')
}
function requireSubscriptionNodes(r){
 if(!r.outbounds.length||r.skipped){
  const reason=r.warnings.find(w=>/^(?:第 \d+ (行|项)|此 Clash 配置)/.test(w))||r.warnings[0]||'请检查协议和节点参数。'
  issue(subscriptionSummary(r)+'。未能完整解析节点。'+reason)
 }
 return r
}
// Losing half of a multi-node feed warrants review. Allow ordinary 2→1
// changes, and never second-guess an initial single-node response.
function subscriptionDrop(p,count){
 const before=p?.nodes.length
 return before>=3&&2*count<=before?'节点从 '+before+' 个减少至 '+count+' 个。':''
}
async function refresh(p,automatic=false,retry=null,reset=false){
 if(typeof studioSubGuard==='function'&&studioSubGuard(p,automatic,reset))return
 if(refreshing.has(p)||!p?.url)return
 const url=p.url,authorized=dohAllowed(p)
 if(retry&&(automatic||!retry.origin||retry.origin!==subscriptionOrigin(url)))return
 const stale=sourceRefreshGuard(p,false,automatic)
 refreshing.add(p);lastFetch.set(p,Date.now())
 let stage='读取失败'
 try{
  const raw=await getRemote(url,authorized||!!retry,savedFeedClient(p))
  if(stale())return
  stage='来源不完整'
  const result=requireSubscriptionNodes(parse(raw))
  if(unsafeRefresh(result))issue('更新内容有解析提示，已保留原节点。请编辑订阅并重新读取以核对提示。')
  const candidate=refreshedProfile(p,result,reset,raw)
  const next=candidate.profiles[model.profiles.indexOf(p)]
  const drop=subscriptionDrop(p,next.nodes.length)
  if(drop)issue(drop+'已保留原节点，请编辑订阅并重新读取以确认。','node_drop')
  const changed=JSON.stringify(next.nodes)!==JSON.stringify(p.nodes)
  if(changed&&p.enabled){
   stage='校验失败'
   await checkSourceModel(candidate)
   if(stale())return
  }
  if(retry?.remember===true)setDoh(next,true)
  if(changed||reset)rememberVersion(model,candidate,'刷新「'+p.name+'」之前')
  // Preserve object identity for an in-flight refresh queue and DoH UI.
  for(const k of ['error','failedAt','failures','overrides'])delete p[k]
  Object.assign(p,next)
  if(changed||reset){
   model.groups=candidate.groups;model.picked=candidate.picked;model.versions=candidate.versions
   markChanged('订阅已更新'+(stat.running?'，运行配置需手动应用。':'。'),true)
  }else{await save();if(!automatic)say('检查完成，节点未变更');if(tab===2)render()}
 }catch(e){
  if(stale())return
  const fake=e.code==='fake_dns'&&!authorized
  failSource(p,['missing_node','node_drop'].includes(e.code)?problem(e):fake?'fake_dns':retry?'doh_failed':stage)
  await save()
  say(fake?'订阅域名返回了模拟地址，可在订阅管理中用加密 DNS 重试。':problem(e))
  if(tab===2)render()
 }
 finally{
  refreshing.delete(p)
  const index=model.profiles.indexOf(p)
  const refreshButton=document.querySelector('[data-act="refresh:'+index+'"]')
  if(refreshButton)refreshButton.innerHTML=i('refresh-cw',16)+'刷新'
 }
}
async function readFile(f){
 if(!f?.size||f.size>4194304)issue('请选择 4 MB 以内的文件。')
 if(!f.type.startsWith('image/'))return f.text()
 if(!['image/jpeg','image/png','image/webp'].includes(f.type))issue('请选择 PNG、JPEG 或 WebP 图片。')
 const bitmap=await createImageBitmap(f)
 const c=document.createElement('canvas')
 const ratio=Math.min(1,1800/Math.max(bitmap.width,bitmap.height))
 c.width=bitmap.width*ratio;c.height=bitmap.height*ratio
 const ctx=c.getContext('2d');ctx.drawImage(bitmap,0,0,c.width,c.height);bitmap.close()
 const qr=jsQR(ctx.getImageData(0,0,c.width,c.height).data,c.width,c.height)
 if(!qr?.data)issue('未识别到二维码。请裁剪出完整二维码后重试。')
 return qr.data
}
function importDialog(){
 let pending=null,definition=''
 const full=document.createElement('button')
 full.type='submit';full.className='work-btn';full.textContent='预览整份配置'
 const form=openDialog('导入订阅或节点',input('label','分组名称（可选）','','maxlength="64" placeholder="例如 工作线路"')+
 `<label class="w-field">订阅地址、分享链接或配置内容<textarea name="source" spellcheck="false" rows="5" autocomplete="off" placeholder="HTTPS 订阅地址、Clash YAML、sing-box JSON 或每行一条分享链接"></textarea></label>`+
 input('file','也可读取文件或二维码图片','','type="file"')+feedClientField()+input('period','网址刷新间隔（分钟，0 为关闭）',0,'type="number" min="0" max="43200"')+
 checked('single','将单条 HTTPS 地址作为代理节点导入',false)+
 note('支持 HTTPS 和 sub:// 订阅。默认用 Clash 标识读取一次，自动识别格式。若服务商限制激活或读取次数，请按需刷新。')+
 dohPanel()+'<div id="import-summary" aria-live="polite"></div>',async (data,form,trigger)=>{
  if(!pending){
   const original=String(data.get('source')),txt=original.trim()
   if(!txt)issue('请先输入订阅内容或选择文件。')
   if(encoder.encode(original).length>4194304)issue('输入内容超过 4 MB。')
   const isFeed=/^sub:/i.test(txt)||!data.has('single')&&/^https:\/\/\S+$/i.test(txt)&&!txt.split(/[/?#]/,3)[2]?.includes('@')
   const url=isFeed?subscriptionAddress(txt):''
   const client=url?feedClient(data.get('subscriptionClient')??defaultFeedClient):''
   const remote=url?await dns.read(url,trigger,client):null
   if(url&&!remote)return false
   const r=parse(remote?remote.text:original)
   if(remote)requireSubscriptionNodes(r)
   if(!r.outbounds.length)issue('未找到可导入的节点。'+(r.warnings.find(w=>/^第 [0-9]+ (行|项)/.test(w))||r.warnings[0]||'请检查格式。'))
   pending={enabled:true,url,nodes:r.outbounds,format:r.format,at:Date.now()}
   setFeedClient(pending,client)
   setDoh(pending,remote?.subscriptionDoh)
   dns.reset('')
   const summary=form.querySelector('#import-summary')
   summary.textContent=[subscriptionSummary(r),r.outbounds.slice(0,4).map(n=>n.tag).join('、'),...r.warnings].filter(Boolean).join('\n')
   const submit=form.querySelector('[type=submit]')
   if(remote&&r.format!=='Shadowrocket'&&/^[ \t]*\[\s*(?:Proxy[ \t]+Group|Rule)\s*\]/im.test(remote.text)&&InfinProxyProfile.recognize(remote.text)){
    // Keep the raw response in this preview only, never in the saved subscription.
    definition=remote.text
    summary.textContent+='\n检测到策略组或规则。仅导入节点会忽略这些内容。预览整份配置后可另行确认导入。'
    submit.textContent='仅导入节点'
    submit.after(full)
   }else submit.textContent='确认导入'
   dialogBottom(form)
   return false
  }
  pending.name=data.get('label').trim()||'分组 '+(model.profiles.length+1)
  pending.period=pending.url?+data.get('period'):0
  if(trigger===full&&definition){
   strategyImport(definition,true,{profile:pending,done:()=>form.closest('dialog').close()})
   return false
  }
  if(pending.nodes.some(n=>n.detour)){
   const names=new Set(list().map(r=>r.tag))
   if(pending.nodes.some(n=>names.has(n.tag)))issue('包含前置代理的来源与本机节点重名，请先改名。')
  }
  model=checkedSourceProfile(null,pending)
  groupFilter=-1;filter='';tab=studioDesktop?3:1
  markChanged('已导入 '+pending.nodes.length+' 个节点',true)
 },'解析并预览')
 const dns=dohDialog(form)
 form.oninput=e=>{
  if(e&&['label','period','subscriptionDoh'].includes(e.target.name))return
  pending=null;definition='';full.remove();dns.reset('');form.querySelector('#import-summary').textContent=''
  form.querySelector('[type=submit]').textContent='解析并预览'
 }
 form.elements.file.onchange=async()=>{
  const f=form.elements.file.files[0];if(!f)return
  const err=form.querySelector('.w-error');err.hidden=true
  form.elements.source.value=''
  const buttons=[form.elements.source,form.elements.file,form.querySelector('[type=submit]')]
  buttons.forEach(b=>b.disabled=true)
  try{form.elements.source.value=await readFile(f);form.oninput()}catch(e){dialogError(form,e)}
  finally{buttons.forEach(b=>b.disabled=false)}
 }
}


function editProfile(j){
 const p=model.profiles[j]
 const recheck=p.url&&/^节点从 \d+ 个减少至/.test(p.error)
 const form=openDialog('编辑订阅',input('label','分组名称',p.name,'maxlength="64" required')+(p.url?input('url','订阅地址',p.url,'required type="password" autocomplete="off"')+feedClientField(p)+
  (recheck?checked('recheck','重新读取并核对节点数量',false):'')+
  input('period','刷新间隔（分钟，0 为关闭）',p.period,'type="number" required min="0" max="43200"')+dohPanel(new URL(p.url).hostname,dohAllowed(p),true):'')+checked('enabled','启用此分组',p.enabled),async (d,form,trigger)=>{
  if(!d.get('label').trim())issue('分组名称不能为空。')
  let url=p.url
  let runtimeChanged=d.has('enabled')!==p.enabled
  if(url)url=subscriptionAddress(d.get('url'))
  const client=url?feedClient(d.get('subscriptionClient')??savedFeedClient(p)):''
  let next={...p}
  const changingURL=url!==p.url
  if(changingURL||url&&client!==savedFeedClient(p)||recheck&&d.has('recheck')){
   if(changingURL&&p.overrides?.length&&!window.confirm('更换地址将移除这个来源的本机覆盖。仍要继续吗？'))return false
   const remote=await dns.read(url,trigger,client)
   if(!remote)return false
   const r=requireSubscriptionNodes(parse(remote.text))
   if(unsafeRefresh(r))issue('新来源有解析提示，已保留原订阅。'+r.warnings.join(' '))
   const replacement=refreshedProfile(p,r,changingURL,remote.text)
   next=replacement.profiles[j]
   if(!window.confirm(subscriptionSummary(r)+'。'+subscriptionDrop(p,next.nodes.length)+'确认保存这次读取的节点吗？'))return false
   if(JSON.stringify(p.nodes)!==JSON.stringify(next.nodes))runtimeChanged=true
  }
  setFeedClient(next,client)
  Object.assign(next,{name:d.get('label').trim(),url,period:+d.get('period'),enabled:d.has('enabled')})
  if(Object.hasOwn(p,'seconds')&&next.period!==p.period)next.seconds=next.period*60
  setDoh(next,url&&dns.remember(url))
  const candidate=checkedSourceProfile(p,next)
  if(runtimeChanged&&next.enabled)await checkSourceModel(candidate)
  if(p!==model.profiles[j])issue('配置已变化，请重新打开。')
  rememberVersion(model,candidate,'编辑订阅之前')
  lastFetch.delete(p)
  model=candidate
  groupFilter=-1
  if(runtimeChanged)markChanged('分组已保存',true)
  else{save();say('分组已保存');render()}
 })
 const dns=p.url?dohDialog(form,p):null
 if(dns)form.elements.url.oninput=()=>dns.reset(form.elements.url.value)
}
function showShare(index,approved=false){
 const row=list()[index];if(!row)return
 if(row.node.detour)issue('此节点依赖前置代理。请导出完整配置或加密备份。')
 if(!approved&&row.node.private_key){
  const held=JSON.stringify(row.node)
  return confirmAction('此节点包含私钥','二维码和链接包含完整私钥。请勿公开发送，其他设备宜生成独立密钥。',()=>{if(held!==JSON.stringify(list()[index]?.node))issue('节点发生变化，请重新操作。');showShare(index,true)},'查看私密内容')
 }
 const text=InfinCodec.share?.(row.node)||JSON.stringify({[row.node.type==='wireguard'?'endpoints':'outbounds']:[row.node]})
 const f=openDialog('分享节点',note((text.startsWith('infin:')?'infin 专用分享格式。':'')+'链接和二维码中含有连接凭据，请仅交给可信设备。')+'<div class="w-qr"></div><textarea rows="4" spellcheck="false" readonly aria-label="节点分享内容"></textarea><button class="work-btn copytext" type="button">复制内容</button>')
 f.querySelector('textarea').value=text
 f.querySelector('.copytext').onclick=async()=>{
  try{await navigator.clipboard.writeText(text);f.querySelector('.copytext').textContent='已复制'}
  catch{f.querySelector('textarea').select()}
 }
 drawSecretQR(f,text)
}
function drawSecretQR(f,text){
 try{
  const qr=qrcode(0,'M')
  qr.addData(text,'Byte');qr.make()
  const c=document.createElement('canvas'),n=qr.getModuleCount(),s=7
  c.height=c.width=(n+8)*s
  const g=c.getContext('2d')
  g.fillStyle='#fff';g.fillRect(0,0,c.width,c.height);g.fillStyle='black'
  for(let r=0;r<n;r++)for(let col=0;col<n;col++)if(qr.isDark(r,col))g.fillRect((col+4)*s,(r+4)*s,s,s)
  f.querySelector('.w-qr').append(c)
 }catch{f.querySelector('.w-qr').textContent='内容过长，请直接复制。'}
}
function parseNodeEdit(raw,previous){
 raw=raw.trim()
 let value=raw,detour
 if(raw.startsWith('{')){
  try{
   const parsed=JSON.parse(raw)
   if(parsed.type){detour=parsed.detour;delete parsed.detour;value=JSON.stringify({outbounds:[parsed]})}
  }catch{issue('JSON 格式错误。')}
 }
 const r=parse(value)
 if(r.outbounds.length!==1||r.skipped)issue('需要一个可完整解析的节点。'+(r.warnings[0]||''))
 const node=r.outbounds[0]
 if(detour!==undefined)try{return InfinProxyProfile.withDetour(node,detour)}catch(e){issue(e.message)}
 if(previous?.detour&&!node.detour&&!window.confirm('这将移除节点的前置代理。确认改为直接连接该节点吗？'))return null
 return node
}
function editNode(k){
 const row=k>=0?list()[k]:null
 const owner=row&&model.profiles[row.j],original=owner?.nodes[row.k]
 const f=openDialog(row?'编辑节点':'手动添加节点',note('填写单个 sing-box 出站 JSON 或分享链接。手工修改保存在本机，优先于后续更新。可在订阅管理中还原来源。')+`<label class="w-field">节点配置<textarea name="entry" rows="11" required spellcheck="false"></textarea></label>`,d=>{
  const node=parseNodeEdit(d.get('entry'),original)
  if(!node)return false
  if(row){
   const p=model.profiles[row.j]
   if(p!==owner||p.nodes[row.k]!==original)issue('节点已变化，请重新打开。')
   const candidate=checkedSourceProfile(p,editSourceNode(p,row.k,node))
   rememberVersion(model,candidate,'编辑节点之前')
   model=candidate
  }
  else{
   let p=model.profiles.find(p=>p.manual&&p.enabled)
   if(node.detour)currentModel({...model,profiles:[...model.profiles,{enabled:true,nodes:[node]}]})
   if(!p){p={name:'手动添加',manual:true,nodes:[],enabled:true,format:'sing-box',url:'',period:0,at:Date.now()};model.profiles.push(p)}
   p.nodes.push(node);filter='';groupFilter=-1
  }
  markChanged('节点已保存',true)
 })
 f.elements.entry.value=JSON.stringify(original||{type:'socks',tag:'本地 SOCKS',server:'127.0.0.1',server_port:1080,version:'5'},null,2)
}
function profileRows(){
 return model.profiles.map((p,j)=>{
  const host=p.url?new URL(p.url).hostname:'',allowed=dohAllowed(p)
  const status=host?host+' · '+feedClients[savedFeedClient(p)]+' · '+(p.period?'每 '+(p.seconds&&p.seconds%60?p.seconds+' 秒':Number(p.period)+' 分钟'):'手动更新')+(allowed?' · 模拟地址时使用加密 DNS':''):'本地导入'
  const retry=host&&!allowed&&['fake_dns','doh_failed'].includes(p.error)?
   '<div class="w-dns-retry" data-origin="'+esc(subscriptionOrigin(p.url))+'">'+dohPanel(host)+mini('doh-refresh:'+j,dohRetryText,'','primary')+'</div>':''
  return `<div class="w-split"><div class="w-grow"><b>${esc(p.name)}</b> <small>${esc(p.format)} · ${p.nodes.length} 个节点 · ${p.enabled?'已启用':'已停用'}</small><small>${esc(status)} · ${esc(when(p.at)+resourceSummary(p))}</small>${p.error?'<small class="w-bad">'+esc(sourceFailureDetail(p)||'上次更新失败，保留原节点')+'</small>':''}</div><div class="w-actions">${p.url?mini('dns-check:'+j,'诊断')+mini('refresh:'+j,refreshing.has(p)?'更新中':'刷新','refresh-cw'):''}${mini('profile:'+j,'编辑')+(p.url&&p.overrides?.length?mini('reset-source:'+j,'还原来源'):'')}${mini('remove:'+j,'移除','','danger')}</div>${retry}</div>`
 }).join('')||emptyView()
}
function emptyView(){
 return `<div class="w-empty">${i('layers',29)}<h3>还没有可用节点</h3><p>导入订阅或分享链接。已有 Surge 配置可一次导入节点、策略组和规则。</p><div class="w-actions">${mini('import','导入订阅','plus','primary')}${mini('config-groups','导入整份配置','file-text')}${mini('add','手动添加')}</div></div>`
}
function visibleNodes(){
 const all=list().map((r,n)=>({...r,index:n})).filter(r=>(groupFilter===-1||groupFilter===r.j)&&[r.tag,r.source,r.node.type,InfinCodec.protocolName(r.node),r.node.server||r.node.peers?.[0]?.address].join(' ').toLowerCase().includes(filter.toLowerCase()))
 if(sortLatency)all.sort((a,b)=>(Number.isFinite(delays.get(a.tag))?delays.get(a.tag):Infinity)-(Number.isFinite(delays.get(b.tag))?delays.get(b.tag):Infinity))
 return all
}
let nodePage=0
function nodeRows(){
 const all=visibleNodes()
 if(!all.length)return list().length?note('未找到匹配的节点。'):emptyView()
 const span=60,count=Math.ceil(all.length/span)
 nodePage=Math.max(0,Math.min(nodePage,count-1))
 const pager=count<2?'':'<div class="w-actions probe-pager">'+(nodePage?mini('nodes-prev','上一页'):'')+'第 '+(nodePage+1)+' / '+count+' 页，共 '+all.length+' 个'+(nodePage<count-1?mini('nodes-next','下一页'):'')+'</div>'
 const rows=all.slice(nodePage*span,nodePage*span+span).map(({tag,node,source,index:n})=>{
  const rec=measured.get(tag)
  const recent=rec&&Math.max(...Object.values(rec).map(r=>r.measuredAt))
  const info=[node.detour?'前置代理 · '+node.detour:'',udpChecks.get(tag),rates.has(tag)?'↓ '+rates.get(tag):'',uploads.has(tag)?'↑ '+uploads.get(tag):'',recent?new Date(recent).toLocaleTimeString('zh-CN',{hour12:false}):''].filter(Boolean).join(' · ')
  const reading=listDelay(tag)
  const test=reading?'<button type="button" data-act="test:'+n+'" class="work-btn" aria-label="单测延迟 · '+esc(reading.title)+'" title="'+esc(delayLabel(tag))+'">'+reading.html+'</button>':mini('test:'+n,delayLabel(tag)||'测延迟')
  return `<div class="w-split node-row ${tag===model.picked&&!model.auto&&!model.dynamic?'chosen':''}"><button data-act="pick:${n}" class="node-pick">${i(tag===model.picked&&!model.auto&&!model.dynamic?'circle-check':'circle',18)}<span><b>${esc(tag)}</b><small>${esc(InfinCodec.protocolName(node))} · ${esc(source)}</small>${info?'<small>'+esc(info)+'</small>':''}</span></button><div class="w-actions">${test}${mini('measure:'+n,rec?'测速详情':'测速')}${mini('edit:'+n,'编辑')}${mini('share:'+n,'分享')}${mini('delete:'+n,'删除','','danger')}</div></div>`
 }).join('')
 return pager+rows+pager
}
function nodesPage(){
 const options=model.profiles.map((p,j)=>`<option ${j===groupFilter?'selected':''} value="${j}">${esc(p.name)}</option>`).join('')
 return snippet('代理节点 · '+list().length,`<div class="w-tools"><input id="node-filter" value="${esc(filter)}" placeholder="名称、协议或服务器" aria-label="搜索节点"><select id="profile-filter" aria-label="分组"><option value="-1">全部分组</option>${options}</select>${mini('sort',sortLatency?'恢复顺序':'按延迟排序','arrow-up-down')}${mini('test-all','批量测延迟','gauge')}${mini('measure-all','批量测速')}</div>
 <div class="w-actions probe-rail"><span id="probe-network">${esc(networkHint())}</span>${mini('direct-test','直连对照')}${mini('delay-settings','延迟设置')}${mini('probe-settings','传输设置')}</div>
 <div id="w-probe-status" role="status">${probeStatus()}</div><div id="w-nodes">${nodeRows()}</div>`+note('可在代理关闭时独立测试。批量测试涵盖筛选结果的所有页。点击测速详情可查 UDP、上传、下载和分阶段耗时。')+note(probeTimingHelp+'按延迟排序时使用首响。'),mini('add','添加')+mini('config-groups','导入整份配置')+mini('import','导入节点','plus','primary'))
}
function networkHint(){
 const target=delayTarget()
 return (stat.network?'网络 '+stat.network.slice(0,6):'网络未识别')+' · '+(stat.running?'使用运行中的内核':'独立测速')+' · '+new URL(target.url).host+' · 超时 '+target.timeoutMS+' ms'
}
function refreshNodes(){
 if(typeof studioEnabled==='function'&&studioEnabled()&&tab===3&&!studioProfilesOpen())studioGroupRefresh()
 const box=$('#w-nodes'),status=$('#w-probe-status'),stats=$('#w-stats')
 if(box)box.innerHTML=nodeRows()
 if(status)status.innerHTML=probeStatus()
 if(stats)stats.innerHTML=stats.rendered=statusPanel()
}
async function pickNode(n){
 const r=list()[n];if(!r)return
 const smartName=selectedSmart(model)
 if(smartName){
  const manual=()=>selectManual(r)
  if(stat.running&&!dirty){
   const groups=(await api('strategies')).groups||[]
   const group=groups.find(g=>g.type==='smart'&&g.tag===smartName)
   const member=group?.members.find(n=>n.name===r.tag)
   if(member)return smartControl(group,member,manual)
  }
  return confirmAction('退出 Smart？','默认策略将改为手动选择「'+r.tag+'」。如需临时固定，请先应用 Smart 配置，再到策略组调整。',manual,'改为手动')
 }
 return selectManual(r)
}
async function selectManual(r){
 if(!list().some(n=>n.tag===r.tag))issue('节点已更新，请重新选择。')
 if(stat.running&&(model.dynamic||model.auto))dirty=true
 if(stat.running&&!dirty){
  if(serverMode)await serverSelect('PROXY',r.tag,{...model,picked:r.tag,auto:false,dynamic:''})
  else await api('select',{group:'PROXY',name:r.tag},'PUT')
 }
 model.picked=r.tag;model.auto=false;model.dynamic=''
 save();say(stat.running?(dirty?'已设为默认节点，请应用更改':'运行节点已切换'):'已设为默认节点');render()
}
function groupPage(){
 return snippet('PROXY · 高级设置',`<form id="strategy">
 <label class="w-field"><span>选择方式</span><select name="kind"><option value="manual">手动选择</option><option value="auto" ${model.auto?'selected':''}>自动优选 · URLTest</option>${Object.entries(dynamicLabels).map(([v,n])=>'<option value="'+v+'" '+(model.dynamic===v?'selected':'')+'>'+n+'</option>').join('')}</select></label>
 <label class="w-field"><span>手动出口</span><select name="picked">${[...proxyGroups(model),...list()].map(r=>`<option value="${esc(r.tag)}" ${r.tag===model.picked?'selected':''}>${esc(r.tag)}${r.type==='smart'?' · Smart':r.type==='selector'?' · 手动组':''}</option>`).join('')}</select></label>
 <div class="w-pair">${input('interval','检测间隔（秒）',model.interval,'type="number" min="30" max="86400" required')}
 ${input('tolerance','切换容差（毫秒）',model.tolerance,'type="number" min="0" max="10000" required')}</div>
 <div id="smart-weight"></div>
 ${checked('probe','对其余动态组开启定时检测',model.probe)}
 ${note('此开关控制未单独设置检测方式的 Smart、故障转移和负载均衡组。每组的定时、按需、首次使用前检测及 URLTest 独立生效。默认访问 gstatic。Smart 超过 12 个节点时分批复测。')}
 ${model.smartProbe?'<details><summary>Smart 测速地址与超时</summary>'+smartProbeDetails(model.smartProbe)+checked('resetSmartProbe','清除自定义测速设置，恢复 gstatic 和默认超时')+'</details>':''}
 <details class="w-smart-explain"><summary tabindex="0">Smart 如何选路</summary>
 ${note(probeTimingHelp)}
 ${note('Smart 分站点记录 TCP 和 UDP 的表现，优先保持出口稳定。同一服务的关联域名、命中本地 ASN 表的同网络 IP 会共享部分经验。TCP 建连缓慢时会尝试备用线路，已经发出的请求不会重放。')}
 ${note('选路记录只保存在内存中，重启后清空。临时固定或避开仅影响本组的新连接，不会写入配置或备份。')}
 ${note('Smart 记录 TCP 首个 MiB 的下载耗时。持续变慢时会为新连接尝试其他线路，若多条线路都慢，会降低对原节点的影响。有样本时，Smart 会参考上游 TCP 重传或 QUIC 会话判丢，分值越低越好。QUIC 统计近两分钟内需确认的传输包，至少 64 包才计分。多条连接可共用一个会话，不能据此判断单个网站的丢包率。')}
 </details>
 ${note('迁移 Smart、故障转移和轮询请导出 infin 运行方案。单独导出 sing-box JSON 只保留手动选择组。')}
 <button class="work-btn primary">保存策略</button></form>`)
}


function fmt(bytes){
 let x=Number(bytes)||0,j=0
 while(x>=1024&&j<4){x/=1024;j++}
 return (j?x.toFixed(x<10?2:1):Math.round(x))+' '+['B','KB','MB','GB','TB'][j]
}
const liveTag=()=>readIssues.proxies?'暂不可用':model.dynamic&&!dirty?dynamicLabels[model.dynamic]:runtime.PROXY?.now==='AUTO'?runtime.AUTO?.now||'自动优选':runtime.PROXY?.now||''
const liveRows=()=>Array.isArray(traffic.connections)?traffic.connections:[]
function session(){
 if(serverMode)return serverSession()
 const title=hosted?(connected?(stat.running?'运行中':stat.available?'已停止':'未找到 sing-box'):'本机服务未连接'):'离线配置'
 const detail=stat.running?`PID ${stat.pid} · 127.0.0.1:${stat.port||'—'}`:connected?(stat.version?'sing-box '+stat.version:'查看内核管理或使用 --core 指定路径'):'可导入、编辑和导出，不会接管网络'
 const state=`<div class="w-runtime"><div class="w-grow"><b><span class="w-led ${stat.running?'running':''}"></span>${esc(title)}</b><small>${esc(detail)}</small></div>`
 const action=hosted?(connected?(!stat.available?mini('goto:11','内核管理','cpu','primary'):stat.running?mini('stop','停止','power','danger')+mini('start',dirty?'应用更改':'重新启动','refresh-cw','primary'):mini('start','启动','play','primary')):mini('help','连接说明','circle-help')):mini('help','如何运行','circle-help')
 return state+`<div class="w-actions">${action}</div></div>`+(stat.running&&dirty?note('当前编辑内容与运行配置可能不同，点击「应用更改」后生效。'):'')
}
function overview(){
 if(serverMode)return serverOverview()
 if(desktop)return deskOverview()
 const all=list(),count=model.profiles.length
 const group=`<div class="w-pref"><span>出站模式</span><div class="w-modes">${['规则','全局','直连'].map((v,k)=>mini('mode:'+k,v,'',model.mode===k?'selected':'')).join('')}</div></div>
 ${policyRows()}
 <div class="w-pref"><span>本地监听</span>${mini('goto:7','127.0.0.1:'+Number(model.policy.port),'network')}</div>
 <div class="w-pref"><span>DNS</span>${mini('goto:6',model.policy.smartDNS?'智能分流':model.policy.dnsProfile?'已导入覆盖':model.policy.dnsType==='local'?'系统解析':model.policy.dnsType.toUpperCase(),'server')}</div>
 <div class="w-pref"><span>分流规则</span>${mini('goto:5',model.policy.rules.filter(x=>x.enabled).length+' 条','route')}</div>`
 const explainer=hosted?'只有当前服务启动的内核会显示在这里。':'启动本机控制台后，可在这里查看真实连接。'
 return `<div class="w-stack"><section class="w-block" id="w-session">${session()}</section>
 <div class="w-dashboard"><div class="w-stack">${snippet('订阅与节点',all.length?`<div class="w-counters"><button data-act="goto:2"><small>分组</small><b>${count}</b></button><button data-act="goto:1"><small>已启用节点</small><b>${all.length}</b></button><button data-act="goto:1"><small>有延迟结果</small><b>${[...delays.values()].filter(Number.isFinite).length}</b></button></div>`:emptyView(),all.length?mini('import','导入','plus'):'')}
 ${snippet('运行流量','<div id="w-live">'+runtimeBody()+'</div>',mini('goto:4','查看连接','activity'))}
 ${snippet('最近操作',events.length?events.slice(0,4).map(([t,msg])=>`<div class="w-event"><time>${esc(t)}</time>${esc(msg)}</div>`).join(''):note(explainer),mini('goto:8','日志','scroll-text'))}</div>
 <div class="w-stack">${snippet('配置概览',group)}${snippet('本机存储',note(lockKey?'本地自动加密保存已启用。':vaultBlob?'本机已有加密工作区，请解锁或使用当前临时会话。':'临时会话。刷新或关闭页面会丢失尚未另存的配置。')+`<div class="w-actions">${mini('goto:10','备份管理','lock-keyhole')}${!lockKey?mini(vaultBlob?'unlock':'enable',vaultBlob?'解锁':'启用保存'):''}</div>`)}</div></div></div>`
}
function runtimeBody(){
 if(readIssues.status||readIssues.connections)return note(readIssues.status?'暂时无法确认内核状态，将自动重试。':'实时流量暂时无法读取，将自动重试。')
 if(desktop)return deskTraffic()
 if(!stat.running)return `<div class="w-idle">${i('activity',26)}${note('内核尚未运行，没有实时数据。')}</div>`
 const spark=values=>{
  const scale=Math.max(...historyDown,...historyUp,1024)
  return values.map((n,k)=>`${(60-values.length+k)*10},${84-80*n/scale}`).join(' ')
 }
 return `<div class="w-counters">${[['下载',fmt(historyDown.at(-1))+'/s'],['上传',fmt(historyUp.at(-1))+'/s'],['活跃连接',liveRows().length]].map(([title,value])=>`<div><small>${title}</small><b>${value}</b></div>`).join('')}</div>
 <svg width="100%" height="94" viewBox="0 0 590 86" preserveAspectRatio="none" aria-label="最近 60 次采样"><path d="M0 4H590M0 44H590M0 84H590" stroke="var(--line)"/><polyline points="${spark(historyDown)}" stroke="var(--blue)" fill="none" stroke-width="1.8"/><polyline points="${spark(historyUp)}" stroke="var(--teal)" fill="none" stroke-width="1.8"/></svg>
 ${note('累计下载 '+fmt(traffic.downloadTotal)+' · 上传 '+fmt(traffic.uploadTotal)+' · 策略组 '+(liveTag()||'—'))}`
}
let connectionFilter=''
// Use the same redacted fields for both rendering and search. A match against
// the original private SOCKS rule could otherwise reveal parts of its token.
function connectionLabel(value){
 if(typeof value!=='string')return ''
 if(value.length>1024||/[@?\\\x00-\x1f\x7f]|[a-z0-9_-]{32}|:\/\/|%3a%2f%2f|infin-|auth[_-]?user|authorization|token|passw(?:ord|d)|secret|uuid|cookie|key\s*[:=]|bearer\s/i.test(value))return '已隐藏'
 return value
}
function connectionRows(){
 const all=[],term=connectionFilter.trim().toLowerCase()
 const past=typeof endedRows!=='undefined'&&endedRows!==null
 if(!past&&(readIssues.status||readIssues.connections))return note('实时连接暂时无法读取，将自动重试。')
 for(const r of past?endedRows:liveRows()){
  if(!r||typeof r!=='object')continue
  const m=r.metadata||{}
  const tun=/^tun\/(?:infin-tun-web|tun-in)$/i.test(m.type||'')
  const internal=(!tun&&/\/infin-/i.test(m.type))||/auth[_-]?user|infin-/i.test(r.rule)
  const rule=internal?'内部转接':/^final$/i.test(r.rule)?'FINAL · 未命中其他规则':connectionLabel(r.rule)
  const chain=Array.isArray(r.chains)?r.chains.slice(-48).reverse().map(connectionLabel).filter(Boolean).join(' → '):''
  const nameOfProcess=typeof flowProcess==='function'?flowProcess(r):connectionLabel(m.process)
  const winner=typeof verifiedExit==='function'?verifiedExit(r):''
  const detail=[connectionLabel(m.network),tun?'TUN':'',nameOfProcess,rule,chain+(winner?' → '+winner:''),past?when(r.closedAt):''].filter(Boolean).join(' · ')
  const ip=connectionLabel(m.destinationIP),name=connectionLabel(m.host)||ip||'—'
  const port=/^\d{1,5}$/.test(m.destinationPort)?':'+m.destinationPort:''
  const host=port&&name.includes(':')&&!name.startsWith('[')?'['+name+']':name
  const dns=typeof flowDNS==='function'?flowDNS(r):null
  if(term&&![host+port,ip,detail,dns?.label,dns?.facts.flat().join(' ')].join(' ').toLowerCase().includes(term))continue
  all.push({r,host,port,detail,dns})
  if(all.length>400)break
 }
 const hint=!past&&traffic.tunIssue?note('近期 TUN 错误 · '+connectionLabel(traffic.tunIssue)):''
 return hint+(all.slice(0,400).map(({r,host,port,detail,dns})=>{
  const close=typeof r.id==='string'&&/^[a-zA-Z0-9_-]{1,128}$/.test(r.id)?mini('flow-detail:'+r.id,'详情')+(past?'':mini('close:'+r.id,'断开','','danger')):''
  const badge=dns?'<span class="w-flow-dns'+(dns.quiet?' quiet':'')+'">'+esc(dns.label)+'</span>':''
  return `<div class="w-split"><div class="w-grow"><div class="w-flow-target"><b>${esc(host+port)}</b>${badge}</div><small>${esc(detail)}</small></div><span>↓ ${fmt(r.download)}　↑ ${fmt(r.upload)}</span>${close}</div>`
 }).join('')+(all.length>400?note('显示前 400 条，请缩小筛选范围。'):'')||note(stat.running?'暂无匹配的连接。':'尚未启动本机内核。'))
}
function configPage(){
 let body
 try{
  const config=currentModel(),labels=['规则','全局','直连']
  const masked=JSON.stringify(config,(k,v)=>/(password|uuid|key|token|secret|authorization|client_id|short_id|headers|username|auth_str|private|path|certificate|session|psk|plugin_opts|url|service_name|early_data|auth|ticket)/i.test(k)?'••••••':v,2)
  body=note('当前模式为'+labels[model.mode]+'，预览隐藏常见凭据。导出配置给独立 sing-box，导出运行方案给 infin（保留 Smart、故障转移和轮询）。两者都含明文凭据。')+`<pre class="w-source">${esc(masked)}</pre>`
 }catch(e){body=note(problem(e))}
 return strategyConfigPanel()+modulePanel()+(serverMode?'':snippet('HTTP 调试与脚本',note('HTTP 可测试脚本和改写。HTTPS 仅处理你授权的域名，支持有限的调试头规则。'),mini('lab',stat.lab?'调试运行中':'HTTP 调试')+mini('https-debug',stat.httpsDebug?'查看 HTTPS 调试':'HTTPS 调试')))+snippet('sing-box JSON',body,mini('check','内核校验','check')+mini('runtime-export','导出运行方案','download')+mini('export','导出配置','download','primary'))
}
function backupPage(){
 if(serverMode)return serverBackup()
 if(desktop)return deskBackup()
 return `<div class="w-stack">${snippet('本机加密保存',note('默认只在内存中编辑。开启后，当前浏览器在相同地址和端口下可解锁本地配置。命令行请固定 --port。清除站点数据或更换浏览器会失去本地副本。')+
 `<div class="w-actions">${vaultBlob?(lockKey?mini('lock','锁定配置','lock-keyhole'):mini('unlock','解锁','lock-keyhole','primary')):''}${!vaultBlob||lockKey?mini('enable',lockKey?'更换密码':'启用加密保存'):''}${vaultBlob?mini('forget','清除本地保存','','danger'):''}</div>`)}
 ${snippet('加密备份',note('AES-GCM 加密，使用密码解锁。导入备份仅替换编辑内容，不会自动安装服务或改变网络。')+`<div class="w-actions">${mini('backup','导出备份','download')}${mini('restore','恢复备份','upload')}</div>`)}</div>`
}
let latestStatus='',queryingRelease=false
async function checkVersion(){
 if(!token)return showHelp()
 if(queryingRelease)return
 queryingRelease=true;latestStatus='正在读取 GitHub 官方发布信息…';render()
 try{
  const json=await api('release')
  if(!/^v\d+\.\d+\.\d+$/.test(json.tag_name)||json.prerelease||json.draft)issue('未能识别官方稳定版。')
  const version=json.tag_name.slice(1)
  latestStatus='GitHub 最新稳定版 '+version+'。'+(stat.version===version?(stat.enhanced?'增强版使用相同的上游版本，功能有差异。':'当前版本与官方一致。'):!version.startsWith('1.14.')?'当前受管模式仅支持 1.14.x。':'此操作仅检查版本。')
 }catch{latestStatus='未能从 GitHub 读取版本。请检查网络或稍后重试，当前内核未变更。'}
 finally{queryingRelease=false;if(tab===11)render()}
}
function kernelPage(){
 if(serverMode)return serverKernel()
 if(desktop)return deskKernel()
 const source=stat.managed?(stat.autoUpdate?'受管 · 启动时检查更新':'受管 · 使用本地版本'):'外部程序'
 const windows=/Win/i.test(navigator.platform)
 const command=windows?'.\\infin-console.exe':'./infin-console'
 const launch=flag=>'<pre class="w-source">'+command+' --'+flag+' --port 18652 --open</pre>'
 const title=connected?(stat.available?'sing-box '+stat.version:'未找到 sing-box'):'未连接控制台'
 return '<div class="w-stack">'+snippet('当前内核','<p>'+esc(title)+'</p>'+note(connected?source:'请在本机启动 infin-console，再打开终端输出的地址。')+
  featureNotice()+(stat.updateInfo?note(stat.updateInfo):'')+(latestStatus?note(latestStatus):''),token?mini('check-version',queryingRelease?'检查中…':'检查更新','refresh-cw'):mini('help','如何运行','circle-help'))+
  snippet('受管内核',note('以下命令在控制台程序所在目录运行。先备份配置、停止内核并退出旧控制台。保留你原来的 --port 端口，以便读取相同的本机工作区。')+
   '<h3>首次安装或启动时更新</h3>'+note('使用此参数启动时会连接 GitHub，下载匹配平台的官方稳定版 1.14.x，核对发布包 SHA-256。与手动指定的 --core 互斥，不改写外部程序。')+launch('auto-update')+
   '<h3>使用已有受管内核</h3>'+launch('managed-core')+
   '<h3>切回上一版</h3>'+note('本机需要已经保留另一受管版本。回退后请先校验配置。')+launch('rollback-core'))+releasePanels()+'</div>'
}
function body(){
 if(typeof studioEnabled==='function'&&studioEnabled()){
  if(tab===0)return studioOverview()
  if(tab===2)return studioSubsPage()
  if(tab===3)return studioProfilesOpen()?studioProfilesPage():studioGroupPage()
 }
 switch(tab){
 case 0:return overview()
  case 1:return inlineWindows&&!model.profiles.length?'<div class="desk-blank">'+emptyView()+'</div>':nodesPage()
  case 2:{
   if(inlineWindows&&!model.profiles.length)return '<div class="desk-blank">'+emptyView()+'</div>'
   const hint=inlineWindows?'定时刷新在托盘运行时仍有效。配置锁定或有未保存的编辑时暂停。更新后需手动应用。':'启用的分组会合并为一个节点列表。定时刷新需要'+(nativeWindows?'保持高级编辑器打开':desktop?'保持客户端运行':'本机控制台页面保持打开')+'，编辑策略、规则、DNS 或网络时会暂停。更新不会中断当前连接，需手动应用新配置。'
   const refreshAll=!inlineWindows||model.profiles.some(p=>p.url&&p.enabled)?mini('all-refresh','刷新全部','refresh-cw'):''
   return snippet('订阅与分组',note(hint)+profileRows(),mini('resources','更新记录')+mini('config-groups','导入整份配置')+refreshAll+mini('import','导入','plus','primary'))
  }
 case 3:return strategyPage()
 case 4:return snippet(endedRows?'最近结束':'实时连接',connectionToolbar())
  case 5:case 6:case 7:return `<div class="w-stack">${tab===7&&!studioDesktop&&!serverMode?snippet('系统代理',note('由 sing-box 的 mixed 入站设置，正常停止时恢复。异常退出后请核对系统代理。')+mini('system',model.system?'已勾选，点击取消':'选择系统代理','globe',model.system?'selected':'')):''}<div id="w-policy"></div></div>`
 case 8:return `<div class="w-stack">${serverMode?'':snippet('HTTP 调试',note('检查本机测试请求、调试模块和脱敏会话。'),mini('lab-archive','调试摘要')+mini('lab',stat.lab?'调试运行中':'打开调试'))}${snippet('本机服务事件','<pre class="w-source" id="w-log">'+esc(logReport())+'</pre>')}${snippet('工作区操作',events.map(([t,msg])=>`<div class="w-event"><time>${esc(t)}</time>${esc(msg)}</div>`).join('')||note('暂无操作。'),mini('clear-log','清空操作记录'))}</div>`
 case 9:return configPage()
 case 10:return backupPage()
 case 11:return kernelPage()
 }
}
function render(){
 if(backgroundRefresh)return
 if(studioDesktop)deskRememberPage()
 document.title='infin · '+names[tab]
 const app=$('#app')
 app.className='w-root'+(drawer?' open':'')+(desktop?' desk'+(studioDesktop?' inline':deskCompact?' folded':''):'')
 const navigation=desktop?'':names.map((n,j)=>`<button class="w-nav ${tab===j?'current':''}" data-act="goto:${j}">${i(symbols[j],17)}${n}</button>`).join('')
 if(typeof studioEnabled==='function'&&studioEnabled())studioMount(app)
 else app.innerHTML=desktop?deskShell():`<nav class="w-side"><button class="w-brand" data-act="goto:0">${brandMark('work')}infin</button>${navigation}<div class="w-grow"></div><button class="w-nav" data-act="help">${i('circle-help',17)}运行说明</button></nav><button class="w-mask" aria-label="关闭菜单" data-act="menu"></button>
 <main class="w-main"><header class="w-head"><button class="w-menu ico" data-act="menu" aria-label="菜单">${i('menu')}</button><h1>${names[tab]}</h1><div class="w-grow"></div><span class="w-label">${hosted?'本机控制台':'离线编辑'} · ${lockKey?'加密保存':vaultBlob?'待解锁':'临时会话'}</span>${hosted?'':mini('demo','演示','monitor-smartphone')}${mini('theme','',isNight()?'sun':'moon','w-theme')}</header>
 <article>${vaultBlob&&!lockKey&&tab===0?`<div class="w-dirty w-unlock"><span>本机有加密存档，解锁后可继续使用原有节点和规则。</span>${mini('unlock','解锁工作区','lock-keyhole','primary')}</div>`:''}${dirty&&stat.running&&tab!==0?`<div class="w-dirty"><span>有尚未应用的配置</span>${mini('start','应用更改')}</div>`:''}${body()}</article></main>`
 if(serverMode)serverHeader()
 if(desktop)deskStorageStatus()
 const target=$('#w-policy')
 const groups=$('#w-groups')
 if(groups){
  const rows=list()
  groups.replaceChildren(InfinGroups.view(model.groups,rows.map(r=>r.tag),saveEditedGroups,model.probe,rows.map(r=>r.node)))
 }
 if(target){
  target.replaceChildren(InfinPolicy.view(model.policy,['rules','dns','network'][tab-5],[...list(),...model.groups].map(r=>r.tag),next=>{
   if(typeof studioJob!=='undefined'&&studioJob)issue('网络正在切换，稍后可保存。')
   // The tray can change access while this page stays open. Never replay
   // a hidden TUN value when saving the port or virtual adapter options.
   if(studioDesktop&&tab===7&&studioEnabled())next.tun=model.policy.tun
   const candidate=tab===5?editedRuleModel(model,next):{...model,policy:next}
   if(model.modules?.length)layeredPolicy(candidate)
   if(inlineWindows&&tab===7&&$('#desk-system'))model.system=$('#desk-system').checked
   if(typeof rememberVersion==='function'){rememberVersion(model,candidate,'调整配置之前');model.versions=candidate.versions||model.versions}
   model.groups=candidate.groups;model.policy=candidate.policy;markChanged(studioDesktop?'设置已保存':'已保存到工作区')
  },typeof studioEnabled==='function'&&studioEnabled(),tab===5?{tags:list().map(r=>r.tag),groups:model.groups}:null,serverMode))
  if(tab===5)target.querySelector('.ip-title').insertAdjacentHTML('beforeend',mini('rule-notices','命中提醒')+mini('resources','来源')+mini('versions','撤销与版本')+mini('trace-route','分流测试')+mini('config-groups','从配置添加','file-text'))
  if((tab===5||tab===6)&&model.modules?.some(m=>m.enabled)){
   const count=model.modules.filter(m=>m.enabled).length
   target.querySelector('.ip-title').insertAdjacentHTML('afterend','<div class="im-hint"><span>已启用 '+count+' 个模块，优先于下方主配置。</span>'+mini('goto:9','管理模块')+'</div>')
  }
  if(inlineWindows&&tab===7&&!studioEnabled())target.querySelector('.ip-title').insertAdjacentHTML('afterend',
   `<label class="ip-field"><span class="ip-key">系统代理<p class="ip-help">启动时接管系统代理，正常停止时恢复。异常退出后请检查系统代理。</p></span><input class="ip-switch" id="desk-system" type="checkbox" ${model.system?'checked':''}></label>`)
 }
 const strategy=$('#strategy')
 if(strategy){
  const weight=InfinGroups.priorityField(model.priority,model.evaluateBeforeUse)
  $('#smart-weight').append(weight.box)
  const kind=strategy.elements.kind
  kind.onchange=()=>{weight.box.hidden=kind.value!=='smart';strategy.elements.picked.closest('label').hidden=kind.value!=='manual'}
  kind.onchange()
  strategy.onsubmit=e=>{
   e.preventDefault()
   const d=new FormData(e.currentTarget)
   if(kind.value==='smart'){
    if(!weight.validate()){weight.control.focus();return}
    model.priority=weight.control.value.trim()
    model.evaluateBeforeUse=weight.evaluate.checked
   }
   model.dynamic=Object.hasOwn(dynamicLabels,d.get('kind'))?d.get('kind'):'';model.probe=d.has('probe');model.auto=d.get('kind')==='auto';model.picked=d.get('picked')||''
   if(d.has('resetSmartProbe'))delete model.smartProbe
   model.interval=+d.get('interval');model.tolerance=+d.get('tolerance');markChanged('策略已保存')
  }
 }
 if($('#conn-filter'))$('#conn-filter').oninput=e=>{connectionFilter=e.target.value;$('#w-conns').innerHTML=connectionRows()}
 if($('#node-filter')){
  $('#node-filter').oninput=e=>{nodePage=0;filter=e.target.value;refreshNodes()}
  $('#profile-filter').onchange=e=>{nodePage=0;groupFilter=Number(e.target.value);refreshNodes()}
 }
 if(typeof studioEnabled==='function'&&studioEnabled())studioReady()
 if(studioDesktop)deskPageReady()
}


function resetRuntime(){
 runtimeGeneration++;readIssues={}
 clearMeasurements()
 if(typeof resetFlows==='function')resetFlows()
 traffic={connections:[]};runtime={};strategyStats=[];shownStats=[];smartRevision++;lastTraffic=null;historyDown=[];historyUp=[]
}
// An old poll may be awaiting data when an apply, restart or Smart command
// completes. Discard those late replies rather than mixing generations.
async function refreshRuntime(){
 const generation=runtimeGeneration
 let next
 try{
  next=await api('status')
  if(typeof next?.running!=='boolean'||next.running&&(!Number.isSafeInteger(next.pid)||next.pid<=0))throw Error()
 }catch{
  if(generation!==runtimeGeneration||busy)return
  connected=false;resetRuntime();readIssues.status=true
  // Retain the last process identity for reconnect and comparison. Unknown
  // status must never initiate a stopped-mode test or suggest a restart.
  checkSmartDialog()
  return
 }
 if(generation!==runtimeGeneration||busy)return
 const restarted=stat.running!==next.running||stat.running&&next.pid!==stat.pid
 if(restarted)resetRuntime()
 const switched=stat.network!==undefined&&next.network!==stat.network
 stat=next
 if(stat.coreArch)InfinCodec.setCoreArch(stat.coreArch)
 if(serverMode)serverObserve(next)
 connected=true;readIssues.status=false
 void readRuleNotices()
 if(switched){if(!restarted)clearMeasurements();say('网络已切换，实时测速已重置，历史记录仍可查看。')}
 if(expireDelays()||switched||restarted)refreshNodes()
 const hint=$('#probe-network')
 if(hint)hint.textContent=networkHint()
 const progress=$('#w-probe-status')
 if(progress&&activeProbe)progress.innerHTML=probeStatus()
 checkSmartDialog()
 if(stat.running){if(+runKey!==stat.pid)dirty=true}
 else dirty=false
 const current=runtimeGeneration,rev=smartRevision,tasks=[]
 function read(key,receive,failed){
  const valid=()=>current===runtimeGeneration&&stat===next&&(key!=='strategies'||rev===smartRevision)
  tasks.push((async()=>{
   try{
    const value=await api(key)
    if(valid()){receive(value);readIssues[key]=false}
   }catch{
    if(valid()){readIssues[key]=true;failed()}
   }
  })())
 }
 if(stat.running){
  if(!inlineWindows||tab===0||tab===4)read('connections',value=>{
   if(!value||value.connections!==null&&!Array.isArray(value.connections))throw Error()
   traffic=value
   const now=Date.now()
   for(const [name,target] of [['downloadTotal',historyDown],['uploadTotal',historyUp]]){
    const rate=lastTraffic?Math.max(0,(traffic[name]-lastTraffic[name])*1000/Math.max(1,now-lastTraffic.time)):0
    target.push(rate||0);if(target.length>60)target.shift()
   }
   lastTraffic={time:now,downloadTotal:traffic.downloadTotal,uploadTotal:traffic.uploadTotal}
  },()=>{traffic={connections:[]};lastTraffic=null;historyDown=[];historyUp=[]})
  if(tab===0||tab===3||!inlineWindows&&!runtime.PROXY)read('proxies',value=>{
   if(!value?.proxies||typeof value.proxies!=='object'||Array.isArray(value.proxies))throw Error()
   runtime=value.proxies
  },()=>{runtime={}})
  if(tab===3||tab===0)read('strategies',value=>{
   if(!value||value.groups!==null&&!Array.isArray(value.groups))throw Error()
   strategyStats=value.groups||[]
  },()=>{strategyStats=[];shownStats=[];checkSmartDialog()})
 }
 if(tab===8)read('logs',value=>{
  if(!value||value.lines!==null&&!Array.isArray(value.lines))throw Error()
  logs=value.lines||[]
 },()=>{logs=[]})
 await Promise.all(tasks)
}
async function poll(){
 if(checking||!token||busy||(inlineWindows&&(!pane.visible||pane.leaving)))return
 checking=true
 const before=[stat.running,stat.pid,stat.available,connected].join()
 try{await refreshRuntime()}
 finally{checking=false}
 if(connected)void retryDelays()
 if(before!==[stat.running,stat.pid,stat.available,connected].join()&&!document.querySelector('dialog')&&(tab===0||tab===11))render()
 if(desktop)deskSync()
 if(serverMode&&tab===11)serverRefreshUpdate()
 if($('#w-session'))$('#w-session').innerHTML=session()
 if(tab===0)refreshPolicyRows()
 if($('#w-live'))$('#w-live').innerHTML=runtimeBody()
 if($('#w-conns')&&(readIssues.status||readIssues.connections||!$('#w-conns').matches(':focus-within')))$('#w-conns').innerHTML=connectionRows()
 const stats=$('#w-stats')
 if(stats&&!document.querySelector('dialog[open]')){
  const html=statusPanel()
  if(stats.rendered!==html){
   const focused=stats.contains(document.activeElement)&&document.activeElement.dataset.act
   stats.innerHTML=stats.rendered=html
   if(focused)Array.from(stats.querySelectorAll('[data-act]')).find(b=>b.dataset.act===focused)?.focus({preventScroll:true})
  }
 }
 if($('#w-log'))$('#w-log').textContent=logReport()
}
function showHelp(){
 if(serverMode)return serverHelp()
 openDialog('启动本机控制台',`<p>离线文件可导入、编辑和导出。真实启停、订阅网址更新、延迟与连接需要本机服务。</p><ol><li>解压对应平台的 infin-console 包，准备带 Clash API 的 sing-box。也可在「内核管理」查看自动安装命令。</li><li>在终端中指定内核路径，保持终端运行。</li></ol>
 <pre class="w-source">.\\infin-console.exe --core .\\sing-box.exe --port 18652 --open\n\n./infin-console --core ./sing-box --port 18652 --open</pre>
 <p>浏览器打开后导入并校验配置。离线工作区可以用加密备份迁移。控制台地址含有访问令牌，请勿分享。关闭网页不会停止内核。</p>`)
}
async function apply(kind){
 if(readIssues.status)issue('暂时无法确认内核状态，请稍后重试。')
 if(!token)return showHelp()
 const config=currentModel(),plans=selectionPlan(),probe=model.probe
 const startRev=rev,startPID=stat.running?stat.pid:0
 const hasTun=config.inbounds.some(x=>x.type==='tun')
 const sys=config.inbounds.some(x=>x.set_system_proxy)
 const execute=async()=>{
  if(busy)issue('正在处理上一个请求。')
  if(serverMode&&(startRev!==rev||startPID!==(stat.running?stat.pid:0)))issue('配置或运行状态已变化，请重新确认。')
  busy=true
  try{
   const pid=stat.pid
   let result
   if(kind==='start'&&inlineWindows&&nativeWindows&&deskWinReady&&!vaultBlob&&!lockKey){
    if(startRev!==rev||(stat.running?pid:0)!==startPID||readIssues.status)issue('配置或运行状态已变化，请重新确认。')
    const record=deskWindowsRecord()
    if(!record.runtime||JSON.stringify(record.runtime.config)!==JSON.stringify(config)||JSON.stringify(record.runtime.plans)!==JSON.stringify(plans))issue('配置已变化，请重新确认。')
    result=await deskQueueWindows(startRev,()=>api('desktop/apply',{record,expectedPID:startPID,startStopped:!startPID,allowTun:hasTun,allowSystemProxy:sys}))
    if(!result?.running||!result.pid)issue('未确认启动结果，请刷新状态。')
    if(startRev===rev)deskWriteError=false
   }else{
    result=await api(kind,{config,plans,probe,allowTun:hasTun,allowSystemProxy:sys,...(kind==='start'&&stat.running&&pid?{expectedPID:pid}:{})})
   }
   if(kind==='start'){
    resetRuntime();stat=result;runKey=String(stat.pid);dirty=false
    try{dirty=probe!==model.probe||JSON.stringify(plans)!==JSON.stringify(selectionPlan())||JSON.stringify(config)!==JSON.stringify(currentModel())}catch{dirty=true}
   }
   say(kind==='check'?'sing-box 配置校验通过':pid&&pid===result.pid?'规则已更新，已建立的连接继续使用原出口':'内核已启动并应用配置')
   render()
  }finally{busy=false;poll()}
 }
 if(kind==='check'&&!sys&&!hasTun)return execute()
 const start=kind==='start'
 openDialog(start?'启动并应用配置':'校验配置',`<p>${start?stat.running?stat.enhanced?'仅更改兼容路由规则时可保留连接。其他情况会重启内核并中断连接。':'重启将中断当前连接。':'启动后将按照当前配置处理流量。':'仅检查配置，不启动网络监听。'}</p>
 ${note('混合端口 127.0.0.1:'+model.policy.port+' · '+['规则','全局','直连'][model.mode])}
 ${hasTun?checked('tun','确认配置含 TUN。运行时会修改系统路由，可能需要管理员权限。'):''}
 ${sys?checked('sys','确认配置含系统代理。运行时会更改系统代理，异常退出后请核对设置。'):''}
 ${start&&config.route.rule_set?.length?note('本次将下载远程规则集。请确认来源可信，更新频率按规则集设置执行。'):''}
 ${start&&plans.some(p=>p.evaluateBeforeUse)?note('首次选路前会通过节点测速。若全部测速失败，该次连接将失败。'):''}
 ${start&&(model.auto||probe&&plans.length||plans.some(p=>p.scheduled||p.onDemand||p.evaluateBeforeUse)||model.groups.some(g=>g.type==='urltest'))?note('自动检测默认通过节点访问 gstatic。部分组在启动时立即检测，详见策略组设置。'):''}
 ${start&&plans.some(p=>p.smartProbe)?smartProbeDetails(model.smartProbe):''}`,async d=>{
  if((hasTun&&!d.has('tun'))||(sys&&!d.has('sys')))issue('请确认已了解所选网络设置的影响。')
  await execute()
 },start?'确认启动':'确认校验')
}
async function dispatch(code){
 const [action,arg]=code.split(':'),j=Number(arg)
 if(serverMode&&action==='server-logout')return serverLogout()
 if(serverMode&&action==='server-retry')return serverRetry()
 if(serverMode&&action==='server-update')return serverUpdateAction(arg)
 const p=model.profiles[j]
 if(action.startsWith('mod-'))return moduleAction(action,j)
 if(action.startsWith('sp-'))return studioProfilesAction(action,arg)
 if(action.startsWith('sg-'))return studioGroupAction(code)
 if(action.startsWith('sub-'))return studioSubsAction(code)
 if(action.startsWith('st-'))return studioAction(action,arg)
 switch(action){
 case 'fold':deskCompact=!deskCompact;$('#app').classList.toggle('folded',deskCompact);localWrite('infin.desktop.folded',deskCompact?'1':'');break
  case 'reconnect':await poll();if(!connected)say(inlineWindows?'本机服务未响应。将自动重试，若一直无法恢复，请导出备份后从托盘退出并重新打开。':'重新连接失败，请重新启动 infin。');break
 case 'path-group':{
  const tag=overviewPolicies()[j]?.tag
  if(!tag)break
  tab=3;drawer=false;render();window.scrollTo(0,0);revealPolicyGroup(tag);poll();break
 }
 case 'goto':tab=j;drawer=false;render();window.scrollTo(0,0);poll();break
 case 'menu':drawer=!drawer;$('#app').classList.toggle('open',drawer);break
 case 'theme':
  document.body.classList.toggle('dark')
  localWrite(uiKey,isNight()?'dark':'light')
  updateIcon()
  document.querySelector('.w-theme').innerHTML=i(isNight()?'sun':'moon',18)
  if(inlineWindows)deskTitleTheme()
  break
 case 'demo':window.open(location.pathname+'?demo=1','_blank','noopener,noreferrer');break
 case 'help':showHelp();break
 case 'check-version':await checkVersion();break
 case 'enable':case 'unlock':case 'backup':case 'restore':protectDialog(action);break
 case 'auto-local':deskDisablePassword();break
 case 'lock':
  if(lockKey){
   const blob=await protect(lockKey,salt,model)
   if(desktop)await deskVault(blob)
   else if(!localWrite(vaultKey,blob))issue('无法保存，保留当前工作区。')
   vaultBlob=blob;rev++;lockKey=null;salt=null;model=blank();tab=0
   void readRuleNotices()
   if(studioDesktop)deskResetPages()
   filter='';groupFilter=-1;connectionFilter='';events=[];clearMeasurements();lastFetch.clear()
   say('已锁定编辑内容，运行中的内核不受影响');render()
  }break
 case 'forget':confirmAction('清除本机副本','清除后只能使用已导出的备份恢复。当前正在编辑的内容会留在内存中。'+(desktop?'本次打开期间将暂停自动保存。':''),async()=>{
  if(desktop)await deskVault('')
  else if(!localWrite(vaultKey,''))issue('无法清除，请核对浏览器设置。')
  rev++;lockKey=null;salt=null;vaultBlob='';render()
 },'清除');break
 case 'mode':
  if(typeof studioEnabled==='function'&&studioEnabled())studioSwitchMode(j)
  else model.mode=j
  markChanged('出站模式已保存');break
 case 'tun':model.policy.tun=!model.policy.tun;markChanged('TUN 设置已保存，启动内核时生效');break
 case 'system':model.system=!model.system;markChanged('系统代理设置已保存，启动内核时生效');break
 case 'import':if(typeof studioEnabled==='function'&&studioEnabled())return studioSubsAction('sub-new:url');importDialog();break
 case 'profile':editProfile(j);break
 case 'refresh':await refresh(p);break
 case 'doh-refresh':{
  const button=$('[data-act="doh-refresh:'+j+'"]'),box=button?.closest('.w-dns-retry')
  if(!box||!p?.url||refreshing.has(p))break
  button.disabled=true
  try{await refresh(p,false,{origin:box.dataset.origin,remember:box.querySelector('input').checked})}
  finally{button.disabled=false}
  break
 }
 case 'all-refresh':{
  const online=model.profiles.filter(p=>p.url&&p.enabled)
  if(!online.length)issue('没有已启用的网址订阅。')
  for(const p of online)await refresh(p)
  break
 }
 case 'remove':confirmAction('移除分组','将移除该分组及其所有节点。',()=>{
  if(model.profiles[j]!==p)issue('该订阅已变化，请重新打开。')
  const candidate=checkedSourceProfiles(model.profiles.filter(old=>old!==p))
  rememberVersion(model,candidate,'移除分组之前')
  model=candidate;groupFilter=-1;lastFetch.delete(p);markChanged('已移除分组',true)
 },'移除');break
 case 'rule-refresh':await refreshRuleSet(model.policy.ruleSets[j]);break
 case 'reset-source':confirmAction('还原远程节点','重新读取该订阅并清除本组的本机覆盖。读取失败时不作修改。',async()=>{if(model.profiles[j]===p)await refresh(p,false,null,true)},'还原');break
 case 'lab-archive':showLabArchive();break
 case 'lab':await labDialog();break
 case 'gateway':await gatewayDialog();break
 case 'mesh':await meshDialog();break
 case 'https-debug':await httpsDebugDialog();break
 case 'dns-check':dnsCheckDialog(p);break
 case 'dns-leak':dnsLeakDialog();break
 case 'resources':await showResourceStatus();break
 case 'versions':showVersions();break
 case 'config-groups':strategyImport();break
 case 'rule-notices':showRuleNotices();break
 case 'trace-route':showRouteTrace();break
 case 'add-smart':quickSmart();break
 case 'smart-fold':case 'smart-page':smartPanelAction(code);break
 case 'smart-auto':say('Smart 已启用自动选路，会按站点和协议选择节点。');break
 case 'smart-use':await useStrategyChoice(-1,decodeURIComponent(arg));break
 case 'smart-test':probeSmartGroup(decodeURIComponent(arg));break
 case 'smart-more':probeSmartGroup(decodeURIComponent(arg),true);break
 case 'subnet-choose':case 'subnet-auto':adjustSubnet(j,action==='subnet-auto');break
 case 'group-choose':await useStrategyChoice(j,$('#route-choice-'+j)?.value);break
 case 'smart-control':case 'smart-reset':case 'smart-log':case 'smart-explain':{
   const g=shownStats[j]
   if(!g||!stat.running||g.type!=='smart'&&!['smart-control','smart-reset'].includes(action))issue('当前策略组不可用，请刷新后重试。')
   if(action==='smart-log')showDecisions(g)
   else if(action==='smart-explain')showSmartExplain(g)
   else if(action==='smart-reset')resetSmart(g)
   else smartControl(g,g.members[Number(code.split(':')[2])])
   break
  }
  case 'pick':await pickNode(j);break
 case 'test':await requestProbe('delay',[list()[j]]);break
 case 'test-all':requestProbe('delay',visibleNodes(),true);break
 case 'speed':requestProbe('bandwidth',[list()[j]]);break
 case 'speed-all':requestProbe('bandwidth',visibleNodes(),true);break
 case 'measure':transferMenu(list()[j]);break
 case 'measure-all':transferMenu();break
 case 'probe-abort':abortProbe();break
 case 'direct-test':directMenu();break
 case 'probe-settings':setupProbes();break
 case 'delay-settings':sgDelaySettings();break
 case 'nodes-prev':case 'nodes-next':nodePage+=action==='nodes-next'?1:-1;refreshNodes();$('#w-nodes')?.scrollIntoView({block:'start'});break
 case 'probe-stop':stopProbes(false);break
 case 'sort':sortLatency=!sortLatency;render();break
 case 'add':editNode(-1);break
 case 'edit':editNode(j);break
 case 'share':showShare(j);break
 case 'delete':{
  const r=list()[j],profile=model.profiles[r.j],node=profile.nodes[r.k]
  confirmAction('删除节点','移除 '+r.tag+'？远程源刷新后可能重新出现。',()=>{
   if(model.profiles[r.j]!==profile||profile.nodes[r.k]!==node)issue('该节点已变化，请重新打开。')
   const next={...profile,nodes:profile.nodes.filter(n=>n!==node)}
   if(next.overrides)next.overrides=next.overrides.filter(o=>o.node.tag!==node.tag)
   model=checkedSourceProfile(profile,next)
   markChanged('已删除节点',true)
  },'删除');break
 }
 case 'start':case 'check':
  if(desktop&&vaultBlob&&!lockKey)return protectDialog('unlock')
  if(desktop&&action==='start'&&!list().length&&model.mode!==2)return importDialog()
  await apply(action);break
 case 'runtime-export':{
  const runtimeFile={format:'infin-runtime-v1',config:currentModel(),plans:selectionPlan(),probe:model.probe}
  confirmAction('导出 infin 运行方案',(runtimeFile.plans.some(InfinGroups.limited)?'含实测出口限制，须使用支持此功能的 infin 运行。':'可用 infin-console --profile 运行。')+'保存当前节点、路由与动态策略快照，含明文凭据，请勿分享。不会导出订阅刷新任务。',()=>download('infin-runtime.json',JSON.stringify(runtimeFile,null,2)),'导出');break
 }
 case 'export':{
  if(selectionPlan().some(InfinGroups.limited))issue('原生 sing-box JSON 不支持实测出口地区限制。请导出 infin 运行方案或策略文件。')
  const conf=currentModel()
  confirmAction('导出明文配置',(selectionPlan().length?'动态策略将在独立核心中变为手动选择。':'')+'含完整连接凭据。运行此文件时会启用其中的监听和路由，请勿公开分享。'+(model.system||model.policy.tun?'当前包含系统代理或 TUN。':''),()=>download('infin-config.json',JSON.stringify(conf,null,2)),'导出');break
 }
 case 'stop':{
  const expectedPID=stat.running?stat.pid:0
  confirmAction('停止内核',serverMode?'停止服务器代理并取消下次自动恢复。编辑内容仍会保留。':desktop?'当前代理连接将断开。':'当前控制台管理的连接将断开。',async()=>{
   stat=await api('stop',serverMode?{expectedPID}:{});resetRuntime();runKey='';dirty=false;say('内核已停止');render()
  },'停止');break
 }
 case 'playback':playbackDialog();break
 case 'flow-stats':await showMeter();break
 case 'flow-detail':inspectConnection(arg);break
 case 'flow-history':await pastConnections();break
 case 'flow-live':resetFlows();render();poll();break
 case 'flow-clear':confirmAction('清除已结束的连接','清空本次内核的最近连接及对应决策详情。正在传输的连接和流量合计将保留。',async()=>{await api('history',null,'DELETE');await pastConnections();say('最近结束的连接记录已清除。')},'清除');break
 case 'close':if(readIssues.status||readIssues.connections||!liveRows().some(r=>r.id===arg))issue('连接列表已变化，请刷新后重试。');await api('connections/'+encodeURIComponent(arg),null,'DELETE');say('已断开连接');await poll();break
 case 'clear-log':events=[];render();break
 }
}
let scheduleActive=false
async function schedule(limit=Infinity){
 if(serverMode&&serverBlocked())return
 if(scheduleActive||!token||refreshing.size||(!inlineWindows&&(document.querySelector('dialog[open]')||busy)))return
 scheduleActive=true
 try{
  const ready=()=>!busy&&!refreshing.size&&(studioDesktop?!(deskEditing()||pane.pending||deskSaving||deskWriteError):
   !document.querySelector('dialog[open],.ig-editor:not(:empty),.ip-editor:not(:empty),.ip-set-editor:not(:empty)')&&![3,6,7].includes(tab))
  for(const p of model.profiles){
   if(!ready())return
   if(deskScheduled(p)&&Date.now()>=nextSourceCheck(p)){await refresh(p,true);if(--limit<=0)return}
  }
  for(const set of model.policy.ruleSets){
   if(!ready())return
   if(scheduledSet(set)&&Date.now()>=nextSourceCheck(set)){await refreshRuleSet(set,true);if(--limit<=0)return}
  }
  for(const item of model.modules||[]){
   if(!ready())return
   if(scheduledModule(item)&&Date.now()>=nextSourceCheck(item)){await refreshModule(item);if(--limit<=0)return}
  }
 }finally{scheduleActive=false}
}
async function init(){
 if(hosted){
  const t=serverMode?null:new URLSearchParams(location.hash.slice(1)).get('token')
  if(t&&/^[a-f0-9]{64}$/.test(t)){
   token=t
   history.replaceState(null,'',location.pathname+(desktop?'?desktop=1':''))
   try{sessionStorage.setItem('infin-session',token)}catch{}
  }else if(!serverMode)try{token=sessionStorage.getItem('infin-session')||''}catch{}
 }
 document.body.dataset.device='workspace'
 document.body.classList.toggle('dark',storeGet(uiKey)==='dark')
 model=blank()
 if(serverMode){
  await serverAuthenticate()
 }else if(desktop){
  document.title='infin'
  document.body.classList.add('desktop-app')
  if(typeof studioEnabled==='function'&&studioEnabled()){
   document.body.classList.add('studio')
   if(!storeGet(uiKey))document.body.classList.toggle('dark',matchMedia('(prefers-color-scheme:dark)').matches)
  }
  deskCompact=!studioDesktop&&storeGet('infin.desktop.folded')==='1'
  tab=deskInitialTab()
  if(studioDesktop&&tab===1)tab=3
  if(inlineWindows){deskBridge();deskTitleTheme()}
  if(portableDesktop)deskPlatformBridge()
  $('#app').innerHTML='<div class="w-empty">正在启动 infin…</div>'
  while(!connected){
   try{
    stat=await api('status')
    if(stat.ok!==true||typeof stat.running!=='boolean'||typeof stat.available!=='boolean')throw new Error()
    if(stat.coreArch)InfinCodec.setCoreArch(stat.coreArch)
    connected=true
   }catch{
    $('#app').innerHTML='<div class="w-empty"><h3>本机服务暂未连接</h3><p>'+(inlineWindows?'正在自动重试…':'请重新打开 infin，或稍后重试。')+'</p><button class="work-btn">重试</button></div>'
    if(backgroundRefresh){deskPost('sync:retry');return}
    if(!inlineWindows){$('#app button').onclick=()=>location.reload();return}
    if(pane.tab<0){pane.tab=tab;deskPost('tab:'+tab)}
    await new Promise(resolve=>{
     const retry=setTimeout(resolve,4000)
     $('#app button').onclick=()=>{clearTimeout(retry);resolve()}
    })
    if(pane.leaving)return
   }
  }
  window.infinCanClose=studioDesktop?()=>pane.leaving||(!deskEditing()&&!pane.pending&&!refreshing.size&&deskCanClose()):deskCanClose
  if(inlineWindows){
   if(!await deskOpenInline())return
  }else{
   try{await deskOpen()}catch{say('无法读取本地配置，已暂停本机写入。请确认应用存储可用。')}
  }
  if(studioDesktop&&stat.running)dirty=!runKey||+runKey!==stat.pid
  // A one-shot, hidden WebView runs exactly the same guarded import pipeline.
  // Nothing runs while a password is required. Wait for the atomic DPAPI write
  // before returning ownership to the native UI.
  if(backgroundRefresh){
   try{
    if(!deskReady()||vaultBlob||!connected||!token){deskPost('sync:retry');return}
    await schedule(1)
    await deskWriteTail
    deskPost(deskWriteError||deskSaving?'sync:retry':dirty?'sync:dirty':'sync:ok')
   }catch{deskPost('sync:retry')}
   return
  }
 }else vaultBlob=storeGet(vaultKey)
 updateIcon()
 $('#app').addEventListener('click',e=>{
  const b=e.target.closest('[data-act]')
  if(b&&!b.disabled){
   if(studioDesktop)deskAction(b.dataset.act)
   else dispatch(b.dataset.act).catch(e=>say(problem(e)))
  }
 })
 window.addEventListener('keydown',e=>{if(e.key==='Escape'){drawer=false;$('#app').classList.remove('open')}})
 window.addEventListener('beforeunload',e=>{if(serverMode?serverUnsaved():desktop?!window.infinCanClose():!lockKey&&JSON.stringify(model)!==JSON.stringify(blank())){e.preventDefault();e.returnValue=true}})
 render()
 if(!inlineWindows||[0,3,4,8].includes(tab))poll()
 if(studioDesktop)schedule()
 if(token){setInterval(poll,2000);setInterval(schedule,15000)}
}
return {active,init}

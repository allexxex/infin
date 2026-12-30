// Keep live and historical snapshots separate. UUID is the sole join key for
// a group decision. A host/port search offers a list, never a guessed winner.
let endedRows=null,flowRequest=0
const flowTimestamp=r=>Date.parse(r.closedAt||r.start||'')||0
const flowHost=r=>r.metadata?.host||r.metadata?.destinationIP||''
const flowProcess=r=>{
 const path=String(r.metadata?.process||r.metadata?.processPath||'')
 return connectionLabel(path.split(/[\\/]/).pop().replace(/\s+\([^()]*\)$/,''))
}
const flowChain=r=>(Array.isArray(r.chains)?r.chains:[]).slice(-48).reverse().map(connectionLabel).filter(Boolean)
function verifiedExit(r){
 const d=r.decision
 if(!d||d.multiple||!d.winner||!r.timeline||!r.chains?.includes(d.group))return ''
 return connectionLabel(d.winner)
}
// Only describe the saved observation. Re-resolving here would expose the
// hostname and could replace a historical route with today's DNS settings.
const flowResolvers=new Map([
 ['smart-cn','阿里 DNS'],['smart-remote','Cloudflare DNS · 经代理'],
 ['system','系统 DNS'],['static','DNS · 本地映射'],['custom','自定义 DNS']
])
function flowDNSAddress(provider){
 return provider==='smart-cn'?'223.5.5.5 · DoH':provider==='smart-remote'?'1.1.1.1 · DoH':''
}
function flowDNS(row){
 const path=row.timeline?.dnsPath||{},d=row.decision
 let mode=path.mode,provider=path.resolver,resolver=flowResolvers.get(provider),exit=false
 if((mode==='relay'||mode==='node')&&typeof d?.group==='string'&&d.group&&Array.isArray(row.chains)&&row.chains.includes(d.group)){
  if(d.multiple)return {label:'DNS · 多目标',quiet:true,facts:[['目标 DNS','此会话包含多个目标，无法归入单一解析路径。']]}
  if(['node','ip','exit'].includes(d.dnsMode)){
   mode=d.dnsMode
   exit=mode==='exit'
   provider=d.dnsResolver
   resolver=flowResolvers.get(provider)
  }
 }
 const mapped=flowResolvers.get(path.mapped),rule=flowResolvers.get(path.ruleResolver)
 let label='DNS · 未观测',detail='未观测到目标域名的解析路径。',quiet=false
 if(mode==='node'&&row.timeline?.failed&&!d?.dnsMode){
  label='DNS · 交接未确认'
  detail='已选择向代理传递域名，连接建立失败，无法确认节点收到域名。'
  quiet=true
 }else if(mode==='node'){
  label='DNS · 交给节点'
  detail='域名交给节点解析，节点使用的 DNS 服务器不可见。'
 }else if(exit){
  label=resolver||'DNS · 出口校验'
  detail=(resolver?resolver+'。':'')+'为校验出口解析域名，再将 IP 交给节点。'
 }else if(mode==='lookup'){
  label=resolver||'DNS · 内核解析'
  detail=resolver||'内核解析了目标域名，未记录具体解析器。'
 }else{
  quiet=true
  if(mode==='ip'){
   label=mapped?mapped+' · 缓存关联':'DNS · 已有 IP'
   detail='连接使用已有 IP，无法确定应用如何取得该地址。'
  }else if(mode==='relay')detail='策略组尚未报告最终解析路径。'
 }
 const facts=[['目标 DNS',detail]]
 if((mode==='lookup'||exit)&&flowDNSAddress(provider))facts.push(['解析服务',flowDNSAddress(provider)])
 if(path.virtual===true)facts.push(['虚拟地址','内核已从虚拟地址还原目标域名。'])
 if(rule)facts.push(['分流查询',[rule,flowDNSAddress(path.ruleResolver)].filter(Boolean).join(' · ')+'，用于匹配 IP 规则。'])
 if(mapped)facts.push(['缓存关联','内核缓存中有来自'+[mapped,flowDNSAddress(path.mapped)].filter(Boolean).join(' · ')+' 的同域名、同 IP 记录，无法确认本次连接使用了这条记录。'])
 return {label,quiet,facts}
}
function routeCompare(result,row){
 const chain=flowChain(row),winner=verifiedExit(row),t=row.timeline
 const actual=chain.concat(winner?[winner]:[]).join(' → ')||'未报告'
 if(!result||result.unknown)return {actual,state:'unknown',hint:'推演缺少条件，只列出实际路径'}
 if(!chain.length||chain.includes('已隐藏'))return {actual,state:'unknown',hint:'内核未提供可比较的完整路径'}
 if(result.path.length!==chain.length||result.path.some((tag,i)=>tag!==chain[i]))
  return {actual,state:'different',hint:'实际出站链与推演不同'}
 if(!Number.isInteger(t?.ruleIndex))return {actual,state:'unknown',hint:'出站链一致，缺少实际命中序号'}
 if(t.ruleIndex!==result.ruleIndex)return {actual,state:'different',hint:'实际命中的规则与推演不同'}
 if((result.group||result.auto)&&(!winner||winner==='已隐藏'))return {actual,state:'partial',hint:'规则和策略组一致，未取得实际出口'}
 return {actual,state:'match',hint:winner?'规则和策略组一致，已按连接编号核对实际节点':'命中规则与出站链一致'}
}
function flowDiagnosis(tm){
 if(!tm)return '当前内核未提供阶段计时，无法判断卡顿来源。'
 const t=[]
 if(tm.failed)t.push('此次通道建立失败')
 if(tm.dnsUs>300000)t.push('目标解析累计超过 300 毫秒')
 if(tm.connectedUs-tm.routeUs>1000000)t.push('建立出站通道用时超过 1 秒')
 if(tm.receivedUs-tm.sentUs>1000000)t.push('从首次发送到收到数据超过 1 秒，需对照其他出口和源站')
 if(tm.blockUs-tm.receivedUs>2000000)t.push('从首个回包到累计 64 KiB 超过 2 秒，可能包含应用等待')
 if(!t.length)return '目前没有足够的网络证据判断卡顿原因。画面卡住但声音正常时，可另查播放器掉帧和硬件解码。'
 return t.join('。')+'。单条连接不能确定源站、链路或解码是唯一原因。'
}
function flowDuration(us){
 if(!(us>0)||!Number.isFinite(us))return '未观测'
 return us>=1e6?(us/1e6).toFixed(2)+' 秒':us<100?'＜0.1 ms':(us/1000).toFixed(1)+' ms'
}
function flowTimings(t){
 if(!t)return []
 const span=(end,start)=>end>start&&start>0?end-start:null
 return [
  ['目标 DNS 累计',t.dnsUs],['其他解析累计',t.upstreamDNSUs],
  ['入站到选路完成',t.routeUs],['建立出站通道',span(t.connectedUs,t.routeUs)],
  ['首次上行到回包',span(t.receivedUs,t.sentUs)],['首包到 64 KiB',span(t.blockUs,t.receivedUs)]]
}
function flowFacts(row){
 const t=row.timeline,d=row.decision,md=row.metadata||{}
 let predicted
 try{
  const query={host:flowHost(row).toLowerCase(),port:+md.destinationPort,network:md.network,
   process:flowProcess(row),sourceIP:md.sourceIP,sourcePort:+md.sourcePort,resolvedIP:md.destinationIP,interface:md.interface,inbound:(md.type||'').split('/').at(-1),protocol:row.protocol,networkType:md.networkType}
  if(query.host&&query.port&&query.network)predicted=traceRoute(currentModel(),selectionPlan(),model,query)
 }catch{}
 const compare=routeCompare(predicted,row)
 const fields=[['目标',connectionLabel(flowHost(row))+(/^\d{1,5}$/.test(md.destinationPort)?':'+md.destinationPort:'')],
  ['协议 / 进程',[connectionLabel(md.network)?.toUpperCase(),flowProcess(row)].filter(Boolean).join(' · ')],
  ['开始时间',when(row.start)],['结束时间',row.closedAt?when(row.closedAt):'连接中'],
  ['内核规则',connectionLabel(row.rule)],['实际路径',compare.actual],
  ...flowDNS(row).facts,
  ['当前配置推演',predicted?[predicted.why,predicted.path.map(connectionLabel).join(' → ')].filter(Boolean).join(' · '):'无法推演']]
 const block=(title,pairs)=>'<h3>'+esc(title)+'</h3><dl class="w-facts">'+pairs.map(([key,v])=>'<dt>'+esc(key)+'</dt><dd>'+esc(v||'—')+'</dd>').join('')+'</dl>'
 let html=block('本次连接',fields)+note(compare.hint)
 if(dirty||t&&stat.generation!==undefined&&t.generation!==stat.generation)html+=note('当前编辑配置或运行规则已变更，这条连接可能仍沿用先前的规则。')
 if(t)html+=block('阶段耗时',flowTimings(t).map(([k,v])=>[k,flowDuration(v)]))+
  note('解析用时可能与其他阶段重叠。计时基于转发的字节，不读取正文。没有观测到的阶段不计为零。')
 html+=note(flowDiagnosis(t))
 if(d?.attempts?.length){
  const state={dial:'建立中',winner:'已选用',cancelled:'已取消',timeout:'超时',failed:'失败',forwarded:'已转发',answered:'已应答','no-reply':'未应答'}
  html+=block('策略组尝试过程',d.attempts.map(a=>[connectionLabel(a.node),[a.parallel?'并发建连':'',state[a.state]||'未确认',a.elapsedUs?flowDuration(a.elapsedUs):''].filter(Boolean).join(' · ')]))
  if(d.quietMs)html+=note('请求发出后 3 秒未应答。同站新连接可优先尝试其他节点，原请求保留且未重发。'+(d.lateReplyMs?' 本次在 '+d.lateReplyMs+' ms 后收到回复。':''))
  if(d.multiple)html+=note('此 UDP 会话包含多个目标，不能归入单个出口。')
  if(d.skipped)html+=note('已省略更早的 '+d.skipped+' 次尝试。')
 }
 return html
}
function inspectConnection(id){
 const row=(endedRows||liveRows()).find(r=>r.id===id)
 if(!row)issue('连接已结束。可以在最近结束中查找。')
 openDialog('连接时间线',flowFacts(row),null)
}
function resetFlows(){endedRows=null;flowRequest++}
function connectionToolbar(){
 const past=endedRows!==null
 return '<div class="w-tools"><input id="conn-filter" aria-label="筛选连接" placeholder="域名、DNS、进程、节点或规则" value="'+esc(connectionFilter)+'">'+
 (stat.enhanced&&stat.running?(past?mini('flow-live','返回实时')+mini('flow-history','刷新记录')+mini('flow-clear','清除记录','','danger'):mini('flow-history','最近结束')):'')+
 mini('flow-stats','流量统计')+mini('playback','视频诊断')+'</div>'+
 (past?note('本次运行最近结束的 1000 条连接，结束进程即清空。列表是打开或刷新时的快照。'):'')+
 '<div id="w-conns">'+connectionRows()+'</div>'
}
async function pastConnections(){
 const pid=stat.pid,id=++flowRequest
 const result=await api('history')
 if(id!==flowRequest||pid!==stat.pid||tab!==4)return
 endedRows=(result.connections||[]).sort((a,b)=>flowTimestamp(b)-flowTimestamp(a))
 render()
}
async function evidenceFor(host,port,process){
 const pid=stat.pid
 const records=await Promise.all([api('connections'),stat.enhanced?api('history'):Promise.resolve({})])
 if(stat.pid!==pid)issue('运行状态已变化，请重新测试。')
 const matches=new Map()
 for(const r of records.flatMap(d=>d.connections||[])){
  const md=r.metadata||{}
  if(!r.id||!md.network||+md.destinationPort!==port||![md.host,md.destinationIP].some(n=>n?.toLowerCase()===host))continue
  if(process&&process.toLowerCase()!==flowProcess(r).toLowerCase())continue
  matches.set(r.id,r)
 }
 return [...matches.values()].sort((a,b)=>flowTimestamp(b)-flowTimestamp(a))
}
function evidenceSummary(result,records,network){
 const rows=records.filter(r=>r.metadata.network===network)
 if(!rows.length)return note('未找到对应的实际连接，未发起新请求。')
 return '<h4>实际连接 · '+rows.length+'</h4>'+rows.slice(0,8).map(r=>{
  const compare=routeCompare(result,r)
  return '<div class="w-proof '+compare.state+'"><small>'+esc(when(r.start))+' · '+(r.closedAt?'已结束':'连接中')+'</small><strong>'+esc(compare.actual)+'</strong>'+esc(compare.hint)+'</div>'
 }).join('')+(rows.length>8?note('显示最近 8 条，完整信息见连接页。'):'')
}

function meterDate(d){
 return d.getFullYear()+'-'+String(d.getMonth()+1).padStart(2,'0')+'-'+String(d.getDate()).padStart(2,'0')
}
function meterSamples(rows){
 return (Array.isArray(rows)?rows:[]).filter(r=>r&&Number.isSafeInteger(r.hour)&&r.hour>0&&r.hour<2400000000&&
  Number.isSafeInteger(r.up)&&r.up>=0&&Number.isSafeInteger(r.down)&&r.down>=0)
}
function meterDays(rows) {
 const days=new Map()
 for(const {hour,up,down} of meterSamples(rows)){
  const key=meterDate(new Date(hour*3600000))
  const old=days.get(key)||{day:key,up:0,down:0}
  old.up+=up;old.down+=down;days.set(key,old)
 }
 return [...days.values()].sort((a,b)=>b.day.localeCompare(a.day))
}
// The ledger stores UTC hours. Calendar days follow the device timezone,
// including 23/25 hour days. Missing samples are never drawn as zero traffic.
function meterBuckets(samples,range=24,now=Date.now()){
 if(range!==24&&range!==7&&range!==30)return []
 const hourly=range===24,items=new Map()
 const pad=n=>String(n).padStart(2,'0')
 const stamp=new Date(now),end=Math.floor(now/3600000)
 const buckets=Array.from({length:range},(_,i)=>{
  const ago=range-1-i
  const d=hourly?new Date((end-ago)*3600000):new Date(stamp.getFullYear(),stamp.getMonth(),stamp.getDate()-ago)
  const day=meterDate(d),label=hourly?day.slice(5)+' '+pad(d.getHours())+':'+pad(d.getMinutes()):day.slice(5)
  const rec={label,up:0,down:0,available:false}
  items.set(hourly?end-ago:day,rec)
  return rec
 })
 for(const {hour,up,down} of meterSamples(samples)){
  if(hour>end)continue
  const rec=items.get(hourly?hour:meterDate(new Date(hour*3600000)))
  if(rec){rec.up+=up;rec.down+=down;rec.available=true}
 }
 return buckets
}
function meterChart(samples,range){
 const series=meterBuckets(samples,range)
 const maxBytes=Math.max(...series.map(r=>r.up+r.down),1)
 const total=k=>fmt(series.reduce((t,row)=>t+row[k],0))
 const format=row=>row.label+(row.available?'　↓ '+fmt(row.down)+'　↑ '+fmt(row.up):'　无记录')
 const legend='<div class="w-meter-key"><span>↓ 下载 '+total('down')+'</span><span>↑ 上传 '+total('up')+'</span></div>'
 const bar=v=>v?Math.max(2,Math.round(v*72/maxBytes)):0
 const plot=series.map(row=>'<span title="'+esc(format(row))+'" class="'+(row.available?'has-data':'gap')+'"><i style="height:'+bar(row.down)+'px"></i><i style="height:'+bar(row.up)+'px"></i></span>').join('')
 const tick=i=>'<small>'+esc(series[i].label)+'</small>'
 return legend+'<div class="w-meters" aria-hidden="true">'+plot+'</div><div class="w-meter-axis">'+tick(0)+tick(range-1)+'</div>'+
  '<details><summary>查看明细 · 空白表示没有记录</summary>'+series.reverse().filter(r=>r.available).map(row=>'<div class="w-day"><b>'+esc(row.label)+'</b><span>↓ '+fmt(row.down)+'</span><span>↑ '+fmt(row.up)+'</span></div>').join('')+'</details>'
}
async function showMeter(){
 const data=await api('usage'),rows=meterDays(data.rows),days=[0,1,7,30,90]
 const summary=rows.length?'<div class="w-meter-block"><div class="w-meter-ranges" role="group" aria-label="统计时间范围">'+
  [[24,'近 24 小时'],[7,'近 7 天'],[30,'近 30 天']].map(([n,label])=>'<button type="button" class="work-btn" data-range="'+n+'" aria-pressed="'+(n===24)+'">'+label+'</button>').join('')+'</div><div data-chart>'+meterChart(data.rows,24)+'</div></div>':note('还没有跨时间统计。')
 const label='本次启动　↓ '+fmt(data.live?.down||0)+'　↑ '+fmt(data.live?.up||0)
 const form=openDialog('流量统计',
  (stat.running?note(data.reading?label:'暂时读不到内核统计。'):'')+
  (stat.running&&!data.exact?note('当前内核累计值可能包含内部转接流量。'):'')+
  (data.error?note('本机统计文件无法读取或写入，保存前请核对磁盘状态。'):'')+
  (data.available?'<label class="w-field"><span>保留时长</span><select name="days">'+days.map(n=>'<option value="'+n+'" '+(data.days===n?'selected':'')+'>'+(n?n+' 天':'不保存')+'</option>').join('')+'</select></label>'+
  note('默认关闭。开启后每分钟按小时汇总上传与下载字节，不保存域名、IP、节点名或进程名。缩短时长会删除较早的数据。关闭将清空。')+
  (data.days?checked('clear','立即清除已保存的流量合计'):''):note('当前环境不提供跨启动统计。'))+
  (rows.length?'<button type="button" class="work-btn" data-export-usage>导出脱敏统计</button>':'')+summary,
  data.available?async d=>{
   const n=+d.get('days'),clear=d.has('clear')
   if(!days.includes(n))issue('请选择保留时长。')
   if(data.days>0&&(n<data.days||clear)&&rows.length&&!form.querySelector('[name=confirm]')){
    form.querySelector('.w-body').insertAdjacentHTML('afterbegin',checked('confirm','确认删除相应历史合计，无法恢复。'))
    form.querySelector('.w-body').scrollTop=0
    issue('请确认删除后再次保存。')
   }
   if(data.days>0&&(n<data.days||clear)&&rows.length&&!d.has('confirm'))issue('请先勾选删除确认。')
   await api('usage',{days:n,clear})
   say(n?'流量统计保留 '+n+' 天。':'跨启动统计已关闭，历史合计已清除。')
  }:null)
 for(const button of form.querySelectorAll('[data-range]'))button.onclick=()=>{
  for(const entry of form.querySelectorAll('[data-range]'))entry.setAttribute('aria-pressed',String(entry===button))
  form.querySelector('[data-chart]').innerHTML=meterChart(data.rows,Number(button.dataset.range))
 }
 const exportUsage=form.querySelector('[data-export-usage]')
 if(exportUsage)exportUsage.onclick=()=>download('infin-usage.json',JSON.stringify({dailyBytes:rows},null,2))
}

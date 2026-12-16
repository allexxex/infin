// Enclosed in InfinConsole at build time. The preview has a separate data model.
const query=new URLSearchParams(location.search)
const hosted=location.protocol==='http:'&&location.hostname==='127.0.0.1'&&(
 /^#token=[\da-f]{64}$/i.test(location.hash)||(()=>{try{return !!sessionStorage.getItem('infin-session')}catch{return false}})())
const active=hosted||query.has('console')||(document.body.dataset.start==='auto'&&!query.has('demo')&&!query.has('logo')&&!family(location.hash.slice(1)))
let token=''
const vaultKey='infin.workspace.v1',uiKey='infin.appearance'
const names=['概览','代理节点','订阅管理','策略组','连接','路由规则','DNS','网络设置','运行日志','配置文件','安全与备份','内核管理']
const symbols=['layout-dashboard','globe','layers','waypoints','activity','route','server','network','scroll-text','file-text','lock-keyhole','cpu']
const esc=v=>String(v??'').replace(/[&<>"']/g,k=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[k]))
const mini=(act,label,icon='',cls='')=>`<button type="button" data-act="${esc(act)}" class="work-btn ${cls}">${icon?i(icon,16):''}${esc(label)}</button>`
const input=(key,title,value='',attrs='')=>`<label class="w-field"><span>${esc(title)}</span><input name="${key}" value="${esc(value)}" ${attrs}></label>`
const checked=(key,title,value=false)=>`<label class="w-check"><input type="checkbox" name="${key}" ${value?'checked':''}>${esc(title)}</label>`
const snippet=(label,body,tools='')=>`<section class="w-block"><div class="w-title"><h2>${esc(label)}</h2><div class="w-actions">${tools}</div></div>${body}</section>`
const note=text=>`<p class="w-note">${esc(text)}</p>`
const when=v=>v?new Date(v).toLocaleString('zh-CN',{hour12:false}):'从未更新'
const parse=txt=>InfinCodec.parse(txt)
const blank=()=>({schema:1,profiles:[],groups:[],policy:InfinPolicy.defaults(),picked:'',auto:false,dynamic:'',priority:'',evaluateBeforeUse:false,probe:false,interval:180,tolerance:50,mode:0,system:false})
const dynamicLabels={smart:'Smart 智能选路',fallback:'按序故障转移','load-balance':'轮询负载均衡'}
const rates=new Map()
let strategyStats=[],shownStats=[],speedLock=false,smartRevision=0
function selectionPlan(m=model){
 const tags=list(m).map(x=>x.tag)
 const entries=InfinGroups.plan(m.groups,tags).map(({tag,type,outbounds,interval,tolerance,priority,evaluateBeforeUse})=>({tag,type,outbounds,interval,tolerance,...(priority?{priority}:{}),...(evaluateBeforeUse?{evaluateBeforeUse:true}:{})}))
 const priority=m.dynamic==='smart'&&InfinGroups.priority(m.priority)
 if(m.dynamic&&tags.length)entries.unshift({tag:'PROXY',type:m.dynamic,outbounds:tags,interval:m.interval,tolerance:m.tolerance,...(priority?{priority}:{}),...(m.dynamic==='smart'&&m.evaluateBeforeUse?{evaluateBeforeUse:true}:{})})
 if(entries.length>48||entries.some(x=>x.outbounds.length>1024))issue('最多使用 48 个动态组，每组最多 1024 个节点。可用筛选缩小范围。')
 return entries
}
function statusPanel(){
 shownStats=strategyStats
 if(!stat.running)return note('启动动态策略后，这里会显示由本机测得的首包时间和失败次数。')
 if(!strategyStats.length)return note('当前运行配置未使用动态策略。')
 const statLine=m=>m.good||m.failed?(m.good?m.ms+' ms · ':'')+m.good+' 次成功 / '+m.failed+' 次失败'+(m.paused?' · 暂避':''):'等待样本'
 return shownStats.map((g,j)=>{
  const smart=g.type==='smart'
  const summary=smart?['已记住 '+g.sites+' 个站点与协议组合']:['只对新连接重新选路']
  const state=({waiting:'首轮测速待触发',checking:'首轮测速中',ready:'首轮测速通过',retry:'首轮测速未通过，稍后建立新连接时重试'})[g.initialCheck]
  if(smart&&state)summary.push(state)
  if(g.probeCount>0)summary.push('上轮探测 '+g.probeCount+' / '+g.members.length)
  if(smart&&g.slowSites>0)summary.push(g.slowSites+' 个站点尝试换线')
  if(smart&&g.siteLimited>0)summary.push(g.siteLimited+' 个站点多线均慢')
  const avoided=new Set(g.avoided||[])
  if(g.pinned)summary.push('已固定到 '+g.pinned)
  if(avoided.size)summary.push('已避开 '+avoided.size+' 个节点')
  const tools=smart?'<div class="w-actions">'+mini('smart-log:'+j,'选路记录')+(g.pinned||avoided.size?mini('smart-reset:'+j,'恢复自动'):'')+'</div>':''
  const members=g.members.map((n,k)=>{
   const details=[]
   if(smart){
    if(n.tcp.bps>0)details.push('手测 '+(n.tcp.bps/1048576).toFixed(2)+' MiB/s')
    if(n.priority&&n.priority!==1)details.push('权重 ×'+n.priority)
    if(n.tcp.firstMiBMs>0)details.push('首 MiB '+n.tcp.firstMiBMs+' ms')
    if(Number.isFinite(n.tcp.lossRatio))details.push('TCP 重传 '+(n.tcp.lossRatio*100).toFixed(2)+'%')
    if(Number.isFinite(n.tcp.score)&&(n.tcp.good||n.tcp.failed))details.push('评分 '+Math.round(n.tcp.score)+' ms')
   }
   const pin=g.pinned===n.name,skip=avoided.has(n.name)
   const until=pin?g.pinnedUntil:g.avoidUntil?.[n.name]
   const flag=pin||skip?'<small class="w-metrics">'+(pin?'临时固定':'暂时避开')+' · '+(until?'至 '+esc(when(until)):'至重启')+'</small>':''
   const control=smart?mini('smart-control:'+j+':'+k,'调整','',pin||skip?'selected':''):''
   return '<div class="w-split"><div class="w-grow"><b>'+esc(n.name)+'</b>'+flag+'<small>TCP　'+esc(statLine(n.tcp))+'</small><small>UDP　'+esc(statLine(n.udp))+'</small>'+(details.length?'<small class="w-metrics">'+esc(details.join(' · '))+'</small>':'')+'</div>'+control+'</div>'
  }).join('')
  return '<div class="w-monitor"><div class="w-title"><b>'+esc(g.tag)+' · '+esc(dynamicLabels[g.type])+'</b>'+tools+'</div>'+note(summary.join(' · '))+members+'</div>'
 }).join('')
}
// A history snapshot is disclosed only inside the dialog and is not exported.
function showDecisions(group){
 const rows=group?.decisions||[]
 const form=openDialog('选路记录',note(group.tag+' · 最近 '+rows.length+' 条。仅保存在内存，含访问站点，请勿公开截图。')+
  (rows.length?input('search','筛选记录','','type="search" placeholder="站点、节点、原因或协议" autocomplete="off"')+'<div class="w-decisions"></div>':note('出现新连接后，可在这里查看选路及换线原因。')))
 if(!rows.length)return
 const search=form.elements.search
 const draw=()=>{
  const q=search.value.trim().toLowerCase()
  form.querySelector('.w-decisions').innerHTML=rows.filter(x=>[x.site,x.network,x.from,x.to,x.reason].join(' ').toLowerCase().includes(q)).map(x=>{
   const member=x.from&&x.from!==x.to?x.from+' → '+x.to:x.to
   return '<div class="w-decision" tabindex="0"><div><b>'+esc(x.site)+'</b> · '+esc(String(x.network).toUpperCase())+'</div>'+
    '<small>'+esc(when(x.at))+(x.ms>0?' · '+esc(Math.round(x.ms))+' ms':'')+'</small><div>'+esc(member)+'</div><small>'+esc(x.reason)+'</small></div>'
  }).join('')||note('没有匹配的记录。')
 }
 search.oninput=draw
 search.onkeydown=e=>{if(e.key==='Enter')e.preventDefault()}
 draw()
}
async function smartCommand(pid,group,action,node='',seconds=0){
 if(!['pin','avoid','unavoid','reset'].includes(action)||!Number.isInteger(seconds)||seconds<0||seconds>86400||
    (action==='reset'?node!==''||seconds!==0:!node))issue('请检查 Smart 操作、节点及有效期。')
 if(!stat.running||pid!==stat.pid)issue('内核状态已变化，请刷新后重试。')
 await api('smart',{group,action,node,seconds})
 const rev=++smartRevision
 say(({pin:'已临时固定',avoid:'已暂时避开',unavoid:'已取消避开',reset:'已恢复自动选路'})[action])
 try{
  const {groups}=await api('strategies')
  if(rev===smartRevision&&stat.pid===pid){
   strategyStats=groups||[]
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
 const form=openDialog('调整 Smart 选路','<div class="w-smart-name">'+esc(group.tag)+' · '+esc(node)+'</div>'+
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
   unavoid:'允许 Smart 再次正常选择此节点。',manual:'默认策略将保存为手动选择，需应用更改才能生效。'
  })[action.value]
 }
 action.onchange()
}
function checkBandwidth(items){
 if(!stat.running||dirty)issue('请先启动并应用当前配置。')
 if(!items.length||!items[0])issue('请先启用节点。')
 if(speedLock)issue('正在测下载速度。')
 confirmAction('测试下载速度','将通过 '+items.length+' 个节点依次从 speed.cloudflare.com 各下载 4 MiB，合计约 '+(items.length*4)+' MiB。测速消耗套餐流量。完整结果会反馈给 Smart，下载失败不直接处罚节点。',async()=>{
  speedLock=true
  try{
   const pid=stat.pid
   for(const r of items){
    if(stat.pid!==pid||!stat.running||dirty)break
    rates.set(r.tag,'测速中…');refreshNodes()
    try{const v=await api('bandwidth',{name:r.tag});rates.set(r.tag,(v.bps/1048576).toFixed(2)+' MiB/s')}
    catch{rates.set(r.tag,'测速失败')}
    refreshNodes()
   }
   say('下载速度测试结束')
  }finally{speedLock=false}
 },'开始测试')
}
let model,tab=0,drawer=false,filter='',groupFilter=-1,sortLatency=false,delays=new Map(),busy=false,dirty=false,runKey='',lockKey=null,salt=null,vaultBlob='',rev=0,checking=false
let stat={running:false,available:false},connected=false,traffic={connections:[]},runtime={},logs=[],events=[],refreshing=new Set(),lastFetch=new Map(),lastTraffic=null,historyDown=[],historyUp=[]
const storeGet=key=>{try{return localStorage.getItem(key)||''}catch{return ''}}
const localWrite=(key,val)=>{try{if(val)localStorage.setItem(key,val);else localStorage.removeItem(key);return true}catch{return false}}
function log(msg){events.unshift([new Date().toLocaleTimeString('zh-CN'),msg]);events=events.slice(0,80)}
function say(msg){log(msg);notifyUI(msg)}
function issue(message){throw Object.assign(new Error(message),{safe:true})}
const problem=e=>e?.safe?e.message:'操作未完成，请核对输入和运行状态。'
async function api(endpoint,data,method=data?'POST':'GET'){
 if(!token)issue('请使用 infin-console 输出的本机地址。')
 const ctrl=new AbortController(),timer=setTimeout(()=>ctrl.abort(),endpoint==='start'?65000:35000)
 try{
  const response=await fetch('/api/'+endpoint,{method,credentials:'omit',redirect:'error',cache:'no-store',referrerPolicy:'no-referrer',signal:ctrl.signal,headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},body:data?JSON.stringify(data):undefined})
  const result=await response.json()
  if(!response.ok||result.ok===false)issue(String(result.error||'本地服务没有完成请求').slice(0,150))
  return result
 }catch(e){if(e.safe)throw e;issue('无法访问本机服务，请确认控制台仍在运行。')}finally{clearTimeout(timer)}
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
 const chosen=tags.includes(m.picked)?m.picked:tags[0]
 if(!chosen&&m.mode!==2)issue('先在订阅管理中导入并启用节点，或明确选择直连模式。')
 const outbounds=[]
 if(m.auto&&tags.length)outbounds.push({type:'urltest',tag:'AUTO',outbounds:tags,url:'https://www.gstatic.com/generate_204',interval:m.interval+'s',tolerance:m.tolerance,...(m.interval>1800?{idle_timeout:(m.interval*2)+'s'}:{})})
 outbounds.unshift({type:'selector',tag:'PROXY',outbounds:tags.length?(m.auto?['AUTO',...tags]:tags):['DIRECT'],default:chosen?(m.auto?'AUTO':chosen):'DIRECT'})
 outbounds.push({type:'direct',tag:'DIRECT'},...all.map(x=>x.node))
 try{
  outbounds.push(...InfinGroups.build(m.groups,tags,all.map(x=>x.node)))
  const config=InfinPolicy.apply({log:{level:'warn'},outbounds},m.policy,m.mode)
  const mixed=config.inbounds.find(x=>x.type==='mixed')
  if(m.system&&mixed)mixed.set_system_proxy=true
  return config
 }catch(e){issue(String(e.message||'请核对规则和网络设置').slice(0,150))}
}
function markChanged(msg,resetDelay=false){
 if(resetDelay){delays.clear();rates.clear()}
 if(stat.running)dirty=true
 const all=list()
 if(!all.some(x=>x.tag===model.picked))model.picked=all[0]?.tag||''
 save();if(msg)say(msg)
 render()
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
   const ok=await submit(data,form)
   if(ok!==false)dialog.close()
  }catch(ex){err.textContent=problem(ex);err.hidden=false}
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
 if(!lockKey)return
 const generation=++rev
 protect(lockKey,salt,model).then(blob=>{
  if(generation!==rev)return
  if(!localWrite(vaultKey,blob)){say('加密保存失败，请导出备份。');return}
  vaultBlob=blob
 }).catch(()=>say('无法保存，请导出备份。'))
}
async function unlock(blob,password){
 try{
  const file=JSON.parse(blob)
  if(file.type!=='infin-v1')throw Error()
  const s=decode64(file.salt),key=await derive(password,s)
  const text=decoder.decode(await crypto.subtle.decrypt({name:'AES-GCM',iv:decode64(file.iv)},key,decode64(file.data)))
  const next=JSON.parse(text)
  const ensure=ok=>{if(!ok)throw Error()}
  const range=(v,min,max)=>Number.isInteger(v)&&v>=min&&v<=max
  ensure(next.schema===1&&Array.isArray(next.profiles)&&[0,1,2].includes(next.mode)&&next.policy)
  ensure(typeof next.picked==='string'&&typeof next.auto==='boolean'&&typeof next.system==='boolean')
  ensure(range(next.interval,30,86400)&&range(next.tolerance,0,10000))
  for(const profile of next.profiles){
   ensure(Array.isArray(profile.nodes)&&typeof profile.name==='string'&&typeof profile.enabled==='boolean')
   ensure(typeof profile.url==='string'&&typeof profile.format==='string'&&range(profile.period,0,43200))
   if(profile.url)validateURL(profile.url)
   profile.nodes=profile.nodes.map(node=>{
    ensure(node&&typeof node.tag==='string'&&typeof node.type==='string')
    const parsed=parse(JSON.stringify({outbounds:[node]}))
    ensure(parsed.outbounds.length===1&&!parsed.skipped)
    return parsed.outbounds[0]
   })
  }
  next.dynamic??='';next.probe??=false;next.policy.ruleSets??=[]
  if(next.evaluateBeforeUse===undefined)next.evaluateBeforeUse=false
  ensure(typeof next.evaluateBeforeUse==='boolean')
  next.priority=InfinGroups.priority(next.priority)
  ensure((next.dynamic===''||Object.hasOwn(dynamicLabels,next.dynamic))&&typeof next.probe==='boolean')
  next.groups??=[]
  ensure(Array.isArray(next.groups))
  for(const group of next.groups){
   ensure(group&&typeof group.tag==='string'&&Array.isArray(group.outbounds)&&group.outbounds.every(n=>typeof n==='string')&&['selector','urltest','smart','fallback','load-balance','chain'].includes(group.type))
   ensure(!InfinGroups.priority(group.priority)||group.type==='smart')
   ensure(group.evaluateBeforeUse===undefined||group.evaluateBeforeUse===false||group.type==='smart'&&group.evaluateBeforeUse===true)
  }
  const policy=next.policy
  for(const [key,sample] of Object.entries(InfinPolicy.defaults()))ensure(typeof policy[key]===typeof sample)
  ensure(Array.isArray(policy.rules)&&policy.rules.every(r=>r&&typeof r.enabled==='boolean'&&typeof r.target==='string'&&typeof r.type==='string'&&typeof r.value==='string'))
  // Expired subscriptions can leave missing targets. Preserve the rules so they can be repaired.
  const targets=new Set(['PROXY','DIRECT',policy.final,...policy.rules.map(r=>r.target)])
  InfinPolicy.apply({outbounds:[...targets].map(tag=>({tag}))},policy,0)
  return {next,key,s}
 }catch{issue('密码错误或备份文件无效。原工作区保持不变。')}
}
function protectDialog(action){
 const field=input('pass','工作区密码','','type="password" required minlength="8" autocomplete="off"')
 if(action==='enable'||action==='backup'){
  openDialog(action==='enable'?'加密保存到本机':'导出加密备份',field+input('repeat','再输入一次','','type="password" required autocomplete="off"')+note('至少 8 个字符。遗失密码将无法找回。加密内容包括订阅地址、节点、凭据与规则。'+(action==='enable'&&vaultBlob?'保存将覆盖此浏览器上的已有工作区。':'')),async data=>{
   if(data.get('pass')!==data.get('repeat'))issue('两次密码不一致。')
   const s=crypto.getRandomValues(new Uint8Array(16)),key=await derive(data.get('pass'),s)
   const blob=await protect(key,s,model)
   if(action==='backup'){download('infin-backup.json',blob);return}
   if(!localWrite(vaultKey,blob))issue('无法写入当前浏览器，建议导出加密备份。')
   vaultBlob=blob;lockKey=key;salt=s;rev++;say('已启用加密保存');render()
  })
 }else{
  const restore=action==='restore'
  openDialog(restore?'恢复加密备份':'打开本机工作区',(restore?input('file','备份文件','','required type="file"'):'')+field+note('验证成功后替换当前编辑内容，不会自动启动或重启内核。'),async data=>{
   let blob=vaultBlob
   if(restore){
    const f=data.get('file')
    if(!f?.size||f.size>16*1024*1024)issue('请选择小于 16 MB 的备份文件。')
    blob=await f.text()
   }
   const {next,key,s}=await unlock(blob,data.get('pass'))
   model=next;rev++;lockKey=restore?null:key;salt=restore?null:s
   lastFetch.clear();groupFilter=-1;filter='';tab=0
   markChanged(restore?'已恢复到当前会话，可重新开启加密保存。':'已解锁',true)
  },restore?'恢复':'解锁')
 }
}
function validateURL(text){
 let u
 try{u=new URL(text)}catch{issue('请输入有效的 HTTPS 订阅地址。')}
 if(u.protocol!=='https:'||u.username||u.password)issue('仅接受不含用户名和密码的 HTTPS 订阅地址。')
 return u.href
}
async function getRemote(url){
 if(!token)issue('网址更新需要本机控制台。离线时请导入订阅文件或粘贴节点内容。')
 return (await api('fetch',{url:validateURL(url)})).text
}
// A complete YAML profile can include rules that the node importer deliberately does not use.
const unsafeRefresh=r=>!r.outbounds.length||r.skipped||r.warnings.some(x=>!x.startsWith('仅提取独立节点')&&!x.startsWith('已略过内置出站'))
async function refresh(p,automatic=false){
 if(refreshing.has(p))return
 const url=p.url,oldNodes=JSON.stringify(p.nodes)
 const stale=()=>!model.profiles.includes(p)||url!==p.url||oldNodes!==JSON.stringify(p.nodes)
 refreshing.add(p);lastFetch.set(p,Date.now())
 try{
  const r=parse(await getRemote(url))
  if(stale())return
  if(unsafeRefresh(r))issue('更新内容为空或有解析提示，已保留原节点。可手动重新导入查看详情。')
  if(JSON.stringify(p.nodes)!==JSON.stringify(r.outbounds)){
   p.nodes=r.outbounds;p.format=r.format;p.at=Date.now();delete p.error
   markChanged('订阅已更新，运行配置需手动应用。',true)
  }else{p.at=Date.now();delete p.error;save();if(!automatic)say('检查完成，节点未变更');if(tab===2)render()}
 }catch(e){if(stale())return;p.error='更新失败，保留原节点';say(problem(e));if(tab===2)render()}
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
 let pending=null
 const form=openDialog('导入订阅或节点',input('label','分组名称（可选）','','maxlength="64" placeholder="例如 工作线路"')+
 `<label class="w-field">订阅地址、分享链接或配置内容<textarea name="source" spellcheck="false" rows="5" autocomplete="off" placeholder="HTTPS 订阅地址、Clash YAML、sing-box JSON 或每行一条分享链接"></textarea></label>`+
 input('file','也可读取文件或二维码图片','','type="file"')+input('period','网址刷新间隔（分钟，0 为关闭）',0,'type="number" min="0" max="43200"')+
 checked('single','将单条 HTTPS 地址作为代理节点导入',false)+
 note('仅导入节点，忽略外部配置中的监听、路由和脚本。网址将在本机服务中读取，图片在本机解析。导入前请确认来源。')+
 '<div id="import-summary" aria-live="polite"></div>',async data=>{
  if(!pending){
   const txt=String(data.get('source')).trim()
   if(!txt)issue('请先输入订阅内容或选择文件。')
   if(encoder.encode(txt).length>4194304)issue('输入内容超过 4 MB。')
   const url=!data.has('single')&&/^https:\/\/\S+$/i.test(txt)&&!txt.includes('@')?validateURL(txt):''
   const r=parse(url?await getRemote(url):txt)
   if(!r.outbounds.length)issue('未找到可导入的节点。'+(r.warnings[0]||'请检查格式。'))
   pending={name:data.get('label').trim()||'分组 '+(model.profiles.length+1),enabled:true,url,nodes:r.outbounds,format:r.format,period:url?+data.get('period'):0,at:Date.now()}
   const summary=form.querySelector('#import-summary')
   summary.textContent=[r.format+' · 共 '+r.outbounds.length+' 个节点',r.outbounds.slice(0,4).map(n=>n.tag).join('、'),...r.warnings.slice(0,4),r.warnings.length>4?'另有 '+(r.warnings.length-4)+' 条提示':''].filter(Boolean).join('\n')
   form.querySelector('[type=submit]').textContent='确认导入'
   return false
  }
  model.profiles.push(pending)
  groupFilter=-1;filter='';tab=1
  markChanged('已导入 '+pending.nodes.length+' 个节点',true)
 },'解析并预览')
 form.oninput=()=>{pending=null;form.querySelector('#import-summary').textContent='';form.querySelector('[type=submit]').textContent='解析并预览'}
 form.elements.file.onchange=async()=>{
  const f=form.elements.file.files[0];if(!f)return
  const err=form.querySelector('.w-error');err.hidden=true
  form.elements.source.value=''
  const buttons=[form.elements.source,form.elements.file,form.querySelector('[type=submit]')]
  buttons.forEach(b=>b.disabled=true)
  try{form.elements.source.value=await readFile(f);form.oninput()}catch(e){err.textContent=problem(e);err.hidden=false}
  finally{buttons.forEach(b=>b.disabled=false)}
 }
}


function editProfile(j){
 const p=model.profiles[j]
 const show=openDialog('编辑订阅',input('label','分组名称',p.name,'maxlength="64" required')+(p.url?input('url','订阅地址',p.url,'required type="password" autocomplete="off"')+input('period','刷新间隔（分钟，0 为关闭）',p.period,'type="number" required min="0" max="43200"'):'')+checked('enabled','启用此分组',p.enabled),async d=>{
  if(!d.get('label').trim())issue('分组名称不能为空。')
  let url=p.url
  if(url)url=validateURL(d.get('url'))
  if(url!==p.url){
   const r=parse(await getRemote(url))
   if(unsafeRefresh(r))issue('新地址无法完整解析，已保留原订阅。')
   p.format=r.format;p.nodes=r.outbounds;p.at=Date.now();p.error=''
  }
  Object.assign(p,{name:d.get('label').trim(),url,period:+d.get('period'),enabled:d.has('enabled')})
  groupFilter=-1;markChanged('分组已保存',true)
 })
}
function showShare(index){
 const row=list()[index];if(!row)return
 const text=InfinCodec.share?.(row.node)||JSON.stringify({outbounds:[row.node]})
 const f=openDialog('分享节点',note('链接和二维码中含有连接凭据，请仅交给可信设备。')+'<div class="w-qr"></div><textarea rows="4" spellcheck="false" readonly aria-label="节点分享内容"></textarea><button class="work-btn copytext" type="button">复制内容</button>')
 f.querySelector('textarea').value=text
 f.querySelector('.copytext').onclick=async()=>{
  try{await navigator.clipboard.writeText(text);f.querySelector('.copytext').textContent='已复制'}
  catch{f.querySelector('textarea').select()}
 }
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
function editNode(k){
 const row=k>=0?list()[k]:null
 const f=openDialog(row?'编辑节点':'手动添加节点',note('填写单个 sing-box 出站 JSON 或分享链接。手动修改的远程节点可能在下一次订阅刷新时被覆盖。')+`<label class="w-field">节点配置<textarea name="entry" rows="11" required spellcheck="false"></textarea></label>`,d=>{
  const raw=d.get('entry').trim()
  let value=raw
  if(raw.startsWith('{')){
   try{const parsed=JSON.parse(raw);if(parsed.type)value=JSON.stringify({outbounds:[parsed]})}catch{issue('JSON 格式错误。')}
  }
  const r=parse(value)
  if(r.outbounds.length!==1||r.skipped)issue('需要一个可完整解析的节点。'+(r.warnings[0]||''))
  if(row)model.profiles[row.j].nodes[row.k]=r.outbounds[0]
  else{
   let p=model.profiles.find(p=>p.manual&&p.enabled)
   if(!p){p={name:'手动添加',manual:true,nodes:[],enabled:true,format:'sing-box',url:'',period:0,at:Date.now()};model.profiles.push(p)}
   p.nodes.push(r.outbounds[0]);filter='';groupFilter=-1
  }
  markChanged('节点已保存',true)
 })
 f.elements.entry.value=JSON.stringify(row?row.node:{type:'socks',tag:'本地 SOCKS',server:'127.0.0.1',server_port:1080,version:'5'},null,2)
}
function profileRows(){
 return model.profiles.map((p,j)=>`<div class="w-split"><div class="w-grow"><b>${esc(p.name)}</b> <small>${esc(p.format)} · ${p.nodes.length} 个节点 · ${p.enabled?'已启用':'已停用'}</small><small>${p.url?esc(new URL(p.url).hostname)+' · '+(p.period?'每 '+Number(p.period)+' 分钟':'手动更新'):'本地导入'} · ${esc(when(p.at))}</small>${p.error?'<small class="w-bad">上次更新失败，保留原节点</small>':''}</div><div class="w-actions">${p.url?mini('refresh:'+j,refreshing.has(p)?'更新中':'刷新','refresh-cw'):''}${mini('profile:'+j,'编辑')}${mini('remove:'+j,'移除','','danger')}</div></div>`).join('')||emptyView()
}
function emptyView(){
 return `<div class="w-empty">${i('layers',29)}<h3>还没有可用节点</h3><p>导入订阅、粘贴分享链接，或手动填写单个出站。</p><div class="w-actions">${mini('import','导入订阅','plus','primary')}${mini('add','手动添加')}</div></div>`
}
function nodeRows(){
 const all=list().map((r,n)=>({...r,index:n})).filter(r=>(groupFilter===-1||groupFilter===r.j)&&[r.tag,r.source,r.node.type,r.node.server].join(' ').toLowerCase().includes(filter.toLowerCase()))
 if(sortLatency)all.sort((a,b)=>(Number.isFinite(delays.get(a.tag))?delays.get(a.tag):Infinity)-(Number.isFinite(delays.get(b.tag))?delays.get(b.tag):Infinity))
 if(!all.length)return list().length?note('未找到匹配的节点。'):emptyView()
 return all.map(({tag,node,source,index:n})=>`<div class="w-split node-row ${tag===model.picked&&!model.auto&&!model.dynamic?'chosen':''}"><button data-act="pick:${n}" class="node-pick">${i(tag===model.picked&&!model.auto&&!model.dynamic?'circle-check':'circle',18)}<span><b>${esc(tag)}</b><small>${esc(node.type.toUpperCase())} · ${esc(source)}</small></span></button><div class="w-actions">${mini('test:'+n,typeof delays.get(tag)==='number'?delays.get(tag)+' ms':delays.get(tag)||'测延迟')}${mini('speed:'+n,rates.get(tag)||'测速')}${mini('edit:'+n,'编辑')}${mini('share:'+n,'分享')}${mini('delete:'+n,'删除','','danger')}</div></div>`).join('')
}
function nodesPage(){
 const options=model.profiles.map((p,j)=>`<option ${j===groupFilter?'selected':''} value="${j}">${esc(p.name)}</option>`).join('')
 return snippet('代理节点 · '+list().length,`<div class="w-tools"><input id="node-filter" value="${esc(filter)}" placeholder="名称、协议或服务器" aria-label="搜索节点"><select id="profile-filter" aria-label="分组"><option value="-1">全部分组</option>${options}</select>${mini('sort',sortLatency?'恢复顺序':'按延迟排序','arrow-up-down')}${mini('test-all','批量测延迟','gauge')}${mini('speed-all','批量测速')}</div><div id="w-nodes">${nodeRows()}</div>`+note('延迟测试通过节点访问 gstatic，成功或失败都会反馈给 Smart，主动取消除外。完整的 4 MiB 下载测速结果只作辅助参考。'),mini('add','添加')+mini('import','导入','plus','primary'))
}
async function testNode(r){
 if(!stat.running||dirty)issue('请先启动或应用当前配置，再测试已载入的节点。')
 delays.set(r.tag,'测试中')
 refreshNodes()
 try{const v=await api('delay',{name:r.tag});delays.set(r.tag,Number.isFinite(v.delay)?v.delay:'无结果')}
 catch{delays.set(r.tag,'未通过')}
 refreshNodes()
}
function refreshNodes(){const box=$('#w-nodes');if(box)box.innerHTML=nodeRows()}
async function pickNode(n){
 const r=list()[n];if(!r)return
 if(model.dynamic==='smart'){
  const manual=()=>selectManual(r)
  if(stat.running&&!dirty){
   const groups=(await api('strategies')).groups||[]
   const group=groups.find(g=>g.type==='smart'&&g.tag==='PROXY')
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
 if(stat.running&&!dirty)await api('select',{group:'PROXY',name:r.tag},'PUT')
 model.picked=r.tag;model.auto=false;model.dynamic=''
 save();say(stat.running?(dirty?'已设为默认节点，请应用更改':'运行节点已切换'):'已设为默认节点');render()
}
function groupPage(){
 return snippet('PROXY · 默认策略',`<form id="strategy">
 <label class="w-field"><span>选择方式</span><select name="kind"><option value="manual">手动选择</option><option value="auto" ${model.auto?'selected':''}>自动优选 · URLTest</option>${Object.entries(dynamicLabels).map(([v,n])=>'<option value="'+v+'" '+(model.dynamic===v?'selected':'')+'>'+n+'</option>').join('')}</select></label>
 <label class="w-field"><span>默认节点</span><select name="picked">${list().map(r=>`<option ${r.tag===model.picked?'selected':''}>${esc(r.tag)}</option>`).join('')}</select></label>
 <div class="w-pair">${input('interval','检测间隔（秒）',model.interval,'type="number" min="30" max="86400" required')}
 ${input('tolerance','切换容差（毫秒）',model.tolerance,'type="number" min="0" max="10000" required')}</div>
 <div id="smart-weight"></div>
 ${checked('probe','对 Smart、故障转移和轮询组定时测延迟',model.probe)}
 ${note('定时测试和 URLTest 会访问 gstatic。Smart 超过 12 个节点时分批复测，手动批量测试仍覆盖全部启用节点。')}
 <details class="w-smart-explain"><summary tabindex="0">Smart 如何选路</summary>
 ${note('Smart 分站点记录 TCP 和 UDP 的表现，优先保持出口稳定。同一服务的关联域名、命中本地 ASN 表的同网络 IP 会共享部分经验。TCP 建连缓慢时会尝试备用线路，已经发出的请求不会重放。')}
 ${note('选路记录只保存在内存中，重启后清空。临时固定或避开仅影响本组的新连接，不会写入配置或备份。')}
 ${note('Smart 记录 TCP 首个 MiB 的下载耗时。持续变慢时会为新连接尝试其他线路，若多条线路都慢，会降低对原节点的影响。只有取得上游 TCP 重传样本时才计入评分，分值越低越好。')}
 </details>
 ${note('迁移 Smart、故障转移和轮询请导出 infin 运行方案。单独导出 sing-box JSON 只保留手动选择组。')}
 <button class="work-btn primary">保存策略</button></form>`)
}


function fmt(bytes){
 let x=Number(bytes)||0,j=0
 while(x>=1024&&j<4){x/=1024;j++}
 return (j?x.toFixed(x<10?2:1):Math.round(x))+' '+['B','KB','MB','GB','TB'][j]
}
const liveTag=()=>model.dynamic&&!dirty?dynamicLabels[model.dynamic]:runtime.PROXY?.now==='AUTO'?runtime.AUTO?.now||'自动优选':runtime.PROXY?.now||''
const liveRows=()=>Array.isArray(traffic.connections)?traffic.connections:[]
function session(){
 const title=hosted?(connected?(stat.running?'运行中':stat.available?'已停止':'未找到 sing-box'):'本机服务未连接'):'离线配置'
 const detail=stat.running?`PID ${stat.pid} · 127.0.0.1:${stat.port||'—'}`:connected?(stat.version?'sing-box '+stat.version:'查看内核管理或使用 --core 指定路径'):'可导入、编辑和导出，不会接管网络'
 const state=`<div class="w-runtime"><div class="w-grow"><b><span class="w-led ${stat.running?'running':''}"></span>${esc(title)}</b><small>${esc(detail)}</small></div>`
 const action=hosted?(connected?(!stat.available?mini('goto:11','内核管理','cpu','primary'):stat.running?mini('stop','停止','power','danger')+mini('start',dirty?'应用更改':'重新启动','refresh-cw','primary'):mini('start','启动','play','primary')):mini('help','连接说明','circle-help')):mini('help','如何运行','circle-help')
 return state+`<div class="w-actions">${action}</div></div>`+(stat.running&&dirty?note('当前编辑内容与运行配置可能不同，点击「应用更改」后生效。'):'')
}
function overview(){
 const all=list(),count=model.profiles.length
 const group=`<div class="w-pref"><span>出站模式</span><div class="w-modes">${['规则','全局','直连'].map((v,k)=>mini('mode:'+k,v,'',model.mode===k?'selected':'')).join('')}</div></div>
 <div class="w-pref"><span>默认策略</span>${mini('goto:3',model.dynamic?dynamicLabels[model.dynamic]:model.auto?'自动优选':'手动选择','waypoints')}</div>
 <div class="w-pref"><span>所选节点</span>${mini('goto:1',model.mode===2?'本地直连':model.dynamic?'按连接选择':model.auto?'AUTO':model.picked||'未选择','globe')}</div>
 <div class="w-pref"><span>本地监听</span>${mini('goto:7','127.0.0.1:'+Number(model.policy.port),'network')}</div>
 <div class="w-pref"><span>DNS</span>${mini('goto:6',model.policy.dnsType==='local'?'系统解析':model.policy.dnsType.toUpperCase(),'server')}</div>
 <div class="w-pref"><span>分流规则</span>${mini('goto:5',model.policy.rules.filter(x=>x.enabled).length+' 条','route')}</div>`
 const explainer=hosted?'只有当前服务启动的内核会显示在这里。':'启动本机控制台后，可在这里查看真实连接。'
 return `<div class="w-stack"><section class="w-block" id="w-session">${session()}</section>
 <div class="w-dashboard"><div class="w-stack">${snippet('订阅与节点',all.length?`<div class="w-counters"><button data-act="goto:2"><small>分组</small><b>${count}</b></button><button data-act="goto:1"><small>已启用节点</small><b>${all.length}</b></button><button data-act="goto:1"><small>有延迟结果</small><b>${[...delays.values()].filter(Number.isFinite).length}</b></button></div>`:emptyView(),all.length?mini('import','导入','plus'):'')}
 ${snippet('运行流量','<div id="w-live">'+runtimeBody()+'</div>',mini('goto:4','查看连接','activity'))}
 ${snippet('最近操作',events.length?events.slice(0,4).map(([t,msg])=>`<div class="w-event"><time>${esc(t)}</time>${esc(msg)}</div>`).join(''):note(explainer),mini('goto:8','日志','scroll-text'))}</div>
 <div class="w-stack">${snippet('配置概览',group)}${snippet('本机存储',note(lockKey?'本地自动加密保存已启用。':vaultBlob?'本机已有加密工作区，请解锁或使用当前临时会话。':'临时会话。刷新或关闭页面会丢失尚未另存的配置。')+`<div class="w-actions">${mini('goto:10','备份管理','lock-keyhole')}${!lockKey?mini(vaultBlob?'unlock':'enable',vaultBlob?'解锁':'启用保存'):''}</div>`)}</div></div></div>`
}
function runtimeBody(){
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
function connectionRows(){
 const all=liveRows().filter(r=>{
  const m=r.metadata||{}
  return [m.host,m.destinationIP,m.process,m.network,r.rule,...(r.chains||[])].join(' ').toLowerCase().includes(connectionFilter.toLowerCase())
 })
 return all.slice(0,400).map(r=>{
  const m=r.metadata||{}
  return `<div class="w-split"><div class="w-grow"><b>${esc(m.host||m.destinationIP)}:${esc(m.destinationPort)}</b><small>${esc([m.network,m.process,r.rule,(r.chains||[]).join(' ← ')].filter(Boolean).join(' · '))}</small></div><span>↓ ${fmt(r.download)}　↑ ${fmt(r.upload)}</span>${mini('close:'+r.id,'断开','','danger')}</div>`
 }).join('')+(all.length>400?note('显示前 400 条，请缩小筛选范围。'):'')||note(stat.running?'暂无匹配的连接。':'尚未启动本机内核。')
}
function configPage(){
 let body
 try{
  const config=currentModel(),labels=['规则','全局','直连']
  const masked=JSON.stringify(config,(k,v)=>/(password|uuid|key|token|secret|authorization|client_id|short_id|headers|username|auth_str|private|path|certificate|session|psk|plugin_opts|url|service_name|early_data|auth|ticket)/i.test(k)?'••••••':v,2)
  body=note('当前模式为'+labels[model.mode]+'，预览隐藏常见凭据。导出配置给独立 sing-box，导出运行方案给 infin（保留 Smart、故障转移和轮询）。两者都含明文凭据。')+`<pre class="w-source">${esc(masked)}</pre>`
 }catch(e){body=note(problem(e))}
 return snippet('sing-box JSON',body,mini('check','内核校验','check')+mini('runtime-export','导出运行方案','download')+mini('export','导出配置','download','primary'))
}
function backupPage(){
 return `<div class="w-stack">${snippet('本机加密保存',note('默认只在内存中编辑。开启后，当前浏览器在相同地址和端口下可解锁本地配置。命令行请固定 --port。清除站点数据或更换浏览器会失去本地副本。')+
 `<div class="w-actions">${vaultBlob?(lockKey?mini('lock','锁定配置','lock-keyhole'):mini('unlock','解锁','lock-keyhole','primary')):''}${mini('enable',lockKey?'更换密码':'启用加密保存')}${vaultBlob?mini('forget','清除本地保存','','danger'):''}</div>`)}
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
  latestStatus='GitHub 最新稳定版 '+version+'。'+(stat.version===version?'当前版本与官方一致。':!version.startsWith('1.14.')?'当前受管模式仅支持 1.14.x。':'此操作仅检查版本。')
 }catch{latestStatus='未能从 GitHub 读取版本。请检查网络或稍后重试，当前内核未变更。'}
 finally{queryingRelease=false;if(tab===11)render()}
}
function kernelPage(){
 const source=stat.managed?(stat.autoUpdate?'受管 · 启动时检查更新':'受管 · 使用本地版本'):'外部程序'
 const windows=/Win/i.test(navigator.platform)
 const command=windows?'.\\infin-console.exe':'./infin-console'
 const launch=flag=>'<pre class="w-source">'+command+' --'+flag+' --port 18652 --open</pre>'
 const title=connected?(stat.available?'sing-box '+stat.version:'未找到 sing-box'):'未连接控制台'
 return '<div class="w-stack">'+snippet('当前内核','<p>'+esc(title)+'</p>'+note(connected?source:'请在本机启动 infin-console，再打开终端输出的地址。')+
  (stat.updateInfo?note(stat.updateInfo):'')+(latestStatus?note(latestStatus):''),token?mini('check-version',queryingRelease?'检查中…':'检查更新','refresh-cw'):mini('help','如何运行','circle-help'))+
  snippet('受管内核',note('以下命令在控制台程序所在目录运行。先备份配置、停止内核并退出旧控制台。保留你原来的 --port 端口，以便读取相同的本机工作区。')+
   '<h3>首次安装或启动时更新</h3>'+note('使用此参数启动时会连接 GitHub，下载匹配平台的官方稳定版 1.14.x，核对发布包 SHA-256。与手动指定的 --core 互斥，不改写外部程序。')+launch('auto-update')+
   '<h3>使用已有受管内核</h3>'+launch('managed-core')+
   '<h3>切回上一版</h3>'+note('本机需要已经保留另一受管版本。回退后请先校验配置。')+launch('rollback-core'))+'</div>'
}
function body(){
 switch(tab){
 case 0:return overview()
 case 1:return nodesPage()
 case 2:return snippet('订阅与分组',note('启用的分组会合并为一个节点列表。定时刷新需要本机控制台页面保持打开，编辑策略、规则、DNS 或网络时会暂停。更新不会中断当前连接，需手动应用新配置。')+profileRows(),mini('all-refresh','刷新全部','refresh-cw')+mini('import','导入','plus','primary'))
 case 3:return '<div class="w-stack"><div class="w-strategies">'+groupPage()+snippet('动态策略实况','<div id="w-stats">'+statusPanel()+'</div>')+'</div><div id="w-groups"></div></div>'
 case 4:return snippet('实时连接',`<div class="w-tools"><input id="conn-filter" aria-label="筛选连接" placeholder="域名、进程、协议或规则" value="${esc(connectionFilter)}"></div><div id="w-conns">${connectionRows()}</div>`)
 case 5:case 6:case 7:return `<div class="w-stack">${tab===7?snippet('系统代理',note('由 sing-box 的 mixed 入站设置，正常停止时恢复。异常退出后请核对系统代理。')+mini('system',model.system?'已勾选，点击取消':'选择系统代理','globe',model.system?'selected':'')):''}<div id="w-policy"></div></div>`
 case 8:return `<div class="w-stack">${snippet('本机服务事件','<pre class="w-source" id="w-log">'+esc(logs.join('\n')||'尚无服务记录')+'</pre>')}${snippet('工作区操作',events.map(([t,msg])=>`<div class="w-event"><time>${esc(t)}</time>${esc(msg)}</div>`).join('')||note('暂无操作。'),mini('clear-log','清空操作记录'))}</div>`
 case 9:return configPage()
 case 10:return backupPage()
 case 11:return kernelPage()
 }
}
function render(){
 document.title='infin · '+names[tab]
 const app=$('#app')
 app.className='w-root'+(drawer?' open':'')
 const navigation=names.map((n,j)=>`<button class="w-nav ${tab===j?'current':''}" data-act="goto:${j}">${i(symbols[j],17)}${n}</button>`).join('')
 app.innerHTML=`<nav class="w-side"><button class="w-brand" data-act="goto:0">${brandMark('work')}infin</button>${navigation}<div class="w-grow"></div><button class="w-nav" data-act="help">${i('circle-help',17)}运行说明</button></nav><button class="w-mask" aria-label="关闭菜单" data-act="menu"></button>
 <main class="w-main"><header class="w-head"><button class="w-menu ico" data-act="menu" aria-label="菜单">${i('menu')}</button><h1>${names[tab]}</h1><div class="w-grow"></div><span class="w-label">${hosted?'本机控制台':'离线编辑'} · ${lockKey?'加密保存':'临时会话'}</span>${hosted?'':mini('demo','演示','monitor-smartphone')}${mini('theme','',isNight()?'sun':'moon','w-theme')}</header>
 <article>${dirty&&stat.running&&tab!==0?`<div class="w-dirty"><span>有尚未应用的配置</span>${mini('start','应用更改')}</div>`:''}${body()}</article></main>`
 const target=$('#w-policy')
 const groups=$('#w-groups')
 if(groups)groups.replaceChildren(InfinGroups.view(model.groups,list().map(r=>r.tag),next=>{model.groups=next;markChanged('策略组已保存')}))
 if(target)target.replaceChildren(InfinPolicy.view(model.policy,['rules','dns','network'][tab-5],[...list(),...model.groups].map(r=>r.tag),next=>{model.policy=next;markChanged('已保存到工作区')}))
 const strategy=$('#strategy')
 if(strategy){
  const weight=InfinGroups.priorityField(model.priority,model.evaluateBeforeUse)
  $('#smart-weight').append(weight.box)
  const kind=strategy.elements.kind
  kind.onchange=()=>{weight.box.hidden=kind.value!=='smart'}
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
   model.interval=+d.get('interval');model.tolerance=+d.get('tolerance');markChanged('策略已保存')
  }
 }
 if($('#conn-filter'))$('#conn-filter').oninput=e=>{connectionFilter=e.target.value;$('#w-conns').innerHTML=connectionRows()}
 if($('#node-filter')){
  $('#node-filter').oninput=e=>{filter=e.target.value;refreshNodes()}
  $('#profile-filter').onchange=e=>{groupFilter=Number(e.target.value);refreshNodes()}
 }
}


function resetRuntime(){
 traffic={connections:[]};runtime={};strategyStats=[];shownStats=[];smartRevision++;lastTraffic=null;historyDown=[];historyUp=[]
}
async function poll(){
 if(checking||!token||busy)return
 checking=true
 const before=[stat.running,stat.pid,stat.available,connected].join()
 try{
  stat=await api('status')
  connected=true
  if(stat.running){
   if(+runKey!==stat.pid)dirty=true
   try{
    traffic=await api('connections')
    const now=Date.now()
    for(const [name,target] of [['downloadTotal',historyDown],['uploadTotal',historyUp]]){
     const rate=lastTraffic?Math.max(0,(traffic[name]-lastTraffic[name])*1000/(now-lastTraffic.time)):0
     target.push(rate||0);if(target.length>60)target.shift()
    }
    lastTraffic={time:now,downloadTotal:traffic.downloadTotal,uploadTotal:traffic.uploadTotal}
    if(!runtime.PROXY||tab===0)runtime=(await api('proxies')).proxies||{}
   }catch{resetRuntime()}
  }else{resetRuntime();dirty=false}
  if(tab===3&&stat.running){
   const rev=smartRevision
   const result=await api('strategies')
   if(rev===smartRevision)strategyStats=result.groups||[]
  }
  if(tab===8)logs=(await api('logs')).lines||[]
 }catch{connected=false;stat={running:false};resetRuntime()}
 finally{checking=false}
 if(before!==[stat.running,stat.pid,stat.available,connected].join()&&!document.querySelector('dialog')&&(tab===0||tab===11))render()
 if($('#w-session'))$('#w-session').innerHTML=session()
 if($('#w-live'))$('#w-live').innerHTML=runtimeBody()
 if($('#w-conns')&&!$('#w-conns').matches(':focus-within'))$('#w-conns').innerHTML=connectionRows()
 const stats=$('#w-stats')
 if(stats&&!document.querySelector('dialog')){
  const html=statusPanel()
  if(stats.rendered!==html){
   const focused=stats.contains(document.activeElement)&&document.activeElement.dataset.act
   stats.innerHTML=stats.rendered=html
   if(focused)Array.from(stats.querySelectorAll('[data-act]')).find(b=>b.dataset.act===focused)?.focus({preventScroll:true})
  }
 }
 if($('#w-log'))$('#w-log').textContent=logs.join('\n')||'尚无服务记录'
}
function showHelp(){
 openDialog('启动本机控制台',`<p>离线文件可导入、编辑和导出。真实启停、订阅网址更新、延迟与连接需要本机服务。</p><ol><li>解压对应平台的 infin-console 包，准备带 Clash API 的 sing-box。也可在「内核管理」查看自动安装命令。</li><li>在终端中指定内核路径，保持终端运行。</li></ol>
 <pre class="w-source">.\\infin-console.exe --core .\\sing-box.exe --port 18652 --open\n\n./infin-console --core ./sing-box --port 18652 --open</pre>
 <p>浏览器打开后导入并校验配置。离线工作区可以用加密备份迁移。控制台地址含有访问令牌，请勿分享。关闭网页不会停止内核。</p>`)
}
async function apply(kind){
 if(!token)return showHelp()
 const config=currentModel(),plans=selectionPlan(),probe=model.probe
 const hasTun=config.inbounds.some(x=>x.type==='tun')
 const sys=config.inbounds.some(x=>x.set_system_proxy)
 const execute=async()=>{
  if(busy)issue('正在处理上一个请求。')
  busy=true
  try{
   const result=await api(kind,{config,plans,probe,allowTun:hasTun,allowSystemProxy:sys})
   if(kind==='start'){
    resetRuntime();stat=result;runKey=String(stat.pid);dirty=false
    try{dirty=probe!==model.probe||JSON.stringify(plans)!==JSON.stringify(selectionPlan())||JSON.stringify(config)!==JSON.stringify(currentModel())}catch{dirty=true}
   }
   say(kind==='check'?'sing-box 配置校验通过':'内核已启动并应用配置')
   render()
  }finally{busy=false;poll()}
 }
 if(kind==='check'&&!sys&&!hasTun)return execute()
 const start=kind==='start'
 openDialog(start?'启动并应用配置':'校验配置',`<p>${start?stat.running?'重启将中断当前连接。':'启动后将按照当前配置处理流量。':'仅检查配置，不启动网络监听。'}</p>
 ${note('混合端口 127.0.0.1:'+model.policy.port+' · '+['规则','全局','直连'][model.mode])}
 ${hasTun?checked('tun','确认配置含 TUN。运行时会修改系统路由，可能需要管理员权限。'):''}
 ${sys?checked('sys','确认配置含系统代理。运行时会更改系统代理，异常退出后请核对设置。'):''}
 ${start&&config.route.rule_set?.length?note('本次将下载远程规则集。请确认来源可信，更新频率按规则集设置执行。'):''}
 ${start&&plans.some(p=>p.evaluateBeforeUse)?note('Smart 首次选路前会通过节点访问 gstatic。若全部测速失败，该次连接将失败。'):''}
 ${start&&(model.auto||probe&&plans.length||model.groups.some(g=>g.type==='urltest'))?note('定时测试会通过节点访问 gstatic 测试地址。'):''}`,async d=>{
  if((hasTun&&!d.has('tun'))||(sys&&!d.has('sys')))issue('请确认已了解所选网络设置的影响。')
  await execute()
 },start?'确认启动':'确认校验')
}
async function dispatch(code){
 const [action,arg]=code.split(':'),j=Number(arg)
 const p=model.profiles[j]
 switch(action){
 case 'goto':tab=j;drawer=false;render();window.scrollTo(0,0);poll();break
 case 'menu':drawer=!drawer;$('#app').classList.toggle('open',drawer);break
 case 'theme':document.body.classList.toggle('dark');localWrite(uiKey,isNight()?'dark':'light');updateIcon();document.querySelector('.w-theme').innerHTML=i(isNight()?'sun':'moon',16);break
 case 'demo':window.open(location.pathname+'?demo=1','_blank','noopener,noreferrer');break
 case 'help':showHelp();break
 case 'check-version':await checkVersion();break
 case 'enable':case 'unlock':case 'backup':case 'restore':protectDialog(action);break
 case 'lock':
  if(lockKey){
   const blob=await protect(lockKey,salt,model)
   if(!localWrite(vaultKey,blob))issue('无法保存，保留当前工作区。')
   vaultBlob=blob;rev++;lockKey=null;salt=null;model=blank();tab=0
   filter='';groupFilter=-1;connectionFilter='';events=[];delays.clear();rates.clear();lastFetch.clear()
   say('已锁定编辑内容，运行中的内核不受影响');render()
  }break
 case 'forget':confirmAction('清除本机副本','清除后只能使用已导出的备份恢复。当前正在编辑的内容会留在内存中。',()=>{
  if(!localWrite(vaultKey,''))issue('无法清除，请核对浏览器设置。')
  rev++;lockKey=null;salt=null;vaultBlob='';render()
 },'清除');break
 case 'mode':model.mode=j;markChanged('出站模式已保存');break
 case 'system':model.system=!model.system;markChanged('系统代理设置已保存，启动内核时生效');break
 case 'import':importDialog();break
 case 'profile':editProfile(j);break
 case 'refresh':await refresh(p);break
 case 'all-refresh':{
  const online=model.profiles.filter(p=>p.url&&p.enabled)
  if(!online.length)issue('没有已启用的网址订阅。')
  for(const p of online)await refresh(p)
  break
 }
 case 'remove':confirmAction('移除分组','将移除该分组及其所有节点。',()=>{model.profiles.splice(j,1);groupFilter=-1;lastFetch.delete(p);markChanged('已移除分组',true)},'移除');break
 case 'smart-control':case 'smart-reset':case 'smart-log':{
   const g=shownStats[j]
   if(!g||g.type!=='smart'||!stat.running)issue('当前策略组不可用，请刷新后重试。')
   if(action==='smart-log')showDecisions(g)
   else if(action==='smart-reset')resetSmart(g)
   else smartControl(g,g.members[Number(code.split(':')[2])])
   break
  }
  case 'pick':await pickNode(j);break
 case 'test':await testNode(list()[j]);break
 case 'test-all':{
  if(!list().length)issue('暂无可测节点。')
  if(!stat.running||dirty)issue('请先启动或应用当前配置。')
  confirmAction('批量测试延迟','将通过全部已启用的节点访问 gstatic 测试地址，最多同时测试 4 个节点。测速结果会参与 Smart 选路。',async()=>{
   const jobs=list()
   await Promise.all(Array.from({length:4},async()=>{while(jobs.length)await testNode(jobs.shift())}))
   say('延迟测试结束')
  },'开始测试');break
 }
 case 'speed':checkBandwidth([list()[j]]);break
 case 'speed-all':checkBandwidth(list().filter(r=>groupFilter===-1||r.j===groupFilter));break
 case 'sort':sortLatency=!sortLatency;render();break
 case 'add':editNode(-1);break
 case 'edit':editNode(j);break
 case 'share':showShare(j);break
 case 'delete':{
  const r=list()[j]
  confirmAction('删除节点','移除 '+r.tag+'？远程源刷新后可能重新出现。',()=>{model.profiles[r.j].nodes.splice(r.k,1);markChanged('已删除节点',true)},'删除');break
 }
 case 'start':case 'check':await apply(action);break
 case 'runtime-export':{
  const runtimeFile={format:'infin-runtime-v1',config:currentModel(),plans:selectionPlan(),probe:model.probe}
  confirmAction('导出 infin 运行方案','保存当前节点、路由与动态策略快照，包含明文凭据。可在 Linux 等平台用 infin-console --profile 运行。请勿分享。不会导出订阅刷新任务。',()=>download('infin-runtime.json',JSON.stringify(runtimeFile,null,2)),'导出');break
 }
 case 'export':{
  const conf=currentModel()
  confirmAction('导出明文配置',(selectionPlan().length?'动态策略将在独立核心中变为手动选择。':'')+'含完整连接凭据。运行此文件时会启用其中的监听和路由，请勿公开分享。'+(model.system||model.policy.tun?'当前包含系统代理或 TUN。':''),()=>download('infin-config.json',JSON.stringify(conf,null,2)),'导出');break
 }
 case 'stop':confirmAction('停止内核','当前控制台管理的连接将断开。',async()=>{
  stat=await api('stop',{});resetRuntime();runKey='';dirty=false;say('内核已停止');render()
 },'停止');break
 case 'close':await api('connections/'+encodeURIComponent(arg),null,'DELETE');say('已断开连接');await poll();break
 case 'clear-log':events=[];render();break
 }
}
async function schedule(){
 if(!token||document.querySelector('dialog')||busy||[3,5,6,7].includes(tab))return
 for(const p of model.profiles){
  if(!p.enabled||!p.url||!(p.period>=1))continue
  const due=Math.max(Number(p.at)||0,lastFetch.get(p)||0)+p.period*60000
  if(Date.now()>=due)await refresh(p,true)
 }
}
function init(){
 if(hosted){
  const t=new URLSearchParams(location.hash.slice(1)).get('token')
  if(t&&/^[a-f0-9]{64}$/.test(t)){
   token=t
   history.replaceState(null,'',location.pathname)
   try{sessionStorage.setItem('infin-session',token)}catch{}
  }else try{token=sessionStorage.getItem('infin-session')||''}catch{}
 }
 document.body.dataset.device='workspace'
 document.body.classList.toggle('dark',storeGet(uiKey)==='dark')
 model=blank();vaultBlob=storeGet(vaultKey)
 updateIcon()
 $('#app').addEventListener('click',e=>{
  const b=e.target.closest('[data-act]')
  if(b&&!b.disabled)dispatch(b.dataset.act).catch(e=>say(problem(e)))
 })
 window.addEventListener('keydown',e=>{if(e.key==='Escape'){drawer=false;$('#app').classList.remove('open')}})
 window.addEventListener('beforeunload',e=>{if(!lockKey&&(model.profiles.length||JSON.stringify(model)!==JSON.stringify(blank()))){e.preventDefault();e.returnValue=true}})
 render();poll()
 if(token){setInterval(poll,2000);setInterval(schedule,15000)}
}
return {active,init}

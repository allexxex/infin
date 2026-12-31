// Subscription sources stay inside the workspace's normal protected storage.
// Never copy the URL, node credentials or file contents into the page summary.
const studioSubPeriods=[[0,'手动更新'],[15,'每 15 分钟'],[30,'每 30 分钟'],[60,'每小时'],[180,'每 3 小时'],[360,'每 6 小时'],[720,'每 12 小时'],[1440,'每天'],[10080,'每周']]
const studioSubModes={url:['globe','URL 导入','单独设置更新频率'],file:['file-text','文件导入','读取本地文件或二维码'],blank:['pencil','空白新建','手写或粘贴节点']}
function studioSubPeriod(p,minutes){
 const text=String(minutes).trim()
 if(!/^\d+$/.test(text)||Number(text)>43200)issue('请填写 0 至 43200 的整数，填 0 关闭自动更新。')
 const value=Number(text)
 if(value!==p.period&&Object.hasOwn(p,'seconds'))p.seconds=value*60
 p.period=value
}
function studioSubOptions(p){
 const many=studioSubPeriods.slice(),seconds=p.seconds%60?p.seconds:0
 const label=seconds?'每 '+seconds+' 秒':'每 '+p.period+' 分钟'
 if(!many.some(x=>x[0]===p.period))many.push([p.period,label])
 return many.concat([['custom','自定义…']]).map(([v,t])=>'<option value="'+esc(v)+'"'+(v===p.period?' selected':'')+'>'+esc(seconds&&v===p.period?label:t)+'</option>').join('')
}
function studioSubGuard(p,automatic,reset){
 if(!p?.sourceEdited||reset&&!automatic)return false
 if(!automatic)say('已跳过本地修改的订阅。可在订阅管理中单独还原来源。')
 return true
}
function studioSubFull(text){
 return /^[ \t]*\[\s*(?:Proxy Group|Rule|Ruleset)\s*\]/im.test(text)
}
function studioSubSource(p,text,parsed){
 // A combined profile can contain unrelated keys or scripts. Retain only
 // the actual node model there, as with a legacy or transformed source.
 const keep=!parsed?.nodesOnly&&typeof text==='string'&&text.length<=4194304&&!p.overrides?.length&&
  !p.externalPrefix&&!p.externalRelay&&!p.proxyAlias&&!p.sourceID&&
  !studioSubFull(text)&&!/^\s*\[(?!proxy\s*\]|interface\s*\]|peer\s*\])[^\]\r\n]+\]\s*$/im.test(text)&&
  !/(?:^|[,{])\s*["']?(?:proxy-groups|route|inbounds|rules|dns|script|proxy-providers)["']?\s*:/im.test(text)
 p.sourceText=keep?text.replace(/\r\n?/g,'\n'):''
 p.sourceNodes=keep?sourceStamp(p.nodes):''
}
function studioSubText(p){
 if(!p)return ''
 if(typeof p.sourceText==='string'&&p.sourceText&&p.sourceNodes===sourceStamp(p.nodes))return p.sourceText
 return p.nodes.length?JSON.stringify({outbounds:p.nodes},null,2):''
}
function studioSubDecode(text,allowBlank=false,preview=false){
 if(typeof text!=='string'||encoder.encode(text).length>4194304)issue('源文件不能超过 4 MiB。')
 if(!text.trim()&&allowBlank)return {format:'手动编写',warnings:[],outbounds:[],skipped:0}
 // An older subscription may only hold the validated node model. As in
 // validateProfile(), restore detours only for an explicit workspace edit.
 let doc
 if(text.trimStart().startsWith('{')){
  try{doc=JSON.parse(text)}catch{}
 }
 if(Array.isArray(doc?.outbounds)&&Object.keys(doc).length===1&&doc.outbounds.some(n=>n?.detour!==undefined)){
  const rows=doc.outbounds
  if(rows.some(n=>!n?.tag||!n.type))issue('包含前置代理的配置需要完整的节点名称和类型。')
  const parsed=parse(JSON.stringify({outbounds:rows.map(({detour,...n})=>n)}))
  if(parsed.skipped||parsed.outbounds.length!==rows.length)issue('请核对前置代理和组内节点。')
  parsed.outbounds=parsed.outbounds.map((n,j)=>{
   if(n.tag!==rows[j].tag)issue('前置代理配置中有重复或无效的名称。')
   try{return InfinProxyProfile.withDetour(n,rows[j].detour)}catch{issue('前置代理名称无效。')}
  })
  return parsed
 }
 const result=parse(text)
 return preview&&result.outbounds.length?result:requireSubscriptionNodes(result)
}
function studioSubFrequency(p,raw){
 const j=model.profiles.indexOf(p)
 if(j<0||!p.url||p.strategyOwned||refreshing.has(p))issue('此订阅已变化或正在更新，请稍后重试。')
 const next={...p}
 studioSubPeriod(next,raw)
 if(next.period===p.period)return
 model.profiles[j]=next
 lastFetch.delete(p)
 save();render()
 say(p.sourceEdited?'更新频率已保存，还原来源后恢复自动更新。':'已保存这份订阅的更新频率。')
}
function studioSubSelect(e){
 const select=e.target
 if(!select.matches?.('select[data-sub-frequency]'))return
 const p=model.profiles[+select.dataset.subFrequency]
 if(!p?.url)return
 const value=select.value
 select.value=String(p.period)
 if(value==='custom'){
  openDialog('自定义更新频率',input('period','更新间隔（分钟）',p.period,'type="number" required min="0" max="43200" step="1"')+
   note('1 至 43200 分钟，填 0 关闭自动更新。'),d=>studioSubFrequency(p,d.get('period')),'保存频率')
 }else try{studioSubFrequency(p,value)}catch(ex){say(problem(ex))}
}
function studioSubsPage(){
 // The host keeps #app and replaces its contents. A stable handler is added once.
 $('#app')?.addEventListener('change',studioSubSelect)
 const rows=model.profiles.filter(p=>!p.strategyOwned)
 const owned=model.profiles.filter(p=>p.strategyOwned)
 const header='<header class="ss-head"><h2>我的订阅</h2><div class="w-actions">'+
  mini('sub-web','网页导入','globe')+
  mini('resources','更新记录','history')+
  (rows.some(p=>p.enabled&&p.url&&!p.sourceEdited)?mini('sub-sync','全部更新','refresh-cw'):'')+
  mini('sub-new:url','添加订阅','plus','primary')+'</div></header>'
 const body=model.profiles.map((p,j)=>{
  if(p.strategyOwned)return ''
  const mode=p.url?'url':p.sourceKind==='file'?'file':'blank'
  const label=p.url?new URL(p.url).hostname:mode==='file'?'本地文件':p.manual||p.sourceKind==='blank'?'手动编写':'本地导入'
  const flags=[p.enabled?'':'已停用',p.sourceEdited?'本地已修改，暂停自动更新':'',p.overrides?.length?'本机覆盖 '+p.overrides.length+' 个':'',p.error?sourceFailureDetail(p)||'更新失败，保留原节点':''].filter(Boolean)
  const modeLabel=p.url?feedClients[savedFeedClient(p)]:''
  const details=[p.format===label||modeLabel.startsWith(p.format+' ')?'':p.format,modeLabel,p.name===label?'':label,p.at?when(p.at):''].filter(Boolean)
  const source='<span class="ss-icon">'+i(studioSubModes[mode][0],20)+'</span><div><h3>'+esc(p.name)+'</h3><small>'+p.nodes.length+' 个节点 · '+esc(details.join(' · '))+'</small>'+
   (flags.length?'<small class="ss-warning">'+esc(flags.join(' · '))+'</small>':'')+'</div>'
  const timing=p.url?'<label class="ss-period"><small>更新频率</small><select data-sub-frequency="'+j+'" aria-label="'+esc(p.name)+' 更新频率">'+studioSubOptions(p)+'</select></label>':'<div class="ss-period"><small>更新方式</small><span>手动编辑</span></div>'
  const sync=!p.url?'':p.sourceEdited?mini('sub-reset:'+j,'还原来源','rotate-ccw'):mini('refresh:'+j,refreshing.has(p)?'更新中':'刷新','refresh-cw')
  const tools='<div class="w-actions ss-actions">'+sync+mini('sub-edit:'+j,'编辑源文件','pencil','ss-edit')+
   '<details class="ss-more" name="ss-options"><summary aria-label="'+esc(p.name)+' 更多操作">'+i('ellipsis',17)+'</summary><div>'+
   (p.sourceEdited?'':mini('profile:'+j,'订阅设置','settings-2'))+(p.url?mini('dns-check:'+j,'诊断','activity'):'')+
   (p.url&&p.overrides?.length&&!p.sourceEdited?mini('sub-reset:'+j,'还原来源','rotate-ccw'):'')+mini('remove:'+j,'移除','trash-2','danger')+'</div></details></div>'
  const retry=p.url&&!dohAllowed(p)&&['fake_dns','doh_failed'].includes(p.error)?
   '<div class="w-dns-retry" data-origin="'+esc(subscriptionOrigin(p.url))+'">'+dohPanel(label)+mini('doh-refresh:'+j,dohRetryText,'','primary')+'</div>':''
  return '<div class="ss-row"><div class="ss-feed">'+source+'</div>'+timing+tools+retry+'</div>'
 }).join('')
 const quick=Object.entries(studioSubModes).map(([k,[ic,title,tip]])=>'<button type="button" data-act="sub-new:'+k+'"><span class="ss-icon">'+i(ic,18)+'</span><span>'+title+'<small>'+tip+'</small></span></button>').join('')
 const managed=owned.length?'<div class="ss-guide">'+i('layers',16)+'<span>当前策略文件还提供 '+owned.reduce((n,p)=>n+p.nodes.length,0)+' 个节点。切换策略文件时会一同切换。</span>'+mini('sp-list','管理策略文件')+'</div>':''
 return '<section class="ss-page">'+header+body+managed+'<div class="ss-guide">'+i('shield-check',16)+
  '<span>支持 Clash 和 Shadowrocket 订阅。仅同步节点，保留当前策略和 DNS。</span>'+mini('sub-legacy','更多导入方式')+'</div>'+
  '<div class="ss-create">'+quick+'</div></section>'
}
async function studioSubsAction(code){
 if(code==='sub-web')return studioWebSettings()
 const [action,arg]=code.split(':'),j=Number(arg),p=model.profiles[j]
 if(p?.strategyOwned)issue('此来源由策略文件管理，请在策略配置中修改。')
 if(action==='sub-sync'){
  const owner=model
  for(const entry of owner.profiles){
   if(owner!==model)return
   if(entry.enabled&&entry.url&&!entry.sourceEdited&&!entry.strategyOwned)await refresh(entry)
  }
  return
 }
 if(action==='sub-new'&&Object.hasOwn(studioSubModes,arg))return studioSubEditor(null,arg)
 if(action==='sub-edit'&&p)return studioSubEditor(p,p.url?'url':p.sourceKind==='file'?'file':'blank')
 if(action==='sub-reset'&&p?.url){
  return confirmAction('还原订阅来源','将重新读取「'+p.name+'」，成功后清除本地源文件修改和本机节点覆盖。读取失败时保留原内容。',(d,form)=>{
   // Allow the real refresh guard to observe an idle editor.
   form.closest('dialog').addEventListener('close',()=>{
    if(model.profiles[j]===p)refresh(p,false,null,true).catch(ex=>say(problem(ex)))
   },{once:true})
  },'还原来源')
 }
 if(action==='sub-legacy')return importDialog()
}

// Work against a candidate so bad input can never replace a working feed.
// A timer only owns remote nodes. A user-edited document owns its entire set
// until explicitly restored, including deletions, additions and renames.
function studioSubCandidate(p,{kind,text,name,url,minutes,enabled,consent,downloaded,subscriptionClient=savedFeedClient(p),view,confirmPartial}){
 if(p&&!model.profiles.includes(p))issue('订阅已变化，请重新打开。')
 const remote=kind==='url'
 const address=remote?subscriptionAddress(url):'',client=remote?feedClient(subscriptionClient):''
 if(address&&downloaded===undefined&&(address!==p?.url||client!==savedFeedClient(p)))issue('请先读取此地址并核对来源和兼容模式。')
 const same=!!p&&downloaded===undefined&&text===studioSubText(p)
 const localEdit=remote&&!same&&text!==downloaded
 const label=String(name||'').trim()||(address?new URL(address).hostname:'订阅 '+(model.profiles.length+1))
 if(label.length>64||/[\u0000-\u001f\u007f]/.test(label))issue('请将订阅名称缩短至 64 个字符以内。')
 let next={...p}
 if(same&&view?.reparsed){
  next.nodes=view.nodes
  studioSubSource(next,text)
 }else if(!same){
  const parsed=studioSubDecode(text,!remote&&kind==='blank',!!confirmPartial)
  if(parsed.skipped&&!confirmPartial(parsed))return null
  if(remote&&downloaded!==undefined&&p){
   const reset=address!==p.url||localEdit||!!p.sourceEdited
   next=refreshedProfile(p,parsed,reset,text).profiles[model.profiles.indexOf(p)]
  }else{
   next.nodes=parsed.outbounds
   next.format=parsed.format
   delete next.overrides
   resourcesChangedAt(next,p,Date.now(),next.nodes)
   studioSubSource(next,text,parsed)
  }
  next.sourceEdited=localEdit
 }
 Object.assign(next,{name:label,url:address,sourceKind:kind,enabled})
 // Keep the source intact. Only the edited nodes override a later refresh.
 if(view)for(const [index,node] of view.edits){
  if(next.nodes[index]?.tag!==view.nodes[index].tag)issue('节点已变化，请重新检查订阅。')
  next=editSourceNode(next,index,node)
 }
 setFeedClient(next,client)
 studioSubPeriod(next,remote?minutes:0)
 setDoh(next,!!consent&&remote)
 const runtime=!p||p.enabled!==enabled||JSON.stringify(p.nodes)!==JSON.stringify(next.nodes)
 return {candidate:checkedSourceProfile(p,next),runtime,next}
}
function studioSubEditor(p,kind){
 if(p&&refreshing.has(p))issue('此订阅正在更新，请稍后再试。')
 const owner=model,version=rev,original=p?JSON.stringify(p):'',base=studioSubText(p)
 const tabs=Object.entries(studioSubModes).map(([mode,[icon,title]])=>
  '<button type="button" data-origin="'+mode+'">'+i(icon,16)+title+'</button>').join('')
 const period=p?.url?p:{period:0}
 const body=(p?'':'<div class="ss-tabs">'+tabs+'</div>')+
  '<div class="ss-pair">'+input('label','订阅名称',p?.name||'','maxlength="64" placeholder="输入名称" autocomplete="off"')+
  '<div data-remote><label class="w-field">自动更新频率<select name="frequency">'+studioSubOptions(period)+'</select></label>'+
  input('minutes','更新间隔（分钟）',period.period,'type="number" min="0" max="43200" step="1" placeholder="0 关闭自动更新"')+'</div></div>'+
  '<div data-remote><div class="ss-read">'+input('url','来源 URL','','type="password" autocomplete="off" spellcheck="false" placeholder="https://… 或 sub://…"')+
  '<button type="button" data-read class="work-btn">'+i('cloud-download',15)+'读取订阅</button></div>'+
  '<div class="ss-pair">'+feedClientField(p)+'<small>每次只用所选标识读取一次，自动识别格式。若服务商限制激活次数，请避免反复读取或更换标识。</small></div>'+
  dohPanel(p?.url?new URL(p.url).hostname:'',p?dohAllowed(p):false,!!p?.url)+'</div>'+
  '<div class="ss-file" data-file>'+input('file','选择本地文件或二维码图片','','type="file" accept=".txt,.yaml,.yml,.json,.conf,.ini,.list,.png,.webp,.jpg,.jpeg,text/plain"')+'</div>'+
  '<div class="ss-feedback" role="status" data-feedback></div>'+
  '<div class="ss-codebar">'+i('file-text',16)+'<label for="ss-code">源文件</label>'+
  '<button data-node-view type="button" class="work-btn">编辑节点</button>'+
  '<button data-check type="button" class="work-btn">'+i('check',15)+'检查</button></div>'+
  '<div data-decoded hidden><label class="w-field"><select data-node-picker aria-label="选择节点"></select></label>'+
  '<textarea id="ss-entry" spellcheck="false" autocapitalize="off" autocomplete="off" rows="10" aria-label="节点配置"></textarea></div>'+
  '<textarea name="source" id="ss-code" spellcheck="false" autocapitalize="off" autocomplete="off" rows="8" placeholder="粘贴 Clash YAML、Base64、节点分享链接、sing-box 或 Xray JSON。只导入独立节点。"></textarea>'+
  '<div class="ss-foot">'+checked('enabled','启用此订阅',p?.enabled??true)+
  '<small data-help></small></div>'
 let downloaded,loadedURL='',loadedClient='',loading=false,reading=false,hasChanges=false,loadVersion=0,view
 const current=()=>{
  if(owner!==model||rev!==version||p&&(!model.profiles.includes(p)||JSON.stringify(p)!==original))
   issue('工作区已变化，请重新打开订阅。')
 }
 const form=openDialog(p?'编辑源文件':'添加订阅',body,async(data,_,trigger)=>{
  if(loading)issue('正在读取本地文件，请稍候。')
  current()
  if(offerSubscription())return false
  const remote=kind==='url',url=remote?subscriptionAddress(data.get('url')):''
  const client=remote?feedClient(data.get('subscriptionClient')??savedFeedClient(p)):''
  const retry=trigger&&trigger!==submit
  const matching=downloaded!==undefined?loadedURL===url&&loadedClient===client:p?.url===url&&savedFeedClient(p)===client
  if(remote&&(reading||retry||!matching)){
   if((nodeChanges()||!retry&&(source.value!==base||p?.sourceEdited||p?.overrides?.length)&&
    source.value!==downloaded)&&!window.confirm('重新读取将替换编辑框中的内容。保存前不会改动订阅，继续读取吗？'))return false
   const answer=await dns.read(url,trigger,client)
   if(!answer)return false
   current()
   if(typeof answer.text!=='string'||encoder.encode(answer.text).length>4194304)issue('来源过大，请使用 4 MiB 以内的文件。')
   if(!answer.text.trim())issue('来源为空，已保留当前内容。')
   loadedURL=url;loadedClient=client
   dns.reset(url)
   closeNodes()
   source.value=answer.text
   downloaded=source.value
   hasChanges=true
   updateHelp()
   inspect()
   return false
  }
  if(!captureNode())return false
  const text=source.value
  if(p?.nodes.length&&!text.trim()&&!window.confirm('这会清空此订阅中的节点，仍要保存吗？'))return false
  const result=studioSubCandidate(p,{
   kind,text,name:data.get('label'),url,subscriptionClient:client,enabled:data.has('enabled'),consent:remote&&dns.remember(url),
   minutes:data.get('frequency')==='custom'?data.get('minutes'):data.get('frequency'),
   downloaded:remote?downloaded:undefined,view,
   confirmPartial:r=>window.confirm([subscriptionSummary(r),...r.warnings.slice(0,3),'只保存可用节点吗？自动刷新遇到不完整结果时仍会保留原订阅。'].join('\n'))
  })
  if(!result)return false
  const {candidate,runtime,next}=result
  const kept=new Set(next.overrides?.map(o=>o.source))
  if(p?.overrides?.some(o=>!kept.has(o.source))&&!window.confirm('保存将用编辑框中的节点替代原有的本机节点覆盖。继续吗？'))return false
  const drop=remote&&subscriptionDrop(p,next.nodes.length)
  if(drop&&!window.confirm(drop+'确认用这些节点替换原订阅吗？'))return false
  if(runtime&&next.enabled&&list(candidate).length)await checkSourceModel(candidate)
  current()
  rememberVersion(model,candidate,p?'编辑订阅之前':'添加订阅之前')
  model=candidate
  if(p)lastFetch.delete(p)
  groupFilter=-1;filter=''
  if(!p)tab=2
  const msg=next.sourceEdited?'本地修改已保存，自动更新已暂停。':'订阅已保存。'
  if(runtime)markChanged(msg+(stat.running?'请应用更改。':''),true)
  else{save();say(msg);render()}
 },'保存订阅')
 const dialog=form.closest('dialog')
 dialog.classList.add('ss-dialog')
 const get=s=>form.querySelector(s),fields=form.elements,source=fields.source
 const submit=get('footer [type=submit]'),feedback=get('[data-feedback]')
 const entry=get('#ss-entry'),picker=get('[data-node-picker]'),switcher=get('[data-node-view]'),caption=get('.ss-codebar label')
 const error=get('.w-error')
 source.value=base
 fields.url.value=p?.url||''
 const dns=dohDialog(form,p?.url?p:null)
 const drafts={url:'',file:'',blank:''}
 const updateHelp=()=>{
  const remote=kind==='url'
  const local=remote&&(downloaded===undefined?p?.sourceEdited||source.value!==base:source.value!==downloaded)
  get('[data-help]').textContent=local?'本地修改仅保存在本机，自动更新将暂停。':
   view?remote?'以 JSON 编辑节点。刷新时保留本机修改，可在「还原来源」中清除。':'以 JSON 编辑节点。点击「保存订阅」一起保存。':
   p?.nodes.length&&base&&!p.sourceText&&downloaded===undefined?'原文未留存，已从当前节点生成可编辑的 JSON。':
   remote?'仅同步节点。请妥善保管地址和源文件中的凭据。':kind==='file'?'只保存本地副本，不会改写原文件。':'可以先保存空订阅，稍后添加节点。'
 }
 // Keep decoded drafts separate from the source text. Merely inspecting
 // Base64 must never suspend updates or cause another subscription request.
 const nodeChanges=()=>view&&(view.reparsed||view.edits.size||entry.value!==view.text)
 const closeNodes=()=>{
  view=undefined
  picker.innerHTML='';entry.value=''
  get('[data-decoded]').hidden=true;source.hidden=false
  caption.htmlFor='ss-code';caption.textContent='源文件'
  switcher.textContent='编辑节点'
 }
 const showNode=index=>{
  view.index=index;picker.value=String(index)
  entry.value=view.text=JSON.stringify(view.edits.get(index)||view.nodes[index],null,2)
 }
 const openNodes=nodes=>{
  if(!nodes.length)issue('请先读取或粘贴节点。')
  view={nodes,edits:new Map()}
  picker.innerHTML=nodes.map((n,i)=>'<option value="'+i+'">'+(i+1)+' · '+esc(n.tag)+'</option>').join('')
  source.hidden=true;get('[data-decoded]').hidden=false
  caption.htmlFor='ss-entry';caption.textContent='节点配置'
  switcher.textContent='源文件'
  showNode(0);updateHelp()
  get('[data-decoded]').scrollIntoView?.({block:'nearest'})
 }
 const captureNode=()=>{
  if(!view||entry.value===view.text)return true
  const {index,nodes,edits}=view,original=nodes[index]
  const node=parseNodeEdit(entry.value,edits.get(index)||original)
  if(!node)return false
  if(nodes.some((n,j)=>j!==index&&(edits.get(j)||n).tag===node.tag))issue('本组已有同名节点。')
  if(JSON.stringify(InfinCodec.canonical(node))===JSON.stringify(InfinCodec.canonical(original)))edits.delete(index)
  else edits.set(index,node)
  view.text=entry.value
  if(picker.options)picker.options[index].textContent=(index+1)+' · '+node.tag+(edits.has(index)?' *':'')
  return true
 }
 picker.onchange=()=>{
  const index=Number(picker.value)
  picker.value=String(view.index)
  try{
   if(!captureNode())return
   error.hidden=true;showNode(index)
  }catch(ex){dialogError(form,ex)}
 }
 const encoded=()=>!!source.value.trim()&&/^[\da-zA-Z+/=_\s-]+$/.test(source.value)
 const inspect=(edit=false)=>{
  if(!captureNode())return
  error.hidden=true
  updateHelp()
  feedback.textContent=''
  const result=studioSubDecode(source.value,kind==='blank',true)
  const retain=p?.url===loadedURL&&source.value===downloaded&&!p?.sourceEdited
  let nodes=result.outbounds
  if(p&&downloaded===undefined&&source.value===base){
   // Old decoders could discard WS options. Only offer an offline rebuild
   // for the original, unmodified source and the same set of endpoints.
   const canReparse=!nodeChanges()&&!p.sourceEdited&&!p.overrides?.length&&p.sourceText===base&&
    p.sourceNodes===sourceStamp(p.nodes)&&!result.skipped&&nodes.length===p.nodes.length&&nodes.length&&
    nodes.every((n,k)=>['type','tag','server','server_port'].every(key=>n[key]===p.nodes[k][key]))&&
    JSON.stringify(InfinCodec.canonical(nodes))!==JSON.stringify(InfinCodec.canonical(p.nodes))
   if(canReparse&&window.confirm('新版从本机保存的原文中解析出了不同的节点参数。预览新版结果吗？保存后才会替换，无需重新下载。')){
    openNodes(nodes);view.reparsed=true;hasChanges=true
   }else nodes=p.nodes
  }
  else if(p&&downloaded!==undefined&&(p.sourceID||p.externalPrefix||p.externalRelay||p.proxyAlias))
   nodes=refreshedProfile(p,result,!retain,source.value).profiles[model.profiles.indexOf(p)].nodes
  else if(retain)nodes=overridesFor(p,nodes)
  if(!view&&(edit||encoded()))openNodes(nodes)
  if(view)nodes=view.nodes.map((node,index)=>view.edits.get(index)||node)
  const warnings=result.warnings.filter(w=>!result.ignored||!w.startsWith('已略过内置出站'))
  feedback.textContent=[subscriptionSummary(result),subscriptionDrop(p,nodes.length),...warnings].filter(Boolean).join(' ')
  feedback.scrollIntoView?.({block:'nearest'})
  if(p&&!p.sourceID&&!p.externalPrefix&&!p.externalRelay&&!p.proxyAlias){
   const pending={...p,enabled:fields.enabled?.checked??p.enabled,nodes}
   checkSourceReferences(model.profiles.map(row=>row===p?pending:row))
  }
 }
 const custom=()=>{
  const active=kind==='url'&&fields.frequency.value==='custom'
  fields.minutes.closest('label').hidden=!active
  fields.minutes.required=active
  fields.minutes.disabled=!active
 }
 const select=mode=>{
  if(nodeChanges()&&!window.confirm('切换导入方式将放弃本次节点修改，继续吗？'))return
  closeNodes()
  drafts[kind]=source.value
  kind=mode
  loadVersion++;loading=false
  source.value=drafts[kind]
  for(const choice of form.querySelectorAll('[data-origin]'))choice.setAttribute('aria-pressed',String(choice.dataset.origin===kind))
  for(const visible of form.querySelectorAll('[data-remote]'))visible.hidden=kind!=='url'
  get('[data-file]').hidden=kind!=='file'
  error.hidden=true
  feedback.textContent=''
  custom()
  updateHelp()
 }
 // Files, QR images and pasted sub:// wrappers switch to a URL preview.
 // A downloaded document must never prompt or trigger a nested fetch.
 const offerSubscription=()=>{
  if(!/^\s*sub:/i.test(source.value)||kind==='url'&&source.value===downloaded)return false
  if(p&&!p.url)issue('这是订阅地址，请使用「添加订阅」导入。')
  const url=subscriptionAddress(source.value)
  if(kind!=='url')select('url')
  else source.value=base
  fields.url.value=url
  dns.reset(url)
  feedback.textContent='已识别订阅地址 · '+new URL(url).hostname+'。请核对来源与兼容模式，再点击「读取订阅」。'
  feedback.scrollIntoView?.({block:'nearest'})
  return true
 }
 select(kind)
 if(p?.nodes.length&&(encoded()||p.format==='Base64'||p.overrides?.length))openNodes(p.nodes)
 switcher.onclick=()=>{
  if(view){
   if(nodeChanges()&&!window.confirm('返回源文件将放弃本次节点修改，继续吗？'))return
   closeNodes();error.hidden=true;feedback.textContent='';updateHelp()
  }else try{if(!offerSubscription())inspect(true)}catch(ex){dialogError(form,ex)}
 }
 for(const choice of form.querySelectorAll('[data-origin]'))choice.onclick=()=>select(choice.dataset.origin)
 fields.frequency.onchange=custom
 fields.url.oninput=()=>{dns.reset(fields.url.value);feedback.textContent=''}
 fields.subscriptionClient.onchange=()=>{feedback.textContent='请重新读取以预览当前兼容模式的节点。'}
 get('[data-read]').onclick=()=>{
  reading=true
  try{form.requestSubmit(submit)}finally{reading=false}
 }
 get('[data-check]').onclick=()=>{
  feedback.textContent=''
  try{if(!offerSubscription())inspect()}catch(ex){dialogError(form,ex)}
 }
 fields.file.onchange=async()=>{
  const file=fields.file.files[0]
  if(!file)return
  const id=++loadVersion
  loading=true
  try{
   if((nodeChanges()||source.value&&source.value!==base)&&!window.confirm('用新文件覆盖编辑框中的内容吗？'))return
   const text=await readFile(file)
   if(!dialog.open||id!==loadVersion)return
   closeNodes();source.value=text
   if(offerSubscription())return
   if(!fields.label.value.trim())fields.label.value=file.name.replace(/\.[^.]+$/,'').slice(0,64)
   inspect()
  }catch(ex){if(id===loadVersion)dialogError(form,ex)}
  finally{if(id===loadVersion)loading=false}
 }
 form.addEventListener('input',e=>{
  hasChanges=true
  if(e.target===source||e.target===entry){
   ++loadVersion;loading=false
   feedback.textContent='';error.hidden=true;updateHelp()
  }
 })
 const discard=()=>!hasChanges||window.confirm('放弃本次未保存的订阅编辑吗？')
 for(const b of form.querySelectorAll('[data-cancel]'))b.onclick=()=>{if(discard())dialog.close()}
 dialog.oncancel=e=>{if(form.dataset.busy||!discard())e.preventDefault()}
 dialog.addEventListener('close',()=>{++loadVersion;closeNodes();source.value='';fields.url.value='';downloaded=undefined},{once:true})
 return form
}

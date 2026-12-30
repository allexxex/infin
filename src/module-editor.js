// Compiling an overlay only touches the effective policy. The editors and
// subscription refresh continue to work on the original, reversible data.
function modulePlatform(){
 if(typeof serverMode!=='undefined'&&serverMode)return 'linux'
 if(nativeWindows)return 'windows'
 if(token==='android')return 'android'
 if(typeof navigator==='undefined')return ''
 const os=navigator.userAgentData?.platform||navigator.platform||''
 return /mac/i.test(os)?'macos':/win/i.test(os)?'windows':/linux/i.test(os)?'linux':''
}
function moduleTry(fn){
 try{return fn()}catch(e){issue(String(e.message||'请检查模块内容。').slice(0,190))}
}
function layeredPolicy(state){
 if(!state.modules?.length)return state.policy
 const targets=[...list(state),...state.groups].map(x=>x.tag)
 return moduleTry(()=>InfinModules.compose(state.policy,state.modules,targets,modulePlatform()))
}
function moduleList(){
 if(!model.modules?.length)return ''
 return model.modules.map((rec,j)=>{
  const item=InfinModules.scan(rec.text)
  const parts=[rec.enabled?'已启用':'已停用',...new Set(item.items.map(r=>r.section.startsWith('ruleset ')?'内联规则集':({rule:'规则',general:'DNS',host:'主机映射','ssid setting':'接入条件'})[r.section]||'含独立调试段'))]
  if(rec.url){
   parts.push(new URL(rec.url).hostname,scheduledModule(rec)?'每 '+rec.period+' 分钟'+(rec.live?' · 允许热更新':''):rec.period?'定时已暂停':'手动更新')
   if(rec.checked)parts.push('上次检查 '+when(rec.checked))
   if(rec.failedAt)parts.push('刷新失败，已保留旧内容。请手动检查')
  }
  return '<div class="im-entry"><div><strong>'+esc((j+1)+' · '+item.name)+'</strong>'+note(parts.join(' · '))+
   (item.meta.desc?note(item.meta.desc):'')+'</div><div class="w-actions">'+
   (item.hasLab&&!(typeof serverMode!=='undefined'&&serverMode)?mini('mod-lab:'+j,'调试副本'):'')+mini('mod-toggle:'+j,rec.enabled?'停用':'启用')+mini('mod-edit:'+j,'编辑')+
   (rec.url?mini('mod-refresh:'+j,'检查更新'):'')+(j?mini('mod-up:'+j,'上移'):'')+
   (j+1<model.modules.length?mini('mod-down:'+j,'下移'):'')+mini('mod-remove:'+j,'移除','','danger')+'</div></div>'
 }).join('')
}
function modulePanel(){
 const have=model.modules?.length
 return snippet('配置模块'+(have?' · 已启用 '+model.modules.filter(r=>r.enabled).length+' / '+have:''),
  note(have?'从上到下匹配模块规则，最后匹配主配置。停用会移除这一层的规则和 DNS。':'导入 .sgmodule，在现有分流规则前增加条件，或调整 DNS。停用即可恢复原配置。')+
  moduleList(),mini('mod-example','试用示例')+mini('mod-add','添加模块','plus','primary'))
}
function moduleSnapshot(){
 const owner=model,revision=rev,pid=stat.running?stat.pid:0,original=JSON.stringify(model)
 return {pid,check:()=>{
  if(owner!==model||revision!==rev||original!==JSON.stringify(model)||(stat.running?stat.pid:0)!==pid)issue('工作区或运行状态已变化，请重新预览。')
 }}
}
function moduleSummary(state){
 const layers=layeredPolicy(state)
 const added=layers.rules.filter(r=>r.origin==='module')
 const names=(state.modules||[]).filter(m=>m.enabled).map(m=>InfinModules.scan(m.text).name)
 let text=note(names.length?'当前优先级为 '+names.concat('主配置').join(' → '):'只使用主配置。')
 if(names.length&&state.mode!==0)text+=note('当前为'+(state.mode===1?'全局':'直连')+'模式。分流规则切换到规则模式后生效。')
 if(added.length){
  const lines=added.slice(0,40).map(r=>r.moduleName+' · '+InfinPolicy.describeRule(r)+' → '+r.target)
  text+=note('优先规则 '+added.length+' 条'+(added.length>40?'，显示前 40 条':''))+'<pre class="w-source im-preview">'+esc(lines.join('\n'))+'</pre>'
 }
 const changed=layers.ruleSets.filter(s=>!state.policy.ruleSets.includes(s))
 if(changed.length)text+=note('内联规则集 · '+changed.map(s=>s.tag+' '+s.entries.length+' 条').join('，'))
 return {text,layers}
}
function previewModules(records,snapshot,reason){
 snapshot.check()
 const next={...model,modules:records}
 const {text,layers}=moduleSummary(next)
 const scheduled=records.filter(scheduledModule)
 const mixed=records.filter(r=>InfinModules.scan(r.text).hasLab).length
 const runtime=importRuntime(next)
 const keep=rememberVersion(model,next,'调整模块之前')
 const dns=layers.dnsProfile||''
 let previousDNS
 try{previousDNS=layeredPolicy(model).dnsProfile||''}catch{previousDNS=null}
 const changed=dns!==previousDNS
 const body=text+scheduled.map(rec=>note('定时更新 · '+InfinModules.scan(rec.text).name+' · '+new URL(rec.url).host+' · 每 '+rec.period+' 分钟'+(rec.live?' · 允许热更新':''))).join('')+(mixed?note(typeof serverMode!=='undefined'&&serverMode?'服务器将忽略模块中的 HTTP 调试段。':mixed+' 个模块含有 HTTP 调试段。保存不会执行改写，请在模块右侧点「调试副本」单独检查。'):'')+(changed?
  note(model.policy.smartDNS?'智能 DNS 分流已开启，模块规则会参与分流。以下 DNS 覆盖和主机映射在关闭智能分流后生效。':'变更后的 DNS 和域名映射')+'<pre class="w-source im-preview">'+esc(dns||'移除模块覆盖，恢复本机解析设置')+'</pre>'+
  checked('domain','已核对 DNS 和主机映射变化'):'')+
  (keep?'':note('此次配置超出版本快照上限，建议先导出加密备份。'))+
  (snapshot.pid?note('支持热更新时仅替换路由。若涉及 DNS、网络接入等变更，内核可能重启并中断现有连接。')+
  (runtime.allowTun?checked('tun','继续使用 TUN 接管系统流量'):'')+
  (runtime.allowSystemProxy?checked('sys','继续设置系统代理'):''):note('保存后下次启动生效，当前不会启动代理。'))
 openDialog('确认'+reason,body,async data=>{
  snapshot.check()
  if(changed&&!data.has('domain'))issue('请先确认 DNS 变化。')
  await applyPrepared(next,data,snapshot.pid,null,'模块设置')
 },snapshot.pid?'确认并应用':'确认保存')
}
function configureModule(candidate,j,snapshot){
 snapshot.check()
 const info=moduleTry(()=>InfinModules.scan(candidate.text))
 if(typeof serverMode!=='undefined'&&serverMode&&!info.hasPolicy)issue('服务器模式不支持仅包含 HTTP 调试的模块。')
 const filled=info.params.map(({key,value},n)=>input('param'+n,key,candidate.args?.[key]??value,'required maxlength="300" autocomplete="off"')).join('')
 const desc=info.meta.desc?note(info.meta.desc):''
 const previous=model.modules?.[j]
 const sameSource=!!(candidate.url&&previous?.url===candidate.url)
 const canUpdate=!!(candidate.url&&InfinModules.ruleUpdatesOnly(info))
 const automatic=canUpdate?
  input('period','定时更新间隔（分钟，0 为关闭）',String(sameSource?previous.period||0:0),'type="number" step="1" min="0" max="43200" required')+
  checked('live','允许增强内核在规则模式下直接应用更新',sameSource&&previous.live===true)+
  note('开启后，infin 运行且模块已启用时向 '+new URL(candidate.url).host+' 获取更新。新规则可改变哪些网站走已批准的出口。新增出口、通知或 DNS 需重新确认。不会跟随模块内的地址。'):
  candidate.url&&info.hasPolicy?note('含 DNS、主机映射或调试段的模块只允许手动更新。'):''
 const oldText=previous&&previous.text!==candidate.text?'<details><summary>查看更新前的原文</summary><pre class="w-source im-preview">'+esc(previous.text)+'</pre></details>':''
 const form=oldText+'<details open><summary>查看模块原文</summary><pre class="w-source im-preview">'+esc(candidate.text)+'</pre></details>'
 const controls=openDialog(info.name,desc+form+(info.meta['arguments-desc']?note(info.meta['arguments-desc']):'')+filled+automatic+
  (info.hasPolicy?checked('enabled','启用此模块',candidate.enabled):'')+(info.hasLab?note(typeof serverMode!=='undefined'&&serverMode?'服务器只启用策略部分，跳过 HTTP 调试段。':info.hasPolicy?'HTTP 段不会随模块启用。保存后可单独打开调试副本。':'此文件仅含 HTTP 调试。下一步将生成独立草稿，原配置不变。'):'')+note('仅使用数据配置。不会运行脚本、修改系统证书或跟随文件内的下载地址。'),data=>{
   const args=Object.fromEntries(info.params.map(({key},n)=>[key,String(data.get('param'+n)||'').trim()]))
   if(!info.hasPolicy){snapshot.check();return labDialog(moduleTry(()=>InfinModules.httpDraft({...candidate,args},modulePlatform())))}
   const enabled=data.has('enabled')
   const records=[...(model.modules||[])]
   const next={text:candidate.text,args,enabled}
   if(candidate.url){
    next.url=candidate.url
    next.checked=candidate.checked||Date.now()
    resourcesChangedAt(next,sameSource?previous:null,next.checked,next.text)
    if(canUpdate){
     next.period=Number(data.get('period'))
     next.live=next.period>0&&data.has('live')
     if(!Number.isInteger(next.period)||next.period<0||next.period>43200)issue('请输入 0 至 43200 的整数。')
    }
   }
   moduleTry(()=>InfinModules.expand(next.text,args,modulePlatform()))
   if(j<0)records.push(next);else records[j]=next
   previewModules(records,snapshot,j<0?'添加模块':'更新模块')
  },info.hasPolicy?'预览影响':'打开调试副本')
 if(canUpdate){
  const {period,live}=controls.elements
  const sync=()=>{live.disabled=!(period.valueAsNumber>=1&&period.validity.valid)}
  period.addEventListener('input',sync)
  sync()
 }
}
function editModule(j,snapshot,example=false){
 const record=model.modules?.[j],sample='#!name=示例 · 工作域名\n#!desc=为指定域名及其子域名选择已有策略。\n#!arguments=domain:example.com,policy:DIRECT\n\n[Rule]\nDOMAIN-SUFFIX,{{{domain}}},{{{policy}}}'
 const body='<label class="w-field"><span>粘贴内容或 HTTPS 地址</span><textarea name="source" rows="9" required maxlength="262144" autocomplete="off" spellcheck="false">'+esc(example?sample:record?.text||'')+'</textarea></label>'+
 '<label class="w-field"><span>也可选择本机文件</span><input type="file" name="file" accept=".sgmodule,.conf,.txt,text/plain"></label>'+
 note('支持 [Rule]、[Ruleset 名称]、[Host]、[SSID Setting] 及 [General] 中的 DNS。含改写、映射和静态面板的段可单独调试。最多 256 KiB。网址由本机服务读取。'+(record?.url?'编辑原文后会保存为本地模块。':''))
 const form=openDialog(j<0?'添加配置模块':'编辑配置模块',body,async data=>{
  const raw=String(data.get('source')||'').trim()
  let url='',text=raw
  if(/^https:\/\//i.test(raw)&&!/\s/.test(raw)){
   url=moduleTry(()=>InfinPolicy.publicURL(raw))
   text=await getRemote(url,false,'infin')
  }
  const candidate={text,args:record?.args||{},enabled:record?.enabled??true}
  if(url)Object.assign(candidate,{url,checked:Date.now()})
  else if(record?.url&&record.text.trim()===text)Object.assign(candidate,{url:record.url,checked:record.checked})
  configureModule(candidate,j,snapshot)
 },'读取并预览')
 const file=form.elements.file,area=form.elements.source
 file.onchange=async()=>{
  const f=file.files[0]
  if(!f)return
  try{
   if(f.size>262144)issue('模块文件超过 256 KiB。')
   const raw=new TextDecoder('utf-8',{fatal:true}).decode(await f.arrayBuffer())
   if(file.files[0]===f&&form.isConnected){area.value=raw;form.querySelector('.w-error').hidden=true}
  }catch(e){if(file.files[0]===f){file.value='';dialogError(form,e)}}
 }
}
async function moduleAction(action,j){
 if(studioDesktop&&deskDraft())issue('请先保存或取消当前编辑。')
 const snapshot=moduleSnapshot()
 if(action==='mod-add'||action==='mod-example')return editModule(-1,snapshot,action==='mod-example')
 const records=[...(model.modules||[])],rec=records[j]
 if(!rec||!Number.isInteger(j))issue('找不到模块，请刷新后重试。')
 const name=InfinModules.scan(rec.text).name
 if(action==='mod-lab')return labDialog(moduleTry(()=>InfinModules.httpDraft(rec,modulePlatform())))
 if(action==='mod-edit')return editModule(j,snapshot)
 if(action==='mod-refresh'&&rec.url){
  const content=await getRemote(rec.url,false,'infin')
  snapshot.check()
  if(content.trim()===rec.text.trim()){
   rec.checked=Date.now()
   resourcesChangedAt(rec,rec,rec.checked,rec.text)
   await save();render();say('已检查，模块没有更新。');return
  }
  return configureModule({...rec,text:content,checked:Date.now()},j,snapshot)
 }
 if(action==='mod-toggle')records[j]={...rec,enabled:!rec.enabled}
 else if(action==='mod-remove')records.splice(j,1)
 else if(action==='mod-up'||action==='mod-down'){
  const k=j+(action==='mod-up'?-1:1)
  if(!records[k])return
  ;[records[j],records[k]]=[records[k],records[j]]
 }else return
 const tag=action==='mod-remove'?'移除':action==='mod-toggle'?(rec.enabled?'停用':'启用'):'调整顺序'
 previewModules(records,snapshot,tag+'「'+name+'」')
}

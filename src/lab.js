// A fresh session requires a deliberate start. Saved modules are data until
// explicitly reviewed. HAR export is built from a field allowlist.
function labHAR(rows){
 const stamp=ms=>new Date(ms).toISOString()
 const entries=labRows(rows).map(row=>{
  const duration=Math.max(0,row.duration/1000)
  const connect=row.connect?Math.max(0,row.connect/1000):-1
  const first=row.first?Math.max(0,row.first/1000):duration
  const wait=Math.max(0,first-Math.max(0,connect))
  return {
   startedDateTime:stamp(row.at),time:duration,
   request:{method:row.method,url:'http://redacted.invalid/'+row.route,httpVersion:'HTTP/1.1',cookies:[],headers:[],queryString:[],headersSize:-1,bodySize:row.up},
   response:{status:row.code,statusText:'',httpVersion:'HTTP/1.1',cookies:[],headers:[],content:{size:row.down,mimeType:'application/octet-stream'},redirectURL:'',headersSize:-1,bodySize:row.down},
   cache:{},timings:{blocked:-1,dns:-1,connect,send:0,wait,receive:Math.max(0,duration-first),ssl:-1},
   _infin:{index:row.id,local:!!row.local,matchCount:row.count,failed:!!row.failed}
  }
 })
 return {log:{version:'1.2',creator:{name:'infin',version:'0.2.2'},entries}}
}
function labExample(){
 return {origin:'http://echo.invalid',listen:false,scripts:{},modules:[{label:'回显示例',enabled:true,content:`[URL Rewrite]
^http://echo\\.invalid/old http://echo.invalid/demo header

[Header Rewrite]
http-response ^http://echo\\.invalid/demo header-add X-Debug-Result success

[Body Rewrite]
http-response ^http://echo\\.invalid/demo replace hello 你好

[Map Local]
^http://echo\\.invalid/mock data-type=text data="本地响应" status-code=200

[Panel]
Example = title="本机回显",content="发送 POST /old 查看改写，或访问 /mock 查看本地响应。",style=info`}]}
}
const labDrafts=new WeakMap()
function validateLabSpec(raw){
 const value=JSON.parse(JSON.stringify(raw))
 if(!Array.isArray(value.modules)||value.modules.length>12||!value.scripts||typeof value.scripts!=='object'||Array.isArray(value.scripts)||
    Object.keys(value.scripts).length>12||typeof value.origin!=='string'||value.origin.length>512||JSON.stringify(value).length>1800000)throw Error('调试模块过多或内容过长')
 for(const entry of value.modules)if(!entry||typeof entry.content!=='string'||typeof entry.enabled!=='boolean'||typeof entry.label!=='string'||entry.label.length>128)throw Error('请检查模块')
 for(const [file,code] of Object.entries(value.scripts))if(!/^[a-z0-9][a-z0-9_.-]{0,62}\.js$/i.test(file)||typeof code!=='string'||code.length>65536)throw Error('请检查脚本文件名及内容')
 return {origin:value.origin,modules:value.modules,scripts:value.scripts,listen:false}
}
async function labDialog(copy){
 if(vaultBlob&&!lockKey)issue('请先解锁配置。')
 if(copy&&stat.lab)issue('已有调试会话，请先停止再打开调试副本。')
 if(!token)issue('需要本机服务才能使用 HTTP 调试。')
 const form=openDialog(copy?'HTTP 调试副本':'HTTP 调试','<div class="w-lab"></div>',null)
 const dialog=form.closest('dialog'),area=form.querySelector('.w-lab')
 dialog.classList.add('w-lab-dialog')
 const owner=model
 let view=null,timer=0,sessionKey='',draft
 if(copy)draft=validateLabSpec(copy)
 else try{draft=validateLabSpec(labDrafts.get(owner)||model.lab||labExample())}catch{draft=labExample()}
 const remember=()=>{if(!copy)labDrafts.set(owner,draft)}
 function btn(action,label,kind=''){return '<button type="button" data-lab="'+action+'" class="work-btn '+kind+'">'+esc(label)+'</button>'}
 const el=s=>area.querySelector(s)
 const fail=error=>dialogError(form,error?.safe?error:{message:'处理失败，请检查文件、地址和运行状态。',safe:true})
 const values=()=>new FormData(form)
 const access=async(action,data={})=>api('lab',{action,session:view?.session||'',...data})
 function setDraft(){
  if(!el('[data-module-list]'))return
  draft.origin=form.elements.origin.value.trim()
  draft.listen=form.elements.listen.checked
  const checked=values()
  draft.modules.forEach((m,i)=>{m.enabled=checked.has('enable-'+i);m.content=String(checked.get('text-'+i)||'')})
  for(const key of Object.keys(draft.scripts))draft.scripts[key]=form.elements.namedItem('js-'+key).value
  remember()
 }
 function modules(){
  const box=el('[data-module-list]')
  form.elements.confirm.checked=false
  el('[data-summary]').textContent=''
  box.innerHTML=draft.modules.map((m,i)=>`<details class="w-lab-file" ${draft.modules.length===1?'open':''}>
    <summary>${i+1}　${esc(m.label||'本机模块')}</summary>
    <div class="w-split">${checked('enable-'+i,'启用本模块',m.enabled)}<div class="w-actions">${i?btn('raise:'+i,'上移'):''}${btn('remove:'+i,'移除','danger')}</div></div>
    <textarea rows="8" name="text-${i}" aria-label="模块内容" spellcheck="false" autocomplete="off">${esc(m.content)}</textarea>
    </details>`).join('')+
   Object.entries(draft.scripts).map(([key,code])=>`<details class="w-lab-file"><summary>本地脚本　${esc(key)}</summary>
    <textarea rows="7" name="js-${esc(key)}" aria-label="脚本内容" spellcheck="false" autocomplete="off">${esc(code)}</textarea>
    ${btn('removejs:'+key,'移除脚本','danger')}</details>`).join('')
  const scripts=el('[data-scripts]')
  scripts.hidden=!Object.keys(draft.scripts).length
  scripts.querySelector('input').checked=false
 }
 function setup(){
  stat.lab=false;if(desktop)deskSync()
  clearInterval(timer);clearInterval(pauseTimer);view=paused=null;sessionKey=''
  area.innerHTML=(copy?note('独立副本只包含该模块的 HTTP 段。关闭后放弃未保存的修改，原模块和已保存的调试设置不会被覆盖。'):'')+note('默认仅在本机回显，主代理可以保持关闭。不接管系统流量、不解密第三方 HTTPS，也不安装证书。')+
   input('origin','测试源站',draft.origin,'placeholder="http://echo.invalid" autocomplete="off"')+
   note('也可填自有回环服务地址和端口，或已获授权的公网 HTTPS 源站。公网只发 GET 和 HEAD，禁止跳转到其他源站。')+
   '<div class="w-split"><b>模块与本地脚本</b><div class="w-actions">'+btn('new','新建模块')+btn('files','读取文件')+btn('example','脚本示例')+'</div></div>'+
   '<input type="file" data-files multiple hidden accept=".sgmodule,.ini,.txt,.js">'+
   '<div data-module-list></div>'+note('按顺序处理启用的模块。支持 URL、Header、Body Rewrite、Map Local、Script 和 Panel。脚本只读取手工选择的本地文件，按名称引用。')+
   checked('listen','允许其他本机程序通过一次性令牌发起测试请求')+
   checked('confirm','我有权调试这个源站。只发送测试数据，不包含凭据。')+
   '<div data-scripts>'+checked('scripts','我已检查所选 JS，同意在本次会话内运行其中的触发器')+'</div>'+
   '<div class="w-actions">'+btn('check','检查模块')+(copy?'':btn('save','保存模块')+btn('reset','清除模块'))+btn('start','开始调试','primary')+'</div><div role="status" data-summary></div>'
  modules()
  el('[data-files]').onchange=async e=>{
   const files=[...e.target.files]
   if(!files.length)return
   try{
    if(files.length>24||files.reduce((n,f)=>n+f.size,0)>1600000)issue('文件过多或过大。')
    setDraft()
    const next=validateLabSpec(draft)
    for(const file of files){
     const text=await file.text()
     if(/\.js$/i.test(file.name)){
      if(!/^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}\.js$/.test(file.name)||file.size>65536)issue('JS 文件名只用英文、数字、点、下划线和短横线，单个不超过 64 KiB。')
      next.scripts[file.name]=text
     }else next.modules.push({label:file.name,enabled:true,content:text})
    }
    draft=validateLabSpec(next);remember()
    if(!view&&dialog.open)modules()
   }catch(error){fail(error)}
   e.target.value=''
  }
 }
 // These controls can only act on manual test data in this dialog.
 let paused=null,pauseTimer=0
 function headersFrom(raw){
  let result
  try{result=JSON.parse(raw.trim()||'{}')}catch{issue('测试头应为 JSON 对象。')}
  if(!result||typeof result!=='object'||Array.isArray(result)||Object.values(result).some(v=>typeof v!=='string'))issue('每个测试头都须填写一段文字。')
  return result
 }
 function onStep(step){
  clearInterval(pauseTimer);paused=step
  const panel=el('[data-step]')
  if(!panel)return
  panel.replaceChildren();panel.hidden=!step
  el('[data-builder]').hidden=!!step
  if(!step)return
  el('[data-response]').hidden=true
  el('[data-response]').textContent=''
  const request=step.phase==='request'
  const methods=view.origin.startsWith('https:')?['GET','HEAD']:['POST','GET','PUT','PATCH','DELETE','HEAD','OPTIONS']
  const editBody=typeof step.body==='string'&&(!request||!view.origin.startsWith('https:'))
  const headerText=JSON.stringify(step.headers,null,2)
  const phase=request?'发出前':'响应改写前'
  const actions='<div class="w-actions">'+btn('discard','丢弃')+btn('resume',request?'继续发送':'应用并查看结果','primary')+'</div>'
  panel.innerHTML='<div class="w-split"><b>'+phase+'</b><span data-step-time></span></div>'+
   note(request?'URL 和请求改写已完成，尚未发出。更改只用于本次测试。':step.local?'本地响应已生成，未访问其他源站。':'已收到源站响应。编辑仅影响本次显示，不会重新发送请求。')+
   (request?'<div class="w-lab-step-out"><label class="w-field">方法<select name="stepMethod">'+methods.map(v=>'<option '+(v===step.method?'selected':'')+'>'+v+'</option>').join('')+'</select></label>'+
    input('stepPath','同一源站下的路径',step.path,'autocomplete="off"')+'</div>':
    input('stepStatus','状态码',step.status,'inputmode="numeric" autocomplete="off"'))+
   (editBody?'<label class="w-field">正文<textarea rows="4" name="stepBody" spellcheck="false" autocomplete="off"></textarea></label>':
     note('正文 '+step.bytes+' 字节。公网请求、二进制或超过 64 KiB 的正文不能在此修改。'))+
   '<details><summary>可编辑的测试头</summary><textarea name="stepHeaders" rows="4" autocomplete="off" spellcheck="false"></textarea></details>'+
   (step.hits?.length?note('已命中 '+step.hits.join(' / ')):'')+actions
  form.elements.stepHeaders.value=headerText
  if(editBody)form.elements.stepBody.value=step.body
  // Compare to the DOM value to leave original CR/LF and multi-value
  // headers intact unless the user actually edits the corresponding field.
  step.baseHeaders=form.elements.stepHeaders.value
  step.baseBody=form.elements.stepBody?.value
  const tick=()=>{
   if(paused!==step)return
   const remaining=Math.ceil((step.expires-Date.now())/1000)
   if(remaining<=0){
    if(form.dataset.labbing)return
    onStep(null)
    fail({safe:true,message:'断点已超时，本次暂停内容已丢弃。'})
    return
   }
   el('[data-step-time]').textContent=remaining+' 秒后丢弃'
  }
  pauseTimer=setInterval(tick,1000);tick()
  panel.scrollIntoView({block:'nearest'})
 }
 function changeStep(d){
  const edit={}
  if(paused.phase==='request'){
   const path=d.get('stepPath').trim()
   if(!path.startsWith('/')||path.startsWith('//'))issue('请填写以 / 开头的同源路径。')
   if(path!==paused.path)edit.url=path
   if(d.get('stepMethod')!==paused.method)edit.method=d.get('stepMethod')
  }else{
   const status=d.get('stepStatus').trim()
   if(!/^[2-5]\d\d$/.test(status))issue('请填写 200 至 599 之间的状态码。')
   if(+status!==paused.status)edit.status=+status
  }
  if(d.has('stepBody')&&d.get('stepBody')!==paused.baseBody)edit.body=d.get('stepBody')
  if(d.get('stepHeaders')!==paused.baseHeaders)edit.headers=headersFrom(d.get('stepHeaders'))
  return edit
 }
 async function manual(action,d){
  let data
  if(action==='send'||action==='inspect'){
   if(paused)return
   const method=d.get('method'),headers=headersFrom(d.get('headers'))
   data={request:{method,path:d.get('path'),body:['GET','HEAD'].includes(method)?'':d.get('body'),headers}}
  }else{
   if(!paused)return
   data={ticket:paused.id,...(action==='resume'?{edit:changeStep(d)}:{})}
  }
  const session=view.session
  let info
  try{info=await access(action,data)}catch(error){
   if(action==='discard'||error.safe&&/已结束|已清空|超时|回源未完成/.test(error.message))onStep(null)
   throw error
  }
  if(!dialog.open||view?.session!==session||owner!==model){
   if(info.step)api('lab',{action:'discard',session,ticket:info.step.id}).catch(()=>{})
   return
  }
  onStep(info.step||null)
  if(info.step)return
  if(info.response){
   const box=el('[data-response]')
   box.textContent='HTTP '+info.response.status+'\n\n'+info.response.preview+'\n\n'+JSON.stringify(info.response.headers,null,2)
   box.hidden=false;box.scrollIntoView({block:'nearest'})
  }
  update(info)
 }

 function drawLive(){
  if(!view||!el('[data-sessions]'))return
  const printed=labSelected(area,view.rows)
  el('[data-stats]').textContent='本次 '+view.total+' 条 · 最近 '+view.rows.length+' 条'
  el('[data-sample]').textContent=labStatsText(printed)
  el('[data-sessions]').innerHTML=labRecordsHTML(printed)
  for(const action of ['export','snapshot'])el('[data-lab="'+action+'"]').disabled=!printed.length
 }
 function update(status){
  stat.lab=!!status?.active;if(desktop)deskSync()
  if(!status?.active)return setup()
  if(view&&status.session!==view.session)return setup()
  view=status
  drawLive()
  el('[data-panels]').innerHTML=status.panels.map(p=>'<div class="w-lab-panel"><b>'+esc(p.title||p.id)+'</b><p>'+esc(p.content)+'</p></div>').join('')+status.notices.slice(0,2).map(note).join('')
 }
 function live(status){
  if(!dialog.open)return
  view=status;sessionKey=status.token||''
  area.innerHTML=`<div class="w-split"><b>${esc(status.origin)}</b>${btn('stop','停止并清空','danger')}</div>
   ${note('关闭本页不会停止正在运行的调试。退出应用或按「停止并清空」结束会话。')}
   ${status.address?'<details><summary>本机调用 · '+esc(status.address)+'</summary>'+note('向这个本机端口发送请求，使用 X-Infin-Lab 请求头。不会转发此令牌。')+(sessionKey?'<textarea rows="2" aria-label="本次令牌" readonly></textarea>':note('令牌只在启动时显示。需要新令牌时请重启调试。'))+'</details>':''}
   <div data-panels></div>
   <div data-builder><div class="w-lab-request"><label class="w-field">方法<select name="method">${(status.origin.startsWith('https:')?['GET','HEAD']:['POST','GET','PUT','PATCH','DELETE','HEAD','OPTIONS']).map(v=>'<option>'+v+'</option>').join('')}</select></label>
    ${input('path','请求路径',status.origin===labExample().origin?'/old':'/','autocomplete="off"')}
    <div class="w-actions">${btn('inspect','单步调试')+btn('send','发送测试','primary')}</div></div>
   <details ${status.origin===labExample().origin?'open':''}><summary>请求正文与测试头</summary><textarea name="body" rows="3" placeholder="UTF-8 测试正文" spellcheck="false">${status.origin===labExample().origin?'hello':''}</textarea><textarea name="headers" rows="2" placeholder='{"X-Debug-Mode":"test"}' spellcheck="false"></textarea></details>
   </div><section class="w-lab-step" data-step hidden></section>
   <pre class="w-source" data-response hidden></pre>
   <div class="w-actions">${status.actions.map((v,i)=>btn('run:'+i,'运行 '+v)).join('')}</div>
   <div class="w-split"><b data-stats></b><div class="w-actions">${btn('refresh','刷新')+btn('snapshot','保存摘要')+btn('export','脱敏 HAR')+btn('clear','清除记录')}</div></div>
   ${labFilterFields()}<small data-sample></small><div data-sessions class="w-lab-sessions"></div>`
  if(sessionKey)el('textarea[readonly]').value=sessionKey
  update(status)
  clearInterval(timer)
  timer=setInterval(async()=>{
   if(document.hidden||form.dataset.labbing||el('[data-sessions] details[open]'))return
   const prior=view
   try{const info=await api('lab');if(view===prior&&dialog.open)update(info)}catch{}
  },2500)
 }

 area.onclick=async e=>{
  const button=e.target.closest('button[data-lab]')
  if(!button||form.dataset.labbing)return
  const [action,arg]=button.dataset.lab.split(':')
  const d=values()
  setDraft()
  form.dataset.labbing='1';button.disabled=true
  form.querySelector('.w-error').hidden=true
  try{
   if(action==='files')return el('[data-files]').click()
   if(action==='new'){
    if(draft.modules.length>=12)issue('最多 12 个模块。')
    draft.modules.push({label:'模块 '+(draft.modules.length+1),enabled:true,content:'[URL Rewrite]\n'})
    modules();el('[data-module-list]').lastElementChild.open=true;return
   }
   if(action==='remove'||action==='raise'||action==='removejs'){
    if(action==='removejs')delete draft.scripts[arg]
    else if(action==='remove')draft.modules.splice(+arg,1)
    else if(+arg>0)draft.modules.splice(+arg-1,0,...draft.modules.splice(+arg,1))
    return modules()
   }
   if(action==='example')return confirmAction('填入脚本示例','替换当前编辑区。已保存的模块不受影响。',()=>{
    draft=labExample()
    draft.scripts['local.js']='$done({body: $response.body + " · 本地脚本已运行"})'
    draft.modules[0].content+='\n\n[Script]\nexample = type=http-response, pattern=^http://echo, requires-body=true, script-path=local.js'
    setup()
   },'填入')
   if(action==='reset'&&copy)issue('调试副本不影响原模块。')
   if(action==='reset')return confirmAction('清除已保存的模块','移除当前配置中的调试模块和本地脚本。',async()=>{
    delete model.lab;labDrafts.delete(owner);await save();draft=labExample();draft.modules=[];setup()
   },'清除')
   if(action==='check'||action==='start'||action==='save'){
    if(action==='start'&&!d.has('confirm'))issue('请先核对并确认调试范围。')
    const spec=validateLabSpec(draft);spec.listen=draft.listen===true
    if(action==='start'){
     const status=await access('start',{spec,confirm:true,scriptsConfirmed:d.has('scripts')})
     if(!dialog.open){await api('lab',{action:'stop',session:status.session});return}
     remember();live(status);return
    }
    const info=await access('check',{spec})
    const summary=info.modules+' 个模块 · '+info.rules+' 条改写 · '+info.scripts+' 个触发器 · '+info.panels+' 个面板'
    if(action==='save'){
     if(copy)issue('请在原模块中保存修改。')
     if(!desktop&&!lockKey)issue('请先启用本机加密保存。')
     model.lab=validateLabSpec(draft);await save()
     if(desktop&&deskWriteError)issue('本机保存失败，请导出备份。')
    }
    el('[data-summary]').textContent=summary+(action==='save'?'。已保存，重启后仍需手动开启。':'。校验通过，尚未运行。')
    return
   }
   if(action==='snapshot'){
    const rows=labRows(labSelected(area,view.rows))
    if(!rows.length)issue('没有可保存的记录。')
    const at=Date.now()
    return openDialog('保存调试摘要',input('name','名称','测试 '+(owner.labArchive?.length+1||1),'required maxlength="40" autocomplete="off"')+
      note('保存当前筛选的 '+rows.length+' 条统计，最多保留 12 份。名称请勿填写隐私信息。不会保存请求网址、测试头、正文和脚本名称。'),async data=>{
       if(owner!==model)issue('配置已变化，请重新选择。')
       await labSaveArchive([{name:data.get('name').trim(),at,rows},...(owner.labArchive||[])])
       notifyUI('已保存。可在运行日志中打开「调试摘要」。')
      })
   }
   if(action==='export')return download('infin-redacted.har',JSON.stringify(labHAR(labSelected(area,view.rows)),null,2))
   if(action==='stop'){
    await access('stop');setup();return
   }
   if(['send','inspect','discard','resume'].includes(action))return await manual(action,d)
   if(action==='clear'){
    onStep(null)
    el('[data-response]').textContent='';el('[data-response]').hidden=true
    form.elements.body.value='';form.elements.headers.value='';form.elements.path.value='/'
   }
   update(action==='refresh'?await api('lab'):await access(action,action==='run'?{name:view.actions[+arg]}:{}))
  }catch(error){fail(error)}
  finally{delete form.dataset.labbing;button.disabled=false}
 }
 area.oninput=e=>{
  if(view&&e.target.matches('[data-kind],[data-query]'))return drawLive()
  if(view||!el('[data-module-list]'))return
  if(!['scripts','confirm'].includes(e.target.name)){
   form.elements.scripts.checked=false;form.elements.confirm.checked=false
   el('[data-summary]').textContent=''
  }
 }
 dialog.addEventListener('close',()=>{
  clearInterval(timer);clearInterval(pauseTimer)
  if(paused)access('discard',{ticket:paused.id}).catch(()=>{})
  paused=null;setDraft();sessionKey=''
 })
 try{
  const status=await api('lab')
  if(!dialog.open||owner!==model)return
  if(status.active&&copy){dialog.close();notifyUI('已有调试会话，请先停止再打开副本。');return}
  if(status.active)live(status);else setup()
 }catch(e){fail(e)}
}

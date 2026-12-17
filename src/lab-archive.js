// Retain only numeric counters and the per-session opaque path label.
// A restored or hand-edited backup is validated through the same allowlist.
function labRows(rows){
 if(!Array.isArray(rows)||rows.length>128)throw Error('调试记录上限为 128 条')
 return rows.map(r=>{
  const {id,at,method,code,up,down,duration,connect=0,first=0,route}=r||{}
  const count=Array.isArray(r?.hits)?r.hits.length:r?.count??0
  if(typeof route!=='string'||!/^[0-9a-f]{12}$/.test(route)||!['GET','HEAD','POST','PUT','PATCH','DELETE','OPTIONS'].includes(method)||
   ![id,at,code,up,down,duration,connect,first,count].every(n=>Number.isSafeInteger(n)&&n>=0)||
   at>8640000000000000||code>599||id===0||count>1024||duration>86400000000||first>86400000000||connect>86400000000)throw Error('调试记录无效')
  return {id,at,method,code,up,down,duration,connect,first,route,count,local:r.local===true,failed:r.failed===true}
 })
}
function labArchive(entries){
 if(!Array.isArray(entries)||entries.length>12)throw Error('调试摘要最多保留 12 份')
 const seen=new Set()
 return entries.map(s=>{
  if(typeof s?.name!=='string'||!/^[\p{L}\p{N}_. ·()（）-]{1,40}$/u.test(s.name)||s.name.trim()!==s.name||seen.has(s.name)||
    !Number.isSafeInteger(s.at)||s.at<1||s.at>8640000000000000||!s.rows?.length)throw Error('请使用不同的短名称，限 40 个字，不要填写链接。')
  seen.add(s.name)
  return {name:s.name,at:s.at,rows:labRows(s.rows)}
 })
}
function labSubset(rows,kind,query=''){
 const q=query.trim().toLowerCase()
 return rows.filter(r=>{
  if(kind==='failed'&&!r.failed&&r.code<400)return false
  if(kind==='local'&&!r.local||kind==='remote'&&r.local)return false
  if(kind==='slow'&&r.duration<1e6)return false
  if(kind==='matched'&&!(r.hits?.length||r.count))return false
  return !q||[r.id,r.code,r.method,r.route].some(n=>String(n).toLowerCase().includes(q))
 })
}
function labPercentiles(rows){
 const sorted=rows.map(r=>r.duration/1000).sort((a,b)=>a-b)
 const percentile=p=>rows.length?sorted[Math.ceil(p*sorted.length)-1]:null
 return {size:rows.length,p50:percentile(.5),p95:percentile(.95),errors:rows.filter(r=>r.failed||r.code>=400).length,
  up:rows.reduce((n,r)=>n+r.up,0),down:rows.reduce((n,r)=>n+r.down,0)}
}
function labStatsText(rows){
 const part=labPercentiles(rows)
 return !part.size?'暂无匹配记录':part.size+' 条 · 失败或异常 '+part.errors+' 条 · 中位 '+part.p50.toFixed(1)+' ms · P95 '+part.p95.toFixed(1)+' ms'
}
const labFilterFields=()=>'<div class="w-lab-filter"><select aria-label="筛选测试请求" data-kind>'+
 [['all','全部请求'],['failed','异常或失败'],['matched','命中改写'],['slow','至少 1 秒'],['local','本地响应'],['remote','回源响应']].map(([k,n])=>'<option value="'+k+'">'+n+'</option>').join('')+
 '</select><input type="search" data-query aria-label="搜索调试记录" autocomplete="off" placeholder="方法、状态码或路径编号"></div>'
function labRecordsHTML(rows){
 const format=raw=>raw>0?(raw/1000).toFixed(1)+' ms':'—'
 return rows.map(r=>`<details>
    <summary><span>${r.id} · ${esc(r.method)}</span><span>${r.code} · ${r.local?'本地':'回源'} · ${format(r.duration)}</span></summary>
    ${note('路径编号 '+r.route+' · 发出 '+r.up+' B · 收到 '+r.down+' B · 连接 '+format(r.connect)+' · 回源首响 '+format(r.first))}
    ${note(r.hits?.length?'命中 '+r.hits.join(' / '):r.count?'命中改写 '+r.count+' 次':'没有命中改写')}</details>`).join('')||note('没有匹配的测试请求。')
}
function labSelected(root,rows){
 return labSubset(rows,root.querySelector('[data-kind]').value,root.querySelector('[data-query]').value)
}
async function labSaveArchive(next){
 if(vaultBlob&&!lockKey||!desktop&&!lockKey||desktop&&!deskReady())issue('请先开启并解锁本机加密存储。')
 const owner=model,old=owner.labArchive
 try{owner.labArchive=labArchive(next)}catch(e){issue(e.message)}
 try{
  const stored=await save()
  if(owner!==model||stored===false||desktop&&deskWriteError)throw Error()
 }catch{
  if(old===undefined)delete owner.labArchive
  else owner.labArchive=old
  issue('未能确认保存，请检查本机存储后再试。')
 }
}
function showLabArchive(){
 if(vaultBlob&&!lockKey)issue('请先解锁配置。')
 const owner=model
 const collections=owner.labArchive||[]
 if(!collections.length)return openDialog('调试摘要',note('还没有保存的摘要。在「HTTP 调试」里发送测试请求后，可保存当前筛选结果。'))
 const options=collections.map((s,i)=>'<option value="'+i+'">'+esc(s.name)+'</option>').join('')
 const form=openDialog('调试摘要',note('只含本机手动保存的脱敏统计。路径编号仅在同一次会话内相同。不同源站、请求类型和样本量会影响耗时。')+
  '<div class="w-pair"><label class="w-field">查看<select name="left">'+options+'</select></label>'+
  '<label class="w-field">对比<select name="right"><option value="">不对比</option>'+options+'</select></label></div>'+
  labFilterFields()+'<div data-pair></div><div class="w-actions"><button type="button" class="work-btn" data-har>导出所选 HAR</button>'+
  '<button type="button" class="work-btn danger" data-drop>删除这份摘要</button></div><div class="w-lab-sessions" data-saved></div>')
 const q=sel=>form.querySelector(sel)
 const left=()=>collections[+form.elements.left.value]
 const visible=()=>labSelected(form,left().rows)
 function draw(){
  const current=left(),chosen=form.elements.right.value
  const records=visible()
  function summary(group,rows){
   return '<div class="w-lab-panel"><b>'+esc(group.name)+'</b>'+note(when(group.at))+note(labStatsText(rows))+'</div>'
  }
  let both=summary(current,records)
  if(chosen!==''&&collections[+chosen]!==current){
   const other=collections[+chosen],rows=labSelected(form,other.rows)
   both+=summary(other,rows)
   if(records.length&&rows.length){
    const diff=labPercentiles(records).p95-labPercentiles(rows).p95
    both+=note(Math.abs(diff)<0.05?'两份记录的 P95 相同':'第一份的 P95 比第二份'+(diff>0?'多 ':'少 ')+Math.abs(diff).toFixed(1)+' ms')
   }
  }
  q('[data-pair]').innerHTML=both
  q('[data-saved]').innerHTML=labRecordsHTML(records)
  q('[data-har]').disabled=!records.length
 }
 form.addEventListener('input',draw);draw()
 q('[data-har]').onclick=()=>download('infin-redacted.har',JSON.stringify(labHAR(visible()),null,2))
 q('[data-drop]').onclick=()=>{
  const selected=left()
  confirmAction('删除这份摘要','删除「'+selected.name+'」。已导出的文件不受影响。',async()=>{
   if(model!==owner||owner.labArchive!==collections)issue('记录已变化，请重新打开。')
   await labSaveArchive(collections.filter(x=>x!==selected))
   form.closest('dialog').close()
   say('已删除调试摘要。')
  },'删除')
 }
}

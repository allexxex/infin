// The report remains local to this dialog. Only numeric fields and fixed
// labels from InfinPlayback reach this view, including in the SVG.
function playbackDialog(){
 const inspect=globalThis.InfinPlayback
 const form=openDialog('视频诊断',
  '<details data-instructions open><summary>如何记录播放情况</summary><ol>'+
  '<li>在 Chrome 或 Edge 的扩展管理页，打开开发者模式，加载随附的「视频诊断」文件夹。</li>'+
  '<li>播放网页视频，点扩展图标开始记录。保持视频在前台，遇到卡顿后停止并保存 JSON。</li>'+
  '<li>在下方打开报告。可选对照同一台电脑、同一时段的浏览器连接。</li></ol></details>'+
  '<label class="w-field"><span>播放报告 · JSON</span><input type="file" accept=".json,application/json" name="playfile"></label>'+
  checked('relate','对照本机近期浏览器连接')+
  '<p class="w-note">文件只在这里解析，关闭后不保留。对照只看时间和进程，无法定位具体标签页。</p>'+
  '<div data-playresult aria-live="polite"></div>',null)
 form.parentNode.classList.add('w-playback')
 const out=form.querySelector('[data-playresult]'),control=form.elements.playfile
 const timestamp=ms=>[Math.floor(ms/60000),Math.floor(ms/1000)%60].map(v=>String(v).padStart(2,'0')).join(':')
 const seconds=ms=>(ms/1000).toFixed(1)+' 秒'
 const label=k=>inspect.descriptions[k][0]
 const detail=(item,match)=>{
  const fields=['片段 '+item.segment]
  if(item.min!==null)fields.push('最低缓冲 '+seconds(item.min))
  if(item.waits)fields.push('等待事件 '+item.waits+' 次')
  if(item.frames)fields.push('掉帧 '+item.dropped+' / '+item.frames)
  const connect=match?note('同期浏览器连接 '+match.count+' 条'+(match.signals.length?' · '+match.signals.join('、'):'')):''
  return '<details class="w-play-item w-play-'+item.type+'"><summary><span>'+timestamp(item.start)+' – '+timestamp(item.end)+'</span> '+label(item.type)+'</summary>'+
   note(fields.join(' · '))+connect+'<p>'+esc(inspect.descriptions[item.type][1])+'</p></details>'
 }
 function display(data,compare,hint){
  const row=(title,value)=>'<div><span>'+title+'</span><strong>'+value+'</strong></div>'
  const graph=data.series.map(({start,end,type})=>'<rect class="w-play-'+type+'" x="'+start+'" width="'+(end-start)+'" y="0" height="16"><title>'+timestamp(start)+' · '+label(type)+'</title></rect>').join('')
  const keys=Object.keys(inspect.descriptions).filter(t=>data.series.some(r=>r.type===t))
  const legend=keys.map(k=>'<span class="w-play-'+k+'">'+label(k)+'</span>').join('')
  const ratio=data.measured&&data.frames?(data.dropped/data.frames*100).toFixed(1)+'%':'未采集'
  const title=data.elapsed?data.events.length?'异常时段 · '+data.events.length:'未观察到连续停顿或明显掉帧':'没有可分析的播放样本'
  const result=note('记录开始于 '+when(data.started)+' · 总时长 '+seconds(data.span))+
   '<div class="w-play-stats">'+row('有效播放',seconds(data.elapsed))+row('等待事件',data.waiting+' 次')+row('掉帧占比',ratio)+'</div>'+
   '<svg viewBox="0 0 '+data.span+' 16" preserveAspectRatio="none" role="img" aria-label="播放状态时间线">'+graph+'</svg>'+
   '<div class="w-play-legend">'+legend+'</div>'+note((data.frames?'已测 '+data.frames+' 帧，掉帧 '+data.dropped+' 帧。':'未取得有效帧数。')+'媒体加载停滞事件 '+data.stalls+' 次。时间段按秒标记，时长为采样范围。')+
   (hint?note(hint):'')+'<h3>'+title+'</h3>'+
   (!data.elapsed?note('请让视频保持播放，停留在同一标签页数秒后再保存。'):'')+
   data.events.map((ev,n)=>detail(ev,compare?.events[n])).join('')
  out.innerHTML=result
 }
 let version=0
 async function update(){
  const requested=++version,file=control.files?.[0],relate=form.elements.relate.checked
  const stale=()=>requested!==version||!form.isConnected
  out.textContent=''
  if(!file)return
  try{
   if(file.size>524288)throw Error()
   const data=inspect.analyze(inspect.parse(await file.text()))
   if(stale())return
   let hint='',compare=null
   if(relate&&!stat.running)hint='内核未运行，仅展示视频报告。'
   else if(relate){
    const pid=stat.pid
    try{
     const [live,recent]=await Promise.all([api('connections'),stat.enhanced?api('history'):Promise.resolve({})])
     if(stale())return
     if(!stat.running||pid!==stat.pid)throw Error()
     compare=inspect.connections(data,[...(recent.connections||[]),...(live.connections||[])])
     hint=compare.total?'找到 '+compare.total+' 条同期浏览器连接。时间接近仅供参考，不能据此确定卡顿原因。':'未找到同期浏览器连接。记录可能已过期，或系统未提供进程名。'
    }catch{hint='当前无法读取连接记录，仅展示视频报告。'}
   }
   if(!stale()){
    form.querySelector('[data-instructions]').open=false
    display(data,compare,hint)
   }
  }catch{
   if(!stale())out.textContent='报告无效或过大，请打开「infin 视频诊断」保存的原始 JSON（不超过 512 KiB）。'
  }
 }
 control.onchange=update
 form.elements.relate.onchange=update
}

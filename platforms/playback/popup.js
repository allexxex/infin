'use strict'
const get=id=>document.getElementById(id)
const limit=get('limit'),summary=get('summary'),progress=document.querySelector('progress')
let tabId=0,pending=false,timer=null
function render(data){
 const active=data.active,seconds=data.elapsed||0
 get('phase').textContent=active?'记录中':data.count?'已停止':'待开始'
 get('elapsed').textContent=[Math.floor(seconds/60),seconds%60].map(n=>String(n).padStart(2,'0')).join(':')
 get('hint').textContent=active&&!data.found?'等待前台视频':data.count?'播放样本 '+data.playing+' / '+data.count:'先播放一段视频'
 progress.max=data.seconds||Number(limit.value)
 progress.value=seconds
 get('start').hidden=!!(active||data.count)
 get('actions').hidden=!get('start').hidden
 get('stop').hidden=!active
 get('save').disabled=!data.count
 get('erase').hidden=active
 if(!active){clearInterval(timer);timer=null}
 else if(!timer)timer=setInterval(()=>invoke('status'),1100)
}
function save(report){
 if(!report?.rows?.length)throw Error('empty')
 const url=URL.createObjectURL(new Blob([JSON.stringify(report)],{type:'application/json'}))
 const a=document.createElement('a')
 a.download='infin-playback-'+report.started+'.json'
 a.href=url
 a.click()
 setTimeout(()=>URL.revokeObjectURL(url),10000)
 summary.textContent='在 infin 的「连接 → 视频诊断」打开这份 JSON。'
}
async function invoke(command){
 if(pending||!tabId)return
 pending=true
 try{
  const [answer]=await chrome.scripting.executeScript({target:{tabId},world:'ISOLATED',
   func:infinPlaybackSession,args:[command,Number(limit.value)]})
  if(!answer?.result||answer.result.error)throw Error('unexpected')
  if(command==='save'){save(answer.result);return}
  if(command!=='status')summary.textContent=''
  render(answer.result)
 }catch{
  clearInterval(timer);timer=null
  summary.textContent='请在可播放视频的普通网页上打开本面板。部分受保护的页面无法使用。'
 }finally{pending=false}
}
get('record').onclick=()=>invoke('start')
get('stop').onclick=()=>invoke('stop')
get('save').onclick=()=>invoke('save')
get('erase').onclick=()=>invoke('clear')
chrome.tabs.query({active:true,currentWindow:true}).then(([tab])=>{tabId=tab?.id;return invoke('status')})

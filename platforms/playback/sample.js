// Runs in the active tab's isolated world only after an explicit gesture.
// No page text, URLs, frame contents, audio, storage or network requests.
function infinPlaybackSession(command,seconds){
 'use strict'
 const key='__infinPlaybackV1'
 const previous=globalThis[key]
 if(command==='clear'){
  previous?.stop()
  delete globalThis[key]
  return {active:false,count:0}
 }
 if(command==='save')return previous?.report()||null
 if(command==='stop')previous?.stop()
 if(command!=='start'||previous?.active)return previous?.status()||{active:false,count:0}
 if(![60,180,600].includes(seconds))return {error:'duration'}
 const rows=[]
 const started=Date.now(),t0=performance.now()
 const tick=()=>Math.max(0,Math.round(performance.now()-t0))
 const round=(n,bound)=>Number.isFinite(n)&&n>=0?Math.min(bound,Math.round(n)):null
 let bound=null,last=null,listener=null,callback=null,segment=0,waiting=0,stalled=0,seeking=false
 let timer=null,mark=0,presented=null,decoder=null,prev=0,foreground=true
 const events=['waiting','stalled','seeking','seeked','emptied','loadstart','ratechange','pause']
 function foregroundVideo(){
  let player=null,score=0
  for(const video of Array.from(document.getElementsByTagName('video')).slice(0,100)){
   if(video.ended||!video.isConnected)continue
   if(document.pictureInPictureElement===video)return video
   const rect=video.getBoundingClientRect()
   const w=Math.min(innerWidth,rect.right)-Math.max(0,rect.left)
   const h=Math.min(innerHeight,rect.bottom)-Math.max(0,rect.top)
   if(w<28||h<28)continue
   const style=getComputedStyle(video)
   if(style.visibility!=='visible'||Number(style.opacity)===0)continue
   const points=w*h*(video.paused?1:8)
   if(points>score){score=points;player=video}
  }
  return player
 }
 function unbind(){
  if(bound){
   for(const type of events)bound.removeEventListener(type,listener)
   if(callback!==null)bound.cancelVideoFrameCallback?.(callback)
  }
  bound=null;last=null;callback=null;listener=null;presented=null;decoder=null
  waiting=0;stalled=0;seeking=false;mark++
 }
 function attach(video){
  unbind()
  if(!video)return
  bound=video;segment++
  listener=e=>{
   if(!e.isTrusted)return
   if(e.type==='waiting')waiting++
   else if(e.type==='stalled')stalled++
   else if(e.type==='loadstart'||e.type==='emptied'){
    segment++;last=null;waiting=0;stalled=0;presented=null;decoder=null;seeking=true
   }else seeking=true
  }
  for(const type of events)bound.addEventListener(type,listener)
 }
 function frame(){
  if(!bound||!bound.requestVideoFrameCallback||callback!==null)return
  const current=mark
  callback=bound.requestVideoFrameCallback((_,meta)=>{
   if(current!==mark)return
   callback=null
   presented=round(meta.presentedFrames,1e9)
   decoder=round(meta.processingDuration*1000,60000)
  })
 }
 function snapshot(){
  const at=bound.currentTime
  const q=bound.getVideoPlaybackQuality?.()
  let ahead=bound.buffered.length===0?null:0
  for(let i=0;i<bound.buffered.length;i++){
   if(bound.buffered.start(i)<=at+0.05&&bound.buffered.end(i)>=at){
    ahead=round((bound.buffered.end(i)-at)*1000,86400000)
    break
   }
  }
  const state={at:round(at*1000,1e12),frames:round(q?.totalVideoFrames,1e9),dropped:round(q?.droppedVideoFrames,1e9),
   presented,ahead,ready:round(bound.readyState,4),rate:round(bound.playbackRate*1000,16000),paused:bound.paused}
  frame()
  return state
 }
 function delta(a,b){return a===null||b===null||a<b?null:Math.min(1e6,a-b)}
 function visibility(){foreground=false}
 function sample(initial=false){
  const t=tick(),duration=t-prev
  const visible=!document.hidden||Boolean(document.pictureInPictureElement)
  const player=visible?foregroundVideo():null
  if(player!==bound)attach(player)
  let row={t,dt:duration,segment,state:visible?'absent':'hidden'}
  if(bound){
   const now=snapshot()
   const advance=last&&delta(now.at,last.at)
   let state='play'
   if(!foreground||duration>2400)state='gap'
   else if(now.paused)state='pause'
   else if(!last||seeking||bound.seeking||last.paused||advance===null||advance>duration*(now.rate??1000)/1000+550)state='change'
   row={...row,state,advance,ahead:now.ahead,ready:now.ready,rate:now.rate,
    waiting:Math.min(1000,waiting),stalled:Math.min(1000,stalled),
    frames:last&&delta(now.frames,last.frames),dropped:last&&delta(now.dropped,last.dropped),
    presented:last&&delta(now.presented,last.presented),decodeMs:presented!==last?.presented?decoder:null}
   last=now
  }
  waiting=0;stalled=0;seeking=false;foreground=visible;prev=t
  if(!initial&&duration>0&&t<=seconds*1000+5000)rows.push(row)
 }
 function run(){
  try{sample()}catch{unbind()}
  if(tick()>=seconds*1000||rows.length>=602)session.stop()
 }
 const session={
  active:true,
  status(){return {active:this.active,seconds,count:rows.length,elapsed:Math.floor((rows.at(-1)?.t||0)/1000),
    playing:rows.filter(r=>r.state==='play').length,found:Boolean(bound),last:rows.at(-1)?.state}},
  stop(){
   if(!this.active)return
   clearInterval(timer);document.removeEventListener('visibilitychange',visibility)
   globalThis.removeEventListener('pagehide',leave)
   unbind();this.active=false
  },
  report(){return {schema:'infin.playback.1',started,rows:rows.slice()}}
 }
 function leave(){session.stop()}
 globalThis[key]=session
 document.addEventListener('visibilitychange',visibility)
 globalThis.addEventListener('pagehide',leave)
 try{sample(true)}catch{unbind()}
 timer=setInterval(run,1000)
 return session.status()
}

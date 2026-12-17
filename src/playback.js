// Pure, bounded import. Never deserialize strings as markup or store a
// report in the application profile. A time match alone is not a flow ID.
;(()=>{
 'use strict'
 const states=new Set(['play','gap','pause','change','hidden','absent'])
 const limits={t:605000,dt:605000,segment:1000000,advance:1000000,ahead:86400000,ready:4,rate:16000,
  waiting:1000,stalled:1000,frames:1000000,dropped:1000000,presented:1000000,decodeMs:60000}
 const valid=(n,limit)=>Number.isSafeInteger(n)&&n>=0&&n<=limit
 const must=condition=>{if(!condition)throw Error('不是可识别的 infin 视频报告，请选择原始 JSON 文件。')}
 function parse(text){
  must(typeof text==='string'&&text.length<=524288)
  let raw
  try{raw=JSON.parse(text)}catch{must(false)}
  must(raw?.schema==='infin.playback.1'&&valid(raw.started,4102444800000)&&raw.started>=1577836800000)
  must(Array.isArray(raw.rows)&&raw.rows.length>0&&raw.rows.length<=602)
  let prior=0
  const rows=raw.rows.map(r=>{
   must(states.has(r?.state))
   const row={state:r.state}
   for(const [field,max] of Object.entries(limits)){
    const n=r[field]
    must(n==null||valid(n,max))
    row[field]=n??null
   }
   must(row.t>prior&&row.dt>0&&row.dt<=row.t-prior&&row.segment!=null)
   if(row.state==='play')must(row.advance!=null&&row.rate!=null&&row.ready!=null&&row.segment>0)
   if(row.t-prior>2400&&row.state==='play')row.state='gap'
   prior=row.t
   return row
  })
  return {started:raw.started,rows}
 }
 const descriptions={
  waiting:['等数据','播放器等待数据时进度放慢或缓冲不足。请对照同一时段的连接和页面加载情况。'],
  drop:['掉帧偏多','播放器报告了掉帧，且仍有缓冲。建议对照视频清晰度、解码和系统负载。'],
  still:['画面未更新','播放时间前进，连续多个样本未观察到新画面。静态内容和低帧率也可能出现这种情况。'],
  slow:['进度停滞','播放进度明显慢于播放倍速。现有数据不足以分清原因。'],
  normal:['播放中','未达到异常阈值。'],
  skip:['未统计','暂停、切换、后台和未观测到视频的时间均不计入。']
 }
 function analyze(report){
  let elapsed=0,frames=0,dropped=0,measured=0,still=0,lastSegment=0,waiting=0,stalls=0
  const series=[],events=[]
  for(const row of report.rows){
   let type='skip'
   const active=row.state==='play'&&row.rate>0&&row.dt>=300&&row.dt<=2400
   if(!active||row.segment!==lastSegment)still=0
   if(active){
    type='normal';elapsed+=row.dt
    waiting+=row.waiting||0;stalls+=row.stalled||0
    const hasFrames=row.frames!==null&&row.dropped!==null&&row.frames>=row.dropped
    if(hasFrames){measured++;frames+=row.frames;dropped+=row.dropped}
    const enough=row.ahead!==null&&row.ahead>=1500
    const delayed=row.advance<0.25*row.dt*row.rate/1000
    const starved=row.ready<3||row.ahead!==null&&row.ahead<=250
    const stationary=enough&&!delayed&&row.presented===0
    still=stationary?still+row.dt:0
    // A short waiting/playing pair with a full second of progress
    // is common at start-up. Keep the event, not a false stall.
    const behind=row.advance<0.85*row.dt*row.rate/1000
    if((row.waiting>0&&(behind||starved))||delayed&&starved)type='waiting'
    else if(enough&&hasFrames&&row.dropped>=3&&row.dropped>=row.frames*0.05)type='drop'
    else if(still>=1800)type='still'
    else if(delayed)type='slow'
   }
   lastSegment=row.segment
   const start=row.t-row.dt
   series.push({type,start,end:row.t})
   if(type==='skip'||type==='normal')continue
   let item=events.at(-1)
   if(!item||item.type!==type||item.segment!==row.segment||item.end!==start){
    item={type,start,end:row.t,segment:row.segment,count:0,min:null,dropped:0,frames:0,waits:0}
    events.push(item)
   }
   item.end=row.t;item.count++
   if(row.ahead!=null)item.min=item.min===null?row.ahead:Math.min(item.min,row.ahead)
   item.frames+=row.frames||0;item.dropped+=row.dropped||0;item.waits+=row.waiting||0
  }
  return {started:report.started,span:report.rows.at(-1).t,elapsed,measured,frames,dropped,waiting,stalls,events,series}
 }
 function connections(data,items,now=Date.now()){
  const seen=new Set(),slow=[],known=[]
  for(const item of items.slice(0,3000)){
   const process=String(item?.metadata?.process||item?.metadata?.processPath||'').split(/[\\/]/).pop()
   if(!/^(chrome|chromium|msedge|brave|vivaldi|opera|google chrome( helper( \(renderer\))?)?|microsoft edge( helper)?)(?:\.exe)?$/i.test(process))continue
   const start=Date.parse(item.start),end=item.closedAt?Date.parse(item.closedAt):now
   if(!item.id||seen.has(item.id)||!Number.isFinite(start)||!Number.isFinite(end)||start>end||
    start>data.started+data.span+1000||end<data.started-1000)continue
   seen.add(item.id);known.push({start,end})
   const t=item.timeline||{}
   for(const [label,offset,delta,limit] of [
    ['解析较慢',t.routeUs,t.dnsUs,300000],
    ['建连较慢',t.connectedUs,t.connectedUs-t.routeUs,1000000],
    ['首响较慢',t.receivedUs,t.receivedUs-t.sentUs,1000000],
    ['首段较慢',t.blockUs,t.blockUs-t.receivedUs,2000000]
   ]){
    const at=start+offset/1000
    if(offset>0&&delta>limit&&delta<=offset&&at<=end+1000)slow.push({from:at-delta/1000,to:at,label})
   }
   if(t.failed&&item.closedAt)slow.push({from:end,to:end,label:'连接失败'})
  }
  const overlaps=(from,to,ev)=>from<=data.started+ev.end+750&&to>=data.started+ev.start-750
  return {total:known.length,events:data.events.map(ev=>({
   count:known.filter(r=>overlaps(r.start,r.end,ev)).length,
   signals:[...new Set(slow.filter(r=>overlaps(r.from,r.to,ev)).map(r=>r.label))]
  }))}
 }
 globalThis.InfinPlayback=Object.freeze({parse,analyze,connections,descriptions})
})()

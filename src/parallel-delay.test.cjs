// Exercise the real fetch reader and click queue with controlled streams.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','codec','proxy-profile','groups','strategy-config','workspace']
const source=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
const tick=()=>new Promise(resolve=>setImmediate(resolve))
async function waitForCount(streams,n){
 for(let i=0;streams.length<n&&i<100;i++)await new Promise(resolve=>setTimeout(resolve,1))
 assert.equal(streams.length,n)
}
const network='aabbcc112233'
function fixture(){
 const streams=[],stopped=[],timers=new Set()
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,AbortController,atob,btoa,crypto:require('node:crypto').webcrypto,
  network,location:{search:'?console'},$:()=>null,document:{querySelector:()=>null},i:()=>'',
  setTimeout(fn,ms){const t={fn,ms};timers.add(t);return t},clearTimeout(t){timers.delete(t)},
  fetch:async(url,{body})=>{
   const data=JSON.parse(body)
   if(url.endsWith('/cancel')){stopped.push(data.id);return Response.json({ok:true})}
   const stream=new ReadableStream({start(c){
    const send=row=>{
     const bytes=new TextEncoder().encode(JSON.stringify({ok:true,network,...row})+'\n')
     c.enqueue(bytes.slice(0,8));c.enqueue(bytes.slice(8))
    }
    const result=fields=>({name:data.names[0],...fields})
    streams.push({data,send,first:delay=>send({phase:'first',result:result({delay,stages:{reuse:'pending'}})}),
     finish:fields=>{
      send({phase:'result',result:result(fields)})
      send({phase:'done',results:[result(fields)]});c.close()
     },end:row=>{send(row);c.close()}})
   }})
   return new Response(stream,{headers:{'Content-Type':'application/x-ndjson; charset=utf-8'}})
  }}
 const ui=runInNewContext('(()=>{\n'+source+`
  model=blank();token='test';stat={running:true,pid:88,network}
  say=save=()=>{}
  model.profiles=[{name:'demo',url:'',enabled:true,nodes:['A','B','C','D','E','F'].map((tag,i)=>({type:'socks',server:'127.0.0.1',server_port:2000+i,tag}))}]
  return {model,delays,warmDelays,measured,dispatch,abortProbe,resetRuntime,probeStatus,
   click:n=>dispatch('test:'+n),history:n=>delayHistory(list()[n]),
   batch:(n=2)=>requestProbe('delay',list().slice(0,n))}
 })()`,ctx)
 const second=()=>{for(const t of [...timers])if(t.ms===1000){timers.delete(t);t.fn()}}
 return {ui,streams,stopped,second,timers}
}
test('point clicks run concurrently, immediately paint first responses and store one final sample each',async()=>{
 const {ui,streams,second,timers}=fixture()
 const a=ui.click(0),b=ui.click(1)
 assert.equal(streams.length,2)
 assert.notEqual(streams[0].data.id,streams[1].data.id)
 assert.ok(streams.every(s=>s.data.stream===true&&!s.data.nodes))
 streams[1].first(46)
 await tick()
 assert.equal(ui.delays.get('B'),46)
 assert.match(ui.probeStatus(),/已出结果 1 \/ 2/)
 assert.equal(ui.warmDelays.size,0)
 second()
 assert.equal(ui.delays.get('A'),'1s 内无返回')
 assert.equal(ui.delays.get('B'),46)
 assert.equal((await ui.history(0)).length,0)
 streams[1].finish({delay:46,warmDelay:12})
 await b
 assert.equal(ui.warmDelays.get('B'),12)
 assert.equal((await ui.history(1)).length,1)
 assert.match(ui.probeStatus(),/1 \/ 2/)
 streams[0].finish({failure:'timeout',error:'timeout'})
 await a
 assert.equal(ui.delays.get('A'),'超时')
 assert.equal((await ui.history(0))[0].error,'timeout')
 assert.equal(ui.probeStatus(),'')
 assert.equal(timers.size,0)
})
test('slots are refilled independently, duplicate clicks do not start another test, queued time is excluded',async()=>{
 const {ui,streams,second}=fixture()
 const jobs=Array.from({length:5},(_,i)=>ui.click(i))
 jobs.push(ui.click(1))
 assert.equal(streams.length,4)
 assert.match(ui.probeStatus(),/排队 1/)
 second()
 assert.equal(ui.delays.get('E'),'排队中')
 streams[2].finish({delay:23})
 await jobs[2];await tick()
 assert.equal(streams.length,5)
 assert.equal(ui.delays.get('E'),'测试中…')
 streams[0].first(1220);await tick()
 assert.equal(ui.delays.get('A'),1220)
 for(const i of [0,1,3,4])streams[i].finish({delay:i===0?1220:22,stages:{reuse:'timeout'}})
 await Promise.all(jobs)
 assert.equal(ui.delays.get('A'),1220)
 assert.equal((await ui.history(1)).length,1)
 assert.equal(ui.probeStatus(),'')
})
test('abort cancels only running ids and discards queued and provisional results',async()=>{
 const {ui,streams,stopped,second}=fixture()
 ui.model.delayOptions={parallel:2}
 const jobs=[0,1,2].map(n=>ui.click(n))
 assert.equal(streams.length,2)
 streams[1].first(70);await tick()
 ui.abortProbe();second()
 assert.deepEqual(stopped.sort(),streams.map(s=>s.data.id).sort())
 for(const s of streams)s.finish({delay:70})
 await Promise.all(jobs)
 assert.equal(streams.length,2)
 assert.equal(ui.delays.size,0)
 assert.equal(ui.measured.size,0)
 assert.equal((await ui.history(1)).length,0)
})
test('one-click fills each free slot immediately, including after a failed node, without waiting for the slowest',async()=>{
 const {ui,streams,second}=fixture()
 const job=ui.batch(6)
 assert.deepEqual(streams.map(s=>s.data.names),[['A'],['B'],['C'],['D']])
 streams[1].first(44);await tick()
 assert.equal(ui.delays.get('B'),44)
 assert.equal(streams.length,4)
 streams[1].finish({delay:44,warmDelay:10})
 await waitForCount(streams,5)
 assert.deepEqual(streams[4].data.names,['E'])
 assert.equal(ui.delays.get('A'),'测试中…')
 streams[4].finish({failure:'connect',error:'failed'})
 await waitForCount(streams,6)
 assert.deepEqual(streams[5].data.names,['F'])
 assert.equal(new Set(streams.map(s=>s.data.id)).size,6)
 assert.match(ui.probeStatus(),/2 \/ 6/)
 second()
 assert.equal(ui.delays.get('A'),'1s 内无返回')
 for(const i of [2,3,5])streams[i].finish({delay:100+i})
 streams[0].finish({failure:'timeout',error:'timeout'})
 await job
 assert.equal(ui.delays.get('A'),'超时')
 assert.equal(ui.warmDelays.get('B'),10)
 for(let i=0;i<6;i++)assert.equal((await ui.history(i)).length,1)
 assert.equal(ui.probeStatus(),'')
})
test('rolling stop drains only in-flight tests; immediate cancellation cancels each running id',async()=>{
 for(const immediate of [false,true]){
  const {ui,streams,stopped}=fixture()
  ui.model.delayOptions={parallel:2}
  const job=ui.batch(6)
  assert.equal(streams.length,2)
  streams[0].finish({delay:55})
  await waitForCount(streams,3)
  await ui.dispatch(immediate?'probe-abort':'probe-stop')
  assert.deepEqual(stopped,immediate?streams.slice(1).map(s=>s.data.id):[])
  for(const s of streams.slice(1))s.finish({delay:88})
  await job
  assert.equal(streams.length,3)
  assert.equal(ui.delays.size,immediate?1:3)
  assert.equal(ui.model.delayLog.length,immediate?1:3)
  assert.equal(ui.probeStatus(),'')
 }
})
test('repeated rounds never overlap the same node and do not wait for a slow first round',async()=>{
 const {ui,streams}=fixture()
 ui.model.delayOptions={parallel:2,count:2}
 const job=ui.batch(3)
 assert.equal(streams.length,2)
 for(const [i,name] of ['B','C','B','C'].entries()){
  await waitForCount(streams,i+2)
  assert.deepEqual(streams[i+1].data.names,[name])
  streams[i+1].finish({delay:33})
 }
 await tick()
 streams[0].finish({delay:222})
 await waitForCount(streams,6)
 assert.deepEqual(streams[5].data.names,['A'])
 streams[5].finish({delay:33})
 await job
 for(const i of [0,1,2])assert.equal((await ui.history(i)).length,2)
})
test('batch displays out of order before done, invalidation removes provisional samples',async()=>{
 const {ui,streams,second}=fixture()
 const job=ui.batch()
 const s=streams[1]
 s.first(30)
 await tick();second()
 assert.equal(ui.delays.get('B'),30)
 assert.equal(ui.delays.get('A'),'1s 内无返回')
 s.end({ok:false,error:'网络已经改变'})
 streams[0].end({ok:false,error:'网络已经改变'})
 await assert.rejects(job,/网络已经改变/)
 assert.equal(ui.delays.size,0)
 assert.equal(ui.model.delayLog,undefined)
})

// Synthetic workspace and controller. No remote URLs or sockets are used.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','codec','proxy-profile','groups','strategy-config','workspace']
const source=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
const target='https://cp.cloudflare.com/generate_204'
const snapshot=x=>JSON.parse(JSON.stringify(x))
function page(record){
 const calls=[],dialogs=[],writes=[]
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,crypto:require('node:crypto').webcrypto,atob,btoa,record,
  location:{search:'?console'},$:()=>null,document:{querySelector:()=>null},i:()=>'',calls,dialogs,writes,
  reply:(_,data)=>({results:data.names.map(name=>({name,delay:40}))})}
 const ui=runInNewContext('(()=>{\n'+source+`
  model=record?validateProfile(record):blank()
  if(!record)model.profiles=[1,2].map(n=>({enabled:true,name:'Sub'+n,format:'manual',url:'',period:0,
    nodes:[{tag:'A',type:'socks',server:'127.0.0.1',server_port:2020,password:'fixture-secret',username:'example',version:'5'}]}))
  model.picked='A';token='test';stat={running:false,network:'aabbcc112233'}
  say=()=>{};save=()=>writes.push(JSON.stringify(model))
  openDialog=(title,body,submit)=>{dialogs.push({title,body,submit});return {querySelectorAll:()=>[]}}
  api=async (endpoint,data)=>{calls.push({endpoint,data});return reply(endpoint,data)}
  return {model,delays,measured,dispatch,requestProbe,delayOptions,probeSummary,
   history:(n=0)=>delayHistory(list()[n]),clear:n=>clearDelayHistory(n==null?null:list()[n]),
   setNetwork:id=>{stat.network=id;clearMeasurements()},resetRuntime,delayExpired,
   expire:expireDelays,retry:retryDelays,ttl:delayTTL,pending:()=>!!activeProbe,
   batch:()=>requestProbe('delay',list(),true)}
 })()`,ctx)
 const wait=async()=>{
  for(let i=0;i<100&&ui.pending();i++)await new Promise(resolve=>setTimeout(resolve,1))
  assert.equal(ui.pending(),false)
 }
 return {ctx,ui,calls,dialogs,writes,wait}
}
test('a failed 204 expires, a runtime reset invalidates live labels, history survives reopening and renames',async()=>{
 const {ctx,ui,writes}=page()
 const samples=[40,90,260,null]
 ctx.reply=(_,data)=>({results:data.names.map(name=>{
  const ms=samples.shift()
  return ms===null?{name,error:'failed',failure:'timeout'}:{name,delay:ms,warmDelay:4}
 })})
 for(let k=0;k<4;k++)await ui.dispatch('test:0')
 assert.equal(ui.delays.get('A'),'超时')
 assert.match(ui.probeSummary('A'),/超时/)
 assert.equal(ui.delays.size,1)
 ui.expire(Date.now()+ui.ttl+1)
 assert.equal(ui.delayExpired('A'),true)
 assert.equal(ui.delays.size,0)
 ui.resetRuntime()
 assert.equal(ui.measured.size,0)
 assert.equal((await ui.history(1)).length,0)
 const reopened=page(JSON.parse(writes.at(-1))).ui
 assert.equal(reopened.delays.size,0)
 reopened.model.profiles[0].nodes[0].tag='Renamed'
 const log=snapshot(await reopened.history())
 assert.deepEqual(log.map(r=>r.ms??r.error),[40,90,260,'timeout'])
 assert.ok(log[0].warmMS===4&&!('ms' in log[3]))
 assert.doesNotMatch(JSON.stringify(reopened.model.delayLog),/fixture-secret|127\.0\.0\.1|Renamed/)
 reopened.setNetwork('ffeeddccbbaa')
 await reopened.dispatch('test:0')
 assert.deepEqual([...new Set((await reopened.history()).map(r=>r.network))],['aabbcc112233','ffeeddccbbaa'])
 reopened.model.profiles[0].nodes[0].server_port++
 assert.equal((await reopened.history()).length,0)
 reopened.model.profiles[0].nodes[0].server_port--
 await reopened.clear(0)
 assert.equal((await reopened.history()).length,0)
 assert.equal(reopened.delays.size,0)
})
test('repeated manual rounds honor parallelism, target, timeout and completion count',async()=>{
 const {ui,calls,dialogs,wait}=page()
 ui.model.delayOptions={url:target,timeoutMS:1234,count:3,parallel:1,interval:0}
 ui.batch()
 assert.match(dialogs[0].body,/cp\.cloudflare\.com/)
 dialogs[0].submit()
 await wait()
 assert.equal(calls.length,6)
 for(const {data} of calls){
  assert.equal(data.names.length,1)
  assert.deepEqual(snapshot(data.target),{url:target,timeoutMS:1234})
 }
 assert.equal((await ui.history()).length,3)
 assert.equal((await ui.history(1)).length,3)
 ui.model.delayOptions={url:'https://example.invalid/',timeoutMS:99,count:100,parallel:30,interval:1}
 assert.deepEqual(snapshot(ui.delayOptions()),{url:'https://www.gstatic.com/generate_204',timeoutMS:6000,count:1,parallel:4,interval:0})
})
test('restart during a request and cancellation discard late samples, even on the same network',async()=>{
 const {ui,ctx,calls}=page()
 let finish
 ctx.reply=(path,data)=>path==='probe/cancel'?{}:new Promise(resolve=>{finish=()=>resolve({results:[{name:'A',error:'old'}]})})
 for(const act of [()=>ui.resetRuntime(),()=>ui.dispatch('probe-abort')]){
  const job=ui.dispatch('test:0')
  act();finish();await job
  assert.equal(ui.delays.size,0)
  assert.equal((await ui.history()).length,0)
 }
 assert.equal(calls.filter(c=>c.endpoint==='probe/cancel').length,2)
})
test('opt-in retries stop after recovery or two attempts and an explicit retest supersedes a failure',async()=>{
 const {ui,ctx,calls,wait}=page()
 ui.model.delayOptions={interval:15}
 ctx.reply=()=>({results:[{name:'A',error:'failed',failure:'status'}]})
 await ui.dispatch('test:0')
 ui.retry(Date.now()+14000);await wait()
 assert.equal(calls.length,1)
 for(let k=0;k<3;k++){ui.retry(Date.now()+60000);await wait()}
 assert.equal(calls.length,3)
 await ui.dispatch('test:0')
 ctx.reply=()=>({results:[{name:'A',delay:55}]})
 ui.retry(Date.now()+60000);await wait()
 assert.equal(ui.delays.get('A'),55)
 ui.retry(Date.now()+60000);await wait()
 assert.equal(calls.length,5)
 ctx.reply=()=>({results:[{name:'A',error:'failed'}]})
 await ui.dispatch('test:0')
 ctx.reply=()=>({results:[{name:'A',delay:22}]})
 await ui.dispatch('test:0')
 ui.retry(Date.now()+60000);await wait()
 assert.equal(calls.length,7)
 assert.equal(ui.delays.get('A'),22)
})

// No external requests. Exercise the shared node-page actions and their API payloads.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
require('./groups.js')
const source=['codec','strategy-config','workspace'].map(name=>readFileSync(join(__dirname,name+'.js'),'utf8')).join('\n').replace('return {active,init}','')
const clean=v=>JSON.parse(JSON.stringify(v))
function setup(count=6){
 const calls=[],messages=[],dialogs=[]
 const nodes=Array.from({length:count},(_,j)=>({
  type:'socks',tag:j<2?'same':'node-'+j,server:'127.0.0.1',server_port:12000+j
 }))
 const profiles=[{name:'Demo',enabled:true,nodes,url:'https://example.invalid/private'},
  {name:'Other',enabled:false,nodes:[{tag:'disabled'}]}]
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,location:{search:'?console'},
  profiles,InfinGroups:globalThis.InfinGroups,notifyUI:message=>messages.push(message),$:()=>null,i:()=>'',
  capture:(title,body,confirm)=>dialogs.push({title,body,confirm}),
  respond:async(endpoint,data)=>{
   calls.push({endpoint,data:clean(data)})
   return ctx.reply(endpoint,data)
  },
  reply:(_,data)=>({ok:true,results:data.names.map((name,j)=>({name,delay:j,bps:2097152}))})}
 const page=runInNewContext('(()=>{\n'+source+`
  token='test'
  model={profiles,picked:'same',system:true,policy:{tun:true},dynamic:'',groups:[]}
  api=respond
  openDialog=capture
  return {dispatch,delays,rates,nodesPage,statusPanel,uploads,udpChecks,probeSummary,measured,
   modern:(network,opts={})=>{stat.network=network;model.probeOptions=opts},
   smartProbe:settings=>{model.smartProbe=settings},
   probe:(kind,n=1)=>requestProbe(kind,visibleNodes().slice(0,n),n>1),
   abort:abortProbe,
   configure:(groups,stats=[])=>{model.groups=groups;strategyStats=stats},
   setFilter:s=>{filter=s},setRuntime:(pid,changed=false)=>{stat={running:!!pid,pid};dirty=changed},
   sorted:()=>{sortLatency=true;return visibleNodes().map(row=>row.tag)},
   changed:()=>{probeRevision++;delays.clear();warmDelays.clear();rates.clear()},
   pending:()=>!!activeProbe,progress:probeStatus}
 })()`,ctx)
 const wait=async()=>{
  for(let i=0;i<50&&page.pending();i++)await new Promise(resolve=>setImmediate(resolve))
  assert.equal(page.pending(),false)
 }
 return {ctx,page,dialogs,calls,messages,wait}
}

test('stopped single delay sends only the selected, deduplicated node without applying proxy settings',async()=>{
 const {ctx,page,calls,dialogs}=setup()
 await page.dispatch('test:1')
 assert.deepEqual(calls,[{endpoint:'probe',data:{
  kind:'delay',names:['same (2)'],nodes:[{...ctx.profiles[0].nodes[1],tag:'same (2)'}]
 }}])
 assert.equal(dialogs.length,0)
 assert.equal(page.delays.get('same (2)'),0)
 assert.match(page.nodesPage(),/0 ms/)
})
test('older offline hosts without streaming take chunks of four and incomplete samples fail individually',async()=>{
 const {ctx,page,calls,dialogs,wait}=setup(11)
 page.setFilter('node-')
 let active=0
 ctx.reply=async(_,data)=>{
  assert.equal(active++,0)
  await new Promise(resolve=>setImmediate(resolve))
  active--
  return {ok:true,results:data.names.map((name,j)=>[
   {name,delay:10},{name,delay:0,error:'failed'},{name:'wrong',delay:3},{name,delay:-1}
  ][j])}
 }
 await page.dispatch('test-all')
 assert.equal(calls.length,0)
 assert.match(dialogs[0].body,/9 个节点/)
 dialogs[0].confirm()
 await wait()
 assert.deepEqual(calls.map(c=>c.data.names.length),[4,4,1])
 assert.equal(page.delays.has('same'),false)
 assert.equal(page.delays.get('node-2'),10)
 for(const j of [3,4,5])assert.equal(page.delays.get('node-'+j),'未通过')
 for(const {data} of calls)assert.deepEqual(data.nodes.map(n=>n.tag),data.names)
})
test('download confirmation reports the exact volume, sends one node at a time and shows MiB/s',async()=>{
 const {page,calls,dialogs,wait}=setup()
 page.setFilter('same')
 await page.dispatch('speed-all')
 assert.equal(calls.length,0)
 assert.match(dialogs[0].body,/各下载 4 MiB，合计约 8 MiB/)
 dialogs[0].confirm()
 await wait()
 assert.deepEqual(calls.map(c=>[c.endpoint,c.data.kind,c.data.names]),[
  ['probe','bandwidth',['same']],['probe','bandwidth',['same (2)']]
 ])
 assert.equal(page.rates.get('same (2)'),'2.00 MiB/s')
})
test('stop remaining test batches, keep partial results and ignore a late reply after a profile edit',async()=>{
 const {page,calls,dialogs,wait,ctx}=setup()
 let finish
 ctx.reply=(_,data)=>new Promise(resolve=>{
  finish=()=>resolve({results:data.names.map(name=>({name,delay:10}))})
 })
 await page.dispatch('test-all')
 dialogs[0].confirm()
 assert.match(page.progress(),/停止后续测试/)
 await assert.rejects(page.dispatch('test:1'),/正在测试/)
 await page.dispatch('probe-stop')
 finish()
 await wait()
 assert.equal(calls.length,1)
 assert.equal(page.delays.size,4)
 const request=page.dispatch('test:1')
 page.changed()
 finish()
 await request
 assert.equal(page.delays.size,0)
})
test('applied live nodes use the Smart feedback endpoints, without sending credentials',async()=>{
 const {ctx,page,calls,dialogs,wait}=setup()
 ctx.reply=kind=>kind==='delay'?{delay:88}:{bps:1048576}
 page.setRuntime(52)
 await page.dispatch('test:0')
 await page.dispatch('speed:1')
 dialogs[0].confirm()
 await wait()
 assert.deepEqual(calls,[{endpoint:'delay',data:{name:'same'}},{endpoint:'bandwidth',data:{name:'same (2)'}}])
 assert.equal(page.delays.get('same'),88)
 assert.equal(page.rates.get('same (2)'),'1.00 MiB/s')
 page.setRuntime(52,true)
 await assert.rejects(page.dispatch('speed:0'),/请先应用更改/)
 assert.equal(calls.length,2)
})
test('a runtime change invalidates confirmation and a transport error clears in-progress state',async()=>{
 const {ctx,page,calls,dialogs,wait,messages}=setup()
 await page.dispatch('speed:0')
 page.setRuntime(123)
 dialogs[0].confirm()
 await new Promise(resolve=>setImmediate(resolve))
 assert.equal(calls.length,0)
 assert.match(messages.at(-1),/状态已变化/)
 page.setRuntime(0)
 ctx.reply=()=>{throw Object.assign(Error('临时内核不可用'),{safe:true})}
 await page.dispatch('speed:0')
 dialogs[1].confirm()
 await wait()
 assert.match(messages.at(-1),/临时内核不可用/)
 assert.equal(page.rates.size,0)
 assert.equal(page.progress(),'')
})
test('Smart delay targets just the chosen group across pages, with results on its idle cards',async()=>{
 const {page,calls,dialogs,wait}=setup(19)
 const names=['same (2)',...Array.from({length:13},(_,j)=>'node-'+(j+2))]
 page.configure([{type:'smart',tag:'Other',outbounds:['same','node-18'],interval:60,tolerance:50},
  {type:'smart',tag:'AI: 1',outbounds:names,interval:60,tolerance:50}])
 assert.match(page.statusPanel(),/smart-test:AI%3A%201/)
 await page.dispatch('smart-test:AI%3A%201')
 assert.match(dialogs[0].body,/AI: 1.*全部 14 个节点/)
 dialogs[0].confirm()
 await wait()
 assert.deepEqual(calls.flatMap(c=>c.data.names),names)
 assert.equal(page.delays.has('same'),false)
 assert.equal(page.delays.has('node-18'),false)
 const html=page.statusPanel()
 assert.match(html,/手测延迟 0 ms/)
 assert.doesNotMatch(html,/smart-control:|smart-auto:|最常用|最近成功/)
})
test('Smart detour probes require a running core and use the derived outbound without leaking raw credentials',async()=>{
 const {ctx,page,calls,dialogs,wait}=setup()
 ctx.profiles[0].nodes[3].detour='node-2'
 page.configure([{type:'smart',tag:'AI',outbounds:['node-4','node-3'],interval:60,tolerance:50,underlyingProxy:'node-2'}])
 await assert.rejects(page.dispatch('test:3'),/前置代理/)
 await assert.rejects(page.dispatch('smart-test:AI'),/前置代理/)
 assert.equal(calls.length,0)
 assert.equal(dialogs.length,0)
 page.setRuntime(900)
 page.modern('synthetic')
 await page.dispatch('smart-test:AI')
 dialogs[0].confirm()
 await wait()
 assert.deepEqual(calls.map(c=>c.data.names),[['node-4 (via node-2)'],['node-3 (via node-2)']])
 assert.equal(calls[0].data.pid,900)
 assert.equal(calls[0].data.nodes,undefined)
 assert.equal(page.delays.has('node-4'),false)
 assert.equal(page.delays.has('node-4 (via node-2)'),true)
})
test('live Smart group testing calls delay only, leaving member controls unchanged',async()=>{
 const {ctx,page,calls,dialogs,wait}=setup()
 const names=['same (2)','node-3']
 page.setRuntime(900)
 page.configure([{type:'smart',tag:'AI',outbounds:names,interval:60,tolerance:50}],
  [{type:'smart',tag:'AI',members:names.map(name=>({name})),pinned:'node-3',avoided:['same (2)']}])
 ctx.reply=()=>({delay:23})
 await page.dispatch('smart-test:AI')
 dialogs[0].confirm()
 await wait()
 assert.deepEqual(calls,names.map(name=>({endpoint:'delay',data:{name}})))
 const html=page.statusPanel()
 for(const label of ['已固定到 node-3','已避开 1 个节点','手测延迟 23 ms'])assert.ok(html.includes(label))
})
test('live group delay names the applied plan without sending probe URL, credentials or node configuration',async()=>{
 const {page,calls,dialogs,wait}=setup()
 page.setRuntime(900)
 page.modern('home')
 page.configure([{type:'smart',tag:'AI',outbounds:['node-3'],interval:60,tolerance:50}])
 const target='https://cp.cloudflare.com/generate_204'
 page.smartProbe({url:target,timeoutMS:1750})
 await page.dispatch('smart-test:AI')
 assert.equal(calls.length,0)
 assert.ok(dialogs[0].body.includes(target+' · 1.75 秒'))
 dialogs[0].confirm()
 await wait()
 assert.equal(calls[0].endpoint,'probe')
 assert.equal(calls[0].data.group,'AI')
 assert.equal(calls[0].data.pid,900)
 assert.deepEqual(calls[0].data.names,['node-3'])
 assert.doesNotMatch(JSON.stringify(calls[0]),/cloudflare|nodes|password|timeoutMS/)
 page.setRuntime(0)
 page.modern('home')
 await page.dispatch('smart-test:AI')
 assert.match(dialogs[1].body,/gstatic/)
 dialogs[1].confirm()
 await wait()
 assert.equal(calls[1].data.group,undefined)
})
test('first response and reused TLS timings are distinct on both pages, with sorting by first response',async()=>{
 const {page,ctx,dialogs,wait}=setup(2)
 const names=['same','same (2)']
 page.configure([{type:'smart',tag:'Smart',outbounds:names,interval:60,tolerance:50}])
 ctx.reply=()=>({results:[{name:names[0],delay:108,warmDelay:12},{name:names[1],delay:75,warmDelay:30}]})
 await page.dispatch('smart-test:Smart')
 dialogs[0].confirm()
 await wait()
 for(const content of [page.nodesPage(),page.statusPanel()]){
  assert.match(content,/首响 108 ms \/ 复用 12 ms/)
  assert.match(content,/<strong>12 ms<\/strong><small>首响 108 ms<\/small>/)
  assert.match(content,/首响 75 ms \/ 复用 30 ms/)
 }
 assert.deepEqual(clean(page.sorted()),['same (2)','same'])
 assert.match(page.nodesPage(),/TLS 连接.*HEAD/)
})
test('live delay can report a reused connection or replace its last measurement with a single timing',async()=>{
 const {page,ctx}=setup(1)
 page.setRuntime(123)
 ctx.reply=()=>({delay:64,warmDelay:8})
 await page.dispatch('test:0')
 assert.match(page.nodesPage(),/首响 64 ms \/ 复用 8 ms/)
 for(const warmDelay of [undefined,null,-1,NaN,'8']){
  ctx.reply=()=>({delay:72,warmDelay})
  await page.dispatch('test:0')
  assert.match(page.nodesPage(),/<strong>72 ms<\/strong><small>首响<\/small>/)
  assert.doesNotMatch(page.nodesPage(),/\/ 复用 /)
 }
 ctx.reply=()=>({delay:64,warmDelay:8,error:'failed'})
 await page.dispatch('test:0')
 assert.match(page.nodesPage(),/>未通过<\/button>/)
})

test('modern job validates total budget, streams and transfer completion',async()=>{
 const {ctx,page,calls,dialogs,wait}=setup()
 page.modern('home',{up:5,budget:9,streams:2})
 assert.throws(()=>page.probe('upload',2),/超出总预算/)
 page.probe('upload')
 assert.match(dialogs[0].body,/只上传随机/)
 dialogs[0].confirm()
 await wait()
 assert.equal(calls[0].data.network,'home')
 assert.equal(calls[0].data.bytes,5*1048576)
 assert.equal(calls[0].data.streams,2)
 assert.equal(page.uploads.get('same'),'2.00 MiB/s')
 page.setRuntime(30)
 page.modern('office')
 ctx.reply=(_,data)=>({network:'office',results:[{name:'same',udp:'timeout'}]})
 page.probe('udp');dialogs[1].confirm();await wait()
 assert.equal(page.udpChecks.get('same'),'UDP 无回包')
 assert.equal(calls[1].data.pid,30)
 assert.equal(calls[1].data.nodes,undefined)
 assert.match(page.probeSummary('same'),/无回包/)
})
test('abort ID is scoped to one job and old-network responses are dropped',async()=>{
 const {ctx,page,calls}=setup()
 let finish
 ctx.reply=(path,data)=>path==='probe/cancel'?{}:new Promise(resolve=>{finish=()=>resolve({results:[{name:'same',delay:50}]})})
 page.modern('wifi')
 const running=page.probe('delay')
 page.abort()
 assert.equal(calls[1].data.id,calls[0].data.id)
 finish()
 await running
 assert.equal(page.delays.size,0)
 const second=page.probe('delay')
 page.modern('wired')
 finish()
 await second
 assert.equal(page.delays.size,0)
 assert.equal(page.measured.size,0)
})
test('1,000 nodes render one page while batch testing covers the full filter',async()=>{
 const {page,dialogs}=setup(1000)
 assert.equal((page.nodesPage().match(/class="w-split node-row/g)||[]).length,60)
 page.setFilter('node-')
 await page.dispatch('test-all')
 assert.match(dialogs[0].body,/998 个节点/)
 page.setFilter('node-999')
 assert.match(page.nodesPage(),/node-999/)
})

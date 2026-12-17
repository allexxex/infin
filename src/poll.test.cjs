'use strict'
// Inject read faults without stopping the engine or reaching the network.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
require('./groups.js')
const source=readFileSync(join(__dirname,'workspace.js'),'utf8').replace('return {active,init}','')
const entry={type:'smart',tag:'Smart',outbounds:['A','B'],interval:300,tolerance:50}
const model={profiles:[{enabled:true,nodes:['A','B'].map(tag=>({tag,type:'socks'}))}],groups:[entry],dynamic:'',picked:'Smart'}
function setup(){
 const calls=[],failures=new Set(),responses={
  status:{running:true,available:true,pid:42},
  connections:{downloadTotal:16,uploadTotal:5,connections:[{id:'one',metadata:{host:'example.invalid',destinationPort:443,network:'tcp'}}]},
  proxies:{proxies:{PROXY:{now:'Smart'}}},
  strategies:{groups:[{type:'smart',tag:'Smart',members:['A','B'].map(name=>({name,tcp:{},udp:{}}))}]},
  logs:{lines:['message']}
 }
 async function ask(key){
  calls.push(key)
  if(failures.has(key))throw Error('fixture failure')
  if(!Object.hasOwn(responses,key))throw Error('unexpected call')
  return responses[key]
 }
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,location:{search:'?console'},ask,readRuleNotices(){},notifyUI(){},i:()=>'',InfinGroups:globalThis.InfinGroups,initial:model,$:()=>null}
 const ui=runInNewContext('(()=>{\n'+source+`
  model=initial;token='fixture';api=ask;runKey='42'
  return {read(t){tab=t;return refreshRuntime()},list:connectionRows,groups:statusPanel,logs:logReport,
   test:()=>requestProbe('delay',[list()[0]]),apply:()=>apply('start'),
   get state(){return {running:stat.running,pid:stat.pid,connected,issues:{...readIssues},groupCount:strategyStats.length,connections:liveRows().length,route:liveTag()}},
   replace(){resetRuntime();stat={running:true,pid:43};runKey="43"},
   refreshChoice(){smartRevision++;strategyStats=[]}
  }
 })()`,ctx)
 return {ui,calls,failures,responses}
}
test('status stays running on optional API failures, invalid live actions disappear and controls recover',async()=>{
 const {ui,failures}=setup()
 await ui.read(3);assert.match(ui.groups(),/smart-control/)
 failures.add('strategies')
 await ui.read(3)
 assert.equal(ui.state.running,true);assert.equal(ui.state.pid,42);assert.equal(ui.state.connected,true)
 assert.match(ui.groups(),/策略实况暂时无法读取/)
 assert.doesNotMatch(ui.groups(),/未启动|smart-control:|测本组延迟|待应用/)
 assert.equal(ui.state.connections,1)
 failures.clear();await ui.read(3)
 assert.match(ui.groups(),/smart-control/)
 assert.match(ui.list(),/example\.invalid/)
 failures.add('connections')
 await ui.read(4)
 assert.match(ui.list(),/暂时无法读取/)
 assert.doesNotMatch(ui.list(),/暂无匹配|close:one|example\.invalid/)
 assert.equal(ui.state.groupCount,1);assert.equal(ui.state.route,'Smart')
 failures.clear();failures.add('proxies')
 await ui.read(0)
 assert.equal(ui.state.connections,1)
 assert.equal(ui.state.issues.proxies,true)
 assert.match(ui.list(),/example\.invalid/)
 failures.clear();await ui.read(8);assert.equal(ui.logs(),'message')
 failures.add('logs');await ui.read(8)
 assert.match(ui.logs(),/无法读取/)
 assert.equal(ui.state.running,true)
 failures.clear();await ui.read(8);assert.equal(ui.logs(),'message')
})
test('interrupted status is unknown, never interpreted as permission for an isolated measurement',async()=>{
 const {ui,failures,responses,calls}=setup()
 await ui.read(3)
 failures.add('status');await ui.read(3)
 assert.equal(ui.state.connected,false);assert.equal(ui.state.issues.status,true)
 assert.doesNotMatch(ui.groups(),/未启动|smart-control:|测本组延迟/)
 const before=calls.length
 assert.throws(()=>ui.test(),/确认运行状态/)
 await assert.rejects(ui.apply(),/确认内核状态/)
 assert.equal(calls.length,before)
 failures.clear();responses.status={running:false,available:true}
 await ui.read(3);assert.equal(ui.state.running,false);assert.match(ui.groups(),/测本组延迟/)
})
test('a stale poll cannot overwrite a new process or a newer Smart selection',async()=>{
 const {ui,responses}=setup()
 let release,old=responses.strategies
 responses.strategies=new Promise(r=>{release=r})
 const task=ui.read(3)
 await new Promise(r=>setImmediate(r));ui.refreshChoice()
 release(old);await task;assert.equal(ui.state.groupCount,0)
 responses.connections=new Promise(r=>{release=r})
 const inflight=ui.read(4)
 await new Promise(r=>setImmediate(r));ui.replace()
 release({connections:[{id:'obsolete'}]});await inflight
 assert.equal(ui.state.connections,0);assert.equal(ui.state.pid,43)
 responses.status=new Promise(r=>{release=r})
 const last=ui.read(4)
 await new Promise(r=>setImmediate(r));ui.replace()
 release({running:false});await last
 assert.equal(ui.state.running,true);assert.equal(ui.state.pid,43)
})
test('an empty successful response remains distinct from malformed data',async()=>{
 const {ui,responses}=setup()
 responses.connections={connections:null}
 await ui.read(4);assert.match(ui.list(),/暂无匹配/)
 responses.connections={connections:'unavailable'}
 await ui.read(4);assert.match(ui.list(),/暂时无法读取/)
 responses.strategies={}
 await ui.read(3);assert.match(ui.groups(),/策略实况暂时无法读取/)
})

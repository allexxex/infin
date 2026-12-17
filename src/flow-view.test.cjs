const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {runInNewContext}=require('node:vm')
const {join}=require('node:path')
const source=['policy','flow-view','route-trace'].map(n=>readFileSync(join(__dirname,n+'.js'),'utf8')).join('\n')
const {flowTimings,flowDiagnosis,traceRoute,routeCompare,meterDays,meterBuckets,verifiedExit}=runInNewContext(source+'\n;({flowTimings,flowDiagnosis,traceRoute,routeCompare,meterDays,meterBuckets,verifiedExit})',{connectionLabel:s=>s,URL})
test('compare actual chain, rule and exact winner independently, retaining unresolved states',()=>{
 const config={outbounds:[{tag:'G',type:'selector',default:'A'}],route:{final:'DIRECT',rules:[{action:'sniff'},{domain:['stable.example.org'],action:'route',outbound:'G'}]}}
 const prediction=traceRoute(config,[{tag:'G',type:'smart'}],{policy:{rules:[{}]}},{network:'tcp',host:'stable.example.org',port:443})
 const row={timeline:{ruleIndex:1},chains:['G'],decision:{group:'G',winner:'A'}}
 assert.equal(routeCompare(prediction,row).state,'match')
 assert.equal(routeCompare(prediction,row).actual,'G → A')
 row.timeline.ruleIndex=2
 assert.equal(routeCompare(prediction,row).state,'different')
 row.timeline.ruleIndex=1
 row.decision.group='X'
 assert.equal(verifiedExit(row),'')
 assert.equal(routeCompare(prediction,row).state,'partial')
 row.chains=['B','G']
 assert.equal(routeCompare(prediction,row).state,'different')
 assert.equal(routeCompare({unknown:true},row).state,'unknown')
})
test('distinguish connection setup from origin wait, decoder stalls remain undecidable',()=>{
 const fast={routeUs:1000,connectedUs:1200,sentUs:5000,receivedUs:30000}
 assert.match(flowDiagnosis(fast),/没有足够/)
 assert.match(flowDiagnosis({...fast,receivedUs:2500000}),/首次发送/)
 assert.match(flowDiagnosis({...fast,connectedUs:2100000}),/通道/)
 assert.equal(flowTimings(fast)[5][1],null)
 assert.equal(flowTimings(fast)[4][1],25000)
 assert.equal(flowTimings(fast)[0][1],undefined)
})
test('statistics export is a strict allowlist',()=>{
 const result=meterDays([{up:1,down:3,hour:490000,host:'not-exported'},{up:100,down:33,hour:490000,group:'not-exported'}])
 assert.equal(result.length,1);assert.equal(result[0].up,101);assert.equal(result[0].down,36)
 assert.doesNotMatch(JSON.stringify(result),/not-exported|group|host/)
})
test('daily and hourly meter windows distinguish empty intervals and never expose identifiers',()=>{
 const hour=495500,now=hour*3600000+15000
 const rows=[{hour,up:9,down:20,name:'secret'},{hour:hour-23,up:3,down:4},{hour:hour-24,up:11,down:6},
  {hour:hour+1,up:123,down:20},{hour,up:-1,down:96},null]
 const hourly=meterBuckets(rows,24,now)
 assert.equal(hourly.length,24)
 assert.equal(hourly.at(-1).up,9)
 assert.equal(hourly[0].up,3)
 assert.equal(hourly[1].available,false)
 assert.equal(hourly.at(-1).available,true)
 assert.doesNotMatch(JSON.stringify(hourly),/secret|name/)
 for(const n of [7,30]){
  const days=meterBuckets(rows,n,now)
  assert.equal(days.length,n)
  assert.equal(days.reduce((t,r)=>r.up+t,0),23)
 }
 assert.equal(meterBuckets(rows,0,now).length,0)
})

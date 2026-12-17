const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
require('./playback.js')
const {parse,analyze,connections}=globalThis.InfinPlayback
const started=Date.UTC(2026,0,1),scheme='infin.playback.1'
function data(parts){
 const basic={dt:1000,advance:1000,rate:1000,ahead:2500,ready:4,state:'play',segment:1,frames:30,dropped:0,presented:30}
 return {schema:scheme,started,rows:parts.map((p,i)=>({...basic,t:(i+1)*1000,...p}))}
}
const decode=obj=>parse(JSON.stringify(obj))
const result=parts=>analyze(decode(data(parts)))
test('playback separates buffering, slow playout, drops and no new presentation',()=>{
 const report=result([{},{ahead:0,advance:0},{ready:2,advance:50,waiting:2},{advance:20},
  {dropped:3},{presented:0},{presented:0},{presented:0},{ahead:20,dropped:7,stalled:1}])
 assert.deepEqual(report.events.map(x=>[x.type,x.start,x.end]),[
  ['waiting',1000,3000],['slow',3000,4000],['drop',4000,5000],['still',6000,8000]])
 assert.equal(report.elapsed,9000)
 assert.equal(report.frames,270);assert.equal(report.dropped,10)
 assert.equal(report.waiting,2);assert.equal(report.stalls,1)
 assert.equal(report.events[0].min,0)
})
test('unobserved is not zero and seeks or switches cannot create a stall',()=>{
 const hidden=['hidden','gap','change','pause','absent'].map(state=>({state,waiting:3,advance:0,dropped:10,presented:0}))
 const report=result([...hidden,{presented:0},{presented:0,segment:2},
  {frames:null,dropped:null,presented:null},{frames:null,dropped:null,presented:null}])
 assert.equal(report.events.length,0);assert.equal(report.elapsed,4000)
 assert.equal(report.measured,2);assert.equal(report.waiting,0)
 assert.equal(result([{frames:null,dropped:null}]).measured,0)
 const initial=result([{waiting:1},{waiting:1,dropped:4}])
 assert.equal(initial.waiting,2)
 assert.deepEqual(initial.events.map(r=>r.type),['drop'])
 assert.equal(result([{dt:500,advance:250,rate:500}]).events.length,0)
 assert.equal(result([{t:4200,dt:4200,advance:0,ready:1}]).elapsed,0)
})
test('report import accepts numerical schema only, with hard bounds',()=>{
 const sample=data([{url:'https://fixture.invalid/token',frames:12}])
 sample.title='<img onerror=alert(1)>'
 assert.doesNotMatch(JSON.stringify(decode(sample)),/fixture|token|img|url|title/)
 for(const bad of [{schema:'other'},{started:1},{started:null},{rows:[]},{rows:new Array(605).fill({})}]){
  assert.throws(()=>decode({...sample,...bad}))
 }
 for(const bad of [{dt:2000},{dt:0},{t:null},{advance:1.5},{ready:5},{ahead:'1'},{frames:-2},{rate:1e12},{state:'<b>'},{segment:null}])assert.throws(()=>decode(data([bad])))
 assert.throws(()=>decode(data([{}, {t:1100,dt:500}])))
 assert.throws(()=>parse(' '.repeat(524289)))
})
test('connection evidence is scoped by browser process, time, and unique ID, no identifiers exported',()=>{
 const plot=result([{waiting:1,advance:0},{},{dropped:4}])
 const time=ms=>new Date(started+ms).toISOString()
 const row={id:'private-id',metadata:{processPath:'C:\\app\\msedge.exe',host:'test.invalid'},
  start:time(-1100),closedAt:time(500),timeline:{routeUs:400000,dnsUs:350000,connectedUs:1500000}}
 const late={id:'now',start:time(2300),metadata:{process:'chrome.exe'},timeline:{failed:true}}
 const other=[{...row,id:'other',metadata:{process:'notchrome.exe'}},{...row,id:'old',start:time(-15000),closedAt:time(-10000)}]
 const comparison=connections(plot,[row,row,...other,late],started+9000)
 assert.deepEqual(comparison,{total:2,events:[{count:1,signals:['解析较慢','建连较慢']},{count:1,signals:[]}]})
 assert.doesNotMatch(JSON.stringify(comparison),/private|invalid|chrome|msedge/)
})
test('playback extension only activates on demand with no URL access at install time',()=>{
 const base=join(__dirname,'../platforms/playback')
 const manifest=JSON.parse(readFileSync(join(base,'manifest.json')))
 assert.deepEqual(manifest.permissions.sort(),['activeTab','scripting'])
 assert.ok(!manifest.content_scripts&&!manifest.background&&!manifest.host_permissions)
 for(const name of ['sample.js','popup.js']){
  const src=readFileSync(join(base,name),'utf8')
  assert.doesNotMatch(src,/\b(?:fetch|WebSocket|XMLHttpRequest|sendBeacon|srcObject|captureStream|toDataURL|innerHTML|localStorage|sessionStorage|cookie|location|currentSrc)\b/)
 }
})

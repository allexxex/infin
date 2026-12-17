const test=require('node:test'),assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const {labHAR,labExample,validateLabSpec,labArchive,labSubset,labPercentiles}=runInNewContext(['lab-archive.js','lab.js'].map(f=>readFileSync(join(__dirname,f),'utf8')).join('\n')+'\n;({labHAR,labExample,validateLabSpec,labArchive,labSubset,labPercentiles})')
test('HAR is an allowlist, excludes paths, source, key, headers, body and arbitrary hook labels',()=>{
 const row={id:1,route:'01234567890a',at:1700000000000,up:9,down:17,method:'POST',duration:12000,connect:1000,first:10000,code:202,hits:['private-script'],failed:false,token:'private-api',path:'private-path',headers:{authorization:'private-authorization'},body:'private-payload',url:'private-server'}
 const har=labHAR([row]),entry=har.log.entries[0]
 assert.equal(entry.request.url,'http://redacted.invalid/01234567890a')
 assert.equal(entry.timings.wait,9)
 assert.equal(entry.timings.receive,2)
 assert.equal(entry._infin.matchCount,1)
 assert.doesNotMatch(JSON.stringify(har),/private-|authorization/)
})
test('module restore never turns on a listener or restores a session token',()=>{
 const loaded=validateLabSpec({...labExample(),listen:true,token:'private',scripts:{'edit.js':'$done({})'}})
 assert.equal(loaded.listen,false)
 assert.equal(loaded.token,undefined)
 assert.throws(()=>validateLabSpec({...loaded,scripts:{'../unsafe.js':'$done()'}}))
 assert.throws(()=>validateLabSpec({...loaded,scripts:{'https://cloud.example.org/api.js':'$done()'}}))
 assert.equal(loaded.modules[0].enabled,true)
})

test('named capture summaries round trip only the approved fields and allow filtering and percentile comparison',()=>{
 const rows=Array.from({length:20},(_,i)=>({
  id:i+1,at:1700000000000+i,route:'abcdef012345',up:18,down:15,method:i===0?'POST':'GET',duration:1000*(i+1),connect:200,first:500,code:i===1?404:200,
  hits:i===3?['secretHook']:[],failed:i===0,local:i%2===0,session:'secretSession',body:'secretBody',path:'secretPath',headers:{Cookie:'secretCookie'}
 }))
 const output=labArchive([{name:'演示 A',at:1700000000000,token:'secretToken',rows}])
 const again=labArchive(JSON.parse(JSON.stringify(output)))
 assert.deepEqual(again,output)
 assert.equal(labSubset(again[0].rows,'local').length,10)
 assert.equal(labSubset(again[0].rows,'failed').length,2)
 assert.equal(labSubset(again[0].rows,'matched').length,1)
 assert.equal(labSubset(again[0].rows,'slow').length,0)
 assert.equal(labSubset(again[0].rows,'all','post').length,1)
 assert.equal(labSubset(again[0].rows,'all','EF012').length,20)
 const stats=labPercentiles(again[0].rows)
 assert.equal(stats.p50,10)
 assert.equal(stats.p95,19)
 assert.equal(stats.errors,2)
 const har=labHAR(again[0].rows)
 assert.equal(har.log.entries[3]._infin.matchCount,1)
 assert.doesNotMatch(JSON.stringify([har,again]),/secret|Cookie/)
 for(const bad of [{id:0},{code:700},{at:1e17},{duration:NaN},{route:'https://secret.test/key'},{method:'GET?token=secret'}]){
  assert.throws(()=>labHAR([{...rows[0],...bad}]))
 }
 assert.throws(()=>labArchive([...again,...again]))
 assert.throws(()=>labArchive([{name:'https://secret',at:1,rows}]))
 assert.throws(()=>labArchive(Array.from({length:13},(_,i)=>({name:'Test '+i,at:1,rows}))))
})

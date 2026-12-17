const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const view=runInNewContext(readFileSync(join(__dirname,'gateway.js'),'utf8')+'\n;gatewayView',{
 issue:message=>{throw new Error(message)},when:value=>'t'+value
})

test('device limits never turn malformed inputs into an unlimited grant',()=>{
 const lifetime=(choice,custom)=>view.minutes(new Map([['lifetime',choice],['minutes',custom]]))
 assert.deepEqual([...view.ports(' 8443， 443,53 ')],[53,443,8443])
 assert.deepEqual([...view.ports('')],[])
 for(const s of ['443,443','65536','0','22-23','/','443,','1e2',Array.from({length:17},(_,i)=>i+1).join(',')]){
  assert.throws(()=>view.ports(s))
 }
 assert.equal(lifetime('0'),0)
 assert.equal(lifetime('60'),60)
 assert.equal(lifetime('custom','525600'),525600)
 for(const s of ['',0,'-1','1.5','1e2','525601'])assert.throws(()=>lifetime('custom',s))
 assert.throws(()=>lifetime(''))
})

test('the dashboard distinguishes permission, tunnel state and live connections',()=>{
 const peer={mode:'service',target:'10.0.0.2:8080',transport:'tcp'}
 const live={enabled:true,active:true}
 assert.equal(view.policy(peer),'仅 10.0.0.2:8080 · TCP')
 assert.equal(view.status(peer,{}),'已授权')
 assert.equal(view.status(peer,{enabled:true}),'等待恢复')
 assert.equal(view.status(peer,live),'未取得状态')
 peer.activity={enabled:true,session:'established',established:9,active:0,upload:2048,download:1048576}
 assert.equal(view.status(peer,live),'会话已建立')
 assert.doesNotMatch(view.evidence(peer),/MiB/)
 peer.activity.active=2
 assert.equal(view.status(peer,live),'2 条连接')
 assert.match(view.evidence(peer),/t9.*2 KiB.*1 MiB/)
 peer.paused=true
 assert.equal(view.status(peer,live),'已暂停')
 assert.equal(view.evidence(peer),'')
 peer.expired=true
 assert.equal(view.status(peer,live),'已到期')
})

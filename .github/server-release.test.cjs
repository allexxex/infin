'use strict'
const {test}=require('node:test')
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {checkedVersion,publish}=require('./server-release.cjs')
const sha='a'.repeat(40),tag='server-v0.3.23'
const source='const serverVersion = "0.3.23"\n'
const artifact=Buffer.from('local fixture')
const assets=[{name:'infin-server-linux-arm64.tar.gz',file:'fixture',size:artifact.length,
  digest:'sha256:'+createHash('sha256').update(artifact).digest('hex')}]

test('server versions must match the exact server channel and tag',()=>{
  assert.equal(checkedVersion(source,'refs/tags/'+tag),'0.3.23')
  assert.equal(checkedVersion(source,'refs/heads/main'),'0.3.23')
  for(const bad of ['v0.3.23','server-v0.3.22','server-v0.3.23-beta','linux-v0.3.23']){
    assert.throws(()=>checkedVersion(source,'refs/tags/'+bad))
  }
  assert.throws(()=>checkedVersion(source.replace('0.3.23','0.3.023')))
})

function fixture({manual=false,existing=false,badHash=false,moved=false}={}){
  const env={GITHUB_REF:manual?'refs/heads/main':'refs/tags/'+tag,GITHUB_SHA:sha,
    GITHUB_REPOSITORY:'allexxex/infin',GITHUB_RUN_ID:'42',GITHUB_EVENT_NAME:manual?'workflow_dispatch':'push'}
  const events=[]
  const draft={id:7,draft:true,tag_name:tag,prerelease:false,assets:[]}
  async function request(endpoint,method='GET',body){
    if(endpoint==='/git/ref/heads/main')return {object:{sha}}
    if(endpoint==='/git/ref/tags/'+tag)return manual?null:{object:{type:'commit',sha:moved?'b'.repeat(40):sha}}
    if(endpoint==='/releases?per_page=100&page=1')return existing?[draft]:[]
    if(endpoint==='/releases'&&method==='POST'){
      events.push('draft')
      assert.equal(body.make_latest,'false')
      assert.equal(body.draft,true)
      assert.equal(body.target_commitish,sha)
      return draft
    }
    if(endpoint==='/releases/7/assets?name='+assets[0].name&&method==='POST'){
      events.push('upload')
      assert.deepEqual(body,artifact)
      draft.assets.push({...assets[0],state:'uploaded',digest:badHash?'sha256:invalid':assets[0].digest})
      return draft.assets[0]
    }
    if(endpoint==='/releases/7'&&method==='GET'){events.push('verify');return draft}
    if(endpoint==='/releases/7'&&method==='PATCH'){
      events.push('publish')
      assert.deepEqual(body,{draft:false,prerelease:false,make_latest:'false'})
      return {...draft,draft:false}
    }
    throw Error('Unexpected endpoint '+endpoint)
  }
  return {events,run:()=>publish('0.3.23',assets,env,request,()=>artifact)}
}

test('tag and manual releases verify uploads before publishing without taking Latest',async()=>{
  for(const manual of [true,false]){
    const f=fixture({manual})
    await f.run()
    assert.deepEqual(f.events,['draft','upload','verify','publish'])
  }
})

test('existing drafts, tag changes and digest errors never publish',async()=>{
  for(const opts of [{existing:true},{moved:true},{badHash:true}]){
    const f=fixture(opts)
    await assert.rejects(f.run())
    assert.deepEqual(f.events,opts.badHash?['draft','upload','verify']:[])
  }
})

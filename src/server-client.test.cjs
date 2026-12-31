'use strict'
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const source=readFileSync(join(__dirname,'server-client.js'),'utf8')

async function login(record,{running=true,conflict=false}={}){
 const events=[],writes=[]
 let submission
 const ctx={
  location:{pathname:'/'},history:{replaceState(){}},$ :()=>null,rev:0,
  serverLogin:submit=>{submission=submit('test')},
  api:async()=>({model:record,coreArch:'arm64',running,pid:42,revision:7,serverPending:false}),
  InfinCodec:{setCoreArch:arch=>events.push(arch)},
  blank:()=>({profiles:[]}),
  validateProfile(model,changes){
   events.push('validate')
   if(model.legacy){changes.clashVMess=true;return {upgraded:true}}
   return model
  },
  problem:e=>e.message,
  requestAPI:async(endpoint,data,method)=>{
   writes.push(JSON.parse(JSON.stringify({endpoint,data,method})))
   if(conflict)throw Object.assign(new Error('conflict'),{code:'server_conflict'})
   return {revision:data.revision+1}
  }
 }
 const client=runInNewContext(source+'\n;({login:serverAuthenticate,save:serverSave,blocked:serverBlocked})',ctx)
 const ready=client.login()
 await submission
 await ready
 return {events,writes,ctx,client}
}

test('Server sets the remote core architecture before validation and leaves unchanged workspaces alone',async()=>{
 for(const record of [null,{native:true}]){
  const {events,writes,ctx}=await login(record)
  assert.deepEqual(events,record?['arm64','validate']:['arm64'])
  assert.equal(ctx.dirty,false)
  assert.equal(writes.length,0)
 }
})

test('Server saves a migrated draft once with revision protection and leaves the live proxy running',async()=>{
 for(const running of [true,false]){
  const {client,ctx,writes}=await login({legacy:true},{running})
  assert.equal(ctx.dirty,running)
  await client.save()
  assert.deepEqual(writes,[{endpoint:'server/state',method:'POST',data:{revision:7,model:{upgraded:true}}}])
 }
})

test('Server preserves the conflict warning when another tab wins the migration race',async()=>{
 const {client,writes}=await login({legacy:true},{conflict:true})
 assert.equal(client.blocked(),true)
 assert.equal(writes.length,1)
})

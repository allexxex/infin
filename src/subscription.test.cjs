// Offline coverage for per-subscription DNS consent. Nothing leaves this VM.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const source=['policy','groups','profile-import','resource-sync','strategy-config','workspace'].map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n')
const url='https://feed.example.org/a?key=private',origin='https://feed.example.org'
const other='https://other.example.org/b'
const profile=()=>({url,enabled:true,period:1,at:0,nodes:[]})
const fake={ok:false,code:'fake_dns',error:'模拟地址'}
const success={ok:true,text:'synthetic'}

function workspace(profiles=[]){
 const requests=[],messages=[]
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,AbortController,setTimeout,clearTimeout,
  location:{search:'?console'},profiles,notifyUI:m=>messages.push(m),
  document:{createElement:()=>({remove(){}}),querySelector:()=>null},
  ResizeObserver:class {observe(){} disconnect(){}},
  InfinCodec:{parse:()=>({outbounds:[{tag:'test'}],warnings:[],skipped:0})},
  deskScheduled:p=>p.enabled&&p.url&&p.period>=1,
  async fetch(path,options){
   requests.push({path,body:JSON.parse(options.body)})
   const result=await ctx.reply()
   return {ok:result.ok,json:async()=>result}
  },
  reply:()=>success
 }
 const api=runInNewContext('(()=>{\n'+source.replace('return {active,init}','')+
  '\ntoken="test";model={...blank(),profiles};markChanged=()=>{};save=()=>{};render=()=>{};'+
  'return {setDoh,dohAllowed,dohDialog,getRemote,refresh,schedule}})()',ctx)
 return {api,ctx,requests,messages}
}

function formFixture(){
 const label={},domain={},panel={querySelector:s=>s==='b'?label:domain}
 const check={checked:false},dialog={addEventListener(){},scrollHeight:500}
 const submit={textContent:'解析并预览',classList:{add(){},remove(){}},after(b){this.retry=b}}
 const form={closest:()=>dialog,elements:{subscriptionDoh:check},querySelector:s=>({
  '.w-sub-dns':panel,'.w-error':{},'[type=submit]':submit
 })[s]}
 return {form,submit,check,domain,dialog}
}

test('fetch preserves the typed error and requires an explicit retry on the shown origin',async()=>{
 const {api,requests,ctx}=workspace()
 ctx.reply=()=>fake
 await assert.rejects(api.getRemote(url),e=>e.code==='fake_dns'&&e.safe)
 assert.deepEqual(requests.pop(),{path:'/api/fetch',body:{url}})
 const {form,submit,domain,check,dialog}=formFixture()
 const dns=api.dohDialog(form)
 assert.equal(await dns.read(url,submit),null)
 assert.equal(domain.textContent,'feed.example.org')
 assert.equal(dialog.scrollTop,dialog.scrollHeight)
 assert.equal(submit.retry.textContent,'用加密 DNS 重试')
 check.checked=true
 assert.equal(await dns.read(url,submit),null)
 assert.deepEqual(requests.at(-1).body,{url})
 ctx.reply=()=>({ok:false,error:'请重试'})
 await assert.rejects(dns.read(url,submit.retry),/请重试/)
 assert.deepEqual(requests.at(-1).body,{url,subscriptionDoh:true})
 ctx.reply=()=>success
 assert.equal((await dns.read(url,submit.retry)).subscriptionDoh,true)
 check.checked=false
 assert.equal((await dns.read(url,submit.retry)).subscriptionDoh,false)
 assert.deepEqual(requests.at(-1).body,{url,subscriptionDoh:true})
 check.checked=true
 await dns.read(other,submit.retry)
 assert.deepEqual(requests.at(-1).body,{url:other})
 dns.reset(other)
 assert.equal(check.checked,false)
})

test('consent survives path changes but never moves between profiles or origins',()=>{
 const {api}=workspace()
 const p=profile()
 api.setDoh(p,true)
 assert.equal(p.subscriptionDohOrigin,origin)
 assert(api.dohAllowed(p))
 assert(!api.dohAllowed(profile()))
 for(const change of [{url:other},{url:origin+':8443/a'},{url:'http://feed.example.org/'},
  {url:''},{subscriptionDoh:'true'},{subscriptionDohOrigin:undefined},{subscriptionDohOrigin:other}]){
  assert.equal(api.dohAllowed({...p,...change}),false)
 }
 const {form,check}=formFixture()
 check.checked=true
 const dns=api.dohDialog(form,p)
 dns.reset(origin+'/new')
 assert(dns.remember(origin+'/new'))
 dns.reset(other)
 assert(!check.checked)
 assert(!dns.remember(other))
 api.setDoh(p,false)
 assert(!Object.hasOwn(p,'subscriptionDoh'))
 assert(!Object.hasOwn(p,'subscriptionDohOrigin'))
})
test('request mode follows explicit DNS retry and refresh, without custom headers or implicit retries',async()=>{
 const p={...profile(),subscriptionClient:'clash'}
 const {api,requests,ctx}=workspace([p])
 await api.refresh(p)
 assert.deepEqual(requests.at(-1).body,{url,subscriptionClient:'clash'})
 const {form,submit}=formFixture(),dns=api.dohDialog(form)
 ctx.reply=()=>fake
 assert.equal(await dns.read(url,submit,'shadowrocket'),null)
 assert.deepEqual(requests.at(-1).body,{url,subscriptionClient:'shadowrocket'})
 ctx.reply=()=>success
 await dns.read(url,submit.retry,'shadowrocket')
 assert.deepEqual(requests.at(-1).body,{url,subscriptionDoh:true,subscriptionClient:'shadowrocket'})
 await assert.rejects(api.getRemote(url,false,'arbitrary'))
 assert.equal(requests.length,3)
})

test('manual and scheduled refresh honor the same consent without silently opting in',async()=>{
 const a=profile(),b=profile(),c={...profile(),url:other,subscriptionDoh:true,subscriptionDohOrigin:origin}
 const {api,requests,ctx,messages}=workspace([a,b,c])
 api.setDoh(a,true)
 await api.schedule()
 assert.deepEqual(requests.map(r=>r.body),[{url,subscriptionDoh:true},{url},{url:other}].map(r=>({...r,subscriptionClient:'infin'})))
 await api.refresh(a)
 assert.deepEqual(requests.at(-1).body,{url,subscriptionDoh:true,subscriptionClient:'infin'})
 ctx.reply=()=>fake
 await api.refresh(b)
 assert.equal(b.error,'fake_dns')
 assert(!JSON.stringify(messages).includes('private'))
 const attempts=requests.length
 await api.refresh(b,true,{origin,remember:true})
 await api.refresh(c,false,{origin,remember:true})
 assert.equal(requests.length,attempts)
 ctx.reply=()=>success
 await api.refresh(b,false,{origin,remember:false})
 assert.deepEqual(requests.at(-1).body,{url,subscriptionDoh:true,subscriptionClient:'infin'})
 assert(!api.dohAllowed(b))
 await api.refresh(b,false,{origin,remember:true})
 assert(api.dohAllowed(b))
})

test('a delayed reply cannot attach a grant or new nodes to an edited subscription',async()=>{
 const p=profile()
 const {api,ctx}=workspace([p])
 let finish
 ctx.reply=()=>new Promise(done=>{finish=done})
 const task=api.refresh(p,false,{origin,remember:true})
 p.url=other
 finish(success)
 await task
 assert(!api.dohAllowed(p))
 assert.deepEqual(p.nodes,[])
})

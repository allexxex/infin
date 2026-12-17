// Offline import, persistence and live selector regression tests.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const source=['groups','policy','surge-rules','codec','strategy-config','workspace'].map(f=>
 readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n').replace('return {active,init}','')
const plain=x=>JSON.parse(JSON.stringify(x))
const node=tag=>({type:'socks',tag,server:'127.0.0.1',server_port:18000,version:'5'})
function setup(){
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,location:{search:'?console'},node}
 return runInNewContext('(()=>{\n'+source+`
 model=blank()
 model.profiles=[{enabled:true,name:'Demo',period:0,url:'',format:'JSON',nodes:[node('A'),node('B')]}]
 model.picked='B'
 let saved=''
 save=()=>{saved=JSON.stringify(model)}
 say=render=()=>{}
 return {
   get state(){return model}, get dirty(){return dirty},
   live:fn=>{api=fn;stat={pid:4242,running:true}},
   apply:()=>{dirty=false},reload:()=>{model=validateProfile(JSON.parse(saved))},
   rows:overviewPolicies,runtime:(data,err=false)=>{runtime=data;readIssues.proxies=err;readIssues.status=false},
   path:()=>selectedPath(model,list().map(x=>x.tag)),selected:()=>selectedSmart(model),
   plan:selectionPlan,config:currentModel,change:markChanged,edit:saveEditedGroups,
   sections:profileSections,parse:groupBatch,import:async(text,data=new Map(),pid=0)=>applyProfile(groupBatch(text),data,pid),
   add:(text,choice)=>addGroupBatch(groupBatch(text),choice),use:useStrategyChoice,quickSmart
 }
 })()`,ctx)
}
const text='[Proxy Group]\n线路 = select, 智能, A\n智能 = smart, include-all-proxies=true'
test('a named Smart group survives saves, refreshes and relaunch without taking over PROXY',async()=>{
 const app=setup()
 app.add(text,'')
 assert.equal(app.state.picked,'B')
 assert.equal(app.selected(),'')
 await app.use(-1,'线路')
 app.reload()
 assert.deepEqual(plain(app.path()),['PROXY','线路','智能'])
 assert.equal(app.selected(),'智能')
 app.state.profiles[0].nodes=[node('A'),node('C')]
 app.change()
 app.reload()
 assert.equal(app.config().outbounds[0].default,'线路')
 assert.deepEqual(plain(app.plan()[0].outbounds),['A','C'])
 assert.equal(app.selected(),'智能')
})
test('one click creates a dynamic group and renaming preserves rule and default references',()=>{
 const app=setup()
 app.quickSmart()
 assert.equal(app.selected(),'Smart')
 app.state.policy.final='Smart'
 app.state.policy.rules[0].target='Smart'
 app.edit([{...app.state.groups[0],tag:'改名'}])
 app.reload()
 assert.equal(app.selected(),'改名')
 assert.equal(app.state.policy.final,'改名')
 assert.equal(app.state.policy.rules[0].target,'改名')
 assert.equal(app.config().outbounds[0].default,'改名')
})
test('filtered manual group uses its first matching node in both summary and runtime',()=>{
 const app=setup()
 app.add('地区 = select, include-all-proxies=true, policy-regex-filter=^B','地区')
 assert.equal(app.path().at(-1),'B')
 assert.equal(app.config().outbounds.find(g=>g.tag==='地区').default,'B')
})
test('invalid groups and failed live switches leave the saved choice untouched',async()=>{
 const app=setup()
 assert.throws(()=>app.add('X = smart, Missing','X'))
 assert.equal(app.state.groups.length,0)
 app.add(text,'线路')
 app.live(async()=>{throw Error('refused')})
 await assert.rejects(app.use(0,'A'),/refused/)
 await assert.rejects(app.use(0,'B'))
 app.reload()
 assert.equal(app.selected(),'智能')
 const calls=[]
 app.live(async(...args)=>calls.push(args))
 await app.use(0,'A')
 app.reload()
 assert.deepEqual(plain(calls),[['select',{group:'线路',name:'A'},'PUT']])
 assert.equal(app.selected(),'')
 app.change()
 await app.use(-1,'智能')
 assert.equal(calls.length,1)
 assert.equal(app.dirty,true)
 assert.equal(app.selected(),'智能')
})

const profile=text+'\n[Rule]\nDOMAIN,example.org,线路\nDOMAIN-SUFFIX,example.com,智能\nFINAL,DIRECT'
test('group and rule imports use one model, switch to rule mode, and persist in file order',async()=>{
 const app=setup()
 app.state.mode=2
 await app.import(profile)
 app.reload()
 const config=app.config()
 assert.equal(app.state.mode,0)
 assert.equal(config.route.final,'DIRECT')
 assert.deepEqual(plain(config.route.rules),[
  {action:'route',domain:['example.org'],outbound:'线路'},
  {action:'route',domain_suffix:['example.com'],outbound:'智能'}
 ])
 assert.equal(app.state.picked,'B')
 assert.equal(app.plan().length,1)
 await app.import(profile.replace('include-all-proxies=true','B').replace('FINAL,DIRECT','FINAL,智能'))
 app.reload()
 assert.equal(app.state.groups.length,2)
 assert.equal(app.config().route.rules.length,2)
 assert.equal(app.config().route.final,'智能')
 assert.deepEqual(plain(app.plan()[0].outbounds),['B'])
})
test('local rules may follow file rules, repeated import does not duplicate them',async()=>{
 const app=setup(),keep=new Map([['keep','on']])
 await app.import(profile,keep)
 await app.import(profile,keep)
 app.reload()
 assert.equal(app.state.policy.rules.length,3)
 assert.equal(app.config().route.rules.at(-1).ip_is_private,true)
 await app.import('[Rule]\nDOMAIN,example.net,智能',keep)
 assert.equal(app.state.policy.rules.length,2)
 assert.equal(app.config().route.final,'DIRECT')
 assert.equal(app.state.groups.length,2)
 await app.import('[Proxy Group]\n智能 = smart, A')
 assert.equal(app.config().route.rules[0].outbound,'智能')
 assert.deepEqual(plain(app.plan()[0].outbounds),['A'])
})
test('strips non-routing sections while preserving line numbers and protecting the whole prior model',async()=>{
 const app=setup()
 await app.import(profile)
 const before=JSON.stringify(app.state)
 const src='\ufeff[Proxy]\nignore = secret\n[Proxy Group]\n智能 = smart, A\n[Rule]\nDOMAIN,example.org,Missing\n[Script]\nignored = script'
 assert.doesNotMatch(app.sections(src),/secret|script/i)
 await assert.rejects(app.import(src),/第 6 行/)
 for(const bad of [text+'\n[Rules]\nFINAL,DIRECT',text+'\n[Rule\nFINAL,DIRECT',text+'\n[Rule]\nRULE-SET,https://example.invalid,A','智能 = smart, A\n[Rule]\nFINAL,DIRECT','[Rule]\nFINAL,Missing']){
  await assert.rejects(app.import(bad))
  assert.equal(JSON.stringify(app.state),before)
 }
})
test('live import verifies process identity, consent and success before committing changes',async()=>{
 const app=setup()
 app.live(async kind=>{assert.equal(kind,'start');throw Error('config failed')})
 const old=JSON.stringify(app.state)
 await assert.rejects(app.import(profile,new Map(),4242),/config failed/)
 await assert.rejects(app.import(profile,new Map(),999),/状态/)
 assert.equal(JSON.stringify(app.state),old)
 app.state.system=true
 await assert.rejects(app.import(profile,new Map(),4242),/确认/)
 assert.equal(app.state.groups.length,0)
 let count=0
 app.live(async(kind,body)=>{
  count++
  assert.equal(body.expectedPID,4242)
  assert.equal(body.allowSystemProxy,true)
  assert.equal(body.config.route.rules[0].outbound,'线路')
  assert.equal(body.plans[0].tag,'智能')
  return {running:true,pid:4321}
 })
 await app.import(profile,new Map([['sys','on']]),4242)
 assert.equal(count,1)
 app.reload()
 assert.equal(app.state.groups.length,2)
 assert.equal(app.dirty,false)
})

test('overview distinguishes the explicit rule fallback from PROXY in all three modes',()=>{
 const app=setup()
 app.add('[Proxy Group]\nRoute = smart, A, B\nHome = subnet, default=A, TYPE:WIRED=Route','')
 app.state.mode=0
 app.state.policy.final='Home'
 const rows=()=>plain(app.rows()).map(({caption,value})=>[caption,value])
 assert.deepEqual(rows(),[['未命中规则','Home · 按网络选择'],['PROXY 选择','B']])
 app.live(()=>{})
 app.apply()
 app.runtime({Home:{infin_subnet:{rule:1,name:'Route'}}})
 assert.equal(rows()[0][1],'Home → Route')
 app.runtime({Home:{infin_subnet:{rule:1,name:'A'}}})
 assert.doesNotMatch(rows()[0][1],/→/)
 app.runtime({Home:{infin_subnet:{rule:0,name:'A'}}},true)
 assert.doesNotMatch(rows()[0][1],/→/)
 app.state.policy.final='Route'
 assert.equal(rows()[0][1],'Route · Smart')
 app.state.policy.final='REJECT'
 assert.equal(rows()[0][1],'拒绝连接')
 app.state.mode=1
 assert.equal(rows()[1][1],'B')
 assert.ok(!rows().flat().includes('拒绝连接'))
 app.state.mode=2
 assert.deepEqual(rows().map(v=>v[1]),['直连','本地直连'])
})

test('overview links use independent group tags without exposing the tag in a command',()=>{
 const app=setup()
 app.add(`[Proxy Group]
Manual = select, A, B
Route = smart, A, B
Other = smart, B, A`,'')
 app.state.mode=0
 app.state.policy.final='Route'
 app.state.picked='Other'
 const paths=()=>plain(app.rows()).map(({action,tag})=>[action,tag])
 assert.deepEqual(paths(),[['path-group:0','Route'],['path-group:1','Other']])
 app.state.picked='Manual'
 assert.deepEqual(paths(),[['path-group:0','Route'],['path-group:1','Manual']])
 app.state.policy.final='DIRECT'
 assert.deepEqual(paths(),[['goto:5',''],['path-group:1','Manual']])
 app.state.mode=2
 assert.deepEqual(paths().map(x=>x[1]),['',''])
})

'use strict'
// Real compiler + UI state, synthetic loopback nodes, no host or sockets.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const files=['policy','codec','proxy-profile','groups','surge-rules','strategy-config','studio-groups','workspace']
const source=files.map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n;\n').replace('return {active,init}','')
const smart={tag:'Smart',type:'smart',outbounds:['A','B'],interval:120,tolerance:20}
const sample={...smart,members:[{name:'A',recentCount:1},{name:'B',recentCount:8}],last:'A',recent:'B',
 recentSeconds:300,decisions:[{site:'<test.invalid>',network:'tcp',reason:'ok',at:1,to:'A'}]}
function fixture(){
 const calls=[],dialogs=[]
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa,i:()=>'',location:{search:'?console'},
  document:{querySelector:()=>null},calls,dialogs,$:()=>null}
 return runInNewContext('(()=>{\n'+source+'\n'+[
  'function studioModes(){return ""}',
  'model=blank();token="local";render=save=say=()=>{};',
  'model.picked="A";model.profiles=[{name:"Sub",enabled:true,format:"manual",url:"",period:0,nodes:["A","B","C"].map((tag,k)=>({tag,type:"socks",server:"127.0.0.1",server_port:10000+k}))}];',
  'api=async (name,data)=>{calls.push({name,data});return name==="probe"?{results:data.names.map((name,j)=>({name,delay:j*40+20}))}:{ok:true}};',
  'openDialog=(title,body,submit)=>{dialogs.push({title,body,submit});return {querySelectorAll:()=>[]}};',
  'return {model,calls,dialogs,header:studioGroupHeader,home:studioMainRoute,page:studioGroupPage,act:studioGroupAction,dispatch,mode:studioSwitchMode,config:currentModel,plan:selectionPlan,',
  'state:sgState,change:(t,p)=>sgType(sgGroup(sgGraph()),t,p),graph:sgGraph,chain:sgChainCandidate,',
  'live:(rt,s=[],d=false,issues={})=>{stat={running:true,pid:50};runtime=rt;strategyStats=s;dirty=d;readIssues=issues},',
  'clear:clearMeasurements,defaultType:sgDefault,checks:validateProfile}',
  '})()'
 ].join('\n'),ctx)
}
test('ordered chain routes through every selected node and probes the exit, never its individual hops',async()=>{
 const p=fixture()
 const {next,tag}=p.chain(-1,'Relay',['C','A','B'],'final')
 assert.equal(p.model.groups.length,0)
 Object.assign(p.model,next)
 const spec=p.config(),hop=n=>spec.outbounds.find(o=>o.tag===n)
 assert.equal(spec.route.final,tag)
 assert.deepEqual([hop(tag).server_port,hop(hop(tag).detour).server_port,hop(hop(hop(tag).detour).detour).server_port],[10001,10000,10002])
 assert.match(p.page(),/入口[\s\S]*?>C<[\s\S]*?中转[\s\S]*?>A<[\s\S]*?出口[\s\S]*?>B</)
 assert.doesNotMatch(p.page(),/data-act="sg-sort"/)
 await assert.rejects(p.act('sg-chain-test'),/启动并应用/)
 p.live({})
 await p.act('sg-chain-test')
 assert.equal(p.calls.at(-1).data.name,'Relay')
 const edited=p.chain(0,'Relay',['B','A'],'keep').next
 assert.deepEqual([...edited.groups[0].outbounds],['B','A'])
 assert.throws(()=>p.chain(-1,'Bad',['A','A'],'keep'),/不同/)
 assert.throws(()=>p.chain(-1,'Bad',['A','Gone'],'keep'),/Gone/)
 assert.throws(()=>p.chain(-1,'Bad',['A'],'keep'),/入口/)
})
test('global chain keeps the previous Smart policy selectable and leaves rule routing intact',()=>{
 const p=fixture()
 p.model.groups=[{...smart,tag:'Global'}]
 p.model.policy.final='DIRECT'
 p.mode(1)
 const {next}=p.chain(-1,'Relay',['B','C'],'global')
 Object.assign(p.model,next)
 assert.equal(p.config().route.final,'PROXY')
 assert.equal(p.config().outbounds.find(o=>o.tag==='PROXY').default,'Global')
 assert.equal(p.model.groups[0].default,'Relay')
 assert.equal(p.model.groups[2].type,'smart')
 assert.equal(p.model.groups[0].outbounds[1],p.model.groups[2].tag)
 p.mode(0)
 assert.equal(p.config().route.final,'DIRECT')
})
test('rule, global, and direct have distinct effective exits, without changing rules',async()=>{
 const p=fixture()
 p.model.dynamic='smart'
 p.model.groups=[{tag:'全局',type:'selector',outbounds:['B','A'],default:'B'},smart]
 p.model.policy.final='Smart'
 const rules=JSON.stringify(p.model.policy)
 assert.equal(p.config().route.final,'Smart')
 p.mode(1)
 assert.equal(p.config().route.final,'PROXY')
 assert.equal(p.config().outbounds[0].default,'全局')
 assert.equal(p.header().title,'B')
 assert.doesNotMatch(p.page(),/sg-tab:|组内线路.*Smart/)
 await p.act('sg-member:1')
 assert.equal(p.model.groups[0].default,'A')
 p.mode(2);assert.equal(p.config().route.final,'DIRECT')
 p.mode(0);assert.equal(p.model.dynamic,'smart')
 assert.equal(JSON.stringify(p.model.policy),rules)
 p.mode(1);assert.equal(p.header().title,'A')
})
test('the English Global role takes precedence and Smart remains automatic when switching modes',()=>{
 const p=fixture()
 p.model.groups=[smart,{...smart,tag:'全局'},{...smart,tag:'Global'}]
 p.model.policy.final='Smart'
 const visible=()=>Array.from(p.graph().visible,g=>g.tag)
 assert.deepEqual(visible(),['Smart','全局'])
 p.mode(1)
 assert.deepEqual(visible(),['Global'])
 assert.equal(p.config().outbounds[0].default,'Global')
 assert.equal(p.graph().visible[0].type,'smart')
 p.mode(0)
 assert.equal(p.config().route.final,'Smart')
 p.model.policy.final='Global'
 assert.ok(visible().includes('Global'))
})
test('virtual global output is remembered independently, including URLTest',async()=>{
 const p=fixture()
 p.model.groups=[smart]
 p.mode(1)
 await p.act('sg-member:1')
 assert.equal(p.config().outbounds[0].default,'B')
 p.mode(0);assert.equal(p.config().outbounds[0].default,'A')
 p.mode(1);assert.equal(p.model.picked,'B')
 p.change('urltest')
 assert.equal(p.config().outbounds[0].default,'AUTO')
 p.live({AUTO:{now:'C'}})
 assert.equal(p.header().title,'C')
 assert.match(p.page(),/当前优选/)
 await p.act('sg-member:1')
 assert.equal(p.model.auto,true);assert.equal(p.calls.length,0)
 p.change('selector','B')
 assert.equal(p.model.auto,false);assert.equal(p.config().outbounds[0].default,'B')
})
test('Smart reports last successful member, frequent member and decisions without claiming a fixed route',async()=>{
 const p=fixture()
 p.model.groups=[smart];p.model.policy.final='Smart'
 p.live({},[sample])
 assert.equal(p.header().title,'A')
 assert.equal(p.home().title,'A')
 assert.match(p.header().detail,/最近成功/)
 assert.match(p.page(),/近 5 分钟最常用/)
 assert.match(p.page(),/&lt;test.invalid&gt;/)
 await p.act('sg-members')
 assert.match(p.page(),/最近成功/)
 p.live({},[sample],true)
 assert.equal(p.header().title,'Smart 选路')
 assert.doesNotMatch(p.page(),/最近成功/)
 p.live({},[sample],false,{strategies:true})
 assert.match(p.header().detail,/实况暂不可用/)
 p.change('selector','B')
 assert.equal(p.model.groups[0].type,'selector')
 assert.equal(p.config().outbounds.find(g=>g.tag==='Smart').default,'B')
 assert.equal(p.plan().length,0)
})
test('live manual choices go through the existing selector API',async()=>{
 const p=fixture()
 p.live({PROXY:{now:'A'}})
 await p.act('sg-member:1')
 assert.deepEqual(JSON.parse(JSON.stringify(p.calls)),[{name:'select',data:{group:'PROXY',name:'B'}}])
 assert.equal(p.header().title,'B')
})
test('real delay samples populate stable wave slots, filter applies before batch, network changes clear history',async()=>{
 const p=fixture()
 assert.doesNotMatch(p.page(),/height:\d+px/)
 await p.act('sg-ping:1')
 assert.equal(p.calls[0].name,'probe')
 assert.equal(p.calls[0].data.names.join(),'B')
 assert.match(p.page(),/20 ms/)
 assert.match(p.page(),/height:\d+px/)
 await p.act('sg-star:2');await p.act('sg-fav')
 await p.act('sg-batch')
 assert.equal(p.calls[1].data.names.join(),'C')
 p.clear()
 assert.doesNotMatch(p.page(),/height:\d+px/)
 await p.act('sg-menu:2')
 assert.match(p.dialogs[0].body,/UDP 检测/)
 assert.match(p.dialogs[0].body,/直连对照/)
})
test('default probe persists, transfers stay gated and individual delay does not use the transfer default',async()=>{
 const p=fixture()
 await p.act('sg-default')
 p.dialogs[0].submit(new Map([['method','upload']]))
 assert.equal(p.defaultType(),'upload')
 const saved=p.checks(JSON.parse(JSON.stringify(p.model)))
 assert.equal(saved.probeDefault,'upload')
 await p.act('sg-batch')
 assert.match(p.dialogs[1].title,/上传/)
 assert.equal(p.calls.length,0)
 await p.act('sg-ping:0')
 assert.equal(p.calls[0].data.kind,'delay')
})
test('invalid nested Smart conversion is rejected without mutating the group',()=>{
 const p=fixture()
 p.model.groups=[smart,{tag:'Mixed',type:'selector',outbounds:['Smart','A'],default:'Smart'}]
 p.model.policy.final='Mixed'
 assert.throws(()=>p.change('smart'),/Smart/)
 assert.equal(p.model.groups[1].type,'selector')
 assert.equal(p.config().route.final,'Mixed')
})

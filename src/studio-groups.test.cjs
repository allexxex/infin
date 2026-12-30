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
  'openDialog=(title,body,submit)=>{const dialog={title,body,submit,querySelectorAll:()=>[],querySelector:()=>({})};dialogs.push(dialog);return dialog};',
  'return {model,calls,dialogs,header:studioGroupHeader,home:studioMainRoute,page:studioGroupPage,act:studioGroupAction,dispatch,mode:studioSwitchMode,config:currentModel,plan:selectionPlan,',
  'state:sgState,change:(t,p)=>sgType(sgGroup(sgGraph()),t,p),graph:sgGraph,chain:sgChainCandidate,',
  'summary:(samples,filters)=>sgHistorySummary(samples,filters),',
  'manual:(tag,row,ping,warm,pending)=>{measured.set(tag,{delay:row});delays.set(tag,ping);if(warm==null)warmDelays.delete(tag);else warmDelays.set(tag,warm);if(pending)pendingReuse.add(tag);else pendingReuse.delete(tag)},',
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
test('a Smart entry has its own plan, excludes every fixed hop and follows new subscriptions',()=>{
 const p=fixture()
 Object.assign(p.model,p.chain(-1,'Path',['Smart','B','C'],'final','Smart').next)
 const route=p.config().outbounds,exit=route.find(x=>x.tag==='Path')
 const middle=route.find(x=>x.tag===exit.detour),entry=route.find(x=>x.tag===middle.detour)
 assert.equal(exit.server_port,10002)
 assert.equal(middle.server_port,10001)
 assert.deepEqual([...entry.outbounds],['A'])
 assert.deepEqual([...p.plan().find(x=>x.tag===entry.tag).outbounds],['A'])
 assert.deepEqual([...p.plan().find(x=>x.tag==='Smart').outbounds],['A','B','C'])
 p.live({},[{type:'smart',tag:entry.tag,members:[{name:'A'}],last:'A'}])
 assert.match(p.page(),/入口[\s\S]*?Smart · 自动选择[\s\S]*?最近成功 · A/)
 p.model.profiles[0].nodes[0].tag='New'
 assert.deepEqual([...p.plan().find(x=>x.tag===entry.tag).outbounds],['New'])
})
test('a Smart exit routes every candidate through the fixed prefix and probes the live chain',async()=>{
 const p=fixture()
 p.model.groups=[{...smart,outbounds:['A','B','C']}]
 Object.assign(p.model,p.chain(-1,'Path',['A','Smart'],'final').next)
 const cfg=p.config(),row=n=>cfg.outbounds.find(x=>x.tag===n),plan=p.plan().find(x=>x.tag==='Path')
 assert.equal(plan.type,'smart')
 assert.deepEqual([...row('Path').outbounds],[...plan.outbounds])
 assert.deepEqual(Array.from(plan.outbounds,n=>row(n).server_port),[10001,10002])
 for(const name of plan.outbounds)assert.equal(row(row(name).detour).server_port,10000)
 assert.equal(row('B').detour,undefined)
 assert.deepEqual([...p.graph().byTag.get('Path').members],['A','Smart'])
 await assert.rejects(p.act('sg-chain-test'),/启动并应用/)
 p.live({},[{type:'smart',tag:'Path',members:plan.outbounds.map(name=>({name})),last:plan.outbounds[1]}])
 assert.match(p.page(),/出口[\s\S]*?Smart · 自动选择[\s\S]*?最近成功 · C/)
 await p.act('sg-chain-test')
 assert.equal(p.calls.at(-1).data.name,'Path')
 const rerouted=p.chain(1,'Path',['B','Smart'],'keep').next
 assert.deepEqual([...rerouted.groups[1].outbounds],['B','Smart'])
})
test('Smart hop rejects an empty pool, ambiguous positions, nested dial paths and bad transports',()=>{
 const p=fixture()
 p.model.groups=[smart,{...smart,tag:'Other'}]
 const chain=hops=>p.chain(-1,'Path',hops,'final')
 assert.throws(()=>chain(['Smart','A','B']),/没有可用候选/)
 assert.throws(()=>chain(['Smart','Other']),/一端/)
 assert.throws(()=>chain(['A','Smart','B']),/入口或出口/)
 p.model.groups[1]={...smart,tag:'Other',type:'selector',default:'A'}
 assert.throws(()=>chain(['A','Other']),/只能引用节点或 Smart/)
 p.model.profiles[0].nodes[0].detour='B'
 assert.throws(()=>chain(['Smart','C']),/其他拨号路径/)
 delete p.model.profiles[0].nodes[0].detour
 p.model.profiles[0].nodes[0].type='http'
 p.model.profiles[0].nodes[2].type='hysteria2'
 assert.throws(()=>chain(['Smart','C']),/UDP/)
})
test('global Smart may supply one endpoint when the chain takes over Global',()=>{
 const p=fixture()
 p.model.groups=[{...smart,tag:'Global'}]
 Object.assign(p.model,p.chain(-1,'Relay',['Global','A'],'global').next)
 p.mode(1)
 assert.equal(p.model.groups[0].default,'Relay')
 assert.equal(p.model.groups[1].outbounds[0],p.model.groups[2].tag)
 assert.equal(p.config().outbounds.find(n=>n.tag==='PROXY').default,'Global')
 assert.deepEqual([...p.plan().find(n=>n.tag==='Relay · hop 1').outbounds],['B'])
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

test('latency history counts timeouts, separates warm measurements and limits charts by network, target and time',()=>{
 const p=fixture(),now=Date.now(),url='https://www.gstatic.com/generate_204'
 const filters={hours:1,now,network:'net-a',url}
 const sample={at:now-1000,network:'net-a',url,kind:'delay',timeoutMS:6000}
 const rows=[
  {...sample,ms:40,at:now-3000,warmMS:3},
  {...sample,ms:90,at:now-2000},
  {...sample,ms:260},
  {...sample,error:'timeout',at:now},
  {...sample,ms:600,network:'net-b'},
  {...sample,ms:500,at:now-3600001},
  {...sample,ms:300,url:'https://cp.cloudflare.com/generate_204'}
 ]
 const html=p.summary(rows,filters)
 for(const value of ['4 次','75%','90 ms','260 ms','超时 1','失败 0','最近成功','复用 3 ms','延迟分布','延迟趋势'])assert.ok(html.includes(value),value+' not shown')
 assert.doesNotMatch(html,/\b(?:300|500|600) ms/)
 assert.match(p.summary(rows,{...filters,hours:24}),/500 ms/)
 assert.match(p.summary(rows,{...filters,network:'net-b'}),/600 ms/)
 assert.match(p.summary(rows,{...filters,url:rows.at(-1).url}),/300 ms/)
})
test('no bogus zero or success on all-failed charts, and even median averages the middle pair',()=>{
 const p=fixture(),at=Date.now(),filters={hours:168,now:at}
 const failed=p.summary([{at,error:'timeout'},{at,error:'tls'}],filters)
 assert.match(failed,/超时 1/)
 assert.match(failed,/失败 1/)
 assert.match(failed,/TLS/)
 assert.doesNotMatch(failed,/\b0 ms|NaN|undefined|Infinity/)
 assert.match(p.summary([{at,ms:40},{at,ms:91}],filters),/65.5 ms/)
 assert.match(p.summary([],filters),/暂无/)
})
test('single point history and settings stay reachable on compact screens through the node menu',async()=>{
 const p=fixture()
 await p.act('sg-menu:0')
 assert.match(p.dialogs[0].body,/sg-detail:0/)
 assert.match(p.dialogs[0].body,/sg-delay-settings/)
 await p.act('sg-detail:0')
 for(const label of ['近 1 小时','24 小时','7 天','暂无'])assert.ok(p.dialogs[1].body.includes(label))
})
test('delay settings enforce approved endpoints and limits separately from transfer preferences',async()=>{
 const p=fixture(),o={url:'https://cp.cloudflare.com/generate_204',timeoutMS:5000,count:2,parallel:3,interval:30}
 p.model.probeOptions={up:3}
 await p.act('sg-delay-settings')
 const {body,submit}=p.dialogs[0]
 const form=change=>new Map(Object.entries({...o,...change}).map(([k,v])=>[k,String(v)]))
 for(const key of Object.keys(o))assert.ok(body.includes('name="'+key+'"'))
 for(const bad of [{url:'https://invalid.test/'},{timeoutMS:99},{parallel:5},{count:6},{interval:5},{interval:301}]){
  assert.throws(()=>submit(form(bad)))
  assert.equal(p.model.delayOptions,undefined)
 }
 submit(form({}))
 assert.deepEqual({...p.model.delayOptions},o)
 assert.deepEqual(p.model.probeOptions,{up:3})
 assert.match(p.page(),/cp\.cloudflare\.com/)
})
test('group rows promote the reused timing, keeping the first response visible even on reuse failure',()=>{
 const p=fixture(),now=Date.now()
 p.manual('A',undefined,1696,undefined,true)
 assert.match(p.page(),/<strong>1696 ms<\/strong><small>首响 · 复用中<\/small>/)
 const first={measuredAt:now,delay:1696}
 p.manual('A',first,1696,318)
 assert.match(p.page(),/<strong>318 ms<\/strong><small>首响 1696 ms<\/small>/)
 assert.match(p.header().detail,/首响 1696 ms/)
 assert.match(p.page(),/aria-label="单测延迟 · A · 复用 318 ms · 首响 1696 ms/)
 p.manual('A',first,1696,0)
 assert.match(p.page(),/class="sg-line good[^"]*" data-sg-item="0"/)
 assert.match(p.page(),/<strong>0 ms<\/strong><small>首响 1696 ms<\/small>/)
 p.manual('A',first,1696)
 assert.match(p.page(),/<strong>1696 ms<\/strong><small>首响<\/small>/)
 assert.doesNotMatch(p.page(),/复用中|复用 318 ms/)
})
test('Smart TCP success, endpoint failure and UDP are separate, and stale Smart failures expire',async()=>{
 const p=fixture(),now=Date.now()
 p.model.groups=[smart];p.model.policy.final='Smart'
 p.live({},[{...sample,members:[
  {name:'A',tcp:{good:1,ms:32},available:false,testedAt:now},
  {name:'B',available:false,testedAt:now-86400000}
 ]}])
 await p.act('sg-members')
 const page=p.page()
 assert.match(page,/TCP 32 ms/)
 assert.equal(page.match(/Smart 检测未通过/g)?.length,1)
 assert.match(page,/已过期/)
 p.manual('A',{measuredAt:now,error:'timeout'},'未通过')
 assert.match(p.page(),/204 检测未通过/)
 p.manual('A',{measuredAt:now+1,delay:12},12)
 assert.doesNotMatch(p.page(),/204 检测未通过/)
 assert.match(p.page(),/12 ms/)
 p.manual('A',{measuredAt:now+2,error:'timeout'},'未通过')
 p.live({},[{...sample,members:[{name:'A',available:true,testMs:33,testedAt:now+3},{name:'B'}]}])
 assert.match(p.page(),/class="sg-latency"[^>]*>33 ms</)
 assert.doesNotMatch(p.page(),/未通过/)
 p.manual('A',undefined,'测试中…')
 assert.match(p.page(),/class="sg-latency"[^>]*>测试中…</)
})

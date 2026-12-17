// Offline tests for the shared Smart UI. Run with node --test src/explain.test.cjs.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')

const source=readFileSync(join(__dirname,'workspace.js'),'utf8')
function workspace(){
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,location:{search:'?console'}}
 return runInNewContext('(()=>{\n'+source.replace('return {active,init}',"")+
  '\nreturn {explainHost,decisionHost,explainResult,showSmartExplain,checkSmartDialog,'+
  'setStatus:(next,groups=[])=>{stat=next;strategyStats=groups},statusPanel,'+
  'mount:(form,post)=>{openDialog=()=>form;api=post;$=()=>form.closest();say=()=>{}}}})()',ctx)
}
const request={pid:42,group:'PROXY',network:'tcp',host:'example.org'}
const response={...request,ok:true,site:request.host,chosen:'A',reason:'沿用站点线路',
 total:1,candidates:[{name:'A',known:true,score:30.05,priority:1,eligible:true,level:0}]}

test('only a host or IP can be submitted, with no implicit address conversion',()=>{
 const {explainHost,decisionHost}=workspace()
 for(const [input,expected] of [
  [' EXAMPLE.org. ','example.org'],['localhost','localhost'],['例子.中国','xn--fsqu00a.xn--fiqs8s'],
  ['192.0.2.1','192.0.2.1'],['2001:DB8:0::A','2001:db8::a'],['::1','::1']
 ])assert.equal(explainHost(input),expected)
 for(const bad of ['',' ','@ms','user@example.org','example.org:443','https://example.org',
  'a.b?q=token','a.b/path','a.b#fragment','a.b\\path','a.b%2F','a..b','a.b..','-a','a-','_',
  'a b','a\nb','[::1]','fe80::1%lo0','::z','256.1.1.1','123','127.1','192.00.2.1','127.0.0.1.',
  'abcd.123','a'.repeat(64)+'.org',('a'.repeat(63)+'.').repeat(4),'<script>']){
  assert.equal(explainHost(bad),'',bad)
 }
 assert.equal(decisionHost('@ms'),'microsoft.com')
 assert.equal(decisionHost('@google'),'google.com')
 assert.equal(decisionHost('@openai'),'openai.com')
 assert.equal(decisionHost('@other'),'')
 assert.equal(decisionHost('<img onerror>'),'')
})

test('only a running Smart group gets the action, including custom groups',()=>{
 const ui=workspace()
 const smart={tag:'Video & <test>',type:'smart',members:[],sites:0}
 ui.setStatus({running:false},[smart])
 assert.match(ui.statusPanel(),/选路推演/)
 assert.doesNotMatch(ui.statusPanel(),/smart-explain:/)
 ui.setStatus({running:true,pid:42},[{tag:'Primary',type:'fallback',members:[]},smart])
 const html=ui.statusPanel()
 assert.match(html,/smart-log:1.*smart-explain:1/)
 assert.doesNotMatch(html,/smart-explain:0|<test>/)
})

test('rank order, caveats, limits and unsafe text are handled without guessing the winner',()=>{
 const {explainResult}=workspace()
 const unsafe='<img src=x onerror="bad()">'
 const candidates=Array.from({length:80},(_,i)=>({name:i?'node '+i:unsafe,score:99-i,
  level:i===2?3:0,reason:unsafe,priority:.85,known:false,eligible:i!==1,siteMs:32.2,lossMs:7}))
 const html=explainResult({...response,uncertain:true,reason:unsafe,site:unsafe,chosen:unsafe,
  candidates,total:1024,limited:true,evaluateBeforeUse:true,initialCheck:'waiting'},request)
 assert.doesNotMatch(html,/<img|node 64/)
 assert.equal(html.match(/<li>/g).length,64)
 assert(html.indexOf('node 2')<html.indexOf('node 3'))
 for(const part of ['前 64 / 1024','再看 61','&lt;img','排序基准','首轮测速','多条线路均慢','暂无成功样本',
  '站点延迟 32.2 ms','重传惩罚 +7 ms','权重 ×0.85','本次不选','仅作兜底'])assert(html.includes(part),part)
 for(const mismatch of [{pid:43},{pid:'42'},{group:'Other'},{network:'udp'},{chosen:'B'},{candidates:[]}]){
  assert.throws(()=>explainResult({...response,...mismatch},request),/不符/)
 }
})

test('UDP distinguishes successful protocol measurements from a borrowed TCP delay',()=>{
 const {explainResult}=workspace()
 const render=(first,network='udp',others=[])=>explainResult({...response,network,total:1+others.length,
  candidates:[{...response.candidates[0],...first},...others]},{...request,network})
 const borrowed={known:true,protocolKnown:false,tcpHint:true,siteMs:38}
 const noUDP={known:true,protocolKnown:false,tcpHint:false}
 const measured={known:true,protocolKnown:true,tcpHint:false,siteMs:41}
 const result=render(borrowed,'udp',[{...noUDP,name:'B',score:45},{...measured,name:'C',score:53}])
 const [heading,a,b,c]=result.split('<li>')
 for(const text of [heading,a]){
  assert.match(text,/暂无 UDP 成功样本，暂参考 TCP 延迟/)
  assert.doesNotMatch(text,/站点延迟/)
 }
 assert.match(b,/暂无 UDP 成功样本/)
 assert.doesNotMatch(b,/参考 TCP|站点延迟/)
 assert.match(c,/站点延迟 41 ms/)
 assert.doesNotMatch(c,/暂无 UDP/)
 assert.match(render(noUDP).split('<li>')[0],/暂无 UDP 成功样本/)
 assert.doesNotMatch(render(noUDP),/参考 TCP/)
 assert.doesNotMatch(render(measured),/暂无 UDP|参考 TCP/)
 assert.doesNotMatch(render(borrowed,'tcp'),/暂无 UDP|参考 TCP/)
 assert.doesNotMatch(render({known:true}),/暂无 UDP|参考 TCP/)
})

test('rescue wording follows the reported mode and never infers a backup from rank alone',()=>{
 const {explainResult}=workspace()
 const render=(rescue,network='tcp')=>explainResult({...response,network,rescue,total:2,
  candidates:[...response.candidates,{name:'B',score:31,known:true,eligible:true}]},{...request,network})
 assert.match(render({mode:'parallel',next:'B',delayMs:800}),/若「A」约 800 ms 仍未连上，同时尝试「B」/)
 assert.match(render({mode:'serial',next:'B'}),/「A」连接失败后，才尝试「B」/)
 assert.match(render({mode:'udp',next:'B'},'udp'),/建流失败才尝试「B」，已发报文不重放/)
 assert.match(render({mode:'pinned'}),/连接失败也不会换线/)
 assert.match(render({mode:'single'}),/没有备用线路/)
 const explore=render({mode:'explore',alternatives:3,next:'unused'})
 assert.match(explore,/排序基准.*3 条评分接近的备选线路.*接替顺序未定/)
 assert.doesNotMatch(explore,/unused/)
 const unsafe=render({mode:'parallel',next:'<img onerror>',delayMs:120})
 assert.match(unsafe,/120 ms.*&lt;img onerror&gt;/)
 assert.doesNotMatch(unsafe,/<img/)
 for(const missing of [undefined,null,{}, {mode:'other',next:'B'}, {mode:'parallel',next:'B'},
  {mode:'parallel',next:'B',delayMs:0}, {mode:'udp',next:'B'},{mode:'serial'}]){
  assert.doesNotMatch(render(missing),/w-rescue/)
 }
})

test('editing, closing and restarting invalidate outstanding TCP and UDP lookups',async()=>{
 const ui=workspace(),sent=[]
 const host={value:request.host,removeAttribute(){},focus(){}}
 const dialog={open:true,dataset:{},classList:{add(){}},close(){this.open=false}}
 const tcp={},udp={},button={}
 const output={replaceChildren(){},querySelector:s=>s==='.w-tcp'?tcp:udp}
 const form={elements:{host},closest:()=>dialog,querySelector:key=>({
  footer:{remove(){}},'.w-explain-output':output,'[type=submit]':button
 })[key]}
 ui.setStatus({running:true,pid:request.pid})
 ui.mount(form,(endpoint,data)=>new Promise(resolve=>{
  sent.push({endpoint,data:structuredClone(data),finish:()=>resolve({...response,...data,site:data.host})})
 }))
 ui.showSmartExplain({tag:'PROXY'})
 const submit=()=>form.onsubmit({preventDefault(){}})
 submit()
 submit()
 assert.deepEqual(sent.map(x=>x.data),[request,{...request,network:'udp'}])
 assert(sent.every(x=>x.endpoint==='smart/explain'))
 host.value='new.test';host.oninput();submit()
 const flush=()=>new Promise(resolve=>setImmediate(resolve))
 sent.slice(2).forEach(x=>x.finish());await flush()
 sent.slice(0,2).forEach(x=>x.finish());await flush()
 for(const pane of [tcp,udp]){
  assert.match(pane.innerHTML,/new\.test/)
  assert.doesNotMatch(pane.innerHTML,/example\.org/)
 }
 host.value='restart.test';host.oninput();submit()
 ui.setStatus({running:true,pid:43});ui.checkSmartDialog()
 assert.equal(dialog.open,false)
 sent.slice(4).forEach(x=>x.finish());await flush()
 for(const pane of [tcp,udp])assert.doesNotMatch(pane.innerHTML,/restart\.test/)
})

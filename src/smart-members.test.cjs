// Run offline with node --test src/smart-members.test.cjs.
const test=require('node:test')
const assert=require('node:assert/strict')
const {join}=require('node:path')
const {readFileSync}=require('node:fs')
const {runInNewContext}=require('node:vm')
require('./groups.js')
const source=readFileSync(join(__dirname,'workspace.js'),'utf8')
function setup(tags,groups=[],dynamic='smart'){
 const model={profiles:[{enabled:true,nodes:tags.map(tag=>({tag}))}],groups,dynamic,
  interval:180,tolerance:50,priority:'',auto:false,picked:''}
 const ctx={URL,URLSearchParams,TextEncoder,TextDecoder,location:{search:'?console'},
  InfinGroups:globalThis.InfinGroups,initial:model,$:()=>null}
 const ui=runInNewContext('(()=>{\n'+source.replace('return {active,init}','')+
  '\nmodel=initial;return {render:statusPanel,action:smartPanelAction,set:groups=>{stat={running:true,pid:7};strategyStats=groups},'+
  'lookup:(j,k)=>shownStats[j].members[k].name,find:term=>{openDialog=(_t,_b,save)=>{save({get:()=>term});return {elements:{term:{select(){}}}}}}}})()',ctx)
 return {model,ui}
}
const plan=(tag,outbounds,filter='')=>({tag,type:'smart',outbounds,filter,interval:180,tolerance:50})
const live=(tag,names,fields={})=>({tag,type:'smart',sites:0,recentSeconds:300,
 members:names.map(name=>({name,tcp:{},udp:{}})),...fields})

test('stopped Smart groups show expanded configuration without claiming a recent winner or enabling controls',()=>{
 const {model,ui}=setup(['JP 1','HK 2','JP 3'],[plan('Video: A',[],'^JP')])
 const html=ui.render()
 assert.equal((html.match(/class="w-sm-card/g)||[]).length,2)
 assert.equal((html.match(/class="w-sm-node" disabled/g)||[]).length,5)
 assert.match(html,/Smart 自动/)
 assert.match(html,/未启动/)
 assert.match(html,/smart-use:Video%3A%20A/)
 assert.doesNotMatch(html,/smart-control:|smart-auto:|smart-log:|smart-explain:|最近成功|最常用/)
 model.dynamic='';model.picked='Video: A'
 assert.match(ui.render(),/PROXY 已选/)
 assert.doesNotMatch(ui.render(),/smart-use:/)
 model.profiles[0].nodes.pop()
 assert.match(ui.render(),/Smart · 1 个节点/)
})

test('fixed selection, recent frequency and last successful use stay independent',()=>{
 const names=['Tokyo','Sydney','Hong Kong']
 const {ui}=setup(names)
 const group=live('PROXY',names,{pinned:names[1],recent:names[0],last:names[2],avoided:[names[0]]})
 Object.assign(group.members[0],{priority:.8,recentCount:7,tcp:{good:8,failed:2,ms:30,lossRatio:.04,score:35}})
 const fallback={tag:'Failover',type:'fallback',members:[{name:'A',tcp:{},udp:{}}]}
 ui.set([fallback,group])
 const html=ui.render()
 for(const s of ['手动固定','已固定到 Sydney','近 5 分钟最常用','最近成功','近 5 分钟 7 次',
  '权重 ×0.8','TCP 重传 4.00%','8 次成功 / 2 次失败','评分 35 ms','smart-log:1','smart-explain:1',
  'smart-control:1:2','smart-reset:1','按序故障转移'])assert(html.includes(s),s)
 assert.equal(ui.lookup(1,2),'Hong Kong')
 assert.match(html,/class="w-sm-card w-sm-live"/)
 assert.doesNotMatch(html,/w-sm-frequent/)
 assert.match(html,/smart-control:1:1" aria-pressed="true"/)
 group.pinned='';group.recent='';group.last='';group.avoided=[]
 const auto=ui.render()
 assert.match(auto,/smart-auto:1" aria-pressed="true"/)
 assert.match(auto,/暂无样本/)
 assert.match(auto,/暂无记录/)
 assert.doesNotMatch(auto,/smart-reset:|已固定到|w-sm-frequent/)
})

test('automatic recent leader is highlighted without marking it pinned, unless pinned or avoided',()=>{
 const {ui}=setup(['A','B'])
 const group=live('PROXY',['A','B'],{recent:'A',last:'A'})
 group.members[0].recentCount=7
 ui.set([group])
 const html=ui.render()
 assert.match(html,/w-sm-frequent" data-act="smart-control:0:0" aria-pressed="false"/)
 assert.match(html,/A · 7 次/)
 assert.equal((html.match(/w-sm-frequent/g)||[]).length,1)
 group.pinned='B'
 assert.doesNotMatch(ui.render(),/w-sm-frequent/)
 group.pinned='';group.avoided=['A']
 assert.doesNotMatch(ui.render(),/w-sm-frequent/)
 group.avoided=[];group.recent=''
 assert.doesNotMatch(ui.render(),/w-sm-frequent/)
})

test('pending membership changes are not applied to real member indices',()=>{
 const {ui}=setup(['new','B'])
 ui.set([live('PROXY',['old','B'])])
 const html=ui.render()
 assert.match(html,/当前运行/)
 assert.match(html,/待应用/)
 assert.equal((html.match(/smart-control:/g)||[]).length,2)
 assert.equal((html.match(/class="w-sm-node" disabled/g)||[]).length,2)
 assert.equal(ui.lookup(0,0),'old')
})

test('large groups paginate, filter and retain expansion across polls, with escaped labels',()=>{
 const tags=Array.from({length:1024},(_,k)=>'node '+k)
 tags[1023]='<img src=x onerror=alert(1)>'
 const {ui}=setup(tags)
 ui.set([live('PROXY',tags)])
 assert.equal((ui.render().match(/smart-control:/g)||[]).length,12)
 ui.action('smart-page:gPROXY:next')
 assert.match(ui.render(),/smart-control:0:12"/)
 ui.set([live('PROXY',tags,{last:tags[1023]})])
 assert.match(ui.render(),/smart-control:0:12"/)
 ui.find('<img');ui.action('smart-page:gPROXY:find')
 const filtered=ui.render()
 assert.match(filtered,/smart-control:0:1023"/)
 assert.doesNotMatch(filtered,/<img|smart-control:0:0"/)
 ui.action('smart-fold:gPROXY')
 assert.doesNotMatch(ui.render(),/smart-control:/)
 ui.action('smart-fold:gPROXY')
 assert.match(ui.render(),/smart-control:0:1023"/)
 ui.action('smart-page:gPROXY:clear')
 assert.match(ui.render(),/smart-control:0:0"/)
})

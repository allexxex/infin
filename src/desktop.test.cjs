// Offline checks for the editor ↔ native interface, without a browser,
// credential files, or platform APIs. Run with node --test src/desktop.test.cjs.
const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const source=readFileSync(join(__dirname,'desktop.js'),'utf8')
function editor(){
 const keys=new Map(),posts=[],localStorage={
  getItem:key=>keys.get(key)??null,
  setItem:(key,value)=>keys.set(key,value),
  removeItem:key=>keys.delete(key)
 }
 const win={
  localStorage,api:async(path,payload)=>{
   assert.equal(path,'desktop/state')
   if(!payload)return {ok:true,record:null}
   posts.push(structuredClone(payload.record))
   return {ok:true}
  },
  desktop:true,nativeWindows:true,inlineWindows:false,window:{},document:{querySelector:()=>null},
  $:()=>null,model:{mode:0,system:false,probe:false},rev:0,lockKey:null,vaultBlob:'',
  say:()=>{},issue:msg=>{throw new Error(msg)},validateProfile:m=>m,
  currentModel:m=>({route:{final:['rules','PROXY','DIRECT'][m.mode]}}),
  selectionPlan:()=>[],render:()=>{},confirmAction:(_title,_info,action)=>action()
 }
 const ctrl=runInNewContext(source+`
  ;({open:deskLoadWindows,openInline:deskOpenInline,save:deskSave,record:deskWindowsRecord,
   navigate:deskNavigate,shown:deskPageReady,leave:deskLeave,
   vault:deskVault,canClose:deskCanClose,ready:deskReady,disable:deskDisablePassword})`,win)
 return {win,posts,keys,ctrl}
}

test('a migrated VMess profile updates the tray runtime once without binding to an older active core',async()=>{
 const {win,ctrl}=editor(),writes=[]
 const old={mode:0,system:false,model:{mode:0,system:false,probe:false,security:'auto'}}
 let record=old
 Object.assign(win,{inlineWindows:true,stat:{running:true,pid:45},dirty:false,runKey:'',
  api:async(path,payload)=>{
   assert.equal(path,'desktop/state')
   if(!payload)return {ok:true,record:structuredClone(record),appliedPid:45}
   writes.push(payload);record=structuredClone(payload.record);return {ok:true}
  },
  validateProfile:(state,changes)=>{
   if(state.security==='auto'){changes.clashVMess=true;state.security='aes-128-gcm'}
   return state
  },
  currentModel:m=>({route:{final:'test'},outbounds:[{security:m.security}]})
 })
 await ctrl.open()
 assert.equal(win.runKey,'')
 assert.equal(writes.length,1)
 assert.equal(writes[0].livePID,undefined)
 assert.equal(writes[0].record.runtime.config.outbounds[0].security,'aes-128-gcm')
 await ctrl.open()
 assert.equal(writes.length,1)
})
test('failed restore waits for a read-only retry instead of showing an empty subscription list',async()=>{
 const {win,ctrl,posts}=editor()
 const app={},button={},events=[]
 Object.assign(win,{inlineWindows:true,tab:2,backgroundRefresh:false,crypto:{subtle:{}},stat:{running:false},
  $:q=>q==='#app'?app:button,window:{chrome:{webview:{postMessage:s=>events.push(s)}}}})
 let reads=0
 win.api=async(path,payload)=>{
  assert.equal(path,'desktop/state')
  assert.equal(payload,undefined)
  reads++
  return {ok:true,record:{model:{profiles:[{name:'restored'}]},mode:0,system:false}}
 }
 win.validateProfile=m=>{if(reads===1)throw Error('invalid profile');return m}
 const opening=ctrl.openInline()
 await new Promise(resolve=>setImmediate(resolve))
 assert.equal(ctrl.ready(),false)
 assert.match(app.innerHTML,/未能加载本机配置/)
 assert.deepEqual(events,['tab:2'])
 await ctrl.save()
 assert.equal(reads,1)
 button.onclick()
 assert.equal(await opening,true)
 assert.equal(ctrl.ready(),true)
 assert.equal(win.model.profiles[0].name,'restored')
 assert.equal(reads,2)
 assert.deepEqual(posts,[])
})

test('exports all three routes without granting TUN or system permissions',()=>{
 const {win,ctrl}=editor()
 const rec=structuredClone(ctrl.record())
 assert.deepEqual(rec.routes.map(route=>route.final),['rules','PROXY','DIRECT'])
 assert.deepEqual(Object.keys(rec.runtime).sort(),['config','plans','probe'])
 assert.equal(rec.directRuntime,undefined)
 win.currentModel=({mode})=>{
  if(mode!==2)throw Error('no nodes')
  return {route:{final:'DIRECT'}}
 }
 const empty=structuredClone(ctrl.record())
 assert.equal(empty.runtime,null)
 assert.deepEqual(empty.routes,[null,null,{final:'DIRECT'}])
 assert.deepEqual(empty.directRuntime.config.route,empty.routes[2])
})

test('a damaged record does not become a new blank profile',async()=>{
 const {win,ctrl}=editor()
 let writes=0
 win.api=async(_path,payload)=>{if(payload)writes++;return {ok:true,record:{}}}
 await assert.rejects(ctrl.open())
 assert.equal(ctrl.ready(),false)
 await ctrl.save()
 assert.equal(writes,0)
})

test('slow saves cannot race newer writes, and failure requires an exit prompt',async()=>{
 const {win,ctrl}=editor()
 await ctrl.open()
 let unblock
 const seen=[]
 win.api=async(_path,{record})=>{
  seen.push(record.mode)
  if(seen.length===1)await new Promise(resolve=>{unblock=resolve})
  return {ok:true}
 }
 const first=ctrl.save()
 await new Promise(resolve=>setImmediate(resolve))
 win.model.mode=1
 const second=ctrl.save()
 win.model.mode=2
 const last=ctrl.save()
 assert.equal(ctrl.canClose(),false)
 assert.deepEqual(seen,[0])
 unblock()
 await Promise.all([first,second,last])
 assert.deepEqual(seen,[0,2])
 assert.equal(ctrl.canClose(),true)
 win.api=async()=>{throw Error('disk error')}
 await ctrl.save()
 assert.equal(ctrl.canClose(),false)
 win.api=async()=>({ok:true})
 await ctrl.save()
 assert.equal(ctrl.canClose(),true)
})

test('switching protection removes a native copy only after storing the encrypted copy',async()=>{
 const {win,ctrl,posts,keys}=editor()
 await ctrl.open()
 const store=win.localStorage.setItem
 win.localStorage.setItem=()=>{throw Error('no space')}
 await assert.rejects(ctrl.vault('test-ciphertext'))
 assert.deepEqual(posts,[])
 win.localStorage.setItem=store
 await ctrl.vault('test-ciphertext')
 assert.deepEqual([...keys.values()],['test-ciphertext'])
 assert.deepEqual(posts,[null])
 win.lockKey={};win.vaultBlob='test-ciphertext'
 const api=win.api
 win.api=async()=>{throw Error('disk error')}
 let action
 win.confirmAction=(_title,_info,run)=>{action=run}
 ctrl.disable()
 await assert.rejects(action())
 assert.equal(keys.size,1)
 win.api=api
 await action()
 assert.equal(keys.size,0)
 assert.equal(posts.length,2)
 assert.equal(posts[1].mode,0)
})

async function inPane({pid,profiles=[]}={}){
 const {win,ctrl}=editor()
 const messages=[]
 Object.assign(win,{
  inlineWindows:true,connected:true,stat:{pid:42,running:true},runKey:'',
  tab:2,names:Array(12),activeProbe:null,scheduleActive:false,busy:false,dirty:false,poll:()=>{},refreshing:new Set(),
  api:async()=>({ok:true,record:{model:{profiles},mode:0,system:false},appliedPid:pid})
 })
 win.window={scrollTo(){},chrome:{webview:{postMessage:s=>messages.push(s)}}}
 win.render=ctrl.shown
 await ctrl.open()
 ctrl.shown()
 messages.length=0
 return {win,ctrl,messages}
}

test('only exact application of this native profile can clear pending changes',async()=>{
 for(const pid of [42,'42',0,undefined,1337]){
  const {win}=await inPane({pid})
  assert.equal(win.runKey,pid===42?'42':'')
 }
})
test('sidebar retains one pane and hands back the four native pages only when safe',async()=>{
 const {ctrl,messages}=await inPane()
 for(const k of [3,5,6,7,9,10,11,2,0,1,4,8])ctrl.navigate(k)
 assert.deepEqual(messages,['tab:3','tab:5','tab:6','tab:7','tab:9','tab:10','tab:11','tab:2',
  'native:0','native:1','native:4','native:8'])
 for(const change of [{dirty:true},{vaultBlob:'locked'},{refreshing:new Set([{}])},
    {scheduleActive:true}]){
  const pane=await inPane()
  Object.assign(pane.win,change)
  pane.ctrl.navigate(0)
  assert.deepEqual(pane.messages,['tab:0'])
 }
})
test('a future refresh is owned by the native timer without keeping the editor alive',async()=>{
 const {win,ctrl,messages}=await inPane()
 win.model={profiles:[{enabled:true,url:'https://example.invalid',period:60}],policy:{ruleSets:[{url:'https://example.invalid/list',seconds:90,format:'domains'}]}}
 ctrl.navigate(0)
 assert.deepEqual(messages,['native:0'])
})
test('busy dialogs and drafts block page replacement and exit',async()=>{
 const {win,ctrl,messages}=await inPane()
 win.busy=true
 ctrl.navigate(6)
 ctrl.leave('quit')
 assert.deepEqual(messages,['stay','stay'])
 win.busy=false
 let close,discard
 win.openDialog=(_title,_note,choose)=>{
  discard=choose
  return {closest:()=>({addEventListener:(_type,onClose)=>{close=onClose}})}
 }
 win.note=s=>s
 win.$=key=>key.includes('.ig-editor')?{}:null
 ctrl.navigate(7)
 close()
 assert.equal(win.tab,2)
 assert.equal(messages.at(-1),'stay')
 ctrl.navigate(7)
 discard()
 close()
 assert.equal(win.tab,7)
 assert.equal(messages.at(-1),'tab:7')
})

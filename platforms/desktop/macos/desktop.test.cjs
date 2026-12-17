// Run with node --test platforms/desktop/macos/desktop.test.cjs.
const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const file=f=>readFileSync(join(__dirname,f),'utf8')
const menu=file('Menu.swift'), support=file('DesktopSupport.swift')
const source=file('../../../src/desktop.js')
const workspace=file('../../../src/workspace.js')
const isolated=menu.match(/let coreButtons = #"""([\s\S]*?)"""#/)[1]
const actionNames=['core-install','core-bundled','core-rollback']
function launch(props={}){
 const location={origin:'http://127.0.0.1:18652',pathname:'/',search:'?desktop=1',hash:'#token='+'1a'.repeat(32),...props}
 const listeners={},messages=[]
 const window={webkit:{messageHandlers:{infinMacKernel:{postMessage:v=>messages.push(v)}}}}
 window.top=props.frame?{}:window
 const document={documentElement:{dataset:{}}}
 runInNewContext(isolated,{window,location,document,addEventListener:(k,fn)=>listeners[k]=fn})
 listeners.DOMContentLoaded?.()
 location.hash=''
 function click(act,props={}){
   let stopped=false,prevented=false
   const control={dataset:{act},disabled:!!props.disabled,isConnected:!props.detached}
   const target={closest(s){assert.equal(s,'#app .w-main article button[data-act]');return props.foreign?null:control}}
   listeners.click?.({target,isTrusted:!props.fake,button:props.button??0,preventDefault(){prevented=true},stopImmediatePropagation(){stopped=true}})
   return stopped&&prevented
 }
 return {click,messages,location,marker:document.documentElement.dataset.infinMac}
}
test('macOS kernel controls require exact initial origin, top frame, path, query and token',()=>{
 for(const props of [{frame:true},{origin:'https://example.invalid'},{origin:'http://localhost:18652'},
    {origin:'http://127.0.0.1:18653'},{pathname:'/other'},{search:''},{search:'?desktop=1&other=1'},
    {hash:''},{hash:'#token='+'f'.repeat(63)},{hash:'#token='+'0'.repeat(65)},{hash:'#token=broken'}]){
    const {marker,click,messages}=launch(props)
    assert.equal(marker,undefined)
    assert.equal(click('core-install'),false)
    assert.deepEqual(messages,[])
 }
})
test('macOS accepts a trusted active button only and forwards three fixed operations',()=>{
 const {marker,click,messages,location}=launch()
 assert.equal(marker,'1')
 for(const key of ['fake','disabled','detached','foreign'])assert.equal(click('core-install',{[key]:true}),false)
 for(const button of [1,2,3])assert.equal(click('core-install',{button}),false)
 for(const name of ['core-install --config','stop','start','exit','startProxy'])assert.equal(click(name),false)
 for(const name of actionNames)assert.equal(click(name),true)
 location.hash='#unexpected'
 assert.equal(click('core-install'),false)
 location.hash=''
 location.search='?desktop=2'
 assert.equal(click('core-rollback'),false)
 assert.deepEqual(messages,actionNames)
})
function render({marker='1',framed=false,desktop=true,enhanced=false,previous='1.14.8'}={}){
 const window={}
 window.top=framed?{}:window
 const ctx={desktop,window,inlineWindows:false,document:{documentElement:{dataset:{infinMac:marker}}},
   connected:true,stat:{available:true,version:'1.14.9',enhanced,versions:{managedPrevious:previous}},
   esc:s=>s,note:s=>s,mini:a=>'['+a+']',snippet:(a,b,c)=>[a,b,c].join(''),latestStatus:'',queryingRelease:false}
 return runInNewContext(source+'\nreleasePanels=()=>"";deskKernel()',ctx)
}
test('macOS local editor renders only available operations, ordinary web pages get no native actions',()=>{
 for(const opts of [{marker:''},{marker:'true'},{framed:true},{desktop:false}]){
   assert.doesNotMatch(render(opts),/\[core-/)
 }
 for(const name of actionNames)assert.ok(render().includes('['+name+']'))
 const fresh=render({enhanced:true,previous:null})
 assert.ok(fresh.includes('[core-install]'))
 assert.doesNotMatch(fresh,/\[core-(rollback|bundled)\]/)
})
test('macOS bridge remains in a private WKContentWorld and requires explicit native confirmation',()=>{
 assert.match(menu,/controller\.add\(self, contentWorld: controlWorld, name: DesktopSupport\.channel\)/)
 assert.match(menu,/forMainFrameOnly: true, in: controlWorld/)
 assert.match(menu,/privateWorld: message.world == controlWorld/)
 assert.match(menu,/trustedEditor: trustedEditor\(view, message.frameInfo\)/)
 assert.match(menu,/window\.isKeyWindow && window\.isVisible/)
 assert.match(menu,/let accepted = alert\.runModal\(\) == \.alertFirstButtonReturn/)
 assert.match(menu,/guard DesktopSupport\.confirmRestart\(approved: accepted/)
 assert.match(menu,/removeScriptMessageHandler\(\s*forName: DesktopSupport\.channel, contentWorld: controlWorld\)/)
 assert.match(support,/static let channel = "infinMacKernel"/)
 assert.doesNotMatch(source,/messageHandlers\.infinMacKernel/)
})
test('all twelve macOS menu destinations match the embedded workspace',()=>{
 const titles=JSON.parse(support.match(/static let navigation = (\[[\s\S]*?\])/)[1])
 const web=JSON.parse(workspace.match(/const names=(\[.*?\])/)[1].replaceAll("'",'"'))
 assert.deepEqual(titles,web)
 assert.equal(web.length,12)
 assert.match(menu,/for \(index, title\) in DesktopSupport\.navigation\.enumerated\(\)/)
 assert.match(menu,/guard let page = DesktopSupport\.pageIndex\(item.tag\)/)
})
test('menu derives actual proxy state from current controls, never from process readiness',()=>{
 const script=menu.match(/let check = """\s*(\(\(\) => \{[\s\S]*?\}\)\(\))\s*"""/)[1]
 for(const [actions,expected] of [[['stop','start'],'running'],[['start'],'stopped'],[['unlock'],'locked'],[['stop','unlock'],'running'],[['goto:11'],'missing'],[['reconnect'],'']]){
   const window={};window.top=window
   const panel={querySelector:s=>actions.some(a=>s==='[data-act="'+a+'"]')}
   const ctx={window,document:{querySelector:s=>s==='#desk-power'?panel:null},location:{hash:''}}
   assert.equal(runInNewContext(script,ctx),expected)
   ctx.location.hash='#unconsumed'
   assert.equal(runInNewContext(script,ctx),'')
 }
})

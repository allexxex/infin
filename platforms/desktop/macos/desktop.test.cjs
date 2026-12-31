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
test('macOS menu follows Studio navigation with one destination for groups and nodes',()=>{
 const titles=JSON.parse(support.match(/static let navigation = (\[[\s\S]*?\])/)[1])
 const ids=JSON.parse(support.match(/static let destinations = (\[.*?\])/)[1])
 const studio=file('../../../src/studio.js')
 const nav=JSON.parse(studio.match(/const studioNav=(\[.*?\])/)[1])
 const settings=JSON.parse(studio.match(/const studioSections=(\[.*?\])/)[1])
 assert.deepEqual(ids,[...nav,...settings,9])
 const web=runInNewContext('const inlineWindows=false,serverMode=false;'+workspace.match(/^const names=.*$/m)[0]+';'+studio.match(/^const studioLabel=.*$/m)[0]+';studioLabel')
 assert.deepEqual(titles,ids.map(web))
 assert.match(menu,/for \(index, title\) in DesktopSupport\.navigation\.enumerated\(\)/)
 assert.match(menu,/guard let page = DesktopSupport\.pageIndex\(item.tag\)/)
})
test('menu reads the current proxy state only in the main loaded editor',()=>{
 const script=menu.match(/let check = """\s*(\(\(\) => \{[\s\S]*?\}\)\(\))\s*"""/)[1]
 for(const state of ['running','stopped','locked','missing','']){
   const window={infinDesktop:{state:()=>state}};window.top=window
   const ctx={window,location:{hash:''}}
   assert.equal(runInNewContext(script,ctx),state)
   ctx.location.hash='#unconsumed'
   assert.equal(runInNewContext(script,ctx),'')
   ctx.location.hash='';window.top={}
   assert.equal(runInNewContext(script,ctx),'')
 }
})

test('macOS build masks only a duplicate CLT SwiftBridging map, for both Swift and Clang', {
 skip: process.platform==='win32'&&!process.env.INFIN_TEST_SH
},t=>{
 const {mkdtempSync,mkdirSync,writeFileSync,rmSync,existsSync}=require('node:fs')
 const {execFileSync,spawnSync}=require('node:child_process')
 // PWD can differ from the native path under Git Bash and on macOS.
 const temp=require('node:fs').realpathSync(mkdtempSync(join(require('node:os').tmpdir(),'infin mac test ')))
 t.after(()=>rmSync(temp,{recursive:true,force:true}))
 const dir=temp.replaceAll('\\','/')
 const shell=process.env.INFIN_TEST_SH||'/bin/sh'
 const shellDir=execFileSync(shell,['-c','pwd'],{cwd:temp,encoding:'utf8'}).trim()
 const script=file('build.sh').replaceAll('\r','')
 const helpers=script.slice(script.indexOf('\noverlay=\n'),script.indexOf('\nprepare_swift_overlay\n'))
 assert.match(helpers,/compile_swift\(\)/)
 assert.equal(script.match(/xcrun swiftc /g).length,1)
 const stub=[
  'set -eu','work="$PWD"','sdk="$PWD/SDK"',
  'xcrun() { if [ "$1" = --find ]; then echo "$INFIN_TEST_CC_PATH"; else printf "%s\\n" "$@" > "$work/flags"; fi; }',
  helpers,'clt_swift="$PWD/headers"','prepare_swift_overlay',
  'compile_swift -target arm64-apple-macosx13.0 "sample input.swift"'
 ].join('\n')
 const map='module SwiftBridging {\n header "bridging"\n}\n'
 mkdirSync(dir+'/headers')
 writeFileSync(dir+'/headers/bridging','typedef int ProbeType;\n')
 writeFileSync(dir+'/headers/bridging.modulemap',map)
 const clt='/Library/Developer/CommandLineTools/usr/bin/swiftc'
 const legacy=dir+'/headers/module.modulemap'
 const run=(compiler=clt)=>{
  execFileSync(shell,['-c',stub],{cwd:temp,env:{...process.env,INFIN_TEST_CC_PATH:compiler}})
  return readFileSync(dir+'/flags','utf8').trim().split(/\r?\n/)
 }
 assert.ok(!run().includes('-vfsoverlay'))
 writeFileSync(legacy,map+'module Other {}\n')
 assert.ok(!run().includes('-vfsoverlay'))
 writeFileSync(legacy,map)
 assert.ok(!run('/Applications/Xcode.app/Contents/Developer/usr/bin/swiftc').includes('-vfsoverlay'))
 assert.ok(!existsSync(dir+'/bridging.yaml'))
 const flags=run()
 const vfs=shellDir+'/bridging.yaml'
 assert.deepEqual(flags.slice(flags.indexOf('-vfsoverlay'),flags.indexOf('-vfsoverlay')+6),
  ['-vfsoverlay',vfs,'-Xcc','-ivfsoverlay','-Xcc',vfs])
 assert.equal(flags.at(-1),'sample input.swift')
 assert.equal(readFileSync(legacy,'utf8'),map)
 const overlay=JSON.parse(readFileSync(dir+'/bridging.yaml','utf8'))
 assert.deepEqual(overlay.roots,[{type:'file',name:shellDir+'/headers/module.modulemap','external-contents':'empty.modulemap'}])
 assert.equal(readFileSync(dir+'/empty.modulemap','utf8'),'')
 if(process.env.INFIN_TEST_CLANG||process.platform==='darwin'){
  const compile=(...extra)=>spawnSync(process.env.INFIN_TEST_CLANG||'clang',[
   '-fsyntax-only','-fmodules','-fmodules-cache-path='+dir+'/cache'+extra.length,
   '-fmodule-map-file='+dir+'/headers/bridging.modulemap','-fmodule-map-file='+legacy,
   ...extra,'-x','objective-c','-'
  ],{input:'@import SwiftBridging;\nProbeType number;\n',encoding:'utf8'})
  const before=compile()
  assert.match(before.stderr,/redefinition of module 'SwiftBridging'/)
  const after=compile('-ivfsoverlay',vfs)
  assert.equal(after.status,0,after.stderr)
 }
})

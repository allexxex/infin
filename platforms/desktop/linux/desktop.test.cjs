// Run from the repository with node --test platforms/desktop/linux/desktop.test.cjs
const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const source=readFileSync(join(__dirname,'../../../src/desktop.js'),'utf8')
const gtk=readFileSync(join(__dirname,'infin-tray.py'),'utf8')
const script=gtk.match(/CORE_BUTTONS = r"""([\s\S]*?)"""/)[1]

function isolated({origin='http://127.0.0.1:18652',framed=false,hash='#token='+'0'.repeat(64)}={}){
 const posts=[],listeners={},location={origin,hash,pathname:'/',search:'?desktop=1'}
 const window={webkit:{messageHandlers:{infinLinux:{postMessage:code=>posts.push(code)}}}}
 window.top=framed?{}:window
 const document={documentElement:{dataset:{}}}
 runInNewContext(script,{window,location,document,addEventListener:(key,fn)=>listeners[key]=fn})
 listeners.DOMContentLoaded?.()
 location.hash=''
 function click(act,isTrusted=true,disabled=false){
  const target={closest:()=>({disabled,dataset:{act}})}
  listeners.click?.({isTrusted,target,preventDefault(){},stopImmediatePropagation(){}})
 }
 return {posts,document,location,click}
}
test('GTK bridge is limited to the authenticated top frame and trusted kernel clicks',()=>{
 for(const props of [{framed:true},{origin:'https://example.invalid'},{hash:''},{hash:'#token=invalid'}]){
  const {click,posts,document}=isolated(props)
  click('core-install')
  assert.deepEqual(posts,[])
  assert.equal(document.documentElement.dataset.infinLinux,undefined)
 }
 const {click,posts,location,document}=isolated()
 assert.equal(document.documentElement.dataset.infinLinux,'1')
 click('core-install',false)
 click('core-install',true,true)
 click('unknown')
 click('core-install')
 click('core-bundled')
 click('core-rollback')
 location.search='?other=1'
 click('core-install')
 assert.deepEqual(posts,['core-install','core-bundled','core-rollback'])
})

function render({inlineWindows=false,linux=false,framed=false}={}){
 const window={}
 window.top=framed?{}:window
 const ctx={desktop:true,window,inlineWindows,document:{documentElement:{dataset:{infinLinux:linux?'1':undefined}}},
  connected:true,stat:{available:true,version:'1.14.9',managed:true,versions:{managedPrevious:'1.14.8'}},
  esc:s=>s,note:s=>s,mini:action=>'['+action+']',snippet:(a,b,c)=>[a,b,c].join(''),latestStatus:'',queryingRelease:false}
 return runInNewContext(source+'\nreleasePanels=()=>""; deskKernel()',ctx)
}
test('only the Linux desktop and existing Windows inline UI expose core actions',()=>{
 for(const opts of [{},{linux:true,framed:true}]){
  assert.doesNotMatch(render(opts),/\[core-/)
 }
 for(const opts of [{linux:true},{inlineWindows:true}]){
  const text=render(opts)
  for(const action of ['core-install','core-bundled','core-rollback']) assert.ok(text.includes('['+action+']'))
 }
})

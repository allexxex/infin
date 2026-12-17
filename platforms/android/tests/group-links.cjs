// SPDX-License-Identifier: GPL-3.0-or-later
// Against the staged Android asset only. All bridge responses are local.
'use strict'
const {chromium}=require('playwright-core')
const fs=require('node:fs'),assert=require('node:assert/strict')
if(!process.argv[2])throw Error('Pass the staged Android assets/workspace.html')
const html=fs.readFileSync(process.argv[2],'utf8')
;(async()=>{
const browser=await chromium.launch({executablePath:process.env.CHROMIUM,headless:true})
try{
 for(const [name,width,height] of [['phone',390,844],['tablet',1050,788],['tv',960,540]]){
 const p=await browser.newPage({viewport:{width,height},hasTouch:name!=='tv',isMobile:name!=='tv'})
 const errors=[]
 p.setDefaultTimeout(12000)
 p.on('pageerror',e=>errors.push('Page error: '+e.message))
 p.on('console',m=>{if(m.type()==='error')errors.push(m.text().slice(0,180))})
 await p.route('**/*',r=>r.request().isNavigationRequest()?r.fulfill({body:html,contentType:'text/html; charset=utf-8'}):r.abort())
 await p.addInitScript(()=>{
  window.qaCalls=[];window.NativeInfin={hasShare(){return !!window.qaShare},takeShare(){const t=window.qaShare;window.qaShare=null;return t},vpnState(){return 0},request(id,json){
    const d=JSON.parse(json);window.qaCalls.push(d.path)
    const res={ok:true,running:false,version:'1.14.9',available:true,lines:[]}
    setTimeout(()=>window.infinReply(id,btoa(JSON.stringify(res))),12)
  },save(name,text){window.saved={name,text}},share(text){window.shared=text}}
 })
 await p.goto('https://appassets.androidplatform.net/workspace'+(name==='tv'?'?tv=1':''))
 const q=s=>p.locator(s),act=k=>q('[data-act="'+k+'"]').first().click(),submit=()=>q('dialog[open] [type=submit]').click()
 const go=async j=>{if(await q('.w-menu').isVisible())await q('.w-menu').click();await q('.w-nav[data-act="goto:'+j+'"]').click()}
 const checkLayout=async ()=>assert(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1))
 try{
 await q('#w-session').filter({hasText:'1.14.9'}).waitFor()
 await checkLayout()
 if(name==='tv'){
  const active=()=>p.evaluate(()=>document.activeElement.dataset.act)
  assert.equal(await active(),'goto:0')
  await p.keyboard.press('ArrowDown')
  assert.equal(await active(),'goto:1')
  // Same rendering frame. Waiting for focus restoration here would hide
  // a lost D-pad event on a slow television or after an editor re-render.
  await p.evaluate(()=>{
   document.activeElement.click()
   window.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowRight',bubbles:true,cancelable:true}))
  })
  await q('.w-head h1').filter({hasText:'代理节点'}).waitFor()
  assert.equal(await p.evaluate(()=>!!document.activeElement.closest('.w-main')),true)
  assert.equal(await p.evaluate(()=>infinBack()),true)
 }
  const fixture='[Proxy]\nEdgeA = socks5, 127.0.0.1, 43851\nEdgeB = socks5, 127.0.0.1, 43852\n[Proxy Group]\nManual = select, EdgeB, EdgeA\nSmartA = smart, EdgeA, EdgeB\nSmartB = smart, EdgeB, EdgeA\n[Rule]\nDOMAIN,example.invalid,SmartA\nDOMAIN-SUFFIX,local.invalid,SmartB\nFINAL,Manual'
  const shareIn=t=>p.evaluate(v=>{window.qaShare=v;window.infinReceiveShare()},t)
  const focus=()=>p.evaluate(()=>document.activeElement.id||document.activeElement.closest('[data-policy]')?.dataset.policy)
  await shareIn(fixture)
  await q('dialog textarea').first().waitFor()
  await submit()
  await q('#group-summary:visible').waitFor()
  await q('dialog[open] [name=skipSchedule]').check()
  await submit()
  await q('#w-stats').waitFor()
  await go(0)
  await act('path-group:0')
  assert.equal(await focus(),'route-choice-0')
  await q('#route-choice--1').selectOption({label:'SmartB · Smart'})
  await act('group-choose:-1')
  if(await q('dialog[open]').count())await submit()
  await go(0)
  await act('path-group:1')
  assert.equal(await focus(),'SmartB')
  assert.ok(await p.evaluate(()=>{const b=document.activeElement.getBoundingClientRect();return b.y>36&&b.bottom<innerHeight}))
  await checkLayout()
  await go(0)
  await act('path-group:0')
  assert.equal(await focus(),'route-choice-0')
  assert.equal(await q('#route-choice--1').inputValue(),'SmartB')
  assert.deepEqual(errors,[])
  console.log('PASS '+name+' separate overview route to manual group and selected SmartB, no submit on focus')
 }catch(e){console.log(name,errors,await p.title());throw e}
 await p.close({runBeforeUnload:false})
 }
}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})


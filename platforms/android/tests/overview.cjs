'use strict'
// The APK page runs as-is. Neither the host nor a real VPN is started.
const fs=require('node:fs'),assert=require('node:assert/strict')
const {chromium}=require('playwright-core')
const html=fs.readFileSync(process.argv[2],'utf8')
const url='https://appassets.androidplatform.net/workspace'
async function run(){
 const browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM,args:['--disable-background-networking','--host-resolver-rules=MAP * ~NOTFOUND']})
 try{
  const ctx=await browser.newContext({viewport:{width:360,height:760},isMobile:true,hasTouch:true,serviceWorkers:'block'})
  await ctx.route('**/*',r=>r.request().url()===url?r.fulfill({body:html,contentType:'text/html;charset=utf-8'}):r.abort())
  const page=await ctx.newPage()
  page.setDefaultTimeout(6500)
  const errors=[]
  page.on('pageerror',e=>errors.push(e.message))
  await page.addInitScript(()=>{
   window.testApp={state:0,started:false,fail:false,requests:[],changes:[]}
   const m=window.testApp
   window.NativeInfin={
    appUpdateLabel:()=> '新版 0.3.18', appUpdate(){m.checks=(m.checks||0)+1},
    hasShare:()=>!!m.share,takeShare(){const text=m.share;m.share=null;return text},
    vpnState:()=>m.state,vpnCounters:()=>m.counters||'',vpnPath:()=>m.path||'',
    vpnIntroSeen:()=>!!m.seen,
    setVPN(enabled){m.changes.push(enabled);m.state=enabled?1:0},
    request(id,msg){
     const {path,data,vpnDomains}=JSON.parse(msg)
     if(path==='start')m.vpnDomains=vpnDomains
     if(path==='start')m.route=data.config.route
     let ok=true
     if(path==='start'||path==='stop'){
      m.requests.push(path)
      if(m.fail)ok=false
      else m.started=path==='start'
     }
     const result={ok,version:'1.14.9',enhanced:true,running:m.started,available:true,pid:m.started?97:0,port:2080,lines:[],connections:[],error:'test error'}
     if(path==='connections')result.tunIssue=m.issue
     setTimeout(()=>infinReply(id,btoa(JSON.stringify(result))),2)
    }
   }
  })
  const q=s=>page.locator(s)
  const act=k=>q('#w-session [data-act="'+k+'"]').click()
  const submit=()=>q('dialog[open] footer [type=submit]').click()
  const state=t=>q('.am-state').filter({hasText:t}).waitFor()
  const changes=()=>page.evaluate(()=>testApp.changes)
  await page.goto(url)
  await q('[data-act="android-update"]').click()
  assert.equal(await page.evaluate(()=>window.testApp.checks),1)
  assert.equal(await q('#am-update').textContent(),'新版 0.3.18')
  await state('未连接')
  assert(await page.evaluate(()=>[document.documentElement,...document.querySelectorAll('button,[data-act]')].every(el=>getComputedStyle(el).webkitTapHighlightColor==='rgba(0, 0, 0, 0)')),'transparent touch overlay')
  await q('.am-tabs [data-act="android-tab:3"]').click()
  await q('.w-head h1').filter({hasText:'策略组'}).waitFor()
  await q('.am-tabs [data-act="android-tab:0"]').click()
  await q('[data-act="mode:2"]').click()
  await act('android-vpn')
  await q('dialog[open] [data-cancel]').first().click()
  assert.deepEqual(await page.evaluate(()=>testApp.requests),[])
  await page.evaluate(()=>testApp.fail=true)
  await act('android-vpn');await submit()
  await q('dialog[open] .w-error:visible').waitFor()
  assert.deepEqual(await changes(),[])
  await q('dialog[open] [data-cancel]').first().click()
  await page.evaluate(()=>testApp.fail=false)
  await act('android-vpn');await submit()
  await state('VPN 切换中')
  assert.deepEqual(await changes(),[true])
  await page.evaluate(()=>{testApp.state=0;infinResume()})
  await state('仅本机代理')
  await page.evaluate(()=>{const btn=document.querySelector('#w-session [data-act="android-vpn"]');btn.click();btn.click()})
  assert.deepEqual(await changes(),[true,true])
  await page.evaluate(()=>{testApp.state=2;infinResume()})
  await state('VPN 已连接')
  await q('.w-theme').click()
  await q('.am-scene .st-land[data-live=on]').first().waitFor({state:'attached'})
  for(const width of [320,360,390,600,820,980]){
   await page.setViewportSize({width,height:790})
   assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),'overflow '+width)
  }
  await act('android-disconnect');await state('仅本机代理')
  await act('stop');await submit();await state('未连接')
  assert.deepEqual(await changes(),[true,true,false])
  assert.deepEqual(await page.evaluate(()=>testApp.requests),['start','start','stop'])
  await page.evaluate(()=>testApp.seen=true)
  await act('android-vpn');await state('VPN 切换中')
  assert.equal(await q('dialog[open]').count(),0)
  assert.deepEqual(await changes(),[true,true,false,true])
  await page.evaluate(()=>{testApp.state=0;infinResume()})
  await state('仅本机代理')
  await act('stop');await submit();await state('未连接')
  await act('start');await submit();await state('仅本机代理')
  assert.deepEqual(await changes(),[true,true,false,true])
  await act('stop');await submit();await state('未连接')
  await page.setViewportSize({width:390,height:844})
  await page.evaluate(()=>{
   testApp.share='[Proxy]\nExample = socks5, 127.0.0.1, 32109\n[Proxy Group]\nManual = select, Example\n[Rule]\nDOMAIN,example.invalid,DIRECT\nFINAL,Manual'
   infinReceiveShare()
  })
  await submit();await q('#group-summary:visible').waitFor();await submit()
  await q('.w-head h1').filter({hasText:'策略组'}).waitFor()
  await q('.am-tabs [data-act="android-tab:0"]').click()
  await q('[data-act="mode:0"]').click()
  await act('start');await submit();await state('仅本机代理')
  assert.equal(await page.evaluate(()=>testApp.route.final),'Manual')
  await q('[data-act="mode:1"]').click()
  await act('android-vpn');await submit();await state('VPN 切换中')
  assert.equal(await page.evaluate(()=>testApp.route.final),'PROXY')
  assert.deepEqual(await page.evaluate(()=>testApp.route.rules),[])
  assert.equal(await page.evaluate(()=>testApp.vpnDomains),true)
  await page.evaluate(()=>{testApp.state=2;testApp.counters='1,1024,2048';infinResume()})
  await state('VPN 已连接')
  assert.match(await q('.am-totals').innerText(),/↓ 2\.00 KB.*↑ 1\.00 KB/)
  await page.waitForTimeout(350)
  await page.evaluate(()=>{testApp.counters='1,2048,4096';infinResume()})
  await q('.am-totals').filter({hasText:'4.00 KB'}).waitFor()
  assert(+await q('#am-stats strong').first().innerText()>0)
  assert.equal(await q('#am-issue').isVisible(),false)
  await page.evaluate(()=>{testApp.issue='QUIC timeout';testApp.path='已保护 · 已绑定底层网络';infinResume()})
  await q('#am-issue').filter({hasText:'近期网络错误 · QUIC timeout'}).waitFor()
  assert.match(await q('#am-issue').innerText(),/VPN 出站 · 已保护 · 已绑定底层网络/)
  await page.evaluate(()=>{testApp.issue='';infinResume()})
  await q('#am-issue').waitFor({state:'hidden'})
  await q('[data-act="mode:1"]').click()
  assert.equal(await q('#am-pending').isVisible(),false)
  await q('[data-act="mode:0"]').click()
  await q('#am-pending button').click()
  await q('dialog[open] [data-cancel]').first().click()
  assert.equal(await page.evaluate(()=>testApp.state),2)
  assert.equal(await page.evaluate(()=>testApp.route.final),'PROXY')
  await q('#am-pending button').click();await submit();await state('VPN 切换中')
  assert.equal(await page.evaluate(()=>testApp.route.final),'Manual')
  assert.equal(await page.evaluate(()=>testApp.vpnDomains),false)
  await page.evaluate(()=>{testApp.state=2;testApp.counters='2,0,0';infinResume()})
  await state('VPN 已连接')
  await q('[data-act="mode:1"]').click()
  await q('#am-pending button').click();await submit();await state('VPN 切换中')
  assert.equal(await page.evaluate(()=>testApp.route.final),'PROXY')
  assert.equal(await q('#am-pending').isVisible(),false)
  assert.deepEqual((await changes()).slice(-4),[false,true,false,true])
  console.log('PASS Android global exit, stale core, cancel, VPN reconnect, byte counters')
  assert.deepEqual(errors,[])
  console.log('PASS Android navigation, theme, layout, start failure, cancel, repeat, grant, disconnect, local-only mode')
 }finally{await browser.close()}
}
run().catch(e=>{console.error(e.stack);process.exitCode=1})

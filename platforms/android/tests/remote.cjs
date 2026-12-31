'use strict'
// Consume the Android build's workspace.html as is, with its CSP. The bridge
// below is the only backend. No Android device, VPN, web server or account.
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict')
const {chromium}=require('playwright-core')
if(!process.argv[2])throw Error('Pass the staged Android assets/workspace.html')
const read=file=>fs.readFileSync(file,'utf8').replace(/\r\n/g,'\n')
const html=read(process.argv[2])
for(const name of ['navigation.js','android.css']){
 assert.ok(html.includes(read(path.resolve(__dirname,'..',name)).trim()),'Stale Android assets: '+name)
}
assert.doesNotMatch(html,/命令行请固定 --port|保存将覆盖此浏览器上的已有工作区/)
assert.match(html,/不读取 SSID 或 BSSID/)
assert.match(html,/清除应用数据或卸载会删除本地副本/)
const nodes=Array.from({length:128},(_,i)=>'Edge'+String(i).padStart(3,'0')+' = socks5, 127.0.0.1, '+(30000+i))
const profile=['[Proxy]',...nodes,'[Proxy Group]','Manual = select, Edge000, Edge001',
 'SmartA = smart, Edge000, Edge001, Edge002','SmartB = smart, Edge002, Edge001',
 '[Rule]','DOMAIN,example.invalid,SmartB','FINAL,SmartA'].join('\n')

function backend(){
 window.probes=[]
 const held=[]
 window.resumeProbe=()=>held.splice(0).forEach(reply=>reply())
 window.NativeInfin={
  hasShare(){return !!window.shareProfile},
  takeShare(){const s=window.shareProfile;window.shareProfile=null;return s},
  vpnState(){return 0},
  request(id,wire){
   const {path,data}=JSON.parse(wire)
   const reply=x=>window.infinReply(id,btoa(JSON.stringify(x)))
   if(path==='fetch'){
    window.resumeImport=()=>reply({ok:true,text:'socks5://127.0.0.1:32109#LocalPreview'})
    return
   }
   const res={ok:true,running:false,available:true,version:'1.14.9',network:'offline',lines:[]}
   if(path==='probe'){
    if(data.stream)throw Error('Android requires one JSON response per request')
    window.probes.push([data.kind,...data.names])
    res.results=data.names.map(name=>({name,delay:54}))
    if(window.probes.length<=3){held.push(()=>reply(res));return}
   }
   setTimeout(()=>reply(res),path==='probe'?90:8)
  }
 }
}

async function check(browser,tv,width,height){
 const url='https://appassets.androidplatform.net/workspace'+(tv?'?tv=1':'')
 const context=await browser.newContext({viewport:{width,height},hasTouch:!tv,isMobile:!tv,serviceWorkers:'block'})
 const page=await context.newPage(),errors=[]
 page.setDefaultTimeout(5000)
 page.on('pageerror',e=>errors.push(e.message))
 page.on('console',msg=>{if(msg.type()==='error')errors.push(msg.text().slice(0,160))})
 await context.route('**/*',route=>{
  const req=route.request()
  if(req.isNavigationRequest()&&req.url()===url)return route.fulfill({body:html,contentType:'text/html; charset=utf-8'})
  errors.push('Blocked '+req.resourceType());return route.abort()
 })
 await page.addInitScript(backend)
 const $=selector=>page.locator(selector)
 const tick=()=>page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve()))))
 const inspect=()=>page.evaluate(()=>{
  const el=document.activeElement,r=el.getBoundingClientRect()
  const hit=document.elementFromPoint(r.left+r.width/2,r.top+r.height/2)
  return {
   target:el.dataset.act||el.name||el.id||el.getAttribute('aria-label')||el.textContent.trim().slice(0,18),
   visible:el!==document.body&&el.contains(hit),dialog:el.closest('dialog')?.querySelector('h2')?.textContent
  }
 })
 const step=async(key,want)=>{
  if(key==='back')assert.equal(await page.evaluate(()=>infinBack()),true)
  else if(key)await page.keyboard.press(({u:'ArrowUp',d:'ArrowDown',l:'ArrowLeft',r:'ArrowRight',ok:'Enter'})[key])
  await tick()
  const state=await inspect()
  if(want)assert.equal(state.target,want,key+' → '+JSON.stringify(state))
  assert.ok(state.visible,JSON.stringify(state))
  return state
 }
 const compact=!tv&&width<=870,home=compact?'menu':'goto:0'
 const go=async index=>{
  if(compact)await step('ok','goto:0')
  for(let j=1;j<=index;j++)await step('d','goto:'+j)
  await step('ok',compact?'menu':'goto:'+index)
  assert.equal(await $('.w-nav.current').getAttribute('data-act'),'goto:'+index)
  return step(compact?'d':'r')
 }
 try{
  await page.goto(url)
  await $('#w-session').filter({hasText:'1.14.9'}).waitFor()
  if(tv)await step(null,'goto:0')
  // Seed through the same share preview as Android. From overview onward
  // navigation is by arrows, Enter and the Activity's back callback only.
  await page.evaluate(text=>{window.shareProfile=text;window.infinReceiveShare()},profile)
  await $('dialog[open] [type=submit]').click()
  await $('#group-summary:visible').waitFor()
  await $('dialog[open] [type=submit]').click()
  await $('.w-head h1').filter({hasText:'策略组'}).waitFor()
  await page.waitForFunction(()=>!document.querySelector('dialog[open]'))
  assert.equal(await page.evaluate(()=>infinBack()),true)
  await tick()
  await step('d',home)
  if(compact){
   await step('ok','goto:0')
   await step('d','goto:1')
   await step('back','menu')
   assert.equal(await $('.w-root.open').count(),0)
  }

  let state=await go(3)
  for(let n=0;n<3&&state.target.startsWith('route-choice');n++)state=await step('d')
  const fold='smart-fold:gSmartA'
  assert.equal(state.target,fold)
  for(const expanded of ['false','true']){
   await step('ok',fold)
   assert.equal(await $('.w-sm-fold:focus').getAttribute('aria-expanded'),expanded)
  }
  if(width<=720)await step('d','smart-test:SmartA')
  else{await step('r','smart-use:SmartA');await step('r','smart-test:SmartA')}
  assert.equal((await step('ok','关闭')).dialog,'批量测试延迟')
  await step('back','smart-test:SmartA')
  assert.deepEqual(await page.evaluate(()=>probes),[])
  await step('ok','关闭')
  await step('d','取消')
  await step('r','开始测试')
  await step('ok','smart-test:SmartA')
  await page.waitForFunction(()=>probes.length===3)
  assert.deepEqual(await page.evaluate(()=>probes),[['delay','Edge000'],['delay','Edge001'],['delay','Edge002']])
  await step('r','smart-more:SmartA')
  await step('ok','关闭')
  await step('d','测延迟')
  await step('r','测 UDP')
  // Complete the batch while the menu is open. Its original trigger is
  // replaced by the refreshed panel before Android dispatches Back.
  await page.evaluate(()=>resumeProbe())
  await tick()
  assert.deepEqual(await page.evaluate(()=>[infinBack(),document.activeElement.dataset.act]),[true,'smart-more:SmartA'])
  await step(null,'smart-more:SmartA')
  await step('back',home)

  state=await go(1)
  for(let n=0;n<6&&!/^(pick|test|measure):0$/.test(state.target);n++)state=await step('d')
  if(state.target==='pick:0')await step('r','test:0')
  else if(state.target==='measure:0')await step('l','test:0')
  else assert.equal(state.target,'test:0')
  await step('ok','test:0')
  await $('[data-act="test:0"]').filter({hasText:'54 ms'}).waitFor()
  await step(null,'test:0')
  assert.deepEqual(await page.evaluate(()=>probes[3]),['delay','Edge000'])
  await step('r','measure:0')
  assert.equal((await step('ok','关闭')).dialog,'Edge000')
  await step('d','测延迟')
  await step('r','测 UDP')
  await step('back','measure:0')
  await step('l','test:0')
  await step('l','pick:0')
  for(let j=1;j<60;j++)await step('d','pick:'+j)
  assert.ok(await page.evaluate(()=>scrollY>innerHeight))
  await step('d','nodes-next')
  await step('ok','pick:60')
  if((await step('u')).target==='nodes-next')await step('l','nodes-prev')
  await step(null,'nodes-prev')
  await step('r','nodes-next')
  await step('ok','pick:120')
  for(let j=121;j<128;j++)await step('d','pick:'+j)
  await step('d','nodes-prev')
  await step('ok','pick:60')
  await step('back',home)

  assert.equal((await go(2)).target,'resources')
  for(const name of ['config-groups','all-refresh','import'])await step('r',name)
  assert.equal((await step('ok','关闭')).dialog,'导入订阅或节点')
  await step('d','label')
  await step('d','source')
  await page.keyboard.insertText('https://example.invalid/fake')
  await step('d','file')
  await step('d','subscriptionClient')
  await step('d','period')
  await step('d','single')
  for(const checked of [true,false]){
   await step('ok','single')
   assert.equal(await $('input[name=single]').isChecked(),checked)
  }
  for(let n=0;n<4&&(await inspect()).target!=='取消';n++)await step('d')
  await step('r','解析并预览')
  await page.keyboard.press('Enter')
  await $('dialog[open] form[data-busy]').waitFor()
  assert.equal(await page.evaluate(()=>infinBack()),true)
  assert.equal(await $('dialog[open] form[data-busy]').count(),1)
  await page.evaluate(()=>resumeImport())
  await $('#import-summary').filter({hasText:'LocalPreview'}).waitFor()
  await step(null,'确认导入')
  await step('back','import')
  assert.equal(await $('dialog[open]').count(),0)
  await step('back',home)
  if(!tv&&width===960){
   // A WebView survives tablet rotation. An open portrait drawer must
   // become the regular sidebar in landscape, with no hidden overlay.
   await step('d','goto:1')
   await step('ok','goto:1')
   await page.setViewportSize({width:620,height:960})
   await step(null,'menu')
   await step('ok','goto:1')
   await step('d','goto:2')
   await page.setViewportSize({width,height})
   await step(null,'goto:2')
   assert.equal(await $('.w-root.open').count(),0)
   await step('r')
   assert.equal(await $('.w-main :focus').count(),1)
   await step('back','goto:0')
  }
  if(tv&&width===640){
   // Reverse a scroll without leaving the sticky dialog header.
   await page.setViewportSize({width:600,height:288})
   for(let i=0;i<20&&(await inspect()).target!=='help';i++)await step('d')
   await step(null,'help')
   await step('ok','关闭')
   await step('d','关闭')
   assert.ok(await $('dialog[open]').evaluate(d=>d.scrollTop>0))
   await step('u','关闭')
   assert.equal(await $('dialog[open]').evaluate(d=>d.scrollTop),0)
   await step('back','help')
  }
  assert.equal(await page.evaluate(()=>infinBack()),false)
  assert.equal(await page.evaluate(()=>probes.length),4)
  assert.deepEqual(errors,[])
  console.log(tv?'TV':'Tablet',width+'×'+height,'pass')
 }catch(e){
  console.error(tv?'TV':'Tablet',width,height,await inspect(),errors)
  throw e
 }finally{await context.close()}
}
;(async()=>{
 const browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM,
  args:['--disable-background-networking','--disable-sync','--disable-component-update','--no-first-run','--host-resolver-rules=MAP * ~NOTFOUND']})
 try{
  for(const dims of [
   [true,640,360],[true,720,480],[true,960,360],[true,960,540],[true,1280,720],[true,1920,1080],
   [false,960,544],[false,768,1024],[false,600,920],[false,1024,768]
  ])await check(browser,...dims)
 }finally{await browser.close()}
})().catch(e=>{console.error(e.stack);process.exitCode=1})

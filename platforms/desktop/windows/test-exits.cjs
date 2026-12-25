// Windows WebView-compatible UI, synthetic workspace and strictly intercepted APIs.
// Run from the repository root after building host/infin.html.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core')
const hooks=`
window.seedExit=()=>{
 model=blank()
 const tags=['A','B','C']
 model.profiles=[{enabled:true,period:0,name:'Lab',format:'QA',url:'',nodes:tags.map((tag,k)=>({type:'socks',tag,server:'127.0.0.1',server_port:9001+k,version:'5'}))}]
 model.picked='A'
 model.groups=InfinGroups.parseConfig('[Proxy Group]\\nS = smart, include-all-proxies=true\\nPath = chain, A, S',tags)
 model.policy.final='S'
 render()
}
window.refreshHero=()=>{
 const before=studioHead
 try{
  studioHead=()=>({eye:'Q',title:'long-name-'.repeat(9)+performance.now(),detail:'new result'})
  studioSync()
 }finally{studioHead=before}
}
window.exitPlan=()=>selectionPlan()
window.exitIdle=()=>!studioJob&&!busy&&!deskSaving&&!pane.pending&&!document.querySelector('dialog[open]')
`
const body=fs.readFileSync('host/infin.html','utf8').replace('return {active,init}',hooks+'return {active,init}')
async function test(browser){
 const ctx=await browser.newContext({viewport:{width:1080,height:780},serviceWorkers:'block'})
 const page=await ctx.newPage()
 await page.addInitScript(()=>{window.infinInline=true;window.infinNativeWindows=true})
 const url='http://127.0.0.1:34209/?desktop=1#token='+'ab'.repeat(32)
 const stat={ok:true,running:false,pid:0,available:true,enhanced:true,version:'1.14.9',port:2080,systemProxy:false,tun:false}
 let record=null,actions=[],status=[],errors=[],checked=0
 page.on('pageerror',err=>errors.push(err.message))
 page.setDefaultTimeout(4500)
 await ctx.route('**/*',async route=>{
  const r=route.request(),u=new URL(r.url())
  if(u.origin!==new URL(url).origin){errors.push('non-local request');return route.abort()}
  const reply=json=>route.fulfill({json})
  const data=r.method()==='POST'?r.postDataJSON():null
  switch(u.pathname){
  case '/':return route.fulfill({contentType:'text/html; charset=utf-8',body})
  case '/favicon.ico':return route.fulfill({status:204})
  case '/api/desktop/state':
   if(data)record=data.record
   return reply({ok:true,record,appliedPid:stat.pid})
  case '/api/desktop/app-update':return reply({ok:true,phase:'idle',current:'0.3.18',automatic:false})
  case '/api/desktop/tun-service':return reply({ok:true,installed:true,elevated:false,ready:true})
  case '/api/desktop/apply':
   actions.push(data.allowTun?'tun':'system'); record=data.record
   Object.assign(stat,{running:true,pid:2000+actions.length,systemProxy:data.allowSystemProxy,tun:data.allowTun})
   return reply(stat)
  case '/api/stop':actions.push('stop');Object.assign(stat,{running:false,pid:0,systemProxy:false,tun:false});return reply(stat)
  case '/api/status':return reply(stat)
  case '/api/smart':if(data.action==='exit-recheck')checked++;return reply({ok:true})
  case '/api/strategies':
   status=(record?.runtime?.plans||[]).map(p=>({tag:p.tag,type:p.type,members:p.outbounds.map(name=>({name,exit:p.tag==='Path'?{v4:{country:'HK',eligible:true},v6:{country:'',eligible:false,reason:'检测失败或超时'},eligible:true,family:'仅 IPv4'}:{v4:{country:'US',reason:'在黑名单内'},v6:{country:'CN',reason:'在黑名单内'},eligible:false,family:'无合格出口'}})),sites:[],decisions:[],avoided:[]}))
   return reply({ok:true,groups:status})
  case '/api/connections':case '/api/proxies':case '/api/logs':return reply({ok:true,connections:[],proxies:{},logs:[],downloadTotal:0,uploadTotal:0})
  default:errors.push(u.pathname);return route.abort()
  }
 })
 const idle=()=>page.waitForFunction(()=>window.exitIdle?.())
 const click=async selector=>{
  const b=page.locator(selector).first()
  await b.waitFor()
  await b.click()
  await idle()
 }
 const whilePolling=async selector=>{
  const locator=page.locator(selector)
  await locator.waitFor()
  const pos=await locator.boundingBox()
  await page.mouse.move(pos.x+30,pos.y+pos.height/2)
  await page.mouse.down()
  assert(await page.evaluate(s=>{
   const before=document.querySelector(s)
   for(let i=0;i<5;i++)window.refreshHero()
   return before.isConnected&&document.querySelector(s)===before&&!before.disabled
  },selector))
  await page.mouse.up()
  await idle()
 }
 const submit=async()=>{
  await page.locator('dialog[open] footer [type=submit]').click()
  await idle()
 }
 try{
  await page.goto(url)
  await page.waitForFunction(()=>!!document.querySelector('.st-top'))
  await page.evaluate(()=>window.seedExit())
  for(let cycle=0;cycle<2;cycle++){
   await whilePolling('.st-switch[data-act=st-system]')
   await whilePolling('.st-switch[data-act=st-tun]')
   await whilePolling('.st-switch[data-act=st-tun]')
   await whilePolling('.st-location')
   await page.locator('[data-act=sg-exit]').waitFor()
   await click('.st-top nav [data-act="goto:0"]')
   await page.evaluate(()=>{window.infinVisible(false);window.infinVisible(true)})
  }
  assert.deepEqual(actions,['system','tun','stop','system','tun','stop'])
  await whilePolling('.st-location')
  await page.locator('[data-act=sg-exit]').click()
  const editor=page.locator('dialog[open] .ig-exit')
  await editor.locator('select').selectOption('混合')
  const set=async(panel,term,code)=>{
   const section=editor.locator('.ig-regions').nth(panel)
   await section.locator('input').fill(term)
   await section.locator('.ig-options button').filter({hasText:new RegExp('^'+code+' ')}).click()
  }
  await set(0,'香港','HK');await set(0,'Japan','JP');await set(1,'US','US');await set(1,'CN','CN')
  await submit()
  await page.locator('[data-act=sg-chain]').click()
  await page.locator('dialog[open] select[name=chain]').selectOption('1')
  await editor.locator('select').selectOption('黑名单');await set(1,'jp','JP')
  await submit()
  await page.reload()
  await page.locator('.st-location').waitFor()
  const plans=await page.evaluate(()=>window.exitPlan())
  assert.deepEqual(plans[0].includeExitCountries,['HK','JP'])
  assert.deepEqual(plans[0].excludeExitCountries,['US','CN'])
  assert.deepEqual(plans[1].excludeExitCountries,['JP','US','CN'])
  assert.deepEqual(plans[1].exitSources,['B','C'])
  await whilePolling('.st-switch[data-act=st-system]')
  await whilePolling('.st-location')
  if(process.env.INFIN_QA)fs.writeFileSync(require('node:path').join(process.env.INFIN_QA,'synthetic-record.json'),JSON.stringify(record))
  await page.locator('.sg-exit summary').filter({hasText:'无合格出口'}).click()
  await click('.sg-exit [data-act="sg-recheck:0"]')
  assert.equal(checked,1)
  await click('.sg-tabs button:has-text("Path")')
  await page.locator('.sg-exit summary').click()
  assert((await page.locator('.sg-exit').innerText()).includes('A → B'))
  assert.match(await page.locator('.sg-exit').innerText(),/仅 IPv4 · IPv4 HK · 通过.*IPv6 未知 · 检测失败或超时/)
  assert.deepEqual(errors,[])
  console.log('Windows mock: repeated system / TUN / stop, tab transitions, background, concurrent hero refresh, edits, search, reload, chain status and recheck passed')
 }catch(err){
  console.error('Diagnostic',errors,actions,await page.locator('.w-error,.st-network-error,#toast').allTextContents(),await page.evaluate(()=>[document.querySelector('article')?.dataset.st,document.querySelector('.st-copy')?.innerText]))
  throw err
 }finally{await ctx.close()}
}
;(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROMIUM,headless:true,args:['--disable-background-networking']})
 try{await test(browser)}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})

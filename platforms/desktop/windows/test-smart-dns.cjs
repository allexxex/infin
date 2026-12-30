// Synthetic Windows WebView workspace. No user profile, TUN, or live network.
// From the repo root after building host/infin.html:
// node platforms/desktop/windows/test-smart-dns.cjs
const assert=require('node:assert/strict')
const fs=require('node:fs')
const path=require('node:path')
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core')
const seed=`
window.seedDNS=()=>{
 model=blank()
 model.profiles=[{enabled:true,period:0,name:'DNS Lab',format:'QA',url:'',nodes:[{type:'socks',tag:'Local fixture',server:'127.0.0.1',server_port:19001,version:'5'}]}]
 model.picked='Local fixture'
 model.policy.tunDomains=false
 model.policy.rules=[{enabled:true,type:'domain_suffix',value:'example.cn',target:'DIRECT'},{enabled:true,type:'domain_suffix',value:'example.org',target:'PROXY'}]
 render()
}
window.dnsIdle=()=>!studioJob&&!busy&&!deskSaving&&!pane.pending&&!document.querySelector('dialog[open]')
window.dnsUpgrade=overrides=>{
 const previous=JSON.parse(JSON.stringify(model))
 delete previous.policy.smartDNS
 Object.assign(previous.policy,overrides)
 return validateProfile(previous).policy.smartDNS
}
`
const html=fs.readFileSync('host/infin.html','utf8').replace('return {active,init}',seed+'return {active,init}')
assert.ok(html.includes('dns-leak')&&html.includes('window.seedDNS'),'Run node build.cjs and copy infin.html into host/ first.')

const url='http://127.0.0.1:34209/?desktop=1#token='+'03'.repeat(32)
const origin=new URL(url).origin
const checks=(a,b,resolver='virtual')=>[a,b].map((state,i)=>({
 type:i?'AAAA':'A',state,resolver,
 ...(['match','mismatch','inconclusive'].includes(state)?{lease:i?'2001:2::2':'198.18.0.2',restored:true,system:state==='match'?'same':state==='mismatch'?'different':'error'}:{})
}))
async function test(browser){
 const ctx=await browser.newContext({viewport:{width:1080,height:780},serviceWorkers:'block',locale:'zh-CN'})
 const page=await ctx.newPage()
 await page.addInitScript(()=>{window.infinInline=true;window.infinNativeWindows=true})
 const status={ok:true,available:true,enhanced:true,running:false,pid:0,tun:false,systemProxy:false,port:2080,version:'1.14.9'}
 const probes=[],errors=[],writes=[]
 let record=null,response
 page.setDefaultTimeout(6000)
 page.on('pageerror',err=>errors.push(err.message))
 await ctx.route('**/*',async route=>{
  const req=route.request(),u=new URL(req.url())
  if(u.origin!==origin){errors.push('non-local request');return route.abort()}
  const body=req.method()==='POST'?req.postDataJSON():null
  const reply=json=>route.fulfill({json})
  switch(u.pathname){
  case '/':return route.fulfill({contentType:'text/html; charset=utf-8',body:html})
  case '/favicon.ico':return route.fulfill({status:204})
  case '/api/status':return reply(status)
  case '/api/desktop/state':
   if(body){record=body.record;writes.push(record)}
   return reply({ok:true,record,appliedPid:status.pid})
  case '/api/desktop/app-update':return reply({ok:true,phase:'idle',current:'0.3.22',automatic:false})
  case '/api/desktop/tun-service':return reply({ok:true,installed:true,elevated:false,ready:true})
  case '/api/desktop/apply':
   record=body.record
   Object.assign(status,{running:true,pid:12001,tun:body.allowTun,systemProxy:body.allowSystemProxy})
   return reply(status)
  case '/api/connections':case '/api/proxies':case '/api/logs':case '/api/strategies':
   return reply({ok:true,connections:[],proxies:{},logs:[],groups:[],downloadTotal:0,uploadTotal:0})
  case '/api/dns-check':
   probes.push(body)
   return reply({ok:true,kind:'leak',name:'infin-0123456789abcdefabcd.'+body.name,ms:24,...response})
  default:errors.push(u.pathname);return route.abort()
  }
 })
 const idle=()=>page.waitForFunction(()=>window.dnsIdle?.())
 const click=async s=>{await page.locator(s).first().click();await idle()}
 const home=()=>click('.st-logo')
 const dns=()=>click('.st-bottom [data-act="goto:6"]')
 const network=()=>click('.st-gear')
 const save=async()=>{
  const before=writes.length
  await click('#w-policy .ip-actions .ip-main')
  assert.ok(writes.length>before,'Save did not write a record')
 }
 const smart=page.getByRole('checkbox',{name:'智能 DNS 分流',exact:true})
 const byTitle=t=>page.locator('label.ip-field').filter({has:page.locator('.ip-key').filter({hasText:t})})
 const defaults=byTitle('默认解析').locator('select')
 const resolver=byTitle('服务器地址').locator('input')
 const snap=async file=>{
  if(!process.env.INFIN_QA)return
  await page.screenshot({path:path.join(process.env.INFIN_QA,file),animations:'disabled'})
 }
 const visible=async el=>{
  await el.scrollIntoViewIfNeeded()
  const r=await el.boundingBox(),v=page.viewportSize()
  assert.ok(r&&r.x>=0&&r.y>=0&&r.x+r.width<=v.width+1&&r.y+r.height<=v.height+1,JSON.stringify({r,v}))
  assert.ok(await el.evaluate(box=>{const r=box.getBoundingClientRect();return box.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2))}))
 }
 const checkNetwork=async enabled=>{
  await network()
  for(const label of ['接管系统 DNS','TUN 域名分流']){
   const setting=byTitle(label).locator('.ip-switch')
   assert.equal(await setting.isChecked(),enabled,label)
   assert.equal(await setting.isDisabled(),enabled,label)
  }
  await home()
 }
 try{
  await page.goto(url)
  await page.locator('.st-top').waitFor()
  await page.evaluate(()=>window.seedDNS())
  await idle()
  assert.deepEqual(await page.evaluate(()=>[
   window.dnsUpgrade({}),window.dnsUpgrade({smartDNS:false}),
   window.dnsUpgrade({dnsType:'https',dnsAddress:'https://dns.example.org/dns-query'}),
   window.dnsUpgrade({dnsSystemSuffixes:'lab.example.org'})
  ]),[true,false,false,false])
  assert.match(await page.locator('.st-bottom').innerText(),/智能分流/)
  await checkNetwork(true)
  await dns()
  assert.ok(await smart.isChecked())
  assert.ok(await defaults.isHidden())
  assert.match(await page.locator('.ip-dns-summary').innerText(),/直连[\s\S]*代理[\s\S]*拒绝/)
  await snap('smart-dns-settings.png')
  await smart.uncheck()
  assert.ok(await page.locator('.ip-dns-summary').isHidden())
  await defaults.selectOption('https')
  await resolver.fill('https://dns.example.org/dns-query')
  await save()
  assert.equal(record.model.policy.smartDNS,false)
  assert.equal(record.runtime.config.dns.final,'custom')
  assert.ok(record.routes.every(r=>!r.infin_mode_dns))
  await page.reload()
  await page.locator('.st-top').waitFor()
  await home()
  await checkNetwork(false)
  await dns()
  assert.ok(!await smart.isChecked())
  assert.equal(await resolver.inputValue(),'https://dns.example.org/dns-query')
  await smart.check()
  await save()
  assert.equal(record.model.policy.smartDNS,true)
  assert.equal(record.model.policy.dnsAddress,'https://dns.example.org/dns-query')
  assert.ok(record.routes.every(r=>r.infin_mode_dns&&r.infin_smart_dns))
  assert.ok(record.runtime.config.route.rules.some(r=>r.action==='hijack-dns'&&r.port[0]===53))
  await home()
  await checkNetwork(true)
  await click('.st-switch[data-act="st-tun"]')
  assert.equal(status.tun,true)
  assert.equal(record.runtime.config.inbounds.find(i=>i.type==='tun')?.dns_mode,'hijack')
  assert.equal(record.model.policy.tunDNS,false,'Manual setting must stay unchanged')
  await dns()
  await smart.uncheck()
  assert.equal(await defaults.inputValue(),'https')
  assert.equal(await resolver.inputValue(),'https://dns.example.org/dns-query')
  await smart.check()
  const leak=page.locator('[data-act="dns-leak"]')
  await visible(leak)
  await leak.click()
  const modal=page.locator('dialog[open]')
  const select=modal.locator('[name="suffix"]'),submit=modal.locator('[type="submit"]'),report=modal.locator('[data-report]')
  await select.waitFor()
  assert.equal(probes.length,0)
  assert.match(await modal.innerText(),/加密 DNS/)
  const run=async(rows,expected,tun=true)=>{
   response={checks:rows,tun}
   const before=probes.length
   await visible(submit)
   await submit.click()
   await report.getByText(expected).first().waitFor()
   await modal.locator('form:not([data-busy])').waitFor()
   assert.equal(probes.length,before+1)
   assert.deepEqual(probes.at(-1),{kind:'leak',name:await select.inputValue()})
   assert.equal(await submit.innerText(),'重新检测')
   assert.equal(await report.locator('.w-split').count(),2)
  }
  await run(checks('match','match'),/本次系统 A 和 AAAA 查询均命中/)
  assert.match(await modal.innerText(),/IPv4 也能查询 AAAA 记录。结果匹配不代表节点支持 IPv6/)
  assert.match(await report.innerText(),/198\.18\.0\.2[\s\S]*2001:2::2/)
  await snap('smart-dns-match-mock.png')
  await select.selectOption('github.com')
  assert.equal(await report.innerText(),'')
  await run(checks('match','mismatch'),/有绕过风险/)
  assert.equal(await report.locator('.w-bad').count(),1)
  await run(checks('not-virtual','not-virtual','system'),/存在泄露风险/)
  await select.selectOption('google.com')
  await run(checks('match','inconclusive'),/A 记录已匹配，AAAA 记录未能验证/)
  assert.match(await report.innerText(),/系统查询失败，请重试/)
  assert.doesNotMatch(await report.innerText(),/智能 DNS 分流|测试后缀|泄露风险|绕过风险/)
  const empty=checks('inconclusive','match')
  empty[0].system='empty'
  await run(empty,/AAAA 记录已匹配，A 记录未能验证/)
  assert.match(await report.innerText(),/系统未返回此类记录/)
  assert.doesNotMatch(await report.innerText(),/智能 DNS 分流|测试后缀|泄露风险|绕过风险/)
  await run(checks('match','match'),/TUN 未开启/,false)
  await run(checks('blocked','blocked',''),/内核拒绝查询/)
  await run(checks('not-restored','core-error'),/虚拟地址未确认还原/)
  await page.setViewportSize({width:760,height:530})
  await run(checks('match','mismatch'),/有绕过风险/)
  await visible(submit)
  await visible(modal.locator('footer [data-cancel]'))
  assert.ok(await modal.evaluate(d=>d.scrollWidth<=d.clientWidth+1))
  await snap('smart-dns-risk-compact-mock.png')
  await modal.locator('footer [data-cancel]').click()
  await idle()
  await visible(leak)
  await visible(page.locator('#w-policy .ip-actions .ip-main'))
  assert.deepEqual(errors,[])
  console.log('DNS UI passed. Synthetic workspace, smart/manual persistence, TUN linkage, manual DoH preservation, '+probes.length+' explicit checks, compact layout.')
 } catch(e){
  console.error('Diagnostics',errors,await page.locator('.w-error,.ip-warn,.st-network-error,#toast').allTextContents())
  await snap('smart-dns-ui-failure.png')
  throw e
 } finally {await ctx.close()}
}
;(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROMIUM,headless:true,args:['--disable-background-networking','--disable-sync','--no-first-run']})
 try{await test(browser)}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})

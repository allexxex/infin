'use strict'
// Supply the stage-web.cjs result as the sole argument. All traffic is mocked.
// Keep one browser context across reloads, like a profile surviving an APK update.
const fs=require('node:fs'),assert=require('node:assert/strict')
const {chromium}=require('playwright-core')
const html=fs.readFileSync(process.argv[2],'utf8')
const origin='https://appassets.androidplatform.net/workspace'
const profile=['[Proxy]','SampleA = socks5, 127.0.0.1, 34560','SampleB = socks5, 127.0.0.1, 34561','[Proxy Group]','Pick = select, SampleB, SampleA','One = smart, SampleA, SampleB','Two = smart, SampleB, SampleA','[Rule]','DOMAIN,site.invalid,Two','FINAL,One'].join('\n')

async function run(browser) {
 const ctx=await browser.newContext({viewport:{width:960,height:640},isMobile:true,hasTouch:true,serviceWorkers:'block'})
 const page=await ctx.newPage(),errors=[]
 page.setDefaultTimeout(10000)
 page.on('pageerror',e=>errors.push(e.message))
 await ctx.route('**/*',route=>{
  if(route.request().url()===origin&&route.request().isNavigationRequest())return route.fulfill({body:html,contentType:'text/html; charset=utf-8'})
  errors.push('unexpected navigation');return route.abort()
 })
 await page.addInitScript(()=>{
  window.NativeInfin={
   // Simulated native key store for this test-only origin, surviving reload.
   rememberWorkspace(s,k){
    if(window.rejectKey)return false
    window.name=JSON.stringify({s,k})
    return true
   },
   loadWorkspaceKey(s){
    if(!window.name)return null
    const record=JSON.parse(window.name)
    return s===record.s?record.k:''
   },
   forgetWorkspaceKey(){window.name='';return true},
   vpnState(){return 0}, hasShare(){return Boolean(window.incoming)},takeShare(){const s=window.incoming;window.incoming=null;return s},
   request(id,wire){
    if(['start','fetch','probe','stop'].includes(JSON.parse(wire).path))throw Error('unexpected network operation')
    setTimeout(()=>infinReply(id,btoa(JSON.stringify({ok:true,available:true,running:false,version:'1.14.9',network:'test',lines:[]}))),5)
   }
  }
 })
 const q=s=>page.locator(s)
 const act=id=>q('[data-act="'+id+'"]:visible').first().click()
 const submit=()=>q('dialog[open] [type=submit]').last().click()
 const password='fixture-key-'+Date.now()
 const encrypted=()=>page.evaluate(()=>localStorage.getItem('infin.workspace.v1'))
 await page.goto(origin)
 await q('#w-session').waitFor()
 await page.evaluate(text=>{window.incoming=text;window.infinReceiveShare()},profile)
 await submit()
 await q('#group-summary:visible').waitFor()
 await submit()
 await q('.w-head h1').filter({hasText:'策略组'}).waitFor()
 await act('goto:10');await act('enable')
 assert.equal(await q('dialog [name=rememberDevice]').isChecked(),false)
 await q('dialog [name=pass]').fill(password)
 await q('dialog [name=repeat]').fill(password)
 await submit()
 await q('[data-act=lock]').waitFor()
 const saved=await encrypted()
 assert.ok(saved&&saved.length>150&&!saved.includes('SampleB'))
 await page.setViewportSize({width:360,height:720})
 await page.reload()
 const unlock=q('.w-unlock [data-act=unlock]')
 await unlock.waitFor()
 assert.ok(await unlock.evaluate(e=>{const r=e.getBoundingClientRect();return r.bottom<innerHeight&&r.right<=innerWidth&&r.left>=0}))
 await unlock.click()
 await q('dialog [name=pass]').fill('incorrect-test')
 await submit()
 await q('dialog .w-error:visible').waitFor()
 assert.equal(await encrypted(),saved)
 await q('dialog [data-cancel]').first().click()
 await page.reload()
 await unlock.waitFor()
 assert.ok(!(await q('#app').innerText()).includes('SampleA'))
 await page.setViewportSize({width:960,height:640})
 await act('goto:10')
 assert.equal(await q('[data-act=enable]').count(),0)
 assert.equal(await encrypted(),saved)
 await act('goto:0')
 await unlock.click()
 await q('dialog [name=rememberDevice]').check()
 await q('dialog [name=pass]').fill(password)
 await submit()
 await q('dialog[open]').waitFor({state:'detached'})
 assert.equal(await unlock.count(),0)
 const auto=()=>q('.am-vault').filter({hasText:'自动解锁已开启'}).waitFor()
 await auto()
 assert.ok(await page.evaluate(p=>!JSON.stringify(localStorage).includes(p)&&!JSON.stringify(localStorage).includes(JSON.parse(window.name).k),password))
 await page.reload();await auto()
 const reloaded=await encrypted()
 await page.reload();await auto()
 assert.equal(await encrypted(),reloaded)
 await act('goto:3')
 for (const group of ['One','Two','SampleA','SampleB'])await q('#app').getByText(group,{exact:true}).filter({visible:true}).first().waitFor()
 await act('goto:10');await act('android-auto-unlock')
 assert.equal(await page.evaluate(()=>window.name),'')
 await page.reload();await unlock.waitFor()
 const manual=async(pass,remember=false)=>{
  await unlock.click()
  await q('dialog [name=pass]').fill(pass)
  if(remember)await q('dialog [name=rememberDevice]').check()
  await submit()
  await q('dialog[open]').waitFor({state:'detached'})
 }
 await manual(password)
 await act('goto:10');await act('android-auto-unlock')
 await q('dialog [name=pass]').fill('wrong-test-password');await submit()
 await q('dialog .w-error:visible').waitFor()
 assert.equal(await page.evaluate(()=>window.name),'')
 await q('dialog [name=pass]').fill(password);await submit()
 await q('dialog[open]').waitFor({state:'detached'})
 await page.reload();await auto()
 const intact=await encrypted()
 await page.evaluate(()=>{window.name=JSON.stringify({...JSON.parse(window.name),k:btoa('x'.repeat(32))})})
 await page.reload();await unlock.waitFor()
 assert.match(await q('.w-unlock').innerText(),/自动解锁失败/)
 assert.equal(await encrypted(),intact)
 await manual(password,true);await auto()
 await act('goto:10');await act('lock');await unlock.waitFor()
 assert.equal(await page.evaluate(()=>window.name),'')
 await page.reload();await unlock.waitFor()
 await page.evaluate(()=>window.rejectKey=true)
 await manual(password,true)
 assert.equal(await page.evaluate(()=>window.name),'')
 await page.reload();await unlock.waitFor()
 await manual(password,true);await auto()
 await act('goto:10');await act('enable')
 const newPass=password+'-new'
 await q('dialog [name=pass]').fill(newPass)
 await q('dialog [name=repeat]').fill(newPass)
 await submit();await q('dialog[open]').waitFor({state:'detached'})
 assert.equal(await page.evaluate(()=>window.name),'')
 await page.reload();await unlock.waitFor()
 await manual(newPass,true);await auto()
 await act('goto:10');await act('backup')
 assert.equal(await q('dialog [name=rememberDevice]').count(),0)
 await q('dialog [data-cancel]').first().click()
 await act('forget');await submit()
 await q('dialog[open]').waitFor({state:'detached'})
 assert.equal(await page.evaluate(()=>window.name),'')
 assert.equal(await encrypted(),null)
 assert.deepEqual(errors,[])
 await ctx.close()
 console.log('PASS Android vault · opt-in / reload / disable / wrong password / key failure / manual lock / password rotation / backup isolation / forget')
}
;(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROMIUM,headless:true,args:['--disable-background-networking']})
 try{await run(browser)}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})

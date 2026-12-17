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
 await q('dialog [name=pass]').fill(password)
 await submit()
 await q('dialog[open]').waitFor({state:'detached'})
 assert.equal(await unlock.count(),0)
 await act('goto:3')
 for (const group of ['One','Two','SampleA','SampleB'])await q('#app').getByText(group,{exact:true}).filter({visible:true}).first().waitFor()
 await act('goto:10');await act('lock')
 await unlock.waitFor()
 assert.deepEqual(errors,[])
 await ctx.close()
 console.log('PASS Android vault · same storage after reload / cancelled wrong password / no overwrite / mobile unlock / two Smart groups / re-lock')
}
;(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROMIUM,headless:true,args:['--disable-background-networking']})
 try{await run(browser)}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})

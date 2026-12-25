// Isolated UI regression for the Linux and macOS desktop renderers.
// Run from the repository with PLAYWRIGHT_CORE and CHROMIUM set to local paths.
// All requests are fulfilled in memory. No controller, core or real profile is used.
const fs=require('node:fs'),assert=require('node:assert/strict'),{execFileSync}=require('node:child_process')
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core')
const html=fs.readFileSync('host/infin.html','utf8')
const old=execFileSync('git',['show','v0.2.4:host/infin.html'],{encoding:'utf8',maxBuffer:4<<20})
const config=fs.readFileSync('docs/web-import.conf','utf8')
const url='http://127.0.0.1:31989/?desktop=1#token='+'ba'.repeat(32)
const seed="window.seed=async()=>{model={...blank(),picked:'old-node',system:true,profiles:[{name:'old-subscription',url:'',enabled:true,format:'QA',period:0,nodes:[{type:'socks',tag:'old-node',server:'192.0.2.7',server_port:8080,version:'5'}]}]};await save();return deskReady()&&!deskWriteError};"
const v2=old.replace('return {active,init}',seed+'return {active,init}')
assert.notEqual(v2,old)
async function test(browser,platform){
 const ctx=await browser.newContext({viewport:{width:1060,height:780},serviceWorkers:'block',colorScheme:'light'})
 const page=await ctx.newPage(),errors=[],blocked=[],starts=[]
 page.on('pageerror',e=>errors.push(e.message.slice(0,155)))
 page.setDefaultTimeout(5000)
 let body=v2,reads=0
 const stat={ok:true,available:true,enhanced:true,running:false,pid:0,systemProxy:false,tun:false,version:'1.14.9',port:2080,uptime:0}
 await ctx.route('**/*',async r=>{
   const u=new URL(r.request().url()),path=u.pathname
   if(u.origin===new URL(url).origin){
    if(path==='/')return r.fulfill({contentType:'text/html; charset=utf-8',body})
    if(path==='/favicon.ico')return r.fulfill({status:204})
    if(path==='/api/fetch'){reads++;return r.fulfill({json:{ok:true,text:config}})}
    if(path==='/api/start'){
      const payload=r.request().postDataJSON()
      starts.push([payload.allowSystemProxy,payload.allowTun])
      Object.assign(stat,{running:true,pid:100+starts.length,systemProxy:!!payload.allowSystemProxy,tun:!!payload.allowTun})
    }
    if(path==='/api/stop')Object.assign(stat,{running:false,pid:0,systemProxy:false,tun:false})
    if(['/api/status','/api/start','/api/stop'].includes(path))return r.fulfill({json:stat})
    if(['/api/check','/api/strategies','/api/proxies','/api/connections','/api/logs'].includes(path))return r.fulfill({json:{ok:true,connections:[],strategies:[],proxies:{},logs:[]}})
   }
   blocked.push(path.slice(0,52));await r.abort()
 })
 await ctx.addInitScript(key=>document.addEventListener('DOMContentLoaded',()=>{document.documentElement.dataset[key]='1'},{once:true,capture:true}),platform)
 const call=action=>page.locator('#app [data-act="'+action+'"]:visible').first().click()
 const submit=()=>page.locator('dialog[open] footer button[type="submit"]').click()
 const visit=async n=>{
   await page.waitForFunction(()=>window.infinDesktop?.canChange())
   assert.equal(await page.evaluate(i=>window.infinDesktop.go(i),n),true)
   await page.locator('article[data-st="'+n+'"]').waitFor({state:'attached'})
 }
 const ready=()=>page.waitForFunction(()=>window.infinDesktop?.state()==='stopped'&&!!document.querySelector('#app .st-top'))
 const reload=async()=>{await page.reload();await ready()}
 try{
   await page.goto(url)
   await page.locator('.w-side').waitFor({state:'attached'})
   assert(await page.evaluate(()=>window.seed()))
   body=html
   await reload()
   await visit(2)
   assert((await page.locator('article').innerText()).includes('old-subscription'))
   console.log(platform,'0.2.4 IndexedDB encrypted profile loaded')
   await visit(0)
   const bg=()=>page.evaluate(()=>getComputedStyle(document.body).backgroundColor)
   const light=await bg()
   await call('theme');await page.waitForTimeout(480)
   assert.notEqual(await bg(),light)
   await reload()
   assert(await page.locator('body').evaluate(x=>x.classList.contains('dark')))
   await call('theme');await page.waitForTimeout(480);assert.equal(await bg(),light)
   assert.equal(await page.locator('[data-act="st-share"],.st-update-link').count(),0)
   assert.equal(await page.evaluate(()=>window.infinDesktop.go(1)),false)
   for(const n of [3,4,5,7,6,8,10,11,9,0])await visit(n)
   assert(await page.evaluate(()=>window.infinDesktop.start()))
   await page.waitForFunction(()=>window.infinDesktop.state()==='running'&&!!document.querySelector('[data-scene="home/on"]'))
   assert.deepEqual(starts,[[false,false]])
   await call('stop');await ready()
   await call('st-system');await page.waitForFunction(()=>window.infinDesktop.state()==='running')
   await call('st-system');await ready()
   await call('st-tun');await page.waitForFunction(()=>window.infinDesktop.state()==='running')
   await call('st-tun');await ready()
   assert.deepEqual(starts,[[false,false],[true,false],[false,true]])
   console.log(platform,'navigation, local-only menu start, simulated system/TUN switches, palette and theme persistence OK')
   await visit(2)
   for(const cancel of [true,false]){
    if(cancel){
     assert.equal(await page.evaluate(()=>window.infinDesktop.importLink("infin://import?url=https%3A%2F%2Fexample.org%2Fteam.conf&name=Team")),true)
    }else{
     await call('sub-web')
     assert.equal(await page.locator('[data-web-toggle]').count(),0)
     await page.fill('dialog[open] input[name=source]','infin://import?url=https%3A%2F%2Fexample.org%2Fteam.conf&name=Team')
     await submit()
    }
    await page.getByRole('heading',{name:'导入到 infin',exact:true}).waitFor()
    assert.equal(await page.evaluate(()=>window.infinDesktop.go(0)),false)
    assert.equal(reads,0)
    if(cancel){await page.locator('dialog[open] .w-title [data-cancel]').click();continue}
    await submit()
    await page.getByRole('heading',{name:'确认导入',exact:true}).waitFor()
    assert.equal(reads,1)
    assert.equal(await page.isChecked('dialog[open] input[name=dns]'),true)
    if(platform==='infinMac')await page.uncheck('dialog[open] input[name=dns]')
    await submit()
    await page.waitForFunction(()=>!document.querySelector('dialog[open]')&&window.infinDesktop.canChange())
   }
   await reload()
   assert.equal((await page.locator('[data-act="goto:6"]').first().innerText()).includes('配置覆盖'),platform==='infinLinux')
   await visit(2);assert((await page.locator('article').innerText()).includes('old-subscription'))
   await visit(3);assert((await page.locator('article').innerText()).includes('Relay'))
   assert.equal(reads,1);assert.equal(starts.length,3)
   assert.deepEqual(blocked,[]);assert.deepEqual(errors,[])
   console.log(platform,'web import cancel, preview, chain, DNS selection and profile reload OK')
 }catch(err){
   console.error('Error summary:',errors,blocked,await page.locator('dialog[open] .w-error').allTextContents(),await page.evaluate(()=>[document.title,window.infinDesktop?.state(),document.querySelector("article")?.dataset.st]))
   throw err
 }finally{await ctx.close()}
}
;(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROMIUM,headless:true,args:['--disable-background-networking']})
 try{for(const platform of ['infinLinux','infinMac'])await test(browser,platform)}finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})

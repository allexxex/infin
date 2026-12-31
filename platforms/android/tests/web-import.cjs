'use strict'
// Run against the staged Android page with a fake native bridge, no device.
const fs=require('node:fs'),assert=require('node:assert/strict'),path=require('node:path')
const {chromium}=require('playwright-core')
const html=fs.readFileSync(process.argv[2],'utf8')
const profile=fs.readFileSync(path.join(__dirname,'../../../docs/web-import.conf'),'utf8')
const url='https://appassets.androidplatform.net/workspace'
async function run(browser,width,height,tv,arch){
 const target=url+(tv?'?tv=1':'')
 const ctx=await browser.newContext({viewport:{width,height},isMobile:!tv,hasTouch:!tv,serviceWorkers:'block'})
 const page=await ctx.newPage(),errors=[]
 page.setDefaultTimeout(5000)
 page.on('pageerror',e=>errors.push(e.message))
 await ctx.route('**/*',r=>r.request().url()===target&&r.request().isNavigationRequest()?r.fulfill({body:html,contentType:'text/html; charset=utf-8'}):r.abort())
 await ctx.addInitScript(({text,arch})=>{
  window.reads=0;window.forbidden=[]
  window.NativeInfin={
   coreArch:()=>arch,
   vpnState:()=>0,hasShare:()=>!!window.pending,takeShare(){const s=window.pending;window.pending=null;return s},
   request(id,wire){
    const {path,data}=JSON.parse(wire)
    const reply={ok:true,available:true,running:false,enhanced:true,version:'1.14.9',lines:[]}
    if(path==='fetch'){
     window.reads++;window.lastRead=data
     reply.text=data.subscriptionClient==='shadowrocket'?btoa('STATUS=demo\nsocks5://a.example.org:1080#A'):text
    }
    else if(!['check','status','proxies','strategies','connections','logs','usage','history'].includes(path))window.forbidden.push(path)
    setTimeout(()=>infinReply(id,btoa(String.fromCharCode(...new TextEncoder().encode(JSON.stringify(reply))))),5)
   }
  }
 },{text:profile,arch})
 const act=key=>page.locator('[data-act="'+key+'"]:visible').first().click()
 const submit=()=>page.locator('dialog[open] footer [type="submit"]').click()
 const fits=async label=>assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),label+' overflows')
 const go=async n=>{
  if(await page.locator('.w-menu').isVisible())await page.locator('.w-menu').click()
  await page.locator('.w-nav[data-act="goto:'+n+'"]').click()
 }
 try{
  await page.goto(target)
  await page.locator('#w-session').filter({hasText:'1.14.9'}).waitFor()
  const security=await page.evaluate(()=>{
   const proxy={type:'vmess',name:'vm',server:'vm.example.org',port:443,uuid:'9f702a26-4425-41b9-856f-f964f2034393',cipher:'auto'}
   const decode=value=>InfinCodec.parse(JSON.stringify(value)).outbounds[0]
   const node=decode({proxies:[proxy]})
   return [node.security,decode({outbounds:[{...node,security:'auto'}]}).security]
  })
  assert.deepEqual(security,[arch==='arm'?'chacha20-poly1305':'aes-128-gcm','auto'])
  const receive=()=>page.evaluate(()=>{
   window.pending="infin://import?url=https%3A%2F%2Fexample.org%2Ftest.conf&name=Example"
   window.infinReceiveShare()
  })
  await receive()
  await page.locator('dialog[open] h2').filter({hasText:'导入到 infin'}).waitFor()
  assert.equal(await page.evaluate(()=>window.reads),0)
  await page.locator('dialog[open] .w-title [data-cancel]').click()
  await receive();await submit()
  await page.locator('dialog[open] input[name=dns]').waitFor({state:'attached'})
  assert.equal(await page.evaluate(()=>window.reads),1)
  await submit()
  await page.locator('.sp-page').waitFor()
  await fits('policy files')
  assert.match(await page.locator('.sp-page').innerText(),/Example/)
  await act('sp-back');await act('android-details')
  await page.locator('.sg-page').waitFor()
  await fits('groups')
  await act('sg-chain');await page.locator('dialog[open]').waitFor()
  await page.locator('dialog[open] .w-title [data-cancel]').click()
  await go(2);await act('android-details')
  await page.locator('[data-act="sub-new:url"]').first().waitFor()
  await fits('subscriptions')
  // Android text sharing opens an editable preview. No network request is
  // allowed before confirmation, including for QR-compatible sub:// URLs.
  const feed='https://subscription.example.org/feed?a=1&b=2%2B3'
  await page.evaluate(value=>{
   window.pending='sub://'+btoa(value)+'?remarks=demo#Android'
   window.infinReceiveShare()
  },feed)
  await page.locator('dialog[open] select[name=subscriptionClient]').selectOption('shadowrocket')
  assert.equal(await page.evaluate(()=>window.reads),1)
  await submit()
  await page.locator('dialog[open] #import-summary').filter({hasText:'Shadowrocket · 1 个节点'}).waitFor()
  assert.deepEqual(await page.evaluate(()=>window.lastRead),{url:feed,subscriptionClient:'shadowrocket'})
  assert.equal(await page.evaluate(()=>window.reads),2)
  await page.locator('dialog[open] .w-title [data-cancel]').click()
  assert.deepEqual(errors,[])
  assert.deepEqual(await page.evaluate(()=>window.forbidden),[])
  console.log(width,height,'web link, cancel, confirmation, policy files, chain editor, subscriptions PASS')
 }catch(e){
  console.error(errors,await page.locator('dialog[open] .w-error').allTextContents())
  throw e
 }finally{await ctx.close()}
}
;(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROMIUM,headless:true,args:['--disable-background-networking']})
 try{for(const size of [[360,760,false,'arm'],[768,1024,false,'arm64'],[960,540,true,'amd64']])await run(browser,...size)}finally{await browser.close()}
})().catch(e=>{console.error(e.stack);process.exitCode=1})

// Run via TestServerBrowser. The token is only read from a private stdin pipe.
const fs=require('node:fs'),path=require('node:path'),assert=require('node:assert/strict')
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core')
const [url,port]=process.argv.slice(2)
const secret=fs.readFileSync(0,'utf8').trim()
const captures=process.env.INFIN_SERVER_CAPTURES
async function main(){
 const b=await chromium.launch({headless:true,executablePath:process.env.CHROME_PATH})
 const errors=[]
 try{
  const p=await b.newPage({viewport:{width:1360,height:900}})
  const shot=async name=>{if(captures)await p.screenshot({path:path.join(captures,name+'.png'),fullPage:true})}
  const act=a=>p.locator('[data-act="'+a+'"]:visible').first().click()
  const login=async (page=p)=>{
   await page.fill('#sv-token',secret)
   await page.click('.sv-auth button[type=submit]')
   await page.waitForSelector('.sv-banner')
  }
  const idle=async()=>p.getByText('已保存到服务器',{exact:true}).waitFor()
  const submit=async()=>{await p.click('dialog[open] button[type=submit]');await p.waitForSelector('dialog[open]',{state:'detached'})}
  p.on('pageerror',e=>{errors.push(e.message);console.error(e.message)})
  p.on('response',r=>{if(r.status()>=400 && r.status()!==401)console.error('HTTP',r.status(),r.url())})
  p.setDefaultTimeout(9000)
  try{
   await p.goto(url)
   await p.waitForSelector('#sv-token')
   await shot('login')
   await p.fill('#sv-token','0'.repeat(64))
   await p.click('.sv-auth button[type=submit]')
   await p.waitForSelector('#sv-error:not(:empty)')
   await login()
   await shot('home')
   await act('goto:7')
   assert(!await p.locator('[data-act="gateway"]').count())
   await p.locator('input[placeholder="2080"]').fill(port)
   await p.getByRole('button',{name:'保存设置',exact:true}).click()
   await idle()
   await act('goto:0')
   for(const [tag,n] of [['本地测试 A',18081],['本地测试 B',18082]]){
    await act('add')
    await p.fill('dialog textarea[name=entry]',JSON.stringify({type:'http',tag,server:'127.0.0.1',server_port:n}))
    await submit()
    await idle()
   }
   await act('start')
   await submit()
   await p.getByRole('heading',{name:'代理运行中'}).waitFor()
   await idle()
   await shot('running')
   await p.reload()
   await login()
   await p.getByRole('heading',{name:'代理运行中'}).waitFor()
   assert.match(await p.locator('#w-session').innerText(),new RegExp(port))
   await act('goto:1')
   await p.getByText('本地测试 B',{exact:true}).first().click()
   await idle()
   await act('goto:0')
   await p.getByText('本地测试 B',{exact:true}).first().waitFor()
   for(const n of [2,3,4,5,6,7,8,9,10,11,0]){
    await p.locator('.w-side [data-act="goto:'+n+'"]').first().click()
    assert(await p.locator('.w-main article').innerText())
   }
   await act('theme')
   await p.setViewportSize({width:390,height:844})
   await shot('mobile')
   assert(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
   await act('stop')
   await submit()
   await p.getByRole('heading',{name:'代理已停止'}).waitFor()
   await act('server-logout')
   await p.waitForSelector('#sv-token')
   await shot('mobile-login')
   assert.deepEqual(errors,[])
   assert(await p.evaluate(()=>!sessionStorage.length))
   console.log('PASS login, port, nodes, launch, reload, switch, 12 tabs, mobile, stop, logout')
  }catch(e){
   await shot('failure')
   console.error((await p.locator('body').innerText()).slice(0,820))
   throw e
  }
 }finally{await b.close()}
}
main().catch(e=>{console.error(e);process.exitCode=1})

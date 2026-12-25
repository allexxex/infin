// Offline LuCI checks. No filesystem writes, RPC calls or browser required.
const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const source=readFileSync(join(__dirname,'../files/www/luci-static/resources/view/infin.js'),'utf8')
const cloud='https://cp.cloudflare.com/generate_204'
const google='https://www.google.com/generate_204'
function runtime(){
 return {format:'infin-runtime-v1',probe:false,plans:[{
  tag:'Smart',type:'smart',scheduled:true,outbounds:['node'],
  smartProbe:{url:google,timeoutMS:2200,nodes:{node:{url:cloud,timeoutMS:125}}}
 }],config:{outbounds:[{type:'selector',tag:'Smart',outbounds:['node']}]}}
}
async function fixture(){
 const actions=[],writes=[],confirmations=[],buttons=new Map()
 let file,agree=false
 function E(tag,options={},label){
  const element={add(){},append(){},replaceChildren(){},addEventListener(event,fn){this[event]=fn}}
  if(tag==='button')buttons.set(label,element)
  if(options.type==='file')file=element
  return element
 }
 const ctx={
  E,Option:class {},view:{extend:obj=>obj},form:{Map:class {
   section(){return {option:()=>({depends(){},value(){}})}}
   async render(){return {}}
  }},
  window:{confirm(message){confirmations.push(message);return agree}},
  fs:{
   async write(...args){writes.push(args)},
   async exec(path,args){
    actions.push(args)
    if(args[0]==='update-check')return {code:0,stdout:'可更新到 v0.3.18，当前 v0.3.16'}
    const stdout=JSON.stringify({groups:['Smart'],group:0,generation:'0123456789abcdef',members:[{
     name:'node',index:0,probeURL:cloud,probeTimeoutMS:125
    }],decisions:[],total:1})
    return {code:0,stdout}
   }
  }
 }
 const app=runInNewContext('(()=>{'+source+'})()',ctx)
 await app.render()
 const click=label=>buttons.get(label).click()
 return {actions,writes,confirmations,click,allow(v){agree=v},
  upload(data){
   const text=JSON.stringify(data)
   file.files=[{size:text.length,text:async()=>text}]
   return click('校验并导入')
  }}
}
test('LuCI requires separate confirmation of every allowed Smart target before writing any file',async()=>{
 const v=await fixture(),data=runtime()
 await v.upload(data)
 assert.equal(v.writes.length,0)
 assert.equal(v.actions.length,0)
 assert.ok(v.confirmations[0].includes(google)&&v.confirmations[0].includes(cloud))
 assert.match(v.confirmations[0],/125 毫秒.*2200 毫秒/)
 v.allow(true)
 await v.upload(data)
 assert.deepEqual(v.writes[0],['/etc/infin-router/pending.json',JSON.stringify(data),384])
 assert.equal(v.actions[0][0],'upload')
})
test('LuCI refuses unknown targets and unsafe budgets without disclosing raw input',async()=>{
 const v=await fixture()
 v.allow(true)
 for(const value of [{url:cloud+'?credential=secret'},{url:'https://127.0.0.1/'},{timeoutMS:99},{timeoutMS:10001}]){
  const data=runtime()
  data.plans[0].smartProbe.nodes.node=value
  await v.upload(data)
 }
 assert.equal(v.writes.length+v.actions.length+v.confirmations.length,0)
})
test('LuCI manual test uses the confirmed live member and never forwards a URL to the helper',async()=>{
 const v=await fixture()
 await v.click('查看 Smart 选路')
 await v.click('测速')
 assert.equal(v.actions.length,1)
 assert.ok(v.confirmations[0].includes(cloud))
 assert.match(v.confirmations[0],/125 毫秒/)
 v.allow(true)
 await v.click('测速')
 assert.deepEqual([...v.actions[1]],['smart','test','0','0','0','0123456789abcdef'])
})

test('LuCI only submits an update on explicit confirmation after a check',async()=>{
 const v=await fixture()
 await v.click('一键更新')
 assert.equal(v.actions.length,0)
 await v.click('检查更新')
 await v.click('一键更新')
 assert.equal(v.actions.length,1)
 v.allow(true)
 await v.click('一键更新')
 assert.deepEqual(v.actions.map(a=>Array.from(a)),[['update-check'],['update-install']])
 assert.equal(v.writes.length,0)
})

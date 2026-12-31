const waitingNative = new Map()
let nextNative=0
window.infinReply=(id,base64)=>{
 const done=waitingNative.get(id)
 if(!done)return
 waitingNative.delete(id)
 try {
   const bytes=Uint8Array.from(atob(base64),x=>x.charCodeAt(0))
   done(JSON.parse(new TextDecoder().decode(bytes)))
 } catch {done({ok:false,error:'内核响应无效'})}
}
async function api(endpoint,data,method=data?'POST':'GET'){
 // The private Android pipe delivers one JSON response per request.
 // Ask the host for the checked final result instead of NDJSON frames.
 if(endpoint==='probe'&&data?.stream)data={...data,stream:false}
 if(endpoint==='probe/cancel')return {ok:true,stopped:NativeInfin.cancelProbe(String(data?.id||''))}
 if(nextNative>=2147483646)nextNative=0
 const id=++nextNative
 const result=await new Promise(resolve=>{
    const timeout=setTimeout(()=>{waitingNative.delete(id);resolve({ok:false,error:'请求超时，请检查内核状态'})},endpoint==='probe'?155000:65000)
    waitingNative.set(id,r=>{clearTimeout(timeout);resolve(r)})
    const vpnDomains=endpoint==='start'&&model.mode===1&&!model.policy.dnsProfile
    try{ NativeInfin.request(id,JSON.stringify({id,method,path:endpoint,data:data??null,vpnDomains})) }
    catch {waitingNative.delete(id);clearTimeout(timeout);resolve({ok:false,error:'Android 服务不可用，请重新打开应用'})}
 })
 if(result?.ok===false)issue(String(result.error||'操作未完成').slice(0,150),result.code)
 return result
}

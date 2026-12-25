// Shares require the same explicit preview and confirmation as pasted text.
// Never replace an active editor or import into a locked workspace.
let pendingAndroidShare=false
window.infinReceiveShare=()=>{
 if(typeof NativeInfin.takeShare!=='function'||!NativeInfin.hasShare())return
 const editing=document.querySelector('dialog[open]')
 if(editing){
  if(!pendingAndroidShare){
   pendingAndroidShare=true
   editing.addEventListener('close',()=>{pendingAndroidShare=false;window.infinReceiveShare()},{once:true})
   say('先完成当前操作，随后可以预览收到的分享。')
  }
  return
 }
 if(vaultBlob&&!lockKey){
  const d=openDialog('已收到分享',note('本机有加密工作区。请先解锁再查看分享，或取消本次导入。'),async()=>{
   const outer=d.closest('dialog')
   outer.addEventListener('close',()=>{
    protectDialog('unlock')
    const unlock=document.querySelector('dialog[open]')
    if(unlock)unlock.addEventListener('close',()=>{
     if(lockKey)window.infinReceiveShare()
     else NativeInfin.takeShare()
    },{once:true})
   },{once:true})
   d.dataset.unlock='yes'
  },'先解锁')
  d.closest('dialog').addEventListener('close',()=>{if(!d.dataset.unlock)NativeInfin.takeShare()},{once:true})
  return
 }
 const source=NativeInfin.takeShare()
 if(typeof source!=='string'||!source.trim())return
 if(source.startsWith('infin://')){
  try{studioWebOpen(source)}catch(e){say(problem(e))}
  return
 }
 // An explicitly shared policy file gets its own preview. Ordinary
 // subscription URLs and Shadowrocket node lists still use node-only import.
 if(/^\s*\[\s*(proxy\s+group|rule)\s*\]/im.test(source)&&InfinProxyProfile.recognize(source)){
  try{
   if(parse(source).format!=='Shadowrocket'){strategyImport(source);return}
  }catch{/* Leave unsupported shares in the editable input below. */}
 }
 importDialog()
 const field=document.querySelector('dialog[open] textarea[name=source]')
 if(!field)return
 field.value=source
 field.dispatchEvent(new Event('input',{bubbles:true}))
 const hint=document.createElement('p')
 hint.className='w-note'
 hint.textContent='来自 Android 分享。请核对来源，点「解析并预览」后才会读取其中的订阅地址。'
 field.closest('label').before(hint)
}
window.infinReceiveShare()

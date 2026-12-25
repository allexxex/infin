// The device option is scoped to this app installation and the local vault.
// File exports and restores always use the portable password format.
let androidAuto=false,androidUnlockWarning=''
const androidTrustNotice='能解锁这台设备的人也能打开工作区。手动锁定会关闭自动解锁。请保留密码，用于换机、恢复备份或设备密钥失效时解锁。'
function androidUnlockOption(action){
 if(!['enable','unlock'].includes(action))return ''
 return checked('rememberDevice','在这台设备上自动解锁')+note(androidTrustNotice)
}
function androidUnlockPanel(){
 if(!lockKey)return ''
 return snippet('启动时自动解锁',note(androidAuto?'已开启 · 仅限这台设备。手动锁定会关闭自动解锁。':'已关闭 · 重新打开 infin 时需要工作区密码。')+
  '<div class="w-actions">'+mini('android-auto-unlock',androidAuto?'关闭自动解锁':'开启自动解锁','lock-keyhole')+'</div>')
}
function androidForgetKey(){
 if(NativeInfin.forgetWorkspaceKey && !NativeInfin.forgetWorkspaceKey())issue('未能关闭自动解锁，请重试。')
 androidAuto=false
}
async function androidRemember(pass){
 // The regular session key stays non-exportable. Derive an ephemeral copy only
 // on explicit opt-in and authenticate the current local vault before saving it.
 const blob=vaultBlob,active=lockKey,s=salt
 if(!blob||!active||!s)issue('请先解锁本机工作区。')
 const temp=await derive(pass,s,true)
 await unlock(blob,null,temp)
 const raw=new Uint8Array(await crypto.subtle.exportKey('raw',temp))
 try{
  if(active!==lockKey||s!==salt||blob!==vaultBlob)issue('工作区已变化，请重试。')
  let saved=false
  try{saved=NativeInfin.rememberWorkspace(encode64(s),encode64(raw))}catch{}
  if(!saved)issue('设备密钥不可用。工作区仍已加密，下次请用密码解锁。')
  androidAuto=true
 }finally{raw.fill(0)}
}
async function androidOptIn(data){
 if(!data.has('rememberDevice'))return ''
 try{await androidRemember(data.get('pass'));return '已开启本机自动解锁'}
 catch(e){return problem(e)}
}
function androidToggleUnlock(){
 if(!lockKey)return
 if(androidAuto){androidForgetKey();render();say('已关闭自动解锁');return}
 openDialog('开启自动解锁',input('pass','验证工作区密码','','type="password" required minlength="8" autocomplete="off"')+note(androidTrustNotice),async data=>{
  await androidRemember(data.get('pass'))
  render();say('已开启本机自动解锁')
 },'开启')
}
async function androidRestoreWorkspace(){
 if(!vaultBlob||!NativeInfin.loadWorkspaceKey)return
 const blob=vaultBlob
 try{
  const encoded=NativeInfin.loadWorkspaceKey(JSON.parse(blob).salt)
  if(encoded==null)return
  const raw=decode64(encoded)
  let deviceKey
  try{
   if(raw.length!==32)throw Error()
   deviceKey=await crypto.subtle.importKey('raw',raw,'AES-GCM',false,['encrypt','decrypt'])
  }finally{raw.fill(0)}
  const {next,key,s}=await unlock(blob,null,deviceKey)
  if(storeGet(vaultKey)!==blob)throw Error()
  // Restore before the first render and before accepting shares. No save or VPN.
  model=next;lockKey=key;salt=s;rev++;androidAuto=true
 }catch{
  androidUnlockWarning='自动解锁失败，请使用工作区密码。原存档已保留。'
 }
}

const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto')
const project=path.resolve(__dirname,'../..')
const qa=path.resolve(process.env.INFIN_ANDROID_QA||path.join(project,'../../.acceptance-infin/androidqa'))
const assets=path.join(qa,'assets')
fs.mkdirSync(assets,{recursive:true})
let html=fs.readFileSync(path.join(project,'infin.html'),'utf8').replace(/\r\n/g,'\n')
const local=name=>fs.readFileSync(path.join(__dirname,name),'utf8').replace(/\r\n/g,'\n')
edit('近期 TUN 错误 · ','近期网络错误 · ')
edit('function logReport(){',`function logReport(){
 const path=NativeInfin.vpnPath?.()
 if(path&&!readIssues.status&&!readIssues.logs)return [...logs,'Android VPN · '+path].join('\\n')`)
function edit(a,b) {
 const original=html
 html=html.replace(a,()=>b)
 if(original===html)throw Error('Review Android integration: '+String(a).slice(0,80))
}
edit(/const hosted=location\.protocol===.*?\nconst active=/s,'const hosted=true\nconst active=')
edit(/async function api\(endpoint,[\s\S]+?\n\}\nfunction list\(/,local('api.js')+'\nfunction list(')
edit(/function download\(file,text\)\{[\s\S]+?\n\}/,"function download(file,text){ NativeInfin.save(file,text) }")
edit(/function init\(\)\{\n if\(hosted\)\{[\s\S]+?\n document\.body\.dataset\.device=/,"function init(){\n token='android'\n InfinCodec.setCoreArch(NativeInfin.coreArch?.()||'arm64')\n document.body.dataset.device=")
edit("f.querySelector('textarea').value=text","f.querySelector('textarea').value=text\n const share=document.createElement('button');share.type='button';share.className='work-btn';share.textContent='系统分享';share.onclick=()=>NativeInfin.share(text);f.querySelector('.copytext').after(share)")
edit('const sys=config.inbounds.some(x=>x.set_system_proxy)',"const sys=config.inbounds.some(x=>x.set_system_proxy)\n if(sys||hasTun)issue('请先关闭桌面系统代理和 TUN。启动后，可在概览授权 Android VPN。')")
edit(/function kernelPage\(\)\{[\s\S]+?\n\}/,[
 "function kernelPage(){",
 " const title=stat.available?'sing-box '+stat.version:'内核暂不可用'",
 " return snippet('Android 内核','<p>'+esc(title)+'</p>'+featureNotice()+note('内核随 APK 安装。可检查上游版本，升级请安装相同签名的新版应用。')+(latestStatus?note(latestStatus):'')+note('本机代理仅通过 127.0.0.1 提供，不会更改系统设置。其他应用可手动指定 HTTP 或 SOCKS5 端口。'),mini('check-version',queryingRelease?'检查中…':'检查内核','refresh-cw'))+releasePanels()",
 "}"
].join('\n'))
edit(/function showHelp\(\)\{[\s\S]+?\n\}/,[
 "function showHelp(){",
 " openDialog('在 Android 上使用 infin','<ol><li>从订阅文件、分享链接、二维码图片或 HTTPS 网址导入节点。也可在其他应用中把纯文本分享给 infin，核对后再解析。</li><li>选好节点后，手机和平板可在概览点「连接 VPN」并按提示授权，或选择「仅本机」只开放混合端口。</li><li>Android TV 请先启动内核，再点「开启 VPN」。断开 VPN 后本机代理仍在运行，点「停止内核」可关闭。</li><li>退出会停止内核。切到后台后，系统可能暂停刷新订阅。请先启用加密保存。</li></ol>')",
 "}"
].join('\n'))
edit('默认只在内存中编辑。开启后，当前浏览器在相同地址和端口下可解锁本地配置。命令行请固定 --port。清除站点数据或更换浏览器会失去本地副本。','启用加密保存后，可选择在这台设备上自动解锁。清除应用数据或卸载会删除本地副本，请先导出加密备份。')
edit('async function derive(pass,s){',local('unlock.js')+'\nasync function derive(pass,s,forDevice=false){')
edit("base,{name:'AES-GCM',length:256},false,['encrypt','decrypt']", "base,{name:'AES-GCM',length:256},forDevice,['encrypt','decrypt']")
edit("field+input('repeat','再输入一次','','type=\"password\" required autocomplete=\"off\"')", "field+input('repeat','再输入一次','','type=\"password\" required autocomplete=\"off\"')+androidUnlockOption(action)")
edit(":'')+field+note(desktop&&restore?",":'')+field+androidUnlockOption(action)+note(desktop&&restore?")
edit("if(desktop)await deskVault(blob)\n   else if(!localWrite(vaultKey,blob))issue('无法写入当前浏览器","androidForgetKey()\n   if(desktop)await deskVault(blob)\n   else if(!localWrite(vaultKey,blob))issue('无法写入当前浏览器")
edit("rev++;say('已启用加密保存');render()", "rev++;say(await androidOptIn(data)||'已启用加密保存');render()")
edit("model=next;rev++\n   if(!restore){lockKey=key;salt=s}", "if(!restore&&androidUnlockWarning){androidForgetKey();androidUnlockWarning=''}\n   model=next;rev++\n   if(!restore){lockKey=key;salt=s}")
edit(":'已解锁',true)",":await androidOptIn(data)||'已解锁',true)")
edit("}else vaultBlob=storeGet(vaultKey)","}else {vaultBlob=storeGet(vaultKey);await androidRestoreWorkspace()}")
edit("本机有加密存档，解锁后可继续使用原有节点和规则。","${esc(androidUnlockWarning||'本机有加密存档，解锁后可继续使用原有节点和规则。')}")
edit("${snippet('加密备份',note('AES-GCM", "${androidUnlockPanel()}${snippet('加密备份',note('AES-GCM")
edit("case 'lock':\n  if(lockKey){","case 'android-auto-unlock':return androidToggleUnlock()\n case 'lock':\n  if(lockKey){\n   androidForgetKey()")
edit("if(desktop)await deskVault('')\n  else if(!localWrite(vaultKey,''))","androidForgetKey()\n  if(desktop)await deskVault('')\n  else if(!localWrite(vaultKey,''))")
edit('无法写入当前浏览器，建议导出加密备份。','无法写入应用存储，请检查可用空间或导出加密备份。')
edit('保存将覆盖此浏览器上的已有工作区。','保存会覆盖设备上已有的工作区。')
edit('无线网络信息受系统权限限制。条件无法读取时继续匹配下一条，均未命中时使用默认出口。','Android 版不读取 Wi-Fi 名称或接入点标识。SSID 和 BSSID 条件会跳过，请优先用网络类型、网关或 IP 网段。')
edit('无线网络名称和接入点信息受系统权限限制。建议核对当前网络组命中结果。','此 Android 版不读取 SSID 或 BSSID。相关条件不会命中，请核对后续条件和默认出口。')
edit('查看内核管理或使用 --core 指定路径','请检查设备架构与内核兼容性')
edit('启动后将按照当前配置处理流量。','启动后，使用本机代理端口的应用会按当前配置分流。其他应用也能连接此端口。')
edit("function session(){",local('overview.js')+"\nfunction session(){\n const vpn=NativeInfin.vpnState()")
edit("function overview(){","function overview(){\n if(!androidTV)return androidOverview()")
edit("if($('#w-session'))$('#w-session').innerHTML=session()", "if($('#w-session')){if(androidTV)$('#w-session').innerHTML=session();else androidRefresh()}")
edit("if($('#w-live'))$('#w-live').innerHTML=runtimeBody()", "if(androidTV&&$('#w-live'))$('#w-live').innerHTML=runtimeBody()")
edit('async function apply(kind){','async function apply(kind,withVPN=false){')
edit("const start=kind==='start'\n openDialog(", "const start=kind==='start'\n if(withVPN===true&&!stat.running&&!dirty&&NativeInfin.vpnIntroSeen?.())return androidApplyVPN(startRev,startPID,execute,false)\n openDialog(")
edit("await execute()\n },start?'确认启动':'确认校验')","if(withVPN)return androidApplyVPN(startRev,startPID,execute,withVPN==='reconnect')\n  await execute()\n },start?(withVPN==='reconnect'?'断开并重连':withVPN?'连接 VPN':'确认启动'):'确认校验')")
edit("openDialog(start?'启动并应用配置':'校验配置'", "openDialog(start?(withVPN==='reconnect'?'应用新配置并重连 VPN':withVPN?'连接 Android VPN':'启动并应用配置'):'校验配置'")
edit("stat.running?stat.enhanced?'仅更改兼容路由规则时", "withVPN==='reconnect'?'VPN 将短暂断开，期间流量可能直接连接。应用新配置后将重新连接 VPN。':withVPN&&stat.running?'将先更新本机代理配置，再连接 VPN。':stat.running?stat.enhanced?'仅更改兼容路由规则时")
edit("case 'mode':", "case 'mode':if(j===model.mode)return")
edit("'启动后，使用本机代理端口的应用会按当前配置分流。其他应用也能连接此端口。'", "withVPN?'其他应用的网络流量和 DNS 请求将按当前配置转发，系统可能断开其他 VPN。仅在 Android 要求时弹出授权。取消授权后本机代理仍会运行。':'启动后，使用本机代理端口的应用会按当前配置分流。其他应用也能连接此端口。'")
edit("return state+`<div class=\"w-actions\">${action}</div></div>`","return state+`<div class=\"w-actions\">${stat.running||vpn?mini('android-vpn',vpn===2?'断开 VPN':vpn===1?'VPN 切换中':'开启 VPN','shield',vpn?'danger':'primary'):''}${vpn?'':action}</div></div>` + note(vpn===2?'Android VPN 正在运行 · 其他应用经当前规则分流。':vpn===1?'正在切换 VPN 状态。':'启动内核后仅提供本机代理。需要转发其他应用的流量时，可再授权 Android VPN。')")
edit("case 'import':","case 'android-update':return NativeInfin.appUpdate()\n case 'android-tab':return dispatch('goto:'+j)\n case 'android-vpn':return androidConnect()\n case 'android-reconnect':if(!busy&&dirty&&stat.running&&!studioLocked()&&NativeInfin.vpnState()===2)return apply('start','reconnect');break\n case 'android-disconnect':return androidRequestVPN(false)\n case 'import':")
edit("mini('android-vpn',vpn===2?", "mini(vpn===2?'android-disconnect':'android-vpn',vpn===2?")
edit('if(token){setInterval(poll,2000);setInterval(schedule,15000)}',"if(token){setInterval(poll,2000);setInterval(schedule,15000)}\n"+local('receive.js'))
edit('if(checking||!token||busy||','if(document.hidden||checking||!token||busy||')
edit("if(studioDesktop)schedule()","if(studioDesktop)schedule()\n window.infinResume=poll\n document.addEventListener('visibilitychange',()=>{if(!document.hidden)poll()})")
// Leave phone and TV navigation, storage and the VPN bridge in charge. Reuse
// desktop file and chain editors without initializing any Windows services.
edit('function body(){', local('editors.js')+'\nfunction body(){\n if(tab===2||tab===3)return androidEditors(tab)\n return androidBody()\n}\nfunction androidBody(){')
edit('if(studioDesktop)deskPageReady()', 'if(studioDesktop)deskPageReady()\n androidEditorReady()\n androidPageReady()')
edit('async function dispatch(code){', 'async function dispatch(code){\n if(androidEditorAction(code))return')
edit('if(desktop)deskSync()', 'if(desktop)deskSync()\n if(tab===3&&androidDetails[3]&&!studioProfilesOpen())studioGroupRefresh()')
edit('</style>',local('android.css')+'\n'+local('overview.css')+'\n</style>')
edit('</script>', '\n;'+local('navigation.js')+'\n</script>')
html=html.replaceAll('本机控制台','Android').replaceAll('运行说明','使用说明')
html=html.replace("snippet('系统代理',note('由 sing-box 的 mixed 入站设置，正常停止时恢复。异常退出后请核对系统代理。')",
 "snippet('桌面系统代理 · 仅供导出',note('Android 用户请保持下方系统代理和 TUN 关闭。启动后，如需整机转发，可在概览开启 VPN。')")
 .replace("check('启用 TUN','tun','启动时创建虚拟网卡并接管系统路由，通常需要管理员权限。')",
 "check('桌面 TUN · 仅供导出','tun','需要 Android VPN 时，请在概览启动内核后单独授权。')")
if(!html.includes('http_client:{version:1}')||!html.includes('Smart 智能选路'))throw Error('Rebuild the shared workspace first')
// Use palette variables in embedded editor sections on older Android WebViews.
html=html.replace(/body\.studio(\.dark)?\{(?=--studio-)/g,(_,dark)=>'body'+(dark||'')+'{')
const js=html.split('<script>')[1].split('</script>')[0]
new Function(js)
const hash=crypto.createHash('sha256').update(js).digest('base64')
const csp="default-src 'none'; img-src data: blob:; style-src 'unsafe-inline'; font-src data:; script-src 'sha256-"+hash+"'; form-action 'none'; base-uri 'none'; object-src 'none'; frame-src 'none'; connect-src 'none'"
edit('<meta charset="UTF-8">','<meta charset="UTF-8"><meta http-equiv="Content-Security-Policy" content="'+csp+'">')
fs.writeFileSync(path.join(assets,'workspace.html'),html)
fs.copyFileSync(path.join(qa,'sing-box-1.14.9-android-arm64/sing-box-1.14.9-android-arm64/LICENSE'),path.join(assets,'sing-box-LICENSE.txt'))
fs.copyFileSync(path.join(__dirname,'hev-LICENSE.txt'),path.join(assets,'hev-LICENSE.txt'))
console.log('Android workspace and CSP ready')

const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto')
const project=path.resolve(__dirname,'../..')
const qa=path.resolve(process.env.INFIN_ANDROID_QA||path.join(project,'../../.acceptance-infin/androidqa'))
const assets=path.join(qa,'assets')
fs.mkdirSync(assets,{recursive:true})
let html=fs.readFileSync(path.join(project,'infin.html'),'utf8').replace(/\r\n/g,'\n')
const local=name=>fs.readFileSync(path.join(__dirname,name),'utf8').replace(/\r\n/g,'\n')
function edit(a,b) {
 const original=html
 html=html.replace(a,()=>b)
 if(original===html)throw Error('Review Android integration: '+String(a).slice(0,80))
}
edit(/const hosted=location\.protocol===.*?\nconst active=/s,'const hosted=true\nconst active=')
edit(/async function api\(endpoint,[\s\S]+?\n\}\nfunction list\(/,local('api.js')+'\nfunction list(')
edit(/function download\(file,text\)\{[\s\S]+?\n\}/,"function download(file,text){ NativeInfin.save(file,text) }")
edit(/function init\(\)\{\n if\(hosted\)\{[\s\S]+?\n document\.body\.dataset\.device=/,"function init(){\n token='android'\n document.body.dataset.device=")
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
 " openDialog('在 Android 上使用 infin','<ol><li>从订阅文件、分享链接、二维码图片或 HTTPS 网址导入节点。也可在其他应用中把纯文本分享给 infin，核对后再解析。</li><li>选好节点后，在配置文件中校验，回到概览启动。支持代理的应用可连接本机混合端口。</li><li>需要系统 VPN 时，在概览点「开启 VPN」并按系统提示授权。停止或更改配置前，先断开 VPN。</li><li>退出会停止内核。切到后台后，系统可能暂停刷新订阅。请先启用加密保存。</li></ol>')",
 "}"
].join('\n'))
edit('默认只在内存中编辑。开启后，当前浏览器在相同地址和端口下可解锁本地配置。命令行请固定 --port。清除站点数据或更换浏览器会失去本地副本。','默认只在当前会话使用。启用加密保存后，重新打开 infin 时输入密码即可恢复节点、策略和规则。清除应用数据或卸载会删除本地副本，请先导出加密备份。')
edit('无法写入当前浏览器，建议导出加密备份。','无法写入应用存储，请检查可用空间或导出加密备份。')
edit('保存将覆盖此浏览器上的已有工作区。','保存会覆盖设备上已有的工作区。')
edit('无线网络信息受系统权限限制。条件无法读取时继续匹配下一条，均未命中时使用默认出口。','Android 版不读取 Wi-Fi 名称或接入点标识。SSID 和 BSSID 条件会跳过，请优先用网络类型、网关或 IP 网段。')
edit('无线网络名称和接入点信息受系统权限限制。建议核对当前网络组命中结果。','此 Android 版不读取 SSID 或 BSSID。相关条件不会命中，请核对后续条件和默认出口。')
edit('查看内核管理或使用 --core 指定路径','请检查设备架构与内核兼容性')
edit('启动后将按照当前配置处理流量。','启动后，使用本机代理端口的应用会按当前配置分流。其他应用也能连接此端口。')
edit("function session(){","function session(){\n const vpn=NativeInfin.vpnState()")
edit("return state+`<div class=\"w-actions\">${action}</div></div>`","return state+`<div class=\"w-actions\">${stat.running||vpn?mini('android-vpn',vpn===2?'断开 VPN':vpn===1?'VPN 切换中':'开启 VPN','shield',vpn?'danger':'primary'):''}${vpn?'':action}</div></div>` + note(vpn===2?'Android VPN 正在运行 · 其他应用经当前规则分流。':vpn===1?'正在切换 VPN 状态。':'启动内核后仅提供本机代理。需要转发其他应用的流量时，可再授权 Android VPN。')")
edit("case 'import':importDialog();break","case 'android-vpn':if(NativeInfin.vpnState()!==1){NativeInfin.toggleVPN();setTimeout(poll,500)}break\n case 'import':importDialog();break")
edit('if(token){setInterval(poll,2000);setInterval(schedule,15000)}',"if(token){setInterval(poll,2000);setInterval(schedule,15000)}\n"+local('receive.js'))
edit('if(checking||!token||busy||','if(document.hidden||checking||!token||busy||')
edit("if(inlineWindows)schedule()","if(inlineWindows)schedule()\n window.infinResume=poll\n document.addEventListener('visibilitychange',()=>{if(!document.hidden)poll()})")
edit('</style>',local('android.css')+'\n</style>')
edit('</script>', '\n;'+local('navigation.js')+'\n</script>')
html=html.replaceAll('本机控制台','Android').replaceAll('运行说明','使用说明')
html=html.replace("snippet('系统代理',note('由 sing-box 的 mixed 入站设置，正常停止时恢复。异常退出后请核对系统代理。')",
 "snippet('桌面系统代理 · 仅供导出',note('Android 用户请保持下方系统代理和 TUN 关闭。启动后，如需整机转发，可在概览开启 VPN。')")
 .replace("check('启用 TUN','tun','启动时创建虚拟网卡并接管系统路由，通常需要管理员权限。')",
 "check('桌面 TUN · 仅供导出','tun','需要 Android VPN 时，请在概览启动内核后单独授权。')")
if(!html.includes('http_client:{version:1}')||!html.includes('Smart 智能选路'))throw Error('Rebuild the shared workspace first')
const js=html.split('<script>')[1].split('</script>')[0]
new Function(js)
const hash=crypto.createHash('sha256').update(js).digest('base64')
const csp="default-src 'none'; img-src data: blob:; style-src 'unsafe-inline'; font-src data:; script-src 'sha256-"+hash+"'; form-action 'none'; base-uri 'none'; object-src 'none'; frame-src 'none'; connect-src 'none'"
edit('<meta charset="UTF-8">','<meta charset="UTF-8"><meta http-equiv="Content-Security-Policy" content="'+csp+'">')
fs.writeFileSync(path.join(assets,'workspace.html'),html)
fs.copyFileSync(path.join(qa,'sing-box-1.14.9-android-arm64/sing-box-1.14.9-android-arm64/LICENSE'),path.join(assets,'sing-box-LICENSE.txt'))
fs.copyFileSync(path.join(__dirname,'hev-LICENSE.txt'),path.join(assets,'hev-LICENSE.txt'))
console.log('Android workspace and CSP ready')

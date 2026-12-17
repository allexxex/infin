// Run after platform packaging. Verify each package before linking to it.
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto')
process.chdir(path.resolve(__dirname,'..'))
const packs=[],checked=[]
const hash=data=>crypto.createHash('sha256').update(data).digest('hex')
const esc=s=>s.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('"','&quot;')
for(const item of fs.readdirSync('packages',{recursive:true}).sort()){
 if(!item.endsWith('SHA256SUMS.txt'))continue
 const file=path.join('packages',item)
 for(const row of fs.readFileSync(file,'utf8').trim().split(/\r?\n/)){
  const m=row.trim().match(/^([0-9a-fA-F]{64})\s+\*?([^/\\]+)$/)
  if(!m||m[2]==='.'||m[2]==='..'||/[:\x00-\x1f]/.test(m[2]))throw Error('Invalid checksum entry in '+file)
  const [,digest,name]=m,rel=path.join(path.dirname(file),name).replaceAll('\\','/')
  const data=fs.readFileSync(rel)
  if(hash(data)!==digest.toLowerCase())throw Error('Hash mismatch '+name)
  checked.push({rel,digest})
  if(!/\.(?:zip|msi|apk|ipa|ipk|tar\.gz)$/i.test(name))continue
  packs.push({name,rel,digest,size:(data.length/1048576).toFixed(data.length<1048576?3:1)})
 }
}
const categories=[
 ['Windows','windows','x64 已验收控制台和托盘通信','完整解压免安装版后启动 infin.exe。已有节点时可直接测延迟和 UDP。','platforms/desktop/README.md'],
 ['Android','android','手机 · 平板 · Android TV','Android 10 及以上。已在 Android 13 虚拟机检查授权、断网恢复和本机流量，实体设备待验。不确定处理器架构时选通用包。','platforms/android/README.md'],
 ['Apple 移动设备与电视','apple','iPhone · iPad · Apple TV','需在 Mac 上生成工程、编译及签名。这里提供源码包，不能直接装到手机上。','platforms/apple/README.md'],
 ['macOS','darwin','Intel · Apple 芯片','双架构本地套件包含增强内核和控制台。AppKit 应用需在 Mac 上构建，尚未实机测试。','platforms/desktop/macos/README.md'],
 ['Linux','linux','x64、ARM64、ARMv7 虚拟系统已验收','GTK 桌面包包含增强内核。无桌面版可用同架构的 CLI 和控制台管理服务与运行方案。ARM 图形界面待验。','platforms/desktop/README.md'],
 ['OpenWrt','openwrt','24.10.5 x86_64 虚拟机已验收','安装 LuCI 与服务包，另装 sing-box。Smart 还需对应架构的策略组件。局域网客户端使用显式代理。','platforms/openwrt/README.md']
]
function type(p){
 if(p.rel.toLowerCase().includes('/openwrt/')||p.name.startsWith('infin-router'))return 'openwrt'
 if(p.name.includes('android'))return 'android'
 if(p.name.includes('apple'))return 'apple'
 if(p.name.includes('darwin')||p.name.includes('macos'))return 'darwin'
 if(p.name.includes('windows'))return 'windows'
 if(p.name.includes('linux'))return 'linux'
 return 'other'
}
function label(p) {
 const n=p.name
 const cpu=n.includes('arm64')?'ARM64':n.includes('armv7')||n.includes('armeabi')?'ARMv7':n.includes('universal')?'通用':'x64'
 if(type(p)==='openwrt')return n.endsWith('_all.ipk')?'LuCI 与服务':cpu+' · 策略组件'
 if(type(p)==='android')return cpu+' · 预览 APK'
 if(type(p)==='apple')return 'Xcode 工程源码'
 if(n.includes('-macos-local'))return '通用 · 本机构建套件'
 if(n.startsWith('infin-core-'))return cpu+' · 增强内核'
 if(n.endsWith('.msi'))return cpu+' · 安装包'
 if(n.includes('windows')&&!n.includes('console'))return cpu+' · 免安装版'
 return cpu+' · '+(n.includes('desktop-')?'桌面版':n.includes('console-')?'控制台':'命令行和控制台')
}
function priority(p){
 return (p.name.includes('universal')||p.name.endsWith('_all.ipk')?-10:0)+(p.name.includes('desktop-')||p.name.includes('-macos-local')?-6:p.name.includes('console-')?-3:0)+(p.name.includes('amd64')?0:p.name.includes('arm64')?1:2)
}
function row(p){return `<div class="file"><details><summary>${esc(label(p))}</summary><code>${esc(p.name)}</code><small>SHA-256</small><code>${p.digest}</code></details><span>${p.size} MiB</span><a href="${esc(p.rel)}" download>下载</a></div>`}
const blocks=categories.map(([title,id,verified,body,help])=>{
 const matches=packs.filter(p=>type(p)===id).sort((a,b)=>priority(a)-priority(b))
 if(matches.length===0)throw Error('Missing '+id)
 return `<section id="${id}"><div class="heading"><h2>${title}</h2><a href="${help}">使用说明 ↗</a></div><b>${verified}</b><p>${body}</p>${matches.map(row).join('')}</section>`
})
const index=`<!DOCTYPE html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>infin · 下载与验收</title><link rel="icon" href="assets/infin.svg"><style>
:root{color-scheme:light dark;--bg:#f2f5f9;--card:white;--fg:#162540;--muted:#566983;--line:#dfe6ef;--blue:#2457dd}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.65 system-ui,"Microsoft YaHei",sans-serif}
a{color:var(--blue);text-decoration:none;font-weight:500}a:hover,summary:hover{text-decoration:underline}
header{background:#182336;color:white}main,.nav{max-width:1200px;margin:auto;padding:0 28px}.nav,.links,.heading,.file{display:flex;align-items:center;gap:18px}
.nav{height:68px}.nav strong{font-size:26px;letter-spacing:-1px;margin-right:auto}.nav img{width:40px}.nav a{color:#e0e9fa}
.links{flex-wrap:wrap;margin:18px 0 24px;gap:8px 22px}
h1{font-size:26px;margin:25px 0 4px;font-weight:650}h2{font-size:20px;margin:0}.heading{justify-content:space-between;margin-bottom:10px}
.grid{display:grid;grid-template-columns:1fr 1fr;gap:16px;align-items:start;margin-bottom:48px}section{border:1px solid var(--line);border-radius:8px;background:var(--card);padding:18px 22px;scroll-margin:16px;min-width:0}section:target{border-color:var(--blue)}p,span,small{color:var(--muted)}b{font-size:13px;font-weight:600}p{margin:5px 0 16px}.file{border-top:1px solid var(--line);padding:11px 0;line-height:1.5}.file:last-child{padding-bottom:0}
.file a{padding:4px 14px;border:1px solid var(--line);border-radius:5px}.file span{font-variant-numeric:tabular-nums;font-size:13px;white-space:nowrap}details{flex:1;min-width:0}summary{cursor:pointer;font-weight:550}code,small{display:block;overflow-wrap:anywhere;font-size:12px;margin-top:7px;user-select:all}
@media(max-width:825px){.grid{grid-template-columns:100%}main,.nav{padding:0 14px}section{padding:15px}.nav,.file{gap:8px}.nav a{font-size:12px}.file a{padding-inline:8px}.nav img{width:32px}.file{font-size:13px}}
@media(prefers-color-scheme:dark){:root{--bg:#101722;--card:#192333;--fg:#e2e9f5;--muted:#abbad0;--line:#304059;--blue:#8aacff}}</style>
<header><div class="nav"><img src="assets/infin.svg" alt=""><strong>infin</strong><a href="infin.html">配置工作台</a><a href="功能对照.md">验收报告</a></div></header>
<main><h1>下载与验收</h1><p>当前为开发预览。共 ${packs.length} 个文件，点击文件类型可展开查看文件名和 SHA-256。</p><div class="links">${categories.map(([t,id])=>`<a href="#${id}">${t}</a>`).join('')}</div><div class="grid">${blocks.join('')}</div></main></html>`
fs.writeFileSync('下载与验收.html',index)
fs.writeFileSync('SHA256SUMS.txt',checked.map(p=>p.digest+'  '+p.rel).join('\n')+'\n')
console.log('Verified '+packs.length+' package files')

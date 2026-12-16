const families=[
 ['auto','自动布局','monitor-smartphone','随窗口宽度调整'],
 ['desktop','桌面','monitor','Windows · macOS · Linux'],
 ['phone','手机','smartphone','iPhone · Android'],
 ['tablet','平板','tablet','iPad · Android 平板'],
 ['tv','电视','tv','遥控器与方向键'],
 ['router','软路由','router','局域网管理面板'],
 ['linux','Linux 终端','square-terminal','无图形界面 · 命令帮助']
]
const family=d=>families.find(f=>f[0]===d)
const device=()=>document.body.dataset.device
const isTouch=()=>['tablet','phone'].includes(device())
let activeFamily,byLatency=false,trial=0,timerId,noticeTime,sitePins=[-1,-1,-1]
function notifyUI(s){
 const el=$('#toast');el.textContent=s;el.classList.add('show')
 clearTimeout(noticeTime);noticeTime=setTimeout(()=>el.classList.remove('show'),2300)
}
function chooseDevice(){
 const opener=document.activeElement
 $('#overlay').innerHTML=`<dialog id="device-pick"><div class="heading"><h2 class="pick-logo">${/*DIALOG*/''}切换设备</h2><button class="ico" aria-label="关闭" onclick="this.closest('dialog').close()">${i('x')}</button></div>
 ${families.map(([k,n,icon,caption])=>`<button data-target="${k}" class="dChoice ${activeFamily===k?'chosen':''}">${tile(icon)}<div class="grow"><b>${n}</b><small>${caption}</small></div>${i(activeFamily===k?'circle-check':'chevron-right',18)}</button>`).join('')}<a class="to-console" href="?console=1">打开配置工作台 →</a><small>当前为演示数据，切换设备不会修改系统网络。</small></dialog>`
 const dialog=$('#device-pick'), list=[...dialog.querySelectorAll('[data-target]')]
 dialog.onclose=()=>{dialog.remove();if(opener&&opener.isConnected)opener.focus({preventScroll:true})}
 dialog.onclick=e=>{
  const button=e.target.closest('[data-target]')
  if (!button){
   const b=dialog.getBoundingClientRect()
   if(e.clientX<b.left||e.clientX>b.right||e.clientY<b.top||e.clientY>b.bottom)dialog.close()
   return
  }
  const next=button.dataset.target
  dialog.close()
  if(next!==activeFamily)location.hash=next
 }
 dialog.onkeydown=e=>{
  if(e.key==='Backspace'){e.preventDefault();dialog.close()}
  if(!e.key.startsWith('Arrow'))return
  e.preventDefault()
  const step=/Down|Right/.test(e.key)?1:-1
  list[(list.indexOf(document.activeElement)+step+list.length)%list.length].focus()
 }
 dialog.showModal()
 dialog.querySelector('.chosen')?.focus()
}
function pageTools(){
 const d=family(device())
 return `<div class="row"><button onclick="chooseDevice()" class="device-pill" aria-label="切换设备">${i(d[2],16)}<span>${d[1]}演示</span>${i('chevron-down',13)}</button><span class="divi"></span>
 <button class="ico" aria-label="切换明暗主题" onclick="theme()">${i(document.body.classList.contains('dark')?'sun':'moon')}</button>
 <button class="ico" aria-label="内核管理" onclick="page(7)">${i('bell')}${version?'':'<span class="dot"></span>'}</button></div>`
}
function smartSubtitle(){return mode!==0?['','全局模式下暂停','直连模式下暂停'][mode]:opts[2]?'按站点优选节点':'使用当前节点'}
function touchControls(){
 return item('shield-check','VPN 连接',on?'系统隧道已启用':'已断开',btn('on=!on;elapsed=0;render()','','toggle '+(on?'on':'')).replace('<button','<button aria-label="切换 VPN"'))+
 item('waypoints','Smart 选路',smartSubtitle(),toggle(2),'purple')+
 item('wifi','网络切换时重连','Wi-Fi 与移动数据',toggle(4),'mint')
}
function deviceSettings(){
 return item('monitor-smartphone','设备预览',family(device())[1],btn("chooseDevice()","切换设备",'blue'))+
 (isTouch()?item('cpu','内核版本','随应用更新',go(7,i('chevron-right'),'ico'))+item('route','路由规则','查看分流顺序',go(5,i('chevron-right'),'ico'))+item('activity','连接记录','查看模拟出口',go(4,i('chevron-right'),'ico')):'')
}
function simulateUpdate(){
 trial=1;render()
 clearTimeout(timerId)
 timerId=setTimeout(()=>{trial=0;version=1-version;if(cur===7&&device()==='desktop')render();notifyUI(version?'模拟更新完成 · 已保留旧版本':'模拟回退完成')},900)
}
function kernelPanel(){
 if(isTouch())return item('cpu','sing-box  v1.14.8','随应用版本一同更新',i('package-check'),'mint')+item('bell','接收新版本提醒','由应用商店管理安装包',toggle(5))
 return item('cpu','sing-box  v1.14.'+(version?9:8),'官方稳定版 · 桌面端',`<button class="action" onclick="simulateUpdate()" ${trial?'disabled':''}>${trial?'检查中…':version?'模拟回退':'模拟更新'}</button>`)+item('refresh-cw','自动更新','仅接收稳定版本',toggle(3))+item('shield-check','配置兼容性检查',trial?'正在检查本地配置…':version?'已通过 · 保留 v1.14.8':'更新前自动检查，不兼容时保留当前版本',i('check'),'mint')+'<p class="hint">版本号和更新过程为界面演示，不会下载或安装文件。</p>'
}
function smartPage(){
 const chips=['YouTube','GitHub','OpenAI']
 return item('waypoints','Smart 选路',smartSubtitle(),toggle(2),'purple')+
 (opts[2]&&mode===0?chips.map((n,j)=>item('globe',n,sitePins[j]===-1?'智能优选 · '+nodes[(idx+j)%4]:'已固定出口',`<select class="pin" aria-label="${n} 的出口" onchange="sitePins[${j}]=+this.value;render()">${['自动选择',...nodes].map((v,k)=>`<option value="${k-1}" ${k-1===sitePins[j]?'selected':''}>${v}</option>`).join('')}</select>`)).join(''):
 `<p class="hint">${mode!==0?'切回规则模式后，站点偏好会重新生效。':'已关闭智能选择，使用当前节点。'}</p>`)
}
function useNode(n){
 idx=n;if(mode===2)mode=0
 if(!cur){render();notifyUI('当前节点 · '+nodes[n])}else page(0)
}
function speedTest(){
 const base=[32,56,143,186]
 base.forEach((n,j)=>lat[j]=n+Math.floor(Math.random()*15)-7)
 render();notifyUI('模拟测速完成 · 4 个节点')
}
function filterNodes(input){
 const key=input.value.trim().toLowerCase()
 const rows=[...document.querySelectorAll('.secondary .node-item')]
 rows.forEach((e,j)=>{e.hidden=!e.innerText.toLowerCase().includes(key)&&!e.textContent.toLowerCase().includes(key)})
 $('#node-empty').hidden=rows.some(e=>!e.hidden)
}
function nodeBox(compact=false){
 let order=nodes.map((_,i)=>i)
 if(byLatency)order.sort((a,b)=>lat[a]-lat[b])
 const speedBtn=`<button class="link" onclick="speedTest()">${i('gauge',16)}重新测速</button>`
 return (compact?heading('代理节点 <span class="badge">4</span>',speedBtn):`<div class="node-tools"><label class="search">${i('search',16)}<input aria-label="搜索节点" placeholder="搜索节点或协议" oninput="filterNodes(this)"></label>${speedBtn}</div>`)+
 `<div class="node-sort"><span>Aurora Pro</span><button onclick="byLatency=!byLatency;render()">${byLatency?'延迟优先':'默认顺序'} ${i('arrow-up-down',13)}</button></div>`+
 order.map(j=>`<button class="node-item ${j===idx?'picked':''}" aria-pressed="${j===idx}" onclick="useNode(${j})">${flag(j)}<div class="grow"><b>${nodes[j]}</b><small>${['VLESS · TCP','Hysteria2','VMess · WS','Trojan · TLS'][j]}</small></div>${delay(j)}${(j===idx?i('check',17):'<span class="slot"></span>')}</button>`).join('')+
 (compact?'':`<p class="empty" hidden id="node-empty">未找到匹配的节点</p><div class="hint">点击节点设为默认出口。延迟与连接状态均为演示数据。</div>`)
}


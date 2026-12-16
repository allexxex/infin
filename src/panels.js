
// Overview and connection inspector. All endpoints and metrics here are local samples.
let compactRail=false,connectionQuery='',sortBySpeed=false
const fixtures=[
 ['www.youtube.com','TCP','Chrome','8.21 MB/s','724 MB','00:05:32',8210],
 ['github.com','TCP','Git','2.04 MB/s','91.8 MB','00:03:18',2040],
 ['www.douyin.com','UDP','Chrome','816 KB/s','42.7 MB','00:02:11',816],
 ['api.openai.com','TCP','ChatGPT','1.24 MB/s','3.5 MB','00:01:26',1240],
 ['fonts.googleapis.com','TCP','Chrome','174 KB/s','692 KB','00:00:09',174]
]
const smallBadge=n=>`<span class="badge">${n}</span>`
function flag(j){
 const jp='<circle fill="#d4223d" cx="12" cy="8" r="4.6"/>'
 const sg='<path fill="#e8243a" d="M0 0H24V8H0z"/><circle fill="white" cx="5" cy="4" r="3"/><circle fill="#e8243a" cx="6" cy="4" r="2.6"/>'+Array.from({length:5},(_,n)=>`<circle fill="#fff" cx="${7+1.7*Math.sin(n*1.257)}" cy="${4-1.7*Math.cos(n*1.257)}" r=".52"/>`).join('')
 const us='<path stroke="#c62840" stroke-width="1.25" d="M0 .6H24M0 3.07H24M0 5.54H24M0 8H24M0 10.46H24M0 12.93H24M0 15.4H24"/><path fill="#324b89" d="M0 0H11V8.6H0z"/>'+Array.from({length:20},(_,n)=>`<circle fill="white" cx="${1+2.1*(n%5)}" cy="${1.1+2.1*Math.floor(n/5)}" r=".45"/>`).join('')
 const de='<path fill="#17191c" d="M0 0H24V6H0z"/><path fill="#ffcc30" d="M0 10H24V16H0z"/><path fill="#e71d2e" d="M0 5.33H24V10.67H0z"/>'
 return `<span class="flag" aria-hidden="true"><svg viewBox="0 0 24 16"><rect width="24" height="16" fill="white"/>${[jp,sg,us,de][j]}</svg></span>`
}
function quick(){
 if(isTouch())return touchControls()
 return item('globe','系统代理','127.0.0.1:7890',toggle(0))+item('network','TUN 模式','接管系统流量',toggle(1))+item('waypoints','Smart 选路',smartSubtitle(),toggle(2))
}
function detailTarget(n){
 const pin=[0,1,-1,2,-1][n],fixed=pin>=0&&sitePins[pin]!==-1
 if(mode===2||(!mode&&n===2))return ['直连',mode===2?'直连模式':'国内站点']
 if(mode===1)return [nodes[idx],'全局模式']
 if(!opts[2])return [nodes[idx],'默认出口']
 return [nodes[fixed?sitePins[pin]:(idx+[0,1,0,2,0][n])%4],fixed?'手动指定':'Smart']
}
function inspectRecord(n){
 const [host,protocol,app,rate,total,age]=fixtures[n], [dest,rule]=detailTarget(n)
 const dialog=document.createElement('dialog')
 dialog.className='inspect'
 dialog.innerHTML=heading('连接详情',btn("this.closest('dialog').close()",i('x'),'ico').replace('<button','<button aria-label="关闭"'))+
 [['目标',host+':443'],['协议',protocol],['进程',app],['命中规则',rule],['实际出口',dest],['下载速率',rate],['已下载',total],['持续时间',age]].map(([k,v])=>`<div class="fact"><span>${k}</span><b>${v}</b></div>`).join('')+'<p class="hint">此连接来自本地演示数据。</p>'
 dialog.onclose=()=>dialog.remove()
 $('#overlay').append(dialog)
 dialog.showModal()
}
function connectionRows(){
 if(!on)return '<p class="empty">当前没有活跃连接</p>'
 let order=fixtures.map((_,n)=>n)
 if(cur===4)order=order.filter(n=>[...fixtures[n],...detailTarget(n)].join(' ').toLowerCase().includes(connectionQuery.trim().toLowerCase()))
 if(sortBySpeed)order.sort((a,b)=>fixtures[b][6]-fixtures[a][6])
 return order.map(n=>{
  const [host,proto,app,rate]=fixtures[n],[target,rule]=detailTarget(n)
  return `<button class="item record" onclick="inspectRecord(${n})"><span class="domain">${host}</span><span class="proto">${proto}</span><span class="process">${app}</span><span class="rule">${rule}</span><span class="route ${target==='直连'?'direct':''}">${target}</span><span class="speed">${rate}</span></button>`
 }).join('')||'<p class="empty">没有匹配的连接</p>'
}
function links(){
 const action=cur===4?`<label class="search">${i('search',15)}<input aria-label="搜索连接" placeholder="域名、进程或规则" oninput="connectionQuery=this.value;$('#rows').innerHTML=connectionRows()"></label>`:go(4,'全部连接'+i('chevron-right',14),'link')
 return heading('活跃连接 '+smallBadge(on?fixtures.length:0),action)+`<div class="record columns"><span>目标域名</span><span class="proto">协议</span><span class="process">进程</span><span class="rule">规则</span><span>出口</span><button class="speed" onclick="sortBySpeed=!sortBySpeed;render()">下载速率 ${i(sortBySpeed?'arrow-down':'arrow-up-down',12)}</button></div><div id="rows">${connectionRows()}</div>`
}
function usage(compact=false){
 const content=`<div class="spread"><b>Aurora Pro</b><span>108.4 / 300 GB</span></div><div class="meter"><div style="width:36.13%"></div></div>`
 if(compact)return `<button class="subscription" onclick="page(2)" aria-label="查看 Aurora Pro 订阅用量">${content}</button>`
 return heading('本月订阅用量')+`<div class="usage">${content}<div class="spread foot"><span>已用 36.1%</span><span>18 天后重置</span></div></div>`
}
function sessionPanel(){
 const live=`<span class="status"><span class="live"></span>${on?'已连接':'已断开'}</span>`
 const place=go(1,(mode===2?i('earth',17)+'本地直连':flag(idx)+`<b>${nodes[idx]}</b>`)+(on&&mode!==2?delay(idx):'')+i('chevron-down',14),'loc')
 const modes=`<div class="seg" aria-label="出站模式">${['规则','全局','直连'].map((n,j)=>btn('mode='+j+';render()',n,j===mode?'on':'').replace('<button',`<button aria-pressed="${mode===j}"`)).join('')}</div>`
 const control=`<button class="power ${isTouch()?'toggle '+(on?'on':''):''}" aria-label="${on?'断开连接':'启动连接'}" aria-pressed="${on}" onclick="on=!on;elapsed=0;render()">${isTouch()?'':i('power',16)+(on?'断开连接':'启动连接')}</button>`
 return `<section class="hero ${on?'':'offline'}">
  <div class="session-state">${live}<time>00:00:00</time></div>
  <div class="session-node"><small>当前节点</small>${place}</div>
  <div class="session-mode"><small>出站模式</small>${modes}</div>
  ${control}</section>`
}
function home(){
 const phone=device()==='phone'
 const net=sessionPanel()
 const actions=`<section class="quick">${heading('网络设置')}${isTouch()?item('waypoints','Smart 选路',smartSubtitle(),toggle(2))+item('wifi','网络切换时重连','',toggle(4))+
 `<button class="item more-row" onclick="page(4)">${tile('activity')}<b>活跃连接</b><span>${on?5:0}</span>${i('chevron-right',16)}</button>`:quick()}${usage(true)}</section>`
 if(phone)return `<div class="overview">${net}${trafficPanel()}${actions}</div>`
 return `<div class="overview">${net}${trafficPanel()}${actions}<section class="list">${links()}</section><section class="node-panel">${nodeBox(true)}</section></div>`
}
function railButton(n){
 return `<button class="nav ${cur===n?'on':''}" title="${pages[n]}" onclick="page(${n})">${i(icons[n],18)}<span>${pages[n]}</span></button>`
}
function desktopSide(){
 return `<aside class="rail"><button class="brand" onclick="page(0)" aria-label="infin 主页">${logo}<span>infin</span></button>
 ${[0,1,2,3].map(railButton).join('')}<div class="sep"></div>${[4,5].map(railButton).join('')}<div class="grow"></div>
 ${railButton(6)}<button class="coreBtn" aria-label="内核管理" onclick="page(7)">${i('cpu',18)}<span>sing-box<small>v1.14.${version?9:8}${version?'':' · 可更新'}</small></span>${i('chevron-right',15)}</button></aside>`
}
function render(){
 logo=brandMark();updateIcon()
 if(device()==='router')return renderRouter()
 if(device()==='tv')return renderTV()
 if(device()==='linux')return renderTerminalHelp()
 const pad=device()==='tablet',phone=device()==='phone'
 const surface=cur?`<div class="secondary ${cur===4?'full-logs':''}">${subs()}</div>`:home()
 const back=phone&&[4,5,7].includes(cur)?go(6,i('arrow-left',19),'ico'):''
 const title=phone&&!cur?'<h1 class="phone-mark" aria-label="infin 概览">'+logo+'infin</h1>':'<h1>'+pages[cur]+'</h1>'
 const menu=isTouch()?'':`<button class="ico collapse" onclick="compactRail=!compactRail;render()" aria-label="展开或收起侧栏">${i('panel-left',18)}</button>`
 $('#app').innerHTML=`<div class="client ${compactRail&&!isTouch()?'compact':''}">${pad?padNav():phone?'':desktopSide()}<main><div class="head"><div class="row">${menu}${back}${title}</div>${pageTools()}</div><article>${surface}</article></main>${phone?mobileNav():''}</div>`
 if(!cur){tick();plot()}
 if(cur===4)$('.search input').value=connectionQuery
}

function mobileNav(){
 return '<div class="mobile">'+[0,1,2,3,6].map(j=>go(j,i(icons[j],20)+['概览','节点','订阅','Smart','','','设置'][j],(cur===j||(j===6&&cur>3))?'on blue':'')).join('')+'</div>'
}
function padNav(){
 return `<div class="padnav"><button class="brand" onclick="page(0)" aria-label="infin 主页">${logo}</button>${[0,1,2,3,4,5,6].map(j=>go(j,i(icons[j],22)+['概览','节点','订阅','Smart','连接','规则','设置'][j],'padbtn '+(cur===j?'on':''))).join('')}</div>`
}


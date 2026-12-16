const $=s=>document.querySelector(s),i=(s,n=19)=>'<svg width="'+n+'" height="'+n+'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">'+paths[s]+'</svg>',btn=(a,t,c='')=>'<button class="'+c+'" onclick="'+a+'">'+t+'</button>',go=(n,t,c)=>btn('page('+n+')',t,c)
let cur=0,on=true,mode=0,idx=0,opts=[true,false,true,true],version=0,range=0,elapsed=5076
const pages=['概览','代理节点','订阅管理','Smart 选路','连接记录','路由规则','设置','内核管理'],icons=['layout-dashboard','globe','layers','waypoints','activity','route','settings','cpu'],nodes=['日本 · 东京 01','新加坡 · 狮城 02','美国 · 洛杉矶 01','德国 · 法兰克福 01'],lat=[32,56,143,186]
const designs=/*LOGO*/''
const iconParam=new URLSearchParams(location.search).get('logo')
const currentDesign=Object.hasOwn(designs,iconParam)?designs[iconParam]:designs.loop
function isNight(){return document.body.classList.contains('dark')||document.body.dataset.device==='linux'}
function brandMark(prefix='inf'){
 return currentDesign[+isNight()].replaceAll('infinID',prefix)
}
function updateIcon(){
 document.querySelector('link[rel="icon"]').href=currentDesign[2+Number(isNight())]
}
let logo=brandMark()
const delay=j=>'<span class="delay">'+i('signal',16)+lat[j]+' ms</span>',heading=(t,r='')=>'<div class="heading"><h2>'+t+'</h2>'+r+'</div>',tile=(a,c='')=>'<span class="tile '+c+'">'+i(a,18)+'</span>'
function toggle(j){return btn('flip('+j+')','', 'toggle '+(opts[j]?'on':'')).replace('<button','<button aria-pressed="'+opts[j]+'" aria-label="切换'+['系统代理','TUN','Smart 选路','自动更新','网络重连','版本提醒'][j]+'"')}
function flip(j){opts[j]=!opts[j];render()}
function item(a,t,s,r,c=''){return '<div class="item">'+tile(a,c)+'<div class="grow"><b>'+t+'</b><small>'+s+'</small></div>'+r+'</div>'}
function page(n){cur=n;render();window.scrollTo(0,0)}
function subs(){if(cur===1)return nodeBox();
if(cur===2)return usage()+item('layers','Aurora Pro','已同步 · 4 个节点',go(1,'查看节点 →','blue'))
if(cur===3)return smartPage()
if(cur===4)return links()
if(cur===5)return ['本地网络','中国大陆','其余流量'].map((n,j)=>item('route',n,['IP 私有地址','国内站点','默认出口'][j],j<2?'DIRECT':nodes[idx])).join('')
if(cur===6)return deviceSettings()+item('moon','深色模式','',btn('theme()','','toggle '+(isNight()?'on':'')).replace('<button','<button aria-label="深色模式" aria-pressed="'+isNight()+'"'))+quick()
if(cur===7)return kernelPanel()}
function theme(){document.body.classList.toggle('dark');render()}
function tick(){if($('time:not(.rt-time)'))$('time:not(.rt-time)').textContent=new Date(1000*(on?elapsed:0)).toISOString().slice(11,19)}


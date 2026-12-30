// Desktop renderer. A single WebView owns navigation and the protected workspace.
function studioEnabled(){return studioDesktop&&!backgroundRefresh}
const studioNav=[0,3,2,4,5]
const studioSections=[7,6,8,10,11]
const studioLabel=n=>({2:'订阅',9:'高级工具'})[n]||names[n]
const studioLocked=()=>!!(vaultBlob&&!lockKey)
function studioLandscape(sky){
 let seed=415;
const rnd=()=>((seed=(1664525*seed+1013904223)>>>0)/4294967296);
function mountain(el){
 el.append(document.getElementById('studio-fuji').content.cloneNode(true));
 const draw=(sel,fn,num)=>{let result='';for(let i=0;i<num;i++) result+=fn(i);el.querySelector(sel).innerHTML=result};
 draw('.stars',()=>'<circle cx="'+rnd()*960+'" cy="'+rnd()*109+'" r="'+(.3+rnd()*.7)+'" opacity="'+rnd()+'"/>',92);
 draw('.ripples',i=>{
 const y=201+rnd()*99,x=i<65?775+(rnd()-.5)*(28+(y-200)*1.1):rnd()*960;
 return '<rect x="'+x+'" y="'+y+'" width="'+(2+rnd()*(i<65?17:58))+'" height="'+(.3+rnd()*.9)+'" opacity="'+(rnd()*.52+.16)+'" fill="var('+(i<65?'--sun':rnd()<.5?'--snow':'--rock')+')"/>';
 },345);
 function tree(x,y,h){return '<use href="#ifpine" transform="translate('+x+' '+(y-h)+') scale('+h/46+')"/>'}
 draw('.grove',i=>{
 const x=i<145?261+rnd()*235:811+rnd()*149;
 const y=i<145?190+(x-261)*.24:234-(x-811)*.32;
 return tree(x,y,6+rnd()*(i<145?(505-x)*.17:(x-802)*.31))
 },253);
 draw('.near',i=>{
 const x=i<86?245+rnd()*252:864+rnd()*103;
 const y=i<86?211+(x-245)*.36:273-(x-864)*.71;
 return tree(x,y,5+rnd()*(i<86?(500-x)*.24:(x-860)*.78))
 },180);
}
 mountain(sky)
 function art(scene){
 if(sky.dataset.scene===scene)return
 const [v,live]=scene.split('/')
 sky.dataset.scene=scene
 sky.dataset.pic=v
 sky.dataset.live=live
 sky.querySelector('.gate').style.opacity=['home','more'].includes(v)?1:0;
 let shape='';
 if(v==='nodes'){
 shape='<g transform="translate(870 95) scale(.93 1)"><path d="M-1 0h2v52h-2zM-2 9h4v22h-4zM-38 160h76l7 12h-90z"/>';
 for(let i=0;i<7;i++)shape+='<rect x="-4" width="8" height="1.6" y="'+(12+i*3)+'"/>';
 for(let i=0;i<5;i++){
 const w=29+i*4,y=35+i*26;
 shape+='<g transform="translate(0 '+y+') scale('+w/40+' 1)"><rect x="-21" y="14" width="42" height="16"/><path d="M-40 12Q-24 15 0 -4Q24 15 40 12L33 18L0 20L-33 18Z"/><path d="M-19 20h38v5h-38Z" fill="var(--blush)" opacity=".68"/><path d="M-15 19v7M-8 19v7M0 19v7M8 19v7M15 19v7" stroke="var(--ink)" stroke-width="2"/></g>';
 }
 shape+='</g><path d="M750 272Q811 238 875 246L931 217V299H814Z"/>';
 }else if(v==='subs'){
 for(const [x,y,z] of [[739,246,1],[593,226,.5],[820,214,.38]])shape+='<g transform="translate('+x+' '+y+') scale('+z+')"><path d="M-23 0h49l-7 6h-34ZM1-4v-57L-21-4ZM5-47l15 43H5Z"/><path d="M-16 10h32l-12 3 10 3-16 5Z" opacity=".27"/></g>';
 }else if(v==='sessions'){
 let z=13;const r=()=>((z=z*73%571)/571);
 for(let x=490;x<955;x+=11){let y=191-58*r()*(x-455)/500;shape+='<rect x="'+x+'" y="'+y+'" width="13" height="'+(201-y)+'" opacity=".78"/>';
 for(let dy=y+4;dy<199;dy+=6)if(r()>.43)shape+='<rect x="'+(x+3)+'" y="'+dy+'" width="5" height="2" fill="var(--lit)" opacity=".75"/>'}
 shape+='<path d="M836 201Q859 157 861 76H864Q865 157 890 201H878Q862 166 848 201ZM863 83V43M850 121H875V128H850Z" stroke="var(--ink)" stroke-width="3"/><path d="M850 124h25M857 86h11" stroke="var(--lit)" stroke-width="3"/><circle cx="863" cy="42" r="2" fill="#fa8767"/>';
 }else if(v==='teams'||v==='rules'){
 shape='<g fill="none" stroke="var(--ink)" stroke-width="3"><path d="M440 226Q518 226 561 143Q646 261 801 130Q850 195 960 199M560 224V124M801 217V112" /><path d="M431 220L940 210" stroke-width="7"/>';
 for(let x=572;x<800;x+=12){let u=(x-561)/240;let y=(1-u)*(1-u)*143+2*u*(1-u)*261+u*u*130;shape+='<path d="M'+x+' '+y+'V214" stroke-width="1.3"/>'}
 shape+='</g><path d="M554 136h12v98h-12zM795 124h12v101h-12z"/>';
 if(v==='teams')shape='';
 }
 if(v==='teams')for(const [x,y,z] of [[827,69,.87],[526,105,.47],[740,142,.24]])shape+='<g transform="translate('+x+' '+y+') scale('+z+')"><path d="M-7 34C-10 23-27 12-27-6a27 27 0 0 1 54 0C27 12 10 23 7 34Z" fill="var(--ridge)"/><path d="M-3 34C-8 15-27-30 0-33Q-10-22-3 34M3 34Q27-22 0-33Q10-22 3 34" fill="var(--lit)"/><path d="M-5 38h10l-1 7h-8Z"/></g>';
 sky.querySelector('.scenery').innerHTML=shape;
}
 function orbSize(art,w,h){
 if(!w||!h)return;
 const r=Math.min(w/28,h/9.5),o=art.querySelector('.orb');
 o.setAttribute('rx',r*960/w);o.setAttribute('ry',r*300/h)
}
 // Keep both SVG trees mounted. Tab changes only replace the small foreground
 // details and crossfade the two landscapes, including during rapid navigation.
 const second=sky.cloneNode(false)
 second.innerHTML=sky.innerHTML.replaceAll('id="if','id="second-if').replaceAll('#if','#second-if')
 sky.after(second)
 const layers=[sky,second]
 const observer=new ResizeObserver(entries=>{
  for(const entry of entries)orbSize(entry.target,entry.contentRect.width,entry.contentRect.height)
 })
 for(const layer of layers)observer.observe(layer.querySelector('svg'))
 second.style.opacity=0
 return value=>{
  if(sky.dataset.scene===value)return
  if(!sky.dataset.pic||matchMedia('(prefers-reduced-motion:reduce)').matches){
   art(value);return
  }
  const previous=sky
  sky=previous===second?layers[0]:second
  art(value)
  for(const layer of layers)for(const fx of layer.getAnimations())fx.cancel()
  sky.style.zIndex=-2;previous.style.zIndex=-1
  sky.style.opacity=1;previous.style.opacity=0
  previous.animate([{opacity:1},{opacity:0}],{duration:320,easing:'cubic-bezier(.25,.64,.22,1)'})
 }
}
let studioArt,studioLast=-1,studioContent='',studioPid=0,studioOrigin=0
function studioModes(){
 return '<div class="studioModes" role="group" aria-label="出站模式">'+['规则','全局','直连'].map((a,n)=>'<button data-act="mode:'+n+'" aria-pressed="'+(model.mode===n)+'">'+a+'</button>').join('')+'</div>'
}
function studioHead(){
 if(studioLocked()&&tab!==10&&tab!==11)return {eye:'安全与备份',title:'工作区已锁定',detail:'输入密码后继续使用本机配置'}
 const all=tab===2?model.profiles.filter(p=>!p.strategyOwned):model.profiles
 if(tab===0){
  if(model.mode===2)return {eye:'直连模式',title:'直连',detail:'不经过代理线路'}
  if(!all.some(p=>p.enabled&&p.nodes?.length))return {eye:'',title:all.length?'启用订阅':'添加订阅',detail:all.length?'选择需要使用的订阅':'通过链接、文件或手动输入添加线路'}
  return studioMainRoute()
 }
 if(tab===3){
  if(studioProfilesOpen())return {eye:'策略组',title:studioProfilesTitle()||'策略配置',detail:'正在使用　'+studioProfileName()}
  return studioGroupHeader()
 }
 if(tab===2)return {eye:'订阅管理',title:all.length+' 份订阅',detail:all.reduce((n,p)=>n+p.nodes.length,0)+' 条线路　·　'+all.filter(deskScheduled).length+' 份自动更新'}
 if(tab===4)return {eye:['规则模式','全局策略组','直连模式'][model.mode],title:stat.running?liveRows().length+' 条连接':'暂无连接',detail:stat.running?'↓ '+fmt(historyDown.at(-1))+'/s　　↑ '+fmt(historyUp.at(-1))+'/s':'启动代理后可查看连接和分流结果'}
 if(tab===5)return {eye:'路由规则　·　'+studioProfileName(),title:(model.policy.rules.filter(x=>x.enabled).length+1)+' 条规则',detail:model.mode===0?'未匹配时使用 '+model.policy.final:'切换到规则模式后生效'}
 const desc={7:'系统代理、端口与设备接入',6:'解析器、域名映射与分流',8:'本机事件与调试记录',10:'保护本机数据与迁移配置',11:inlineWindows?'infin Windows 客户端与 sing-box 内核':'sing-box 版本、更新与回退',9:'模块、调试与运行方案'}
 return {eye:'设置',title:studioLabel(tab),detail:desc[tab]||''}
}
function studioClock(){
 if(!stat.running||!stat.pid||!Number.isFinite(stat.uptime))return ''
 if(studioPid!==stat.pid||Math.abs((Date.now()-studioOrigin)/1000-stat.uptime)>3){
  studioPid=stat.pid;studioOrigin=Date.now()-stat.uptime*1000
 }
 const t=Math.max(0,Math.floor((Date.now()-studioOrigin)/1000))
 return [Math.floor(t/3600),Math.floor(t/60)%60,t%60].map(n=>String(n).padStart(2,'0')).join(':')
}
function studioHero(){
 const head=studioHead(),home=tab===0&&!studioLocked()
 const eye=home?studioNetworkStatus():head.eye
 const has=home&&model.profiles.some(p=>p.enabled&&p.nodes.length)
 const action=home&&!has&&model.mode!==2?'goto:2':'goto:3'
 const title=esc(head.title)
 const main=home?'<button class="st-location" data-act="'+action+'" title="'+title+'"><span>'+title+'</span>'+i('chevron-right',23)+'</button>':'<h1 title="'+title+'">'+title+'</h1>'
 const prefix=home||tab===3&&!studioProfilesOpen()?'<b class="st-light '+(studioJob?'pending':connected&&stat.running?'on':'')+'"></b>':i(symbols[tab],15)
 return '<div class="st-eyebrow">'+prefix+'<span>'+esc(eye)+'</span>'+(home?'<time></time>':'')+'</div>'+main+'<div class="st-desc" title="'+esc(head.detail)+'">'+(home&&has?i('signal',16):'')+'<span>'+esc(head.detail)+'</span></div>'
}
function studioGraph(rows,color){
 if(!stat.running||rows.length<2)return '<span class="st-flat"></span>'
 const values=rows.slice(-38),scale=Math.max(...values,1)
 const d=values.map((v,k)=>(k?'L':'M')+(k*146/(values.length-1)).toFixed(2)+' '+(41-36*v/scale).toFixed(2)).join(' ')
 return '<svg class="st-plot" style="color:var(--'+color+')" viewBox="0 0 146 46" aria-hidden="true"><defs><linearGradient id="gradient-'+color+'" x2="0" y2="1"><stop stop-color="currentColor" stop-opacity=".2"/><stop offset="1" stop-color="currentColor" stop-opacity="0"/></linearGradient></defs><path d="'+d+' L146 46 H0Z" fill="url(#gradient-'+color+')"/><path d="'+d+'" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"/></svg>'
}
function studioTraffic(){
 const live=stat.running&&lastTraffic&&!readIssues.connections
 const speed=(label,icon,series,color)=>{
  const [v,unit]=fmt(live?series.at(-1):0).split(' ')
  return '<div class="st-speed"><div><small>'+i(icon,15)+label+'</small><strong>'+v+'</strong> '+unit+'/s</div>'+studioGraph(series,color)+'</div>'
 }
 return speed('下载','arrow-down',historyDown,'accent')+speed('上传','arrow-up',historyUp,'green')+'<button data-act="goto:4"><div><small>活跃连接 '+i('chevron-right',14)+'</small><strong>'+(live?liveRows().length:0)+'</strong></div></button>'
}
function studioShareButton(quick=false){
 if(!inlineWindows)return ''
 const text=stat.share?'代理共享 · 已开启':'代理共享'
 return quick?mini('st-share',text,'radio-tower'):'<button data-act="st-share">'+i('radio-tower',15)+text+'</button>'
}
function studioOverview(){
 return '<div class="st-traffic">'+studioTraffic()+'</div><div class="st-controls">'+studioModes()+'<div class="st-bottom"><button data-act="goto:7">'+i('ethernet-port',15)+'混合端口　'+esc(model.policy.port)+'</button>'+studioShareButton()+'<button data-act="goto:6">'+i('server',15)+'DNS　'+(model.policy.smartDNS?'智能分流':model.policy.dnsProfile?'配置覆盖':model.policy.dnsType==='local'?'系统解析':esc(model.policy.dnsType.toUpperCase()))+'</button></div></div>'
}
function studioSettings(){
 return '<div class="st-settings" aria-label="设置分类">'+studioSections.map(n=>'<button data-act="goto:'+n+'" aria-pressed="'+(n===tab)+'">'+i(symbols[n],16)+studioLabel(n)+'</button>').join('')+'</div>'
}
function studioTop(){
 const brand='<button class="st-logo" data-act="goto:0" aria-label="infin 概览"><svg viewBox="0 0 46 28" width="36" height="24" aria-hidden="true">        <path d="M23 14C28 8 31 4 35 4c11 0 11 20 0 20C26 24 20 4 11 4C0 4 0 24 11 24c5 0 8-5 12-10" fill="none" stroke="currentColor" stroke-width="5.5" stroke-linecap="round"/>        <path d="M28 8C34 1 41 4 42.6 11" stroke="var(--wash)" stroke-width="5.5" fill="none" stroke-linecap="round"/>      </svg>infin</button>'
 const update=!inlineWindows?'':'<button class="st-update-link" data-act="goto:11" aria-label="应用更新" hidden>'+i('download',16)+'<span></span></button>'
 return '<header class="st-top">'+brand+'<nav aria-label="主导航">'+studioNav.map(n=>'<button data-act="goto:'+n+'">'+studioLabel(n)+'</button>').join('')+'<span class="st-indicator"></span></nav><div class="st-right">'+update+'<button id="desk-save" class="st-saved" data-act="goto:10" title="安全与备份"></button><button class="w-theme" data-act="theme" title="切换明暗主题" aria-label="切换明暗主题">'+i(isNight()?'sun':'moon',18)+'</button><button class="st-gear" data-act="goto:7" title="设置" aria-label="设置">'+i('sliders-horizontal',18)+'</button></div></header>'
}
function studioUpdate(selector,html){
 const el=$(selector)
 if(el&&el._studio!==html){el.innerHTML=html;el._studio=html}
}
function studioSyncHero(){
 const info=$('.st-info'),html=studioHero()
 if(!info||info._studio===html)return
 const button=info.querySelector('.st-location')
 // Keep the actual click target attached across a poll between down and up.
 if(button&&tab===0&&!studioLocked()){
  const next=document.createElement('template')
  next.innerHTML=html
  const title=next.content.querySelector('.st-location')
  if(title&&title.dataset.act===button.dataset.act){
   button.title=title.title
   button.querySelector('span').textContent=title.title
   info.querySelector('.st-eyebrow').replaceWith(next.content.querySelector('.st-eyebrow'))
   info.querySelector('.st-desc').replaceWith(next.content.querySelector('.st-desc'))
   info._studio=html
   return
  }
 }
 studioUpdate('.st-info',html)
}
function studioIndicator(){
 const el=$('.st-top [aria-current=page]'),line=$('.st-indicator')
 if(!line)return
 line.style.opacity=el?'1':'0'
 if(el)line.style.transform='translateX('+(el.offsetLeft+el.offsetWidth/2-10)+'px)'
}
function studioMount(app){
 if(!app.querySelector('.st-top')){
  app.innerHTML=studioTop()+'<main class="w-main"><div id="desk-retry" role="alert" hidden>本机保存失败，请重试或导出加密备份。'+mini('retry-save','重试保存','refresh-cw')+'</div><section class="st-hero"><div class="st-land" aria-hidden="true"></div><div class="st-copy"></div></section><div class="st-pending"></div><article></article></main>'
  $('.st-copy').innerHTML='<div class="st-info"></div><div class="st-power"></div>'
  studioArt=studioLandscape($('.st-land'))
  setInterval(()=>{if(pane.visible&&tab===0&&stat.running){const time=$('.st-copy time');if(time)time.textContent=studioClock()}},1000)
  new ResizeObserver(studioIndicator).observe($('.st-top nav'))
 }
 const changed=studioLast!==tab
 const buttons=app.querySelectorAll('.st-top nav button')
 buttons.forEach((b,k)=>studioNav[k]===tab?b.setAttribute('aria-current','page'):b.removeAttribute('aria-current'))
 $('.st-gear').classList.toggle('selected',tab>=6)
 studioIndicator()
 const hero=$('.st-hero'),page=app.querySelector('article')
 hero.classList.toggle('st-tall',tab===0&&!studioLocked())
 const locked=studioLocked()&&tab!==10&&tab!==11
 if(locked)page.innerHTML='<div class="st-lock">'+mini('unlock','解锁配置','lock-keyhole','primary')+mini('goto:10','管理备份')+(stat.running?mini('stop','停止代理'):'')+'</div>'
 else{
  const tools=tab===7?'<div class="st-quick"><span class="st-local"></span>'+studioGroupSettings()+studioShareButton(true)+mini('goto:9','高级工具','square-terminal')+'</div>'+(inlineWindows?'<section class="st-tun-service" aria-label="TUN 服务"></section>':note('系统代理取决于当前桌面环境。TUN 需要系统网络权限，未授权时可使用「仅运行本机端口」。')):''
  page.innerHTML=(tab>=6?studioSettings()+tools:'')+body()
 }
 page.dataset.st=String(tab)
 const key=tab+'-'+(tab===3&&studioProfilesOpen()?studioProfilesTitle():'')
 if((changed||key!==studioContent)&&!matchMedia('(prefers-reduced-motion:reduce)').matches){
  const shift=studioNav.indexOf(tab)<studioNav.indexOf(studioLast)?-1:1
  const show=(el,x,y)=>el.animate([{opacity:.15,transform:'translate('+x+'px,'+y+'px)'},{opacity:1,transform:'none'}],{duration:290,easing:'cubic-bezier(.21,.76,.28,1)'})
  show(page,9*shift,4);show($('.st-copy'),tab===0?0:10*shift,0)
 }
 if(key!==studioContent&&tab===3&&studioProfilesOpen())pane.pages.delete(3)
 studioContent=key;studioLast=tab
 studioSync()
}
function studioReady(){
 if(studioLocked())return
 if(tab===3){
  if(studioProfilesOpen())studioProfilesReady()
  else studioGroupReady()
 }
 if(tab===6)studioDNS()
 if(inlineWindows&&tab===7&&!studioJob)studioRefreshTunService()
}
function studioSync(){
 if(!$('.st-copy'))return
 const scene=({0:'home',2:'subs',3:'teams',4:'sessions',5:'rules'})[tab]||'more'
 studioArt?.(scene+'/'+(connected&&stat.running?'on':'off'))
 if(inlineWindows&&typeof studioAppUpdateSync==='function')studioAppUpdateSync()
 studioSyncHero()
 if($('.st-copy time'))$('.st-copy time').textContent=studioClock()
 studioNetworkSync()
 if(studioLocked())return
 for(const button of document.querySelectorAll('[data-act="st-share"]')){
  const caption=stat.share?'代理共享 · 已开启':'代理共享'
  if(button.lastChild.textContent!==caption)button.lastChild.textContent=caption
 }
 if(tab===0)studioUpdate('.st-traffic',studioTraffic())
 if(tab===3&&!studioProfilesOpen())studioGroupRefresh()
}

function studioDNS(){
 const title=$('#w-policy .ip-title')
 if(title)title.insertAdjacentHTML('beforeend',mini('st-dns','高级 JSON','file-text'))
}

// Listener grants are ephemeral host state. The dialog never persists peers or
// silently starts a listener when a workspace is restored.
async function studioShareDialog(){
 if($('dialog[open]'))return
 const first=await api('desktop/share')
 if($('dialog[open]'))return
 const form=openDialog('代理共享','<div class="st-share" aria-live="polite"></div>')
 const root=form.querySelector('.st-share'),dialog=form.closest('dialog')
 let last=null,busy=false,selected='',warning='',pendingGrant=''
 const command=(a,label,style='',ip='')=>'<button type="button" class="work-btn '+style+'" data-lan="'+a+'" data-ip="'+esc(ip)+'">'+label+'</button>'
 function show(data){
  if(last?.session!==data.session)pendingGrant=''
  const interfaces=data.interfaces||[],on=data.running,allowed=data.allowed||[],pending=data.pending||[]
  if(!interfaces.some(x=>x.bind===selected))selected=interfaces[0]?.bind||''
  const info=on?'<div class="st-host">'+i('radio-tower',22)+'<div><strong>'+esc(data.bind.split('/')[0])+':'+esc(data.port)+'</strong><small>HTTP / SOCKS5　·　仅已允许的设备</small></div>'+command('stop','停止共享','danger')+'</div>':
   !data.pid||!data.port?note('请先连接代理，再从这里选择共享的网络。'):!interfaces.length?note('当前没有可用的私有 IPv4 局域网地址。'):
   '<label class="w-field"><span>本机网络</span><select name="address">'+interfaces.map(x=>'<option value="'+esc(x.bind)+'" '+(selected===x.bind?'selected':'')+'>'+esc(x.name)+'　'+esc(x.bind)+'</option>').join('')+'</select></label>'+
   note('将在所选地址的 '+data.port+' 端口监听 HTTP 和 SOCKS5。设备首次连接会被拦截，允许后需重试。')+
   '<div class="st-host"><small>仅在可信局域网开启</small>'+command('start','开启共享','primary')+'</div>'
  const list=(title,rows,action,label)=>'<h3>'+title+' · '+rows.length+'</h3>'+rows.map(row=>{
   const ask=action==='allow'&&row.ip===pendingGrant
   return '<div class="st-host">'+i('smartphone',18)+'<div>'+esc(row.ip)+'<small>'+(action==='allow'?(ask?'确认这是你的设备后再授权':esc(when(row.at))):esc(row.active)+' 条连接')+'</small></div>'+command(ask?'grant':action,ask?'确认允许':label,ask?'primary':'',row.ip)+'</div>'
  }).join('')
  const html=info+(on?list('等待允许',pending,'allow','允许')+list('已允许',allowed,'revoke','撤销'):'')+
    note('授权依据局域网 IP。关闭共享、停止内核或切换网络后失效。不会自动修改系统防火墙。')+
    (warning?'<p role="alert" class="st-share-error">'+esc(warning)+'</p>':'')
  if(root._html!==html){root.innerHTML=html;root._html=html}
  last=data
 }
 show(first)
 async function refresh(payload){
  if(busy||!dialog.open)return
  busy=true;if(payload)root.inert=true
  try{
   const data=await api('desktop/share',payload)
   warning='';show(data)
   if(stat.share!==data.running){
    stat.share=!!data.running
    for(const b of document.querySelectorAll('[data-act="st-share"]'))b.lastChild.textContent=stat.share?'代理共享 · 已开启':'代理共享'
   }
  }catch(e){warning=problem(e);show(last)}
  finally{busy=false;root.inert=false}
 }
 root.onchange=ev=>{if(ev.target.name==='address')selected=ev.target.value}
 root.onclick=ev=>{
  const b=ev.target.closest('[data-lan]')
  if(!b||busy)return
  const {lan,ip}=b.dataset
  if(lan==='allow'){pendingGrant=ip;show(last);return}
  if(lan==='grant'&&pendingGrant!==ip)return
  pendingGrant=''
  if(lan==='start')return refresh({action:'start',expectedPID:last.pid,network:last.network,bind:selected,confirm:true})
  if(lan==='stop')return refresh({action:'stop',session:last.session})
  return refresh({action:lan==='grant'?'allow':'revoke',session:last.session,ip})
 }
 const timer=setInterval(()=>{if(!busy&&pane.visible&&!root.querySelector('select:focus'))refresh()},3000)
 dialog.addEventListener('close',()=>clearInterval(timer),{once:true})
}
function studioAction(action){
 if(action==='st-share'&&inlineWindows)return studioShareDialog()
 if(action!=='st-dns'||tab!==6)return
 if(deskDraft())return say('请先保存当前 DNS 设置。')
 const template={smartDNS:false,dnsType:'local',dnsAddress:'',dnsSystemSuffixes:'',strategy:'',cache:true,lookupByRule:false,resolveIPs:false,fakeIP:false,dnsProfile:'',dnsHosts:'',dnsPolicies:[]}
 const data=Object.fromEntries(Object.entries(template).map(([key,fallback])=>[key,model.policy[key]??fallback]))
 const form=openDialog('DNS 高级设置',note('编辑 infin 的 DNS 设置。保存前会校验服务器、解析规则和域名映射。')+
  '<textarea name="json" aria-label="DNS JSON" class="st-json" rows="16" spellcheck="false">'+esc(JSON.stringify(data,null,2))+'</textarea><button class="work-btn" type="button" data-pretty>格式化</button>',input=>{
   let value
   try{value=JSON.parse(input.get('json'))}catch{issue('JSON 格式有误，请检查引号、逗号和括号。')}
   if(!value||Array.isArray(value)||typeof value!=='object')issue('请输入 DNS 设置对象。')
   for(const [key,v] of Object.entries(value)){
    if(!Object.hasOwn(template,key)||typeof template[key]!==typeof v||Array.isArray(template[key])!==Array.isArray(v))issue('请检查设置项 '+key.slice(0,32))
   }
   const next={...model.policy,...value}
   try{
    InfinPolicy.dnsPlan(next)
    if(model.modules?.length)layeredPolicy({...model,policy:next})
   }catch(e){issue(e.message||'DNS 设置无效。')}
   const candidate={...model,policy:next}
   rememberVersion(model,candidate,'调整 DNS 之前')
   model.versions=candidate.versions||model.versions
   model.policy=next;markChanged('DNS 设置已保存')
  },'保存 DNS')
 form.querySelector('[data-pretty]').onclick=()=>{
  const area=form.elements.json
  try{area.value=JSON.stringify(JSON.parse(area.value),null,2)}
  catch{dialogError(form,{safe:true,message:'JSON 格式有误。'})}
 }
}

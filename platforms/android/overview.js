// Android owns network consent. A local listener alone is never a VPN.
const androidTV=new URLSearchParams(location.search).has('tv')
let androidScenery,androidSky
function androidRequestVPN(enable){
 const state=NativeInfin.vpnState()
 if(enable?state!==0||!stat.running:state!==2)return
 NativeInfin.setVPN(enable)
 setTimeout(poll,300)
}
async function androidConnect(){
 if(busy||NativeInfin.vpnState()!==0)return
 if(studioLocked())return protectDialog('unlock')
 if(!connected||!stat.available||readIssues.status)issue('请等待本机服务就绪。')
 if(stat.running&&!dirty)return androidRequestVPN(true)
 if(!list().length&&model.mode!==2)return importDialog()
 return apply('start',true)
}
// Only the explicitly confirmed "apply and reconnect" path may stop an active
// tunnel. Never attach the VPN to a stale or failed core after a profile edit.
async function androidApplyVPN(startRev,pid,execute,reconnect){
 const valid=()=>startRev===rev&&(stat.running?stat.pid:0)===pid&&!readIssues.status&&!studioLocked()
 if(!valid()||NativeInfin.vpnState()!==(reconnect?2:0))issue('配置或运行状态已变化，请重新确认。')
 if(reconnect){
  NativeInfin.setVPN(false)
  for(let k=0;k<55&&NativeInfin.vpnState()!==0;k++)await new Promise(done=>setTimeout(done,100))
  if(NativeInfin.vpnState()!==0)issue('VPN 未完全断开，未切换配置。')
  if(!valid())issue('状态已变化，请重新确认运行配置。')
 }
 await execute()
 if(!stat.running||!stat.pid||dirty||startRev!==rev)issue('未确认新配置生效，未连接 VPN。')
 androidRequestVPN(true)
}
function androidOverview(){
 const count=list().length
 const locked=studioLocked()
 const tools=locked?'':!count?'<section class="am-section"><h2>添加线路</h2><div class="am-options">'+
   mini('import','订阅','plus')+mini('config-groups','整份配置','file-text')+mini('add','手动添加','pencil')+'</div></section>':
   '<section class="am-section"><button class="am-link" data-act="android-tab:2">'+i('layers',18)+'订阅管理<span>'+model.profiles.length+' 份 · '+count+' 个节点</span>'+i('chevron-right',15)+'</button>'+policyRows()+'</section>'
 const prefs=locked?'':'<section class="am-section"><div class="am-modes" aria-label="出站模式">'+
   ['规则','全局','直连'].map((v,j)=>'<button data-act="mode:'+j+'" aria-pressed="'+(j===model.mode)+'">'+v+'</button>').join('')+'</div>'+
   '<button class="am-link" data-act="android-tab:5">'+i('route',18)+'路由规则<span>'+model.policy.rules.filter(x=>x.enabled).length+' 条</span>'+i('chevron-right',15)+'</button>'+
   '<button class="am-link" data-act="android-tab:6">'+i('server',18)+'DNS<span>'+esc(model.policy.dnsProfile?'已导入覆盖':model.policy.dnsType==='local'?'系统解析':model.policy.dnsType.toUpperCase())+'</span>'+i('chevron-right',15)+'</button>'+
   '<button class="am-link" data-act="android-tab:7">'+i('network',18)+'网络设置<span>端口 '+Number(model.policy.port)+'</span>'+i('chevron-right',15)+'</button></section>'
 return '<div class="am-home"><section class="am-hero"><div id="am-art" aria-hidden="true"></div><div id="w-session"></div></section>'+
  '<div id="am-pending" class="w-dirty" hidden><span></span>'+mini('android-reconnect','应用并重连','refresh-cw')+'</div>'+
  '<div id="am-issue" role="status" hidden></div>'+
  '<div id="am-stats" class="am-stats"></div>'+prefs+tools+
  (NativeInfin.appUpdate?'<button class="am-link am-vault" data-act="android-update">'+i('refresh-cw',17)+'应用更新<span id="am-update">'+esc(NativeInfin.appUpdateLabel())+'</span>'+i('chevron-right',15)+'</button>':'')+
  '<button class="am-link am-vault" data-act="android-tab:10">'+i('lock-keyhole',17)+'安全与备份<span>'+(androidAuto?'自动解锁已开启':lockKey?'已加密保存':locked?'待解锁':'临时会话 · 启用保存')+'</span>'+i('chevron-right',15)+'</button></div>'
}
function androidSession(vpn){
 const active=vpn===2,local=stat.running,locked=studioLocked()
 const ready=connected&&stat.available&&!readIssues.status
 const status=active?'VPN 已连接':vpn?'VPN 切换中':!ready?'等待本机服务':local?'仅本机代理':'未连接'
 const head=studioHead()
 const empty=!locked&&!list().length&&model.mode!==2
 const target=locked?'unlock':empty?'android-tab:2':'android-tab:3'
 const connect=active?mini('android-disconnect','断开 VPN','power'):
  vpn?'<button disabled>切换中…</button>':locked?mini('unlock','解锁','lock-keyhole'):
  !ready?mini('reconnect','重新检查','refresh-cw'):empty&&!local?mini('import','导入订阅','plus'):mini('android-vpn','连接 VPN','power')
 const secondary=vpn||locked||!ready?'':local?mini('stop','停止内核','square'):(empty?'':mini('start','仅本机','monitor-smartphone'))
 return '<div class="am-state"><span class="w-led '+(active?'running':local?'local':'')+'"></span>'+status+
   '<span class="am-version">'+(stat.version?'sing-box '+esc(stat.version):'')+'</span></div>'+
   '<button class="am-route" data-act="'+target+'"><strong>'+esc(head.title)+'</strong>'+i('chevron-right',19)+'</button>'+
  '<p>'+esc(local&&dirty&&!locked?'待应用 · '+['规则','全局','直连'][model.mode]+'模式':head.detail)+'</p><div class="am-actions">'+connect+secondary+
   (local&&dirty&&!vpn&&!locked?mini('start','应用更改'):'')+'</div>'
}
let androidSample
function androidCounters(vpn){
 if(vpn!==2){androidSample=null;return null}
 if(typeof NativeInfin.vpnCounters!=='function')return null
 const raw=NativeInfin.vpnCounters()
 if(!/^\d+,\d+,\d+$/.test(raw))return null
 const [id,tx,rx]=raw.split(','),up=Number(tx),down=Number(rx),time=performance.now()
 const prev=androidSample
 const same=prev&&prev.id===id&&up>=prev.up&&down>=prev.down
 if(same&&time-prev.time<250)return prev
 const seconds=same?(time-prev.time)/1000:0
 const speed=n=>seconds>0&&seconds<=6?n/seconds:null
 androidSample={id,up,down,time,upload:speed(up-(prev?.up||0)),download:speed(down-(prev?.down||0))}
 return androidSample
}
function androidMetrics(vpn){
 const live=stat.running&&lastTraffic&&!readIssues.connections&&!readIssues.status
 const counters=androidCounters(vpn)
 const unknown=stat.running&&!live||readIssues.status
 const rate=(series,key,label,icon)=>{
  const bytes=counters?counters[key]:live?series.at(-1):unknown?null:0
  const [value,unit]=Number.isFinite(bytes)?fmt(bytes).split(' '):['—','']
  return '<div><small>'+i(icon,14)+label+'</small><strong>'+value+'</strong> '+(unit?unit+'/s':'')+'</div>'
 }
 const totals=counters?'<div class="am-totals">本次 VPN　↓ '+fmt(counters.down)+'　↑ '+fmt(counters.up)+'</div>':''
 return rate(historyDown,'download','下载','arrow-down')+rate(historyUp,'upload','上传','arrow-up')+
  '<button data-act="android-tab:4"><small>活跃连接 '+i('chevron-right',13)+'</small><strong>'+(live?liveRows().length:unknown?'—':0)+'</strong></button>'+totals
}
function androidRefresh(){
 const update=$('#am-update')
 if(update)update.textContent=NativeInfin.appUpdateLabel()

 const vpn=NativeInfin.vpnState()
 const pending=$('#am-pending')
 const issue=$('#am-issue')
 const why=stat.running&&!studioLocked()&&traffic.tunIssue
 issue.hidden=!why
 const path=why&&vpn===2&&NativeInfin.vpnPath?.()
 issue.textContent=why?'近期网络错误 · '+why+(path?'\nVPN 出站 · '+path:''):''
 pending.hidden=!(stat.running&&dirty&&!studioLocked())
 if(!pending.hidden){
  pending.querySelector('span').textContent=vpn?'VPN 正在使用之前的配置。':'点击「应用更改」或「连接 VPN」使新配置生效。'
  pending.querySelector('button').hidden=vpn!==2
 }
 androidSky('home/'+(vpn===2||stat.running?'on':'off'))
 for(const [id,html] of [['#w-session',androidSession(vpn)],['#am-stats',androidMetrics(vpn)]]){
  const el=$(id)
  if(el.rendered===html)continue
  const focused=el.contains(document.activeElement)&&document.activeElement.dataset.act
  el.innerHTML=el.rendered=html
  if(focused)Array.from(el.querySelectorAll('[data-act]')).find(b=>b.dataset.act===focused)?.focus({preventScroll:true})
 }
}
function androidPageReady(){
 if(androidTV)return
 const main=$('.w-main')
 if(!main)return
 const header=main.querySelector('.w-head h1')
 if(tab===0&&header)header.innerHTML=brandMark('mobile')+'infin'
 main.insertAdjacentHTML('beforeend','<nav class="am-tabs" aria-label="快捷导航">'+
  [0,3,2,4].map(j=>'<button data-act="android-tab:'+j+'" '+(tab===j?'aria-current="page"':'')+'>'+i(symbols[j],19)+studioLabel(j)+'</button>').join('')+
  '<button data-act="menu" '+(![0,3,2,4].includes(tab)?'aria-current="page"':'')+'>'+i('menu',19)+'更多</button></nav>')
 const art=$('#am-art')
 if(!art)return
 if(!androidScenery){
  androidScenery=document.createElement('div')
  androidScenery.className='studio am-scene'
  androidScenery.innerHTML='<div class="st-land"></div>'
  androidSky=studioLandscape(androidScenery.firstChild)
 }
 art.append(androidScenery)
 androidRefresh()
}

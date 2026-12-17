// Local WireGuard pairing. A device can only forward through the grant
// assigned to its key. The admin dashboard stays on this machine.
const gatewayView=(()=>{
 function ports(value){
  const text=String(value||'').trim()
  if(!text)return []
  const fields=text.split(/[,，\s]+/)
  if(fields.length>16||fields.some(p=>!/^[1-9]\d{0,4}$/.test(p)||+p>65535))issue('请填写最多 16 个端口，范围 1 到 65535，用逗号分隔。')
  const numbers=fields.map(Number)
  if(new Set(numbers).size!==numbers.length)issue('请删除重复端口。')
  return numbers.sort((a,b)=>a-b)
 }
 function minutes(data){
  const choice=data.get('lifetime'),custom=choice==='custom'
  const value=custom?String(data.get('minutes')||'').trim():choice
  if(!/^\d{1,6}$/.test(value)||+value>525600||custom&&+value<1)issue('请设置 1 至 525600 分钟的授权时长，或选长期。')
  return +value
 }
 function bytes(value){
  let v=Number(value)||0,unit=0
  while(v>=1024&&unit<4){v/=1024;unit++}
  return Number(v.toFixed(unit?1:0))+' '+['B','KiB','MiB','GiB','TiB'][unit]
 }
 function policy(d){
  const scope=d.mode==='rules'?'公网 IPv4 · 跟随本机规则':d.mode==='service'?'仅 '+d.target:'公网 IPv4 · '+d.node
  const protocol=d.transport?d.transport.toUpperCase():'TCP 和 UDP'
  return scope+' · '+protocol+(d.ports?.length?' · '+d.ports.join(', '):'')
 }
 function status(d,g){
  if(d.expired)return '已到期'
  if(d.missingNode)return '固定节点不存在'
  if(d.paused)return '已暂停'
  if(!g.enabled)return '已授权'
  if(!g.active)return '等待恢复'
  const row=d.activity
  if(!row)return '未取得状态'
  if(!row.enabled)return '未接入'
  if(row.active>0)return row.active+' 条连接'
  if(row.session==='established')return '会话已建立'
  if(row.session==='handshake')return '正在握手'
  return row.established?'会话已结束':'尚无握手'
 }
 function evidence(d){
  const row=d.activity
  if(!row||!row.enabled||d.paused||d.expired)return ''
  const recent=row.established?'最近建立会话于 '+when(row.established):''
  const counters=row.active?'当前连接 · 上行 '+bytes(row.upload)+' · 下行 '+bytes(row.download):''
  return [recent,counters].filter(Boolean).join('　')
 }
 return {ports,minutes,policy,status,evidence,bytes}
})()

async function gatewayDialog(){
 if(!token)issue('需要连接本机服务。')
 const form=openDialog('设备与网关','<div data-gateway class="w-monitor"></div>',null)
 const root=form.querySelector('[data-gateway]')
 const dialog=form.closest('dialog')
 dialog.style.width='min(650px,96vw)'
 let last=null,serial=0,busy=false,refreshing=false
 const action=(label,code,kind='')=>'<button type="button" class="work-btn '+kind+'" data-gw="'+code+'">'+label+'</button>'
 const field=(name,label,values)=>'<label class="w-field"><span>'+label+'</span><select name="'+name+'">'+values.map(([value,title])=>'<option value="'+esc(value)+'">'+esc(title)+'</option>').join('')+'</select></label>'
 const upgrade='确认保存或启动后，旧版仍可运行主代理，但无法读取新版网关授权。请使用新版管理设备。'
 const duration=(renew=false)=>field('lifetime','授权时长',[...(renew?[['','请重新选择']]:[]),['0','长期，直到撤销'],['15','15 分钟'],['60','1 小时'],['480','8 小时'],['1440','1 天'],['10080','7 天'],['43200','30 天'],['custom','自定义分钟数']])+
  '<div data-minutes hidden>'+input('minutes','分钟数','','type="number" min="1" max="525600" step="1"')+'</div>'
 function durationEvents(view){
  const choice=view.elements.lifetime
  if(!choice)return
  const custom=view.querySelector('[data-minutes]')
  choice.onchange=()=>{
   custom.hidden=choice.value!=='custom'
   view.elements.minutes.disabled=custom.hidden
  }
  choice.onchange()
 }
 const deadlines=p=>p.expires?(p.expired?'已于 '+when(p.expires)+' 到期':'至 '+when(p.expires)):'长期授权'
 async function state(data,silent=false){
  const id=++serial
  const info=await api('gateway',data)
  if(!dialog.open||id!==serial)return
  if(silent&&(busy||document.hidden||document.querySelectorAll('dialog[open]').length>1))return
  if(!silent)form.querySelector('.w-error').hidden=true
  draw(info)
 }
 function device(p,i,g){
  const facts=gatewayView.evidence(p)
  const toggle=p.expired||p.missingNode?'':p.paused?action('恢复','resume-'+i):action('暂停','pause-'+i)
  return '<div class="w-split"><div class="w-grow" style="min-width:min(220px,100%)"><b>'+esc(p.label)+'</b>　<span class="'+(p.expired||p.missingNode?'w-bad':'w-metrics')+'">'+esc(gatewayView.status(p,g))+'</span>'+
   '<small>'+esc(gatewayView.policy(p))+'</small><small>'+esc(deadlines(p))+'</small>'+
   (facts?'<small>'+esc(facts)+'</small>':'')+
   '<details data-peer="'+esc(p.id)+'"><summary style="cursor:pointer;font-size:13px;color:var(--muted)">配对信息</summary>'+
   '<small>隧道地址 '+esc(p.ip)+'　密钥指纹 '+esc(p.fingerprint)+'</small><small>首次配对 '+esc(when(p.created))+'</small></details></div>'+
   '<div class="w-actions">'+toggle+(!g.enabled?action(p.expired?'续期':'时限','renew-'+i):'')+action('撤销','revoke-'+i,'danger')+'</div></div>'
 }
 function pairing(g,options){
  return '<details class="w-gateway" '+(!g.peers.length?'open':'')+'><summary>配对新设备</summary><div class="w-gw-fields">'+
   (!g.bind?'<div class="w-pair">'+field('bind','本机地址',[['','请选择私有网络'],...options])+input('listen','UDP 端口',51820,'type="number" min="1024" max="65535"')+'</div>':'')+
   '<div class="w-pair">'+input('label','设备名称','','placeholder="例如 我的平板" maxlength="32" autocomplete="off"')+
   field('policy','访问范围',[['','请选择用途'],['service','仅一个内网服务'],['rules','公网 IPv4 · 跟随本机规则'],...(g.nodes.length?[['node','公网 IPv4 · 固定节点']]:[])])+'</div>'+
   '<div data-node hidden>'+field('node','出口节点',g.nodes.map(n=>[n,n]))+'</div>'+
   '<div data-service hidden>'+input('target','同一子网的服务 IP 和端口','','placeholder="192.168.1.12:8080"')+note('仅授权这一个地址和端口。请确认你有权共享此服务，并且它不在本机。')+'</div>'+
   '<div class="w-pair"><div>'+field('transport','允许的协议',[['tcp','仅 TCP'],['udp','仅 UDP'],['','TCP 和 UDP']])+'</div><div>'+duration()+'</div></div>'+
   '<div data-public hidden><div class="w-pair">'+input('ports','允许的端口（选填）','','placeholder="如 443, 8443，留空允许全部"')+
   input('dns','客户端 DNS（选填，公网 IPv4）')+'</div>'+note('仅接管公网 IPv4，IPv6 仍遵循客户端网络设置。端口限制也适用于 DNS，填写 DNS 时请允许 UDP 端口 53。')+'</div>'+
   '<details class="w-gateway"><summary>使用设备已有的公钥（可选）</summary>'+input('public','WireGuard 公钥','','autocomplete="off" spellcheck="false" placeholder="留空则生成一次性扫码配置"')+note('不要在这里填写私钥。使用自备公钥时，请在对端补上对应私钥。')+'</details>'+
   checked('confirm',(g.upgradePending?'我同意升级网关授权。':'')+'我有权管理此网络，并授权上述设备、访问范围和时长')+action('生成配对配置','pair','primary')+
   '</div></details>'
 }
 function draw(g){
  last=g
  const peers=g.peers
  const here=g.interfaces.find(x=>x.bind===g.bind)
  const endpoint=g.bind?g.bind.split('/')[0]+':'+g.port:'未绑定接口'
  const options=g.interfaces.map(row=>[row.bind,row.name+' · '+row.bind])
  const active=g.enabled
  stat.gateway=!!active
  if(desktop)deskSync()
  const ready=g.pid&&g.enhanced&&g.networkMatches&&here&&g.enabledCount>0
  const major=active?action('停止接入','stop','danger'):ready?action('启动接入','start','primary'):''
  const focused=document.activeElement?.dataset.gw
  const opened=new Set([...root.querySelectorAll('[data-peer][open]')].map(el=>el.dataset.peer))
  const offset=dialog.scrollTop
  root.innerHTML='<div class="w-split"><div class="w-grow" style="min-width:min(220px,100%)"><span class="w-led '+(g.active?'running':'')+'"></span> <b>'+esc(g.state)+'</b><small>'+esc(endpoint)+' · 授权有效 '+g.enabledCount+' / '+peers.length+' 台</small></div><div class="w-actions">'+major+action('刷新','refresh')+'</div></div>'+
   (!g.enhanced?note('需要增强内核才能提供接入。'):!g.pid?note('如需提供接入，请先启动本机代理。'):g.networkProof?'<div>'+note('本机地址没变，但网络环境有变化。你可以切回原网络，或核对当前网络后再授权。')+action('核对当前网络','trust')+'</div>':g.bind&&(!here||!g.networkMatches)?note('当前网络与配对时不同。请切回原网络，若本机地址已变，请重新配对。'):'')+
   (g.upgradePending?note(upgrade):'')+
   (peers.length?'<div>'+peers.map((p,i)=>device(p,i,g)).join('')+'</div>':'')+
   (active?note((g.active&&!g.statsReady?'暂时无法读取设备状态。':'')+'此页每 5 秒更新一次。流量仅统计当前连接。新增设备或更改时限前请先停止接入。'):
    ready?checked('resume','断网时暂停，回到原网络后自动恢复接入'):'')+
   (!active&&g.pid&&g.enhanced&&options.length&&(!g.bind||here&&g.networkMatches)&&peers.length<32?pairing(g,options):
    !active&&!options.length?note('没有可用的私有 IPv4 地址。'):'')+
   note('局域网配对仅允许同一私有 IPv4 子网的设备。跨网访问需在网络设置中单独授权。不会更改本机路由、DHCP 或防火墙。重启主代理后需要手动启动接入。')+
   (!active&&g.bind?'<div class="w-actions">'+action('清除配对和密钥','forget','danger')+'</div>':'')
  for(const el of root.querySelectorAll('[data-peer]'))el.open=opened.has(el.dataset.peer)
  if(focused)[...root.querySelectorAll('[data-gw]')].find(x=>x.dataset.gw===focused)?.focus({preventScroll:true})
  dialog.scrollTop=offset
  durationEvents(form)
  const mode=form.elements.policy
  if(mode)mode.onchange=()=>{
   root.querySelector('[data-node]').hidden=mode.value!=='node'
   root.querySelector('[data-service]').hidden=mode.value!=='service'
   root.querySelector('[data-public]').hidden=!['rules','node'].includes(mode.value)
   form.elements.transport.value=mode.value==='service'?'tcp':''
   form.elements.confirm.checked=false
  }
 }
 root.onclick=async event=>{
  const button=event.target.closest('[data-gw]')
  if(!button||button.disabled||busy||!last)return
  const g=last,act=button.dataset.gw
  const inputs=new FormData(form)
  const text=k=>String(inputs.get(k)||'').trim()
  const op={action:act,revision:g.revision,upgradeConfirmed:g.upgradePending===true}
  const confirm=(title,warning,more,verb)=>confirmAction(title,(g.upgradePending&&act!=='forget'?upgrade+' ':'')+warning,()=>state({...op,...more,confirm:true}),verb)
  const controls=[...form.querySelectorAll('button:enabled')]
  controls.forEach(b=>b.disabled=true)
  busy=true
  form.dataset.busy='1'
  form.querySelector('.w-error').hidden=true
  try{
   if(act==='refresh')return await state()
   if(act==='stop')return await state(op)
   if(act==='start'){
    const endpoint=g.bind.split('/')[0]+':'+g.port
    return confirm('启动设备接入','只在 '+endpoint+' 监听 WireGuard。'+g.enabledCount+' 台授权有效的设备将按各自权限接入。不会更改防火墙。',{expectedPID:g.pid,bind:g.bind,port:g.port,resume:inputs.has('resume')},'允许并启动')
   }
   if(act==='trust')return confirm('重新确认网络','请核对所连接的网络和本机地址 '+g.bind+'。确认后，这些设备的原有授权将改为仅在当前网络有效。网关仍处于停止状态。',{bind:g.bind,port:g.port,networkProof:g.networkProof},'确认并替换信任记录')
   if(act==='forget')return confirm('清除全部配对','网关密钥和所有配对都将失效。此操作无法撤销。',{},'清除')
   if(act==='pair'){
    if(!inputs.has('confirm'))issue('请先核对设备、授权范围和时长。')
    if(!text('label')||!(g.bind||text('bind')))issue('请填写设备名称并选择私有网络。')
    const mode=text('policy'),isService=mode==='service'
    if(!mode)issue('请选择需要授权的访问范围。')
    if(isService&&!text('target'))issue('请填写一个内网服务的地址和端口。')
    const transport=text('transport'),ports=isService?[]:gatewayView.ports(text('ports')),dns=isService?'':text('dns')
    if(dns&&(transport==='tcp'||ports.length&&!ports.includes(53)))issue('填写 DNS 时请同时允许 UDP 和端口 53，或留空 DNS。')
    const reply=await api('gateway',{...op,expectedPID:g.pid,bind:g.bind||text('bind'),port:g.port||Number(text('listen')),label:text('label'),mode,confirm:true,public:text('public'),
     node:mode==='node'?text('node'):'',target:isService?text('target'):'',dns,ports,transport,minutes:gatewayView.minutes(inputs)})
    if(!dialog.open)return
    secretProfile(reply.profile,reply.ownKey,reply.expires)
    await state()
    return
   }
   const [kind,index]=act.split('-')
   const peer=g.peers[Number(index)]
   if(!peer)issue('设备列表已变化，请刷新。')
   const more={action:kind,id:peer.id}
   const name='「'+peer.label+'」'
   const lastOne=g.enabled&&g.enabledCount===1&&!peer.paused&&!peer.expired&&!peer.missingNode?'这是最后一台有效设备，接入也会停止。':''
   if(kind==='pause')return confirm('暂停设备',name+'的当前连接将断开，恢复时仍可使用原配置。'+lastOne,more,'暂停')
   if(kind==='resume')return confirm('恢复设备',name+'将重新获得以下权限。'+gatewayView.policy(peer)+'，'+deadlines(peer)+'。'+(g.enabled?'':'启动接入后生效。'),more,'恢复')
   if(kind==='revoke')return confirm('撤销设备授权',name+'的配对配置将永久失效。'+lastOne,more,'撤销')
   if(kind==='renew'){
    const view=openDialog(peer.expired?'设备续期':'调整授权时限',note(name+' · '+deadlines(peer)+'。新的时长从确认时开始计算。'+(peer.paused?'设备仍会保持暂停。':'')+(g.upgradePending?upgrade:''))+duration(true),
     data=>state({...op,...more,minutes:gatewayView.minutes(data),confirm:true}),'确认时限')
    durationEvents(view)
   }
  }catch(error){dialogError(form,error)}
  finally{
   delete form.dataset.busy
   controls.forEach(b=>b.disabled=false)
   busy=false
  }
 }
 const refresh=setInterval(async()=>{
  if(!last?.enabled||!dialog.open||document.hidden||busy||refreshing||document.querySelectorAll('dialog[open]').length>1)return
  refreshing=true
  try{await state(undefined,true)}catch(error){if(dialog.open&&!busy)dialogError(form,error)}
  finally{refreshing=false}
 },5000)
 dialog.addEventListener('close',()=>{clearInterval(refresh);serial++},{once:true})
 try{await state()}catch(error){dialogError(form,error)}
}
function secretProfile(text,ownKey,expires,mesh=null){
 const detail=ownKey?'你提供了客户端公钥。请在对端补上对应的 PrivateKey 后导入。':'仅此次显示客户端私钥。请在可信设备上用 WireGuard 扫码，或保存配置并妥善保管。'
 const body=note(mesh?'跨网副本 · '+mesh.label+' · 允许的目标 '+mesh.allowed+'。二维码和文件含设备私钥。请另存为不同的隧道，不要同时开启原隧道。':detail+' 配对完成后，回到上一页启动接入。'+(expires?' 授权至 '+when(expires)+'。':''))+
  (!ownKey?'<div class="w-qr"></div>':'')+
  '<textarea rows="6" autocomplete="off" spellcheck="false" readonly aria-label="WireGuard 配置"></textarea>'+
  '<div class="w-actions"><button type="button" class="work-btn" data-save>保存 .conf</button><button type="button" class="work-btn" data-copy>复制配置</button></div>'
 const view=openDialog('设备配置 · WireGuard',body,null)
 view.querySelector('textarea').value=text
 if(!ownKey)drawSecretQR(view,text)
 view.querySelector('[data-copy]').onclick=async e=>{
  try{await navigator.clipboard.writeText(text);e.target.textContent='已复制，使用后请清空剪贴板'}catch{view.querySelector('textarea').select()}
 }
 view.querySelector('[data-save]').onclick=()=>download('infin-wg.conf',text)
 view.closest('dialog').addEventListener('close',()=>{
  view.querySelector('textarea').value=''
  view.querySelector('canvas')?.remove()
  text=''
 },{once:true})
}

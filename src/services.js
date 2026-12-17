// Local-only controls. No service credentials or peer files enter the workspace model.
function svcButton(action,label,style=''){
 return '<button type="button" data-svc="'+action+'" class="work-btn '+style+'">'+esc(label)+'</button>'
}
function svcTitle(active,title,detail,actions=''){
 return '<div class="svc-top"><div class="w-grow"><b><span class="w-led '+(active?'running':'')+'"></span>'+esc(title)+'</b><small>'+esc(detail)+'</small></div><div class="w-actions">'+actions+'</div></div>'
}
function svcShell(title,endpoint,flag){
 if(!token)issue('请先连接本机服务。')
 if(vaultBlob&&!lockKey)issue('请先解锁配置。')
 const form=openDialog(title,'<div class="svc-host" aria-live="polite">正在读取本机状态…</div>',null)
 const dialog=form.closest('dialog'),area=form.querySelector('.svc-host')
 dialog.classList.add('svc-dialog')
 const find=key=>area.querySelector('[data-slot="'+key+'"]')
 const draw=(key,html)=>{const slot=find(key);if(slot&&slot.innerHTML!==html)slot.innerHTML=html}
 const bind=(name,fn)=>{const el=area.querySelector('[data-svc="'+name+'"]');if(el)el.onclick=()=>run(fn)}
 const error=e=>{if(dialog.open){if(area.children.length===0)area.textContent='服务暂不可用，请关闭并重试。';dialogError(form,e)}}
 let pending=false,pollID=0,background=null
 const run=async(fn,quiet=false)=>{
  if(!quiet&&background)await background
  if(pending||!dialog.open)return
  pending=true
  if(!quiet){form.dataset.busy='1';form.querySelector('.w-error').hidden=true;form.querySelector('[type=submit]').disabled=true}
  try{await fn()}
  catch(e){error(e)}
  finally{pending=false;delete form.dataset.busy;form.querySelector('[type=submit]').disabled=false}
 }
 form.querySelector('[data-cancel]').onclick=()=>{if(!form.dataset.busy)dialog.close()}
 const update=on=>{stat[flag]=!!on;if(desktop)deskSync()}
 const call=data=>api(endpoint,data)
 const watch=fn=>{pollID=setInterval(()=>{
  if(dialog.open&&!pending&&!document.hidden&&Array.from(document.querySelectorAll('dialog[open]')).at(-1)===dialog)background=run(fn,true).finally(()=>{background=null})
 },4000)}
 dialog.addEventListener('close',()=>{clearInterval(pollID);area.replaceChildren()},{once:true})
 return {form,dialog,area,find,bind,draw,run,update,call,watch,error}
}
function svcExactHosts(text){
 // Accept an exact list or the hostname line only. Never load a CA or a key from a profile.
 const rows=text.trim().replace(/^\[MITM\][ \t]*\r?\n/i,'').replace(/^hostname\s*=\s*/i,'')
 const targets=[...new Set(rows.toLowerCase().split(/[\s,，]+/).filter(Boolean))]
 if(targets.length<1||targets.length>8)issue('请指定 1 至 8 个完整域名。')
 for(const host of targets){
  if(host.length>253||!host.includes('.')||/^[\d.]+$/.test(host)||host.split('.').some(label=>!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label)))
    issue('仅接受准确域名，例如 api.example.org。请去掉通配符、端口、路径和其他配置。')
 }
 return targets
}
async function httpsDebugDialog(){
 const {form,dialog,area,find,draw,bind,run,update,call,watch}=svcShell('HTTPS 调试','https-debug','httpsDebug')
 let status=null,visible=0
 const erase=()=>{clearTimeout(visible);find('account')?.replaceChildren()}
 const audit=data=>'<details class="svc-detail"><summary>本机会话记录</summary><div data-slot="events">'+events(data)+'</div></details>'
 const events=data=>(data.events||[]).slice(-12).reverse().map(e=>'<small>'+esc(when(e.at))+'　'+esc(e.event)+'</small>').join('')||note('没有会话记录。')
 const stop=async()=>{const data=await call({action:'stop',session:status.session});erase();show(data)}
 const credentials=async task=>{
  const current=status.session,reply=await call({action:'credentials',session:current})
  if(!dialog.open||current!==status.session||current!==reply.session||reply.expires<=Date.now()||reply.fingerprint!==status.fingerprint)issue('会话已变化，请刷新。')
  if(task==='pem'){download('infin-debug-ca.pem',reply.certificate);return}
  erase()
  find('account').innerHTML='<div class="svc-private"><b>用户名 '+esc(reply.username)+'</b>'+input('credential','临时密码 · 30 秒后收起','','readonly autocomplete="off" spellcheck="false"')+svcButton('conceal','立即收起')+'</div>'
  for(const host of status.targets){
   const pin=reply.pins?.[host]
   if(!pin)continue
   const label=document.createElement('small'),value=document.createElement('code')
   label.textContent='本次调试证书公钥 · '+host;value.textContent=pin
   find('account').append(label,value)
  }
  form.elements.credential.value=reply.password
  form.elements.credential.select()
  bind('conceal',erase)
  visible=setTimeout(erase,Math.min(30000,reply.expires-Date.now()))
 }
 function startPanel(s){
  area.innerHTML=svcTitle(false,'仅调试指定域名','代理只监听本机，默认为关闭。')+
   '<label class="w-field"><span>获授权的域名 · 最多 8 个</span><textarea name="targets" rows="2" maxlength="2100" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="api.example.org, assets.example.org"></textarea></label>'+
   note('逗号或换行分隔，也可粘贴 [MITM] 下的一行 hostname。精确匹配，仅限公网 443。')+
   '<label class="w-field"><span>自动结束</span><select name="minutes"><option value="5">5 分钟</option><option value="15" selected>15 分钟</option><option value="30">30 分钟</option><option value="60">1 小时</option></select></label>'+
   '<details class="svc-detail"><summary>调试用请求头和响应头 · 可选</summary>'+note('仅支持 X-Debug-* 和 X-Lab-*。不执行脚本。')+
   '<label class="w-field"><span>Header Rewrite</span><textarea name="module" rows="4" maxlength="16000" autocomplete="off" spellcheck="false" placeholder="[Header Rewrite]"></textarea></label>'+svcButton('example','填写示例')+'</details>'+
   note('需给测试客户端单独配置代理和临时证书。调试代理直接连接上游，不使用 Smart 或所选节点。其他公网 HTTPS 域名只透传。')+
   checked('approved','我有权测试所列域名，并同意在本机临时解密这些连接。')+
   '<div class="w-actions">'+svcButton('start','开启临时调试','primary')+'</div>'+audit(s)
  const a=form.elements
  for(const key of ['targets','module','minutes'])a[key].oninput=()=>a.approved.checked=false
  bind('example',()=>{
   if(a.module.value.trim())issue('请先清空上面的规则。')
   a.module.value='[Header Rewrite]\nhttp-request ^https://example\\.org/ header-set X-Debug-Mode test\nhttp-response ^https://example\\.org/ header-set X-Debug-Result trial'
   a.approved.checked=false
  })
  bind('start',async()=>{
   const targets=svcExactHosts(a.targets.value)
   if(!a.approved.checked)issue('请先确认调试授权。')
   show(await call({action:'start',confirm:true,targets,minutes:Number(a.minutes.value),module:a.module.value.trim()}))
  })
 }
 function show(s){
  update(s.active)
  if(!dialog.open)return
  const changed=!status||s.active!==status.active||s.session!==status.session
  status=s
  if(changed){erase();dialog.scrollTop=0}
  if(!s.active){if(changed)startPanel(s);return}
  if(changed){
   area.innerHTML=svcTitle(true,'临时调试已开启','到期自动结束 · '+when(s.expires),svcButton('stop','停止调试','danger'))+
    '<div class="svc-setup"><small>HTTP 代理地址</small><code>'+esc('http://'+s.address)+'</code><small>仅调试 '+esc(s.targets.join('、'))+'</small>'+
    '<div class="w-actions">'+svcButton('account','显示临时账号')+svcButton('pem','保存 CA 公钥')+'</div><div data-slot="account"></div>'+
    '<details class="svc-detail"><summary>如何连接测试客户端</summary>'+note('在获授权的测试客户端配置上方 HTTP 代理与临时账号。仅在该客户端指定 PEM 证书作为本次请求的 CA。关闭调试后移除代理和证书设置。无需安装系统根证书。')+
    '<small>SHA-256 指纹</small><code>'+esc(s.fingerprint)+'</code>'+note('受证书固定保护的连接、HTTP/3 和非代理流量不会解密。仅支持 HTTP/1.1。')+'</details></div>'+
    '<div class="svc-test"><label class="w-field"><span>通过本机调试代理验证</span><select name="target">'+s.targets.map(host=>'<option>'+esc(host)+'</option>').join('')+'</select></label>'+svcButton('verify','验证连接')+'</div>'+
    note('点击后仅向所选域名首页发送一次 HEAD 请求，不携带登录信息，不跟随跳转。')+'<div data-slot="verification" role="status"></div>'+
    '<div data-slot="stats"></div><div class="svc-top"><b>请求摘要</b><div class="w-actions">'+svcButton('refresh','刷新')+svcButton('clear','清空记录')+'</div></div>'+
    '<div data-slot="rows" aria-live="off"></div>'+note('只显示方法、目标域名、状态、字节数和计时。关闭此窗口不会提前终止会话。')+audit(s)
   bind('stop',stop);bind('refresh',refresh)
   bind('verify',async()=>{
    const target=form.elements.target.value
    draw('verification',note('正在验证 '+target+'…'))
    try{
     const data=await call({action:'verify',session:status.session,target})
     show(data)
     const result=data.verification
     if(result)draw('verification','<b class="'+(result.ok?'w-metrics':'w-bad')+'">'+esc(result.target)+' · '+esc(result.ok?'已收到 HTTP '+result.code:result.reason||'验证失败')+'</b>')
    }catch(e){draw('verification','');throw e}
   })
   bind('account',()=>credentials('account'));bind('pem',()=>credentials('pem'))
   bind('clear',async()=>{show(await call({action:'clear',session:status.session}));draw('verification','')})
  }
  const n=s.stats||{}
  draw('events',events(s))
  draw('stats','<div class="svc-facts">'+[['请求',n.requests],['失败',n.failed],['规则命中',n.hits],['连接中',n.open]].map(([k,v])=>'<div><small>'+k+'</small><b>'+esc(v||0)+'</b></div>').join('')+'</div>')
  const rows=(s.rows||[]).slice().sort((a,b)=>b.at-a.at||b.id-a.id)
  draw('rows',rows.map(r=>'<div class="svc-row"><div class="w-grow"><b>'+esc(r.method)+'　'+esc(r.host)+'</b><small>'+esc(when(r.at))+' · '+esc(r.duration)+' ms · ↑ '+gatewayView.bytes(r.up)+' ↓ '+gatewayView.bytes(r.down)+(r.hits?' · 命中 '+esc(r.hits):'')+'</small></div><span class="'+(r.failed?'w-bad':'w-metrics')+'">'+esc(r.failed?r.reason||'失败':r.code)+'</span></div>').join('')||note('等待测试客户端发出请求。'))
 }
 async function refresh(){show(await call())}
 const hide=()=>{if(document.hidden)erase()}
 document.addEventListener('visibilitychange',hide)
 dialog.addEventListener('close',()=>{erase();document.removeEventListener('visibilitychange',hide)},{once:true})
 await run(refresh)
 watch(async()=>{if(status?.active)await refresh()})
}

// Convert only the single-peer file created by infin. Never evaluate wg-quick
// directives or send a device key to the controller or the relay.
function meshProfile(source,s){
 const reject=()=>issue('请选择本机为已授权设备生成的单设备 WireGuard 原配置。若使用自己的密钥，请在对端手动替换两项。')
 const goodKey=v=>typeof v==='string'&&/^[A-Za-z0-9+/]{43}=$/.test(v)
 const goodEndpoint=v=>typeof v==='string'&&/^\d{1,3}(?:\.\d{1,3}){3}:[1-9]\d{0,4}$/.test(v)
 if(!s.connected||!goodKey(s.publicKey)||!goodEndpoint(s.endpoint)||!source||source.length>8192)reject()
 const sections={Interface:new Set(['Address','MTU','DNS','PrivateKey']),Peer:new Set(['Endpoint','PublicKey','AllowedIPs','PersistentKeepalive'])}
 const vals=Object.create(null)
 let section=''
 const newline=source.includes('\r\n')?'\r\n':'\n'
 const lines=source.replace(/^\uFEFF/,'').split(/\r?\n/).map(line=>{
  if(!line.trim())return ''
  if(line==='[Interface]'&&!section){section='Interface';return line}
  if(line==='[Peer]'&&section==='Interface'){section='Peer';return line}
  const m=/^([A-Za-z]+)[ \t]*=[ \t]*([A-Za-z0-9.:+/=]+)[ \t]*$/.exec(line)
  if(!m||!section||!sections[section].has(m[1])||vals[m[1]]!==undefined)reject()
  vals[m[1]]=m[2]
  if(m[1]==='Endpoint')return 'Endpoint = '+s.endpoint
  if(m[1]==='PublicKey')return 'PublicKey = '+s.publicKey
  return line
 })
 const peer=s.peers?.find(p=>!p.paused&&!p.expired&&p.ip+'/32'===vals.Address&&s.ids?.includes(p.id))
 if(!peer||!goodKey(vals.PrivateKey)||!goodKey(vals.PublicKey)||vals.PublicKey!==s.localPublicKey||
    !goodEndpoint(vals.Endpoint)||vals.Endpoint!==s.localEndpoint||vals.MTU!=='1340'||vals.PersistentKeepalive!=='25'||
    !/^(?:0\.0\.0\.0\/0|(?:\d{1,3}\.){3}\d{1,3}\/32)$/.test(vals.AllowedIPs||'')||
    vals.DNS&&!/^(?:\d{1,3}\.){3}\d{1,3}$/.test(vals.DNS))reject()
 return {text:lines.join(newline),label:peer.label,allowed:vals.AllowedIPs}
}
async function meshDialog(){
 const {form,dialog,area,find,draw,bind,run,update,call,watch}=svcShell('跨网互联','mesh','mesh')
 let status=null,view=''
 const activePeer=p=>!p.expired&&!p.paused&&!p.missingNode
 const settings=async()=>{
  await gatewayDialog()
  const child=Array.from(document.querySelectorAll('dialog[open]')).at(-1)
  if(child&&child!==dialog)child.addEventListener('close',()=>run(refresh),{once:true})
  else await refresh()
 }
 function setup(s,g){
  const ready=!!(g.active&&g.pid&&g.peers.some(activePeer))
  area.innerHTML=svcTitle(false,'未开启跨网接入',s.state||'本机主动连接自托管中继。',svcButton('refresh','刷新'))+
   '<div class="svc-setup"><div class="svc-top"><b>1　授权 WireGuard 设备</b>'+svcButton('settings','设备与网关')+'</div>'+
   (!ready?note('先启动主代理，打开「设备与网关」配对设备并启动接入，再回到这里。'):
   note('只允许下列勾选的设备跨网使用原有权限。')+g.peers.map((p,i)=>'<label class="svc-peer"><input type="checkbox" value="'+i+'" name="peers" '+(activePeer(p)?'':'disabled')+'><span><b>'+esc(p.label)+'</b><small>'+esc(gatewayView.policy(p))+' · '+esc(activePeer(p)?p.expires?when(p.expires)+' 到期':'长期授权':gatewayView.status(p,g))+'</small></span></label>').join(''))+'</div>'+
   '<div class="svc-setup"><b>2　连接你管理的中继</b>'+
   note('在有公网 IPv4 的服务器启动配套 infin-relay，开放同一端口的 TCP 和 UDP。设备和电脑都向外连接，无需在家中路由器转发端口。')+
   '<details class="svc-detail"><summary>如何获取配对码</summary>'+note('在服务器本机按中继说明启动程序。将下一行中的地址替换为你自己的公网 IPv4。仅在自己的设备之间传递配对码。')+'<code>./infin-relay -public 203.0.113.10:51821</code></details>'+
   (ready?input('relay','一次输入，仅供本次运行','','type="password" placeholder="infin1:…" maxlength="512" autocomplete="new-password" spellcheck="false"')+checked('approved','我已核对设备和权限，允许勾选的设备从其他网络接入。'):'')+'</div>'+
   (ready?'<div class="w-actions">'+svcButton('start','连接中继','primary')+'</div>':'')+
   note('中继仅转发 WireGuard 密文，可见连接的地址、时间和流量大小。关闭窗口后接入会继续，停止跨网或退出程序即可断开。')
  bind('settings',settings)
  bind('refresh',refresh)
  if(!ready)return
  const a=form.elements
  for(const el of area.querySelectorAll('[name=peers],[name=relay]'))el.oninput=()=>a.approved.checked=false
  bind('start',async()=>{
   const ids=[...area.querySelectorAll('[name=peers]:checked:not(:disabled)')].map(el=>g.peers[Number(el.value)].id)
   if(!ids.length)issue('请至少勾选一台已配对的设备。')
   if(!a.relay.value.trim().startsWith('infin1:'))issue('请粘贴中继提供的配对码。')
   if(!a.approved.checked)issue('请先确认授权范围。')
   const code=a.relay.value.trim()
   a.relay.value='';a.approved.checked=false
   await show(await call({action:'start',code,ids,revision:g.revision,expectedPID:g.pid,confirm:true}))
  })
 }
 function readyPanel(s){
  area.innerHTML='<div data-slot="title"></div><div data-slot="peers"></div>'+
   '<div data-slot="pair" class="svc-setup"><b>在对端 WireGuard 切换到跨网</b>'+
   note('复制原隧道，在 [Peer] 中仅替换以下两项。保留原隧道供回家后使用，两个配置请勿同时启动。')+
   input('publicKey','PublicKey · 跨网公钥',s.publicKey,'readonly')+input('endpoint','Endpoint · 中继地址',s.endpoint,'readonly')+
   '<div class="w-actions">'+svcButton('copy','复制这两行')+'</div>'+
   '<details class="svc-detail"><summary>用原配置生成新的二维码</summary>'+note('选择原 .conf 文件后仅在当前界面中转换。新二维码包含设备私钥，禁止公开分享。若密钥只在对端，请直接手动替换两行。')+
   '<label class="w-field"><span>原 WireGuard 配置</span><input type="file" accept=".conf" name="file"></label>'+
   svcButton('convert','查看私密二维码')+'</details></div>'+
   note('授权、网关或运行环境变化可能停止跨网接入。停止跨网不撤销已有局域网配对。')
  bind('copy',async()=>{
   try{await navigator.clipboard.writeText('PublicKey = '+s.publicKey+'\nEndpoint = '+s.endpoint);area.querySelector('[data-svc=copy]').textContent='已复制'}catch{form.elements.publicKey.select();issue('未能复制，请手动复制公钥和地址。')}
  })
  bind('convert',async()=>{
   const field=form.elements.file,file=field.files[0]
   if(!file||file.size>8192)issue('请选择本机生成的 .conf 文件，最大 8 KiB。')
   field.value=''
   const current=await call()
   if(!dialog.open)return
   if(!current.connected||current.publicKey!==s.publicKey||current.endpoint!==s.endpoint)issue('跨网状态已变化，请刷新后重试。')
   const converted=meshProfile(await file.text(),current)
   if(dialog.open)secretProfile(converted.text,false,0,{label:converted.label,allowed:converted.allowed})
  })
 }
 async function show(s){
  update(s.enabled)
  if(!dialog.open)return
  status=s
  if(!s.enabled){
   if(view)area.replaceChildren()
   view=''
   const g=await api('gateway')
   if(dialog.open)setup(s,g)
   return
  }
  const next=JSON.stringify([s.publicKey,s.endpoint,s.ids])
  if(view!==next){view=next;readyPanel(s);dialog.scrollTop=0}
  draw('title',svcTitle(s.connected,s.connected?'中继已连接':'等待中继连接',s.connected?'只允许已选设备使用原有权限':s.state||'仅转发授权设备的加密流量',svcButton('stop','停止跨网','danger')))
  bind('stop',async()=>show(await call({action:'stop'})))
  find('pair').hidden=!s.connected
  draw('peers','<div class="svc-facts"><div><small>已授权</small><b>'+esc(s.ids?.length||0)+' 台</b></div><div><small>接收</small><b>'+gatewayView.bytes(s.rx)+'</b></div><div><small>发送</small><b>'+gatewayView.bytes(s.tx)+'</b></div></div>'+
   (s.peers||[]).map(p=>'<div class="svc-row"><b>'+esc(p.label)+'</b><small>'+esc(p.ip)+' · '+esc(gatewayView.status(p,{enabled:true,active:s.connected}))+'</small></div>').join(''))
 }
 async function refresh(){await show(await call())}
 await run(refresh)
 watch(async()=>{if(status?.enabled)await refresh()})
}

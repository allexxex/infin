// Both the sign-in page and the overview use this self-contained illustration.
function serverDiagram(){
 const unit=y=>`<g transform="translate(0 ${y})" stroke-linejoin="round">
  <path d="M119 81 215 35 311 81 215 127Z" fill="url(#sv-lid)" stroke="#7c9bff"/>
  <path d="M119 81 215 127V157L119 111Z" fill="url(#sv-front)" stroke="#889bff"/>
  <path d="M215 127 311 81V111L215 157Z" fill="url(#sv-side)" stroke="#8399fa"/>
  <g transform="matrix(1 .48 0 1 131 102)">
   <rect y="-6" width="44" height="11" rx="3" fill="#0c1d5b"/>
   <path d="M5 0h20" stroke="#8bafff" stroke-width="2"/>
   <circle cx="60" r="2.6" fill="#92edff"/><circle cx="69" r="2.6" fill="#bcacff"/>
  </g>
  <path transform="matrix(1 -.48 0 1 229 130)" d="M0 0v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12m5-12v12" stroke="#0a195a" stroke-width="2"/>
 </g>`
 return `<svg class="sv-diagram" aria-hidden="true" viewBox="0 0 430 290" fill="none">
  <defs>
   <linearGradient id="sv-lid" x2="1" y2=".45"><stop stop-color="#3ad1fb"/><stop offset="1" stop-color="#7164ff"/></linearGradient>
   <linearGradient id="sv-front"><stop stop-color="#315cbf"/><stop offset="1" stop-color="#29398a"/></linearGradient>
   <linearGradient id="sv-side"><stop stop-color="#192e73"/><stop offset="1" stop-color="#453ea9"/></linearGradient>
   <linearGradient id="sv-link"><stop stop-color="#42cafc"/><stop offset="1" stop-color="#aa95ff"/></linearGradient>
  </defs>
  <g stroke="url(#sv-link)" stroke-width="1.4">
   <path opacity=".5" d="m98 189 117-56 117 56-117 56zM61 189l154-74 154 74-154 74Z"/>
   <path d="m15 106 69 33v25l76 37m128-25 77-37v-26l49-24M338 204l43 21h34M92 204l-53 26M147 78l-51-25H57m229 19 42-20h38" stroke-dasharray="4 5"/>
  </g>
  <g fill="#91e7ff"><circle cx="39" cy="230" r="3"/><circle cx="84" cy="139" r="4"/><circle cx="57" cy="53" r="3"/></g>
  <g fill="#beafff"><circle cx="365" cy="113" r="3"/><circle cx="381" cy="225" r="4"/><circle cx="366" cy="52" r="3"/></g>
  ${unit(72)}${unit(36)}${unit(0)}
  <path d="M215 81c-23-28-56-8-36 4 19 11 38-6 48-11 14-7 37-2 32 9-5 11-29 13-44-2Z" stroke="white" stroke-width="6" stroke-linejoin="round"/>
 </svg>`
}

function serverLogin(submit,message=''){
 document.title='登录服务器 · infin'
 const app=$('#app')
 app.className=''
 app.innerHTML=`<main class="sv-login">
  <div class="sv-panel">
   <div class="sv-cover">
    <div class="brand">${brandMark('svLogin')}infin</div>
    ${serverDiagram()}
    <div class="sv-host">${i('server',16)}Linux 服务器<span>${esc(location.host)}</span></div>
   </div>
   <form class="sv-auth" autocomplete="off" method="post">
    <h1>登录控制台</h1>
    <p>在服务器的安装目录运行以下命令，复制输出的管理令牌。</p>
    <code>${i('terminal',16)}./infin-server token</code>
    <label for="sv-token">管理令牌</label>
    <input id="sv-token" name="token" type="password" required placeholder="粘贴 64 位令牌" autocapitalize="none" autocomplete="off" spellcheck="false" aria-describedby="sv-error">
    <div id="sv-error" role="alert">${esc(message)}</div>
    <button type="submit">登录${i('arrow-right',17)}</button>
    <details><summary>如何通过 SSH 隧道连接</summary>
     <p>在这台电脑上运行下面的命令，将 user@host 换成服务器账号和地址。访问期间保持 SSH 窗口打开。</p>
     <code>ssh -N -L 127.0.0.1:${esc(location.port||'18652')}:127.0.0.1:${esc(location.port||'18652')} user@host</code>
    </details>
   </form>
  </div>
 </main>`
 const form=app.querySelector('form'),field=form.elements.token,button=form.querySelector('button'),error=form.querySelector('[role=alert]')
 const reject=msg=>{
  error.textContent=msg
  field.setAttribute('aria-invalid','true')
  field.focus()
  field.select()
 }
 field.oninput=()=>{error.textContent='';field.removeAttribute('aria-invalid')}
 form.onsubmit=async event=>{
  event.preventDefault()
  if(button.disabled)return
  const value=field.value.trim()
  if(!/^[0-9a-f]{64}$/i.test(value))return reject('请粘贴完整的 64 位十六进制令牌。')
  button.disabled=field.readOnly=true
  error.textContent=''
  try{
   if(await submit(value.toLowerCase())===false)reject('令牌不正确，请重新复制。')
  }catch(e){
   reject(e?.safe?e.message:'无法登录，请检查管理令牌和 SSH 连接。')
  }finally{
   button.disabled=field.readOnly=false
  }
 }
}

function serverSession(){
 const online=connected&&!readIssues.status
 const running=online&&stat.running
 const missing=model.mode!==2&&!model.profiles.some(p=>p.enabled&&p.nodes.length)
 const failed=online&&!running&&stat.serverRestoreFailed
 const title=!online?'控制台连接中断':running?'代理运行中':failed?'代理恢复失败':!stat.available?'未找到内核':'代理已停止'
 const meta=['Linux 服务器']
 if(online&&stat.version)meta.push('sing-box '+stat.version)
 if(running)meta.push('PID '+stat.pid)
 let hint,actions=''
 if(!online){
  hint='暂时无法确认代理状态。请检查 SSH 隧道，页面会自动重试。'
  actions=mini('help','连接说明','circle-help')
 }else{
  if(!stat.available)actions=mini('goto:11','检查内核','cpu','primary')
  else if(missing)actions=model.profiles.length?mini('goto:2','管理订阅','layers','primary'):mini('import','导入订阅','plus','primary')
  else actions=mini('start',running?(dirty?'应用更改':'重新启动'):failed?'重新应用':'启动代理',running?'refresh-cw':'play','primary')
  if(running||stat.serverResume)actions+=mini('stop',running?'停止代理':'取消自动恢复','power')
  else if(missing&&stat.available)actions+=mini('mode:2','切到直连')
  if(running){
   const endpoint=stat.port?'127.0.0.1:'+stat.port:'服务器本机'
   hint=endpoint+' · 已运行 '+studioClock()+(dirty?' · 有配置尚未应用':'')
  }else if(failed)hint='上次的运行方案未能启动。请检查运行日志，调整配置后重新应用。'
  else if(!stat.available)hint='请在服务器上检查 sing-box 文件及执行权限。'
  else if(stat.serverResume)hint='代理已退出。服务重启时仍会尝试恢复上次运行方案。'
  else if(missing)hint='先添加或启用节点。也可以切到直连模式测试端口。'
  else hint='启动后，服务器上的应用可通过 127.0.0.1:'+model.policy.port+' 使用代理。'
 }
 return `<div class="sv-status">
  <p>${i('server',16)}${esc(meta.join('　·　'))}</p>
  <h2><span class="${running?'live':!online||failed?'warning':''}"></span>${title}</h2>
  <div>${esc(hint)}</div>
  <div class="w-actions">${actions}</div>
 </div>`
}

function serverOverview(){
 const all=list(),count=model.profiles.length
 const metrics=[[2,'订阅与分组',count],[1,'启用节点',all.length],[3,'策略组',model.groups.length]]
 const inventory=`<div class="w-counters">${metrics.map(([n,label,value])=>`<button data-act="goto:${n}"><small>${label}${i('chevron-right',13)}</small><b>${value}</b></button>`).join('')}</div>`
 const dns=model.policy.smartDNS?'智能分流':model.policy.dnsProfile?'已导入覆盖':model.policy.dnsType==='local'?'系统解析':model.policy.dnsType.toUpperCase()
 const routing=`<div class="w-pref"><span>出站模式</span><div class="w-modes">${['规则','全局','直连'].map((v,k)=>mini('mode:'+k,v,'',model.mode===k?'selected':'')).join('')}</div></div>
  ${policyRows()}
  <div class="w-pref"><span>混合端口</span>${mini('goto:7','127.0.0.1:'+Number(model.policy.port),'ethernet-port')}</div>
  <div class="w-pref"><span>DNS</span>${mini('goto:6',dns,'server')}</div>
  <div class="w-pref"><span>分流规则</span>${mini('goto:5',model.policy.rules.filter(x=>x.enabled).length+' 条','route')}</div>`
 return `<div class="w-stack sv-overview">
  <section class="sv-banner">${serverDiagram()}<div id="w-session">${serverSession()}</div></section>
  <div class="w-dashboard">
   <div class="w-stack">
    ${snippet('订阅与节点',inventory,mini('add','手动添加')+mini('import','导入订阅','plus'))}
    ${snippet('实时流量','<div id="w-live">'+runtimeBody()+'</div>',mini('goto:4','查看连接','activity'))}
   </div>
   <div class="w-stack">
    ${snippet('代理配置',routing,mini('check','校验配置','check'))}
    <div class="sv-tip">${i('info',16)}<p>关闭网页不影响代理运行。服务重启时会恢复上次成功应用的方案，手动停止代理可取消恢复。</p></div>
   </div>
  </div>
 </div>`
}

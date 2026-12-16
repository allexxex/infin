// Standalone in-memory gateway demo. No router API, network, or configuration writes.
const rtState = {
  page:0, type:0, enabled:true, mode:0, node:0, lan:false, search:'', order:0, delay:[],
  clients:[
    ['laptop','MacBook Pro',12,'Wi-Fi 6',10.28,1.75,0],
    ['monitor','客厅电视',25,'有线',6.42,.18,1],
    ['smartphone','iPhone 16 Pro',36,'Wi-Fi 6',1.21,.21,2],
    ['server','家庭 NAS',8,'有线',.48,.70,2],
    ['laptop','工作电脑',11,'有线',.22,.02,0],
    ['smartphone','iPad Air',46,'Wi-Fi 5',.03,.01,0]
  ]
}
function rtSelect(text, labels, value, callback, disabled=false){
  return `<span class="rt-select"><select aria-label="${text}" onchange="${callback}" ${disabled?'disabled':''}>${labels.map((label,n)=>`<option value="${n}" ${value===n?'selected':''}>${label}</option>`).join('')}</select>${i('chevron-down',14)}</span>`
}
const rtPages=[['layout-dashboard','网关概览'],['activity','流量监控'],['network','在线设备'],['route','代理策略']]
function rtNavigate(n){
  rtState.page=n; rtState.type=0; renderRouter();window.scrollTo(0,0)
}
function rtTopology(){
  const item=(icon,name,detail)=>`<div class="rt-hop">${i(icon,25)}<b>${name}</b><small>${detail}</small></div>`
  const wire='<div class="rt-wire"></div>'
  return `<div class="rt-network" aria-label="网关拓扑">
  ${item('globe','互联网','WAN · 1 Gbps')}${wire}${item('router','家庭网关','192.168.50.1')}${wire}${item('network','局域网',rtState.clients.length+' 台设备')}</div>`
}
function rtSeries(){
 const wan=[8,10,9,10,9,12,16,14,18,16,17,14,15,14,13,11,10,15,19,16,21,24,19,22,18,20,13,15,12,10,11,9,10,9,12,18,17,21,18,22,21,19,17,16,17,16,13,15,11,12,10,8,11,14,16,20,23,20,17,19,18.64]
 const up=[1,2,1,1,2,1,2,1,3,2,2,1,2,3,2,2,3,1,2,3,4,3,5,4,3,4,3,2,1,2,2,1,1,3,1,3,2,2,4,3,2,2,3,2,3,2,1,3,2,3,1,2,1,1,3,2,3,2,4,3,2.87]
 return rtState.lan?[wan.map((n,j)=>j===60?19.22:n+.7+Math.sin(j)*2),up.map((n,j)=>j===60?6.32:n*2+.5)]:[wan,up]
}
function rtInspect(e){
 const box=e.currentTarget,tip=box.querySelector('output'),rect=box.getBoundingClientRect()
 const n=Math.max(0,Math.min(60,Math.round((e.clientX-rect.left)/rect.width*60)))
 const [d,u]=rtSeries()
 tip.style.left=`${n/60*100}%`
 tip.querySelector('span').style.transform=n>30?'translateX(calc(-100% - 8px))':'translateX(8px)'
 tip.querySelector('span').innerHTML=`${n===60?'现在':60-n+' 秒前'}<br>下载　${d[n].toFixed(2)} MB/s<br>上传　${u[n].toFixed(2)} MB/s`
}
function rtPlot(){
 const line=(values,j)=>{
  const color=j?'var(--rt-green)':'var(--blue)'
  const path=values.map((v,i)=>`${i?'L':'M'}${i*10} ${100-v*4}`).join('')
  return `<path d="${path}V100H0Z" fill="${color}" opacity=".06"/><path d="${path}" stroke="${color}" stroke-width="1.8" stroke-linejoin="round" fill="none" vector-effect="non-scaling-stroke"/>`
 }
 return `<div class="rt-graph" onpointermove="rtInspect(event)">
  <div class="rt-scale"><span>25</span><span>20</span><span>15</span><span>10</span><span>5</span><span>0</span></div>
  <svg class="rt-chart" viewBox="0 0 600 100" preserveAspectRatio="none" aria-label="最近一分钟的吞吐量，单位 MB/s">
    <path d="M0 0H600 M0 20H600 M0 40H600 M0 60H600 M0 80H600 M0 100H600" stroke="var(--rt-border)" fill="none" stroke-dasharray="3 3"/>
    ${rtSeries().map(line).join('')}
  </svg><output><span></span></output>
 </div>`
}
function rtFilter(value){
  rtState.search=value
  const table=document.getElementById('rtRows')
  if(!table)return
  const rows=rtState.clients.map((client,j)=>({client,j})).filter(({client:c})=>(c[1]+' 192.168.50.'+c[2]+' '+c[3]).toLowerCase().includes(value.trim().toLowerCase()))
  const s=rtState
  if(s.type)for(let j=rows.length-1;j>=0;j--)if((rows[j].client[3]==='有线'?1:2)!==s.type)rows.splice(j,1)
  document.getElementById('rtCount').textContent=rows.length
  if(s.order)rows.sort((a,b)=>(s.order===1?1:-1)*(b.client[4]-a.client[4]))
  table.innerHTML=rows.map(({client:c,j})=>{
    const label='192.168.50.'+c[2]
    const policies=['跟随网关','默认代理出口','直连','Smart 选路',...nodes]
    return `<div class="rt-tableline">
      <div class="rt-device"><span>${i(c[0],18)}</span><div><b>${c[1]}</b><small>${label}</small></div></div>
      <span class="rt-type">${i(c[3]==='有线'?'ethernet-port':'wifi',15)} ${c[3]}</span>
      <span class="rt-dn">${c[4].toFixed(2)} MB/s</span><span class="rt-up">${c[5].toFixed(2)} MB/s</span>
      ${rtSelect(c[1]+' 的策略',policies,s.enabled?c[6]:2,'rtState.clients['+j+'][6]=+this.value;rtFilter(rtState.search)',!s.enabled)}
    </div>`
  }).join('')||'<div class="rt-empty">没有符合条件的设备</div>'
}
function renderRouter(){
  const s=rtState,dark=document.body.classList.contains('dark')
  if(!s.delay.length)s.delay=lat.slice()
  const rates=rtSeries()
  const rate=(j,label)=>`<span class="rt-rate">${i(j?'arrow-up':'arrow-down',15)}${label}<strong>${rates[j].at(-1).toFixed(2)}</strong> MB/s</span>`
  const meter=(name,value)=>`<div class="rt-metric"><span style="--value:${value}%"><b>${value}%</b></span>${name}</div>`
  document.querySelector('#app').innerHTML=`<div class="rt-app" data-page="${s.page}">
    <div class="rt-side">
      <div class="rt-logo">${logo}infin</div>
      <div class="rt-group">软路由</div>
      <nav aria-label="软路由导航">${rtPages.map(([icon,title],n)=>`<button ${s.page===n?'aria-current="page"':''} onclick="rtNavigate(${n})">${i(icon,18)}${title}</button>`).join('')}</nav>
      <div class="rt-foot"><div>${i('server',16)} <b>OpenWrt</b></div>192.168.50.1</div>
    </div>
    <div class="rt-header"><div class="rt-wrap">
      <div class="rt-title"><span>软路由 ${i('chevron-right',14)}</span><h1>${rtPages[s.page][1]}</h1></div>
      <div class="rt-compact">${brandMark('rtMini')}infin</div>
      <span class="rt-demo">模拟数据</span>
      <button class="rt-theme" aria-label="切换明暗主题" onclick="theme()">${i(dark?'sun':'moon',18)}</button>
      <button class="rt-switch" onclick="chooseDevice()">${i('monitor',16)}切换设备${i('chevron-down',14)}</button>
    </div></div>
    <div class="rt-wrap rt-layout">
      <div class="rt-panel rt-overview">
        <div class="rt-summary">
          <div class="rt-name"><h2>家庭网关</h2><span>在线</span></div>
          <div class="rt-meta">OpenWrt · x86_64</div>
          <div class="rt-meta">已运行 12 天 6 小时</div>
        </div>
        <div class="rt-metrics">${meter('CPU 使用率',s.enabled?16:5)}${meter('内存使用率',s.enabled?38:24)}</div>
        ${rtTopology()}
      </div>
      <div class="rt-panel rt-bandwidth">
        <div class="rt-row"><h2>实时流量</h2><div class="rt-tab">${['WAN','LAN'].map((n,k)=>`<button aria-pressed="${+s.lan===k}" onclick="rtState.lan=${!!k};renderRouter()">${n}</button>`).join('')}</div></div>
        <div class="rt-rates">${rate(0,'下载')}${rate(1,'上传')}</div>
        ${rtPlot()}<div class="rt-row rt-axis"><span>60 秒前</span><span>45 秒</span><span>30 秒</span><span>15 秒</span><span>现在</span></div>
      </div>
      <div class="rt-panel rt-control">
        <div class="rt-row"><h2>透明代理</h2><span class="rt-core">sing-box ${s.enabled?'运行中':'已暂停'}</span><button class="rt-toggle" aria-label="透明代理" role="switch" aria-checked="${s.enabled}" onclick="rtState.enabled=!rtState.enabled;renderRouter()"></button></div>
        <div class="rt-tab rt-modes">${['规则','全局','直连'].map((t,j)=>`<button ${s.enabled?'':'disabled'} aria-pressed="${s.mode===j}" onclick="rtState.mode=${j};renderRouter()">${t}</button>`).join('')}</div>
        <div class="rt-row"><b>默认代理出口</b><button class="rt-test" ${s.enabled?'':'disabled'} onclick="rtState.delay=lat.map(n=>n+Math.round(Math.random()*12-6));renderRouter()">${i('refresh-cw',14)}重新测速</button></div>
        ${rtSelect('默认代理出口',nodes.map((name,j)=>name+'　'+s.delay[j]+' ms'),s.node,'rtState.node=+this.value;renderRouter()',!s.enabled)}
        <small>${!s.enabled?'代理已暂停，全部设备直接联网。':['按路由规则分流，单独设置的设备优先。','默认使用所选出口，单独设置的设备优先。','默认直连，单独设置的设备优先。'][s.mode]}</small>
      </div>
      <div class="rt-panel rt-clients">
        <div class="rt-row"><h2>在线设备 <span id="rtCount">${s.clients.length}</span></h2>
        ${s.page===2?rtSelect('筛选接入方式',['全部接入方式','有线','无线'],s.type,'rtState.type=+this.value;rtFilter(rtState.search)'):''}
        <label>${i('search',15)}<input id="rtSearch" aria-label="搜索在线设备" type="search" placeholder="搜索设备或 IP" oninput="rtFilter(this.value)"></label></div>
        <div class="rt-tableline rt-headings"><span>设备名称 / IP</span><span>接入方式</span><button onclick="rtState.order=(rtState.order+1)%3;renderRouter()">下载${i(['arrow-up-down','arrow-down','arrow-up'][s.order],13)}</button><span>上传</span><span>设备策略</span></div>
        <div id="rtRows"></div>
      </div>
    </div>
  </div>`
  document.getElementById('rtSearch').value=s.search
  rtFilter(s.search)
}


function tvTraffic() {
  const down=[3,5,4,5,5,8,11,7,9,9,8,7,6,5,3,4,4,5,8,14,10,12,11,13,16,11,12,11,9,7,4,5,6,9,9,8,9,11,12,8,7,6,4,6,4,5,4,6,9,11,10,12,18,16,17,15,11,9,9,11,12.48]
  const up=down.map((val,n)=> n===down.length-1?1.26: .95+Math.sin(n*.8)*.4+Math.cos(n*1.1)*.33+val*.08)
  const series=(samples,cls)=>{
    const points=samples.map((v,j)=>`${j*10},${on?120-v*6:120}`).join(' ')
    const last=on?120-samples[samples.length-1]*6:120
    return `<g class="${cls}"><polygon points="0,120 ${points} 600,120" fill="currentColor" fill-opacity=".055"/>
      <polyline points="${points}" stroke="currentColor" fill="none" stroke-linejoin="round" stroke-linecap="round" stroke-width="2.8"/>
      ${on?`<circle cx="600" cy="${last}" r="4.1" fill="currentColor"/>`:''}</g>`
  }
  return `<div class="tv-plot">
    <div class="tv-scale"><span>20</span><span>10</span><span>0</span></div>
    <svg viewBox="0 0 600 120" preserveAspectRatio="none" role="img" aria-label="最近 60 秒下载与上传速率，单位为每秒兆字节">
      <path d="M0 0H600M0 60H600M0 120H600" fill="none" stroke="var(--tv-grid)" stroke-width="1.2"/>
      ${on?series(down,'tv-in')+series(up,'tv-out'):''}
    </svg>
    <div class="tv-axis"><span>60 秒前</span><span>30 秒前</span><span>现在</span></div>
  </div>`
}

function renderTV() {
  logo=brandMark();updateIcon()
  const root = document.getElementById('app')
  const labels = ['规则', '全局', '直连']
  const modes = ['根据分流规则选择出口', '所有流量使用所选节点', '不经过代理节点']
  const isDark = document.body.classList.contains('dark')
  const clock = new Date().toTimeString().slice(0,5)
  const direct = mode === 2
  const smart = !!opts[2]
  const local = (title, hint, icon, id, tail = i('chevron-right')) =>
    `<button class="tv-card" data-tv="${id}" ${id==='smart'?`aria-pressed="${smart}"`:'aria-haspopup="dialog"'}>
       <span class="tv-row">${i(icon)}<b>${title}</b>${tail}</span>
       <span class="tv-value">${hint}</span>
     </button>`
  const speed = (incoming,value) => `<div class="tv-rate"><span class="${incoming?'tv-in':'tv-out'}">${i(incoming?'arrow-down':'arrow-up')}${incoming?'下载':'上传'}</span><b>${on?value:'0.00'}</b> MB/s</div>`
  const pill = state => `<span aria-hidden="true" class="tv-pill ${state?'tv-enabled':''}"></span>`
  root.innerHTML = `
    <div class="tv-scene ${on?'':'tv-idle'}">
      <div class="tv-home">
        <div class="tv-toolbar">
          <div class="tv-wordmark">${logo}infin <span>TV</span></div>
          <div class="tv-system">
            <button data-tv="devices" aria-haspopup="dialog">${i('monitor')} 切换设备</button>
            ${i('wifi')} <strong>${clock}</strong>
          </div>
        </div>
        <div class="tv-overview">
          <div class="tv-current">
            <div class="tv-line"><b>${on?'已连接':'未连接'}</b>${on?'<time>'+new Date(elapsed*1000).toISOString().slice(11,19)+'</time>':''}</div>
            <div class="tv-dest">${direct?i('globe')+'本地直连':flag(idx)+nodes[idx]}
            ${on&&!direct?`<span class="tv-delay">${lat[idx]} ms</span>`:''}</div>
            <button data-tv="power" class="tv-switch" aria-pressed="${on}">${i('power')}${on?'断开连接':'连接'}</button>
          </div>
          <div class="tv-throughput">
            <div class="tv-speeds">${speed(true,'12.48')}${speed(false,'1.26')}</div>
            ${tvTraffic()}
          </div>
        </div>
        <div class="tv-actions">
          ${local('代理节点',`共 ${nodes.length} 个节点`,'globe','nodes')}
          ${local('代理模式',labels[mode]+'模式','route','modes')}
          ${local('Smart 选路',smart?smartSubtitle():'已关闭','waypoints','smart',pill(smart))}
          ${local('设置',isDark?'深色外观':'浅色外观','settings','settings')}
        </div>
        <div class="tv-baseline">
          <div class="tv-help" style="visibility:${renderTV.hideHints?'hidden':'visible'}"><span>↕ ↔</span> 移动 <span>OK</span> 确认 <span>↩</span> 返回</div>
          <span class="tv-preview">模拟数据</span>
        </div>
      </div>
      <div class="tv-sheet"></div>
    </div>`
  const scene = root.querySelector('.tv-scene')
  const home = scene.querySelector('.tv-home')
  const sheet = scene.querySelector('.tv-sheet')
  const focus = key => scene.querySelector('[data-tv="'+key+'"]')?.focus({preventScroll:true})
  const redraw = key => { renderTV(); root.querySelector('[data-tv="'+key+'"]')?.focus({preventScroll:true}) }
  let panel = ''
  const close = () => {
    home.inert = false
    sheet.replaceChildren()
    focus(panel || 'power')
    panel = ''
  }
  const row = (key, content, right) => `<button data-tv="${key}" ${key==='theme'||key==='hints'?`aria-pressed="${key==='theme'?isDark:!renderTV.hideHints}"`:''}>${content}<span class="tv-end">${right}</span></button>`
  const open = which => {
    panel = which
    home.inert = true
    let title, items, selected
    if (which === 'nodes') {
      title = '代理节点'
      selected = 'node'+idx
      items = nodes.map((name, j) => row('node'+j, flag(j)+name, lat[j]+' ms '+(j===idx?i('circle-check'):''))).join('')
    } else if (which === 'modes') {
      title = '代理模式'
      selected = 'mode'+mode
      items = labels.map((name, j) => row('mode'+j, `<span>${name}模式<small>${modes[j]}</small></span>`,j===mode?i('circle-check'):'')).join('')
    } else {
      title = '设置'
      selected = 'theme'
      items = row('theme',i('moon')+'深色模式',pill(isDark)) +
        row('hints',i('info')+'遥控器提示',pill(!renderTV.hideHints)) +
        row('devices',i('monitor')+'切换设备',i('chevron-right'))
    }
    sheet.innerHTML = `<section role="dialog" aria-modal="true" aria-label="${title}">
      <div class="tv-row"><b>${title}</b><button data-tv="back" aria-label="返回">${i('x')}</button></div>
      ${items}
    </section>`
    sheet.querySelector('[data-tv="'+selected+'"]').focus({preventScroll:true})
  }
  const command = key => {
    if (key === 'power') { on = !on; elapsed = 0; redraw('power') }
    else if (key === 'devices') { if(panel)close(); chooseDevice() }
    else if (key === 'smart') { opts[2] = !opts[2]; redraw(key) }
    else if (key === 'back') close()
    else if (/^node\d+$/.test(key)) { idx = Number(key.slice(4)); if(mode===2)mode=0; redraw('nodes') }
    else if (/^mode\d+$/.test(key)) { mode = Number(key.slice(4)); redraw('modes') }
    else if (key === 'theme') { document.body.classList.toggle('dark'); redraw('settings') }
    else if (key === 'hints') {
      renderTV.hideHints = !renderTV.hideHints
      home.querySelector('.tv-help').style.visibility = renderTV.hideHints?'hidden':'visible'
      sheet.querySelector('[data-tv="hints"]').setAttribute('aria-pressed',!renderTV.hideHints)
      sheet.querySelector('[data-tv="hints"] .tv-end').innerHTML = pill(!renderTV.hideHints)
    }
    else open(key)
  }
  scene.onclick = event => {
    if (event.target === sheet) return close()
    const target = event.target.closest('[data-tv]')
    if(target) command(target.dataset.tv)
  }
  scene.onkeydown = event => {
    const key = event.key
    const back = ['Escape','BrowserBack','Backspace','GoBack'].includes(key) || [4,461,10009].includes(event.keyCode)
    if (!back && !key.startsWith('Arrow') && !['Enter','Select','OK'].includes(key)) return
    event.stopPropagation()
    event.preventDefault()
    if(back) return close()
    const current = event.target.closest('[data-tv]')
    if(!current) return
    if(!key.startsWith('Arrow')) { if(!event.repeat)current.click(); return }
    const next = key==='ArrowDown' || key==='ArrowRight'
    if(panel) {
      const rows = [...sheet.querySelectorAll('button')]
      rows[(rows.indexOf(current)+(next?1:-1)+rows.length)%rows.length].focus()
      return
    }
    const action = current.dataset.tv
    if(action==='devices') return focus('power')
    if(action==='power') return focus(key==='ArrowUp'?'devices':key==='ArrowRight'?'modes':'nodes')
    if(key==='ArrowUp') return focus(action==='settings'?'devices':'power')
    if(key==='ArrowDown') return
    const cards = [...scene.querySelectorAll('.tv-card')]
    cards[(cards.indexOf(current)+(next?1:-1)+cards.length)%cards.length].focus()
  }
  focus('power')
}

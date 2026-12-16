// Runtime-independent configuration builder. Every value from a saved profile
// is validated again when it becomes a sing-box setting.
const InfinPolicy = (() => {
  const types = {
    domain:['完整域名','www.example.com'],
    domain_suffix:['域名后缀','example.com'],
    domain_keyword:['域名关键词','example'],
    ip_cidr:['目标 IP / CIDR','192.0.2.0/24'],
    ip_is_private:['私有 IP',''],
    process_name:['进程名称','firefox.exe'],
    port:['目标端口','443'],
    port_range:['端口范围','8000-8080'],
    network:['网络协议','tcp 或 udp'],
    rule_set:['远程规则集','选择规则集']
  }
  const defaultTargets = [['PROXY','代理'], ['DIRECT','直连'], ['REJECT','拒绝']]
  const strategies = [['','自动'],['prefer_ipv4','优先 IPv4'],['prefer_ipv6','优先 IPv6'],['ipv4_only','仅 IPv4'],['ipv6_only','仅 IPv6']]
  const defaults = () => ({
    port:2080, tun:false, tunIPv6:false, tunDNS:false, strictRoute:false, mtu:1500, sniff:false,
    final:'PROXY', ruleSets:[], rules:[{type:'ip_is_private',value:'',target:'DIRECT',enabled:true}],
    dnsType:'local', dnsAddress:'', dnsSystemSuffixes:'', strategy:'', cache:true, resolveIPs:false
  })
  function requireValue(ok,message){ if(!ok)throw new Error(message) }
  const owns=(obj,key)=>Object.prototype.hasOwnProperty.call(obj,key)
  function num(value,low,high,name) {
    requireValue(/^[0-9]+$/.test(String(value)) && +value>=low && +value<=high,`${name}须为 ${low} 至 ${high} 的整数`)
    return +value
  }
  function ipVersion(value) {
    if(value.includes(':')&&/^[a-fA-F0-9:.]+$/.test(value)){
      try {new URL(`http://[${value}]/`); return 6} catch {return 0}
    }
    return value.split('.').length===4 && value.split('.').every(v=>/^(0|[1-9]\d{0,2})$/.test(v)&&+v<256) ? 4 : 0
  }
  function domain(s,suffix=false){
    const raw=s.toLowerCase().replace(/\.$/,'').replace(suffix?/^\./:/^$/,'')
    requireValue(raw&&!/[\s:/?#@\\%*\[\]]/.test(raw),'请填写有效域名，不含协议、路径或通配符')
    let name
    try {name=new URL('https://'+raw).hostname} catch {throw new Error('域名格式有误')}
    requireValue(!ipVersion(name)&&name.length<=253&&name.split('.').every(x=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(x)),'域名格式有误')
    return name
  }
  function match(type,value){
    requireValue(owns(types,type),'不支持该匹配类型')
    if(type==='ip_is_private')return {ip_is_private:true}
    const v=String(value??'').trim()
    requireValue(v.length>0&&v.length<=512&&!/[\u0000-\u001f\u007f]/.test(v),'请填写有效匹配值')
    if(type==='ip_cidr'){
      const [addr,bits,...rest]=v.split('/')
      const family=ipVersion(addr)
      requireValue(family&&!rest.length,'IP 或 CIDR 格式有误')
      const max=family===6?128:32
      return {ip_cidr:[`${addr}/${num(bits??max,0,max,'前缀长度')}`]}
    }
    if(type==='domain'||type==='domain_suffix')return {[type]:[domain(v,type==='domain_suffix')]}
    if(type==='network'){
      requireValue(/^(tcp|udp)$/i.test(v),'协议只支持 TCP 或 UDP')
      return {network:[v.toLowerCase()]}
    }
    if(type==='port')return {port:[num(v,1,65535,'端口')]}
    if(type==='port_range'){
      const ports=v.split(/[-:]/)
      requireValue(ports.length===2,'请使用 8000-8080 这样的端口范围')
      const [a,b]=ports.map(p=>num(p.trim(),1,65535,'端口'))
      requireValue(a<=b,'起始端口不能大于结束端口')
      return {port_range:[`${a}:${b}`]}
    }
    if(type==='process_name')requireValue(!/[\/\\]/.test(v),'请只填写进程名称，不含目录')
    return {[type]:[v]}
  }

  function publicURL(value){
    const invalid='仅支持公网 HTTPS 网址，请勿使用本地地址、网址片段或登录凭据'
    requireValue(typeof value==='string'&&value.length<=4096&&/^https:\/\//i.test(value)&&!/[\\\s#\x00-\x1f\x7f]/.test(value),invalid)
    let u
    try{u=new URL(value)}catch{throw new Error(invalid)}
    requireValue(u.protocol==='https:'&&!u.username&&!u.password&&u.port!=='0',invalid)
    const host=u.hostname.toLowerCase().replace(/^\[|\]$/g,'').replace(/\.$/,'')
    const family=ipVersion(host)
    if(family===4){
      const [a,b,c]=host.split('.').map(Number)
      requireValue(a&&a!==10&&a!==127&&a<224&&!(a===100&&b>=64&&b<128)&&!(a===169&&b===254)&&
        !(a===172&&b>=16&&b<32)&&!(a===192&&(b===168||b===0&&[0,2].includes(c)||b===88&&c===99))&&
        !(a===198&&(b===18||b===19||b===51&&c===100))&&!(a===203&&b===0&&c===113),invalid)
    }else if(family===6){
      requireValue(/^[23][\da-f]{3}:/.test(host)&&!/^(?:2002:|2001:(?:0:|:|db8:|1[0-9a-f]:|2[0-9a-f]:)|3fff:)/.test(host),invalid)
    }else{
      requireValue(host.includes('.')&&!/(^|\.)(localhost|local|lan|internal|home|arpa|onion|test|invalid)$/.test(host),invalid)
      domain(host)
    }
    // DNS results and redirects must also be validated at fetch time by the host.
    return u.href
  }
  function remoteSets(sets){
    requireValue(Array.isArray(sets),'规则集列表无效')
    const names=new Set()
    return Array.from(sets,item=>{
      requireValue(typeof item?.tag==='string'&&item.tag.trim()===item.tag&&/^[^\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]{1,64}$/.test(item.tag),'请填写 1 至 64 个字符的规则集名称')
      requireValue(!names.has(item.tag),'规则集名称重复')
      names.add(item.tag)
      requireValue(['source','binary'].includes(item.format),'规则集格式应为 JSON 或 SRS')
      return {tag:item.tag,type:'remote',format:item.format,url:publicURL(item.url),
        update_interval:num(item.interval,1,8760,'更新间隔')+'h',http_client:{version:1}}
    })
  }
  function conditions(r){return r.type==='logical'?(Array.isArray(r.conditions)?r.conditions:[]):[r]}
  function clause(rule,sets){
    function simple(r){
      requireValue(r&&owns(types,r.type),'不支持该匹配条件')
      if(r.type==='rule_set')requireValue(sets.some(s=>s.tag===r.value),'请选择有效的远程规则集')
      const cond=match(r.type,r.value)
      if(r.invert===true)cond.invert=true
      return cond
    }
    if(rule.type!=='logical')return simple(rule)
    requireValue(['and','or'].includes(rule.mode),'请选择复合规则匹配方式')
    const parts=conditions(rule)
    requireValue(parts.length>=2&&parts.length<=64,'复合规则需要 2 至 64 个条件')
    return {type:'logical',mode:rule.mode,rules:Array.from(parts,simple)}
  }
  function resolver(type,address) {
    const v=String(address??'').trim()
    requireValue(['https','tls','udp','tcp'].includes(type),'请选择有效的 DNS 类型')
    requireValue(v&&!/[\s@\\?#]/.test(v),'请输入有效的 DNS 地址，不含凭据或查询串')
    const link=v.includes('://')?v:`${type}://${ipVersion(v)===6?'['+v+']':v}`
    let url
    try {url=new URL(link)}catch{throw new Error('DNS 地址无效')}
    requireValue(url.protocol===type+':'&&url.hostname&&!url.username&&!url.password,'地址与 DNS 类型不匹配')
    const host=url.hostname.replace(/^\[|\]$/g,'')
    const isIP=ipVersion(host)
    const entry={type,tag:'custom',server:isIP?host:domain(host)}
    if(!isIP) entry.domain_resolver='system'
    if(url.port)entry.server_port=num(url.port,1,65535,'DNS 端口')
    if(type==='https')entry.path=url.pathname==='/'?'/dns-query':url.pathname
    else requireValue(url.pathname===''||url.pathname==='/','该解析类型不支持 URL 路径')
    return entry
  }
  function dnsPlan(s) {
    const dns={servers:[{type:'local',tag:'system'}],final:'system'}
    requireValue(strategies.some(([id])=>id===s.strategy),'DNS 地址偏好无效')
    if(s.strategy)dns.strategy=s.strategy
    if(s.cache===false)dns.disable_cache=true
    if(s.dnsType!=='local'){
      dns.servers.push(resolver(s.dnsType,s.dnsAddress))
      dns.final='custom'
      const list=String(s.dnsSystemSuffixes||'').split(/[\s,，]+/).filter(Boolean).map(v=>domain(v,true))
      if(list.length)dns.rules=[{domain_suffix:[...new Set(list)],action:'route',server:'system'}]
    }
    return dns
  }
  function inboundPlan(s){
    const mixed={tag:'mixed-in',type:'mixed',listen:'127.0.0.1',listen_port:num(s.port,1,65535,'本机端口')}
    const ins=[mixed]
    if(s.tun===true){
      const address=['172.19.0.1/30']
      if(s.tunIPv6===true)address.push('fdfe:dcba:9876::1/126')
      ins.push({type:'tun',tag:'tun-in',stack:'system',address,mtu:num(s.mtu,1280,9000,'MTU'),auto_route:true,
        strict_route:s.strictRoute===true,dns_mode:s.tunDNS===true?'hijack':'disabled'})
    }
    return ins
  }
  function apply(config,settings,mode=0){
    requireValue(config&&Array.isArray(config.outbounds),'请先生成有效出站')
    requireValue([0,1,2].includes(mode),'出站模式无效')
    const s={...defaults(),...settings}
    const tags=new Set(config.outbounds.map(x=>x?.tag))
    const inbounds=inboundPlan(s),dns=dnsPlan(s)
    const rules=[],route={rules,default_domain_resolver:dns.final}
    if(s.tun===true)route.auto_detect_interface=true
    if(s.sniff===true)rules.push({action:'sniff'})
    if(mode===0){
      requireValue(Array.isArray(s.rules),'规则列表无效')
      const sets=remoteSets(s.ruleSets)
      if(sets.length)route.rule_set=sets
      let resolved=false
      for(const [index,r] of s.rules.entries()){
        if(r?.enabled===false)continue
        requireValue(r&&typeof r==='object',`第 ${index+1} 条规则无效`)
        const condition=clause(r,sets)
        if(!resolved&&s.resolveIPs===true&&conditions(r).some(c=>['ip_cidr','ip_is_private','rule_set'].includes(c.type))){
          rules.push({action:'resolve'});resolved=true
        }
        if(r.target==='REJECT')rules.push({...condition,action:'reject'})
        else{
          requireValue(tags.has(r.target)&&r.target,`第 ${index+1} 条规则的出口已失效，请重新选择`)
          rules.push({...condition,action:'route',outbound:r.target})
        }
      }
    }
    route.final=mode===2?'DIRECT':mode===1?'PROXY':s.final
    requireValue(route.final&&tags.has(route.final)&&route.final!=='REJECT','默认出口已失效，请重新选择')
    return {...config,inbounds,dns,route}
  }
  return {defaults,apply,view}

  // All dynamic strings, including labels supplied by subscriptions, are text nodes.
  function view(settings,tab,names,onSave){
    const current={...defaults(),...settings}
    const options=[...defaultTargets]
    for(const name of new Set(names||[])){
      if(typeof name==='string' && name && !defaultTargets.some(([k])=>k===name))options.push([name,name])
    }
    const el=(tag,cls,...nodes)=>{
      const node=document.createElement(tag)
      if(cls)node.className=cls
      node.append(...nodes)
      return node
    }
    const root=el('div','ipol')
    const help=t=>el('p','ip-help',t)
    function button(text,run,cls=''){
      const b=el('button',cls,text)
      b.type='button'
      b.addEventListener('click',run)
      return b
    }
    function input(value,placeholder='',number=false){
      const node=el('input','ip-input')
      node.type='text'
      node.autocomplete='off'
      node.spellcheck=false
      node.value=value??''
      node.placeholder=placeholder
      if(number)node.inputMode='numeric'
      return node
    }
    function pick(choices,value){
      const select=el('select','ip-input')
      for(const [key,title] of choices){
        const option=el('option','',title)
        option.value=key
        select.append(option)
      }
      select.value=value
      return select
    }
    function field(name,control,desc){
      const text=el('span','ip-key',name)
      if(desc)text.append(help(desc))
      return el('label','ip-field',text,control)
    }
    function check(name,key,desc){
      const node=el('input','ip-switch')
      node.type='checkbox'
      node.checked=current[key]===true
      return [field(name,node,desc),node]
    }
    const head=(name,...actions)=>el('div','ip-title',el('h2','',name),...actions)
    const panel=(...nodes)=>el('section','ip-pane',...nodes)
    const warn=el('p','ip-warn')
    warn.setAttribute('role','alert')
    function attempt(getSettings){
      warn.textContent=''
      const fail=err=>{warn.textContent=err.message||'未保存，请检查输入';warn.scrollIntoView({block:'nearest'})}
      try{
        const next=getSettings()
        const pending=onSave(next)
        if(pending&&typeof pending.catch==='function')pending.catch(fail)
      }catch(err){fail(err)}
    }
    function saveButton(read){
      return button('保存设置',()=>attempt(read),'ip-main')
    }

    if(tab==='network'){
      const port=input(current.port,'2080',true),mtu=input(current.mtu,'1500',true)
      const [tunRow,tun]=check('启用 TUN','tun','启动时创建虚拟网卡并接管系统路由，通常需要管理员权限。')
      const [ipv6Row,ipv6]=check('接管 IPv6','tunIPv6','增加 IPv6 虚拟地址和路由。')
      const [dnsRow,dns]=check('接管系统 DNS','tunDNS','使用内核 DNS，启用系统 DNS 设置与 53 端口接管。')
      const [strictRow,strict]=check('严格路由','strictRoute','可能影响局域网访问与其他 VPN。')
      const [sniffRow,sniff]=check('识别连接域名','sniff','根据协议中的主机名匹配域名规则，部分加密流量无法识别。')
      const section=el('div','ip-nested',ipv6Row,dnsRow,strictRow,field('MTU',mtu,'可设为 1280 至 9000'))
      const show=()=>{section.hidden=!tun.checked}
      show()
      tun.addEventListener('change',show)
      root.append(panel(head('本机代理'),field('混合端口',port,'HTTP 和 SOCKS 共用，仅监听 127.0.0.1。'),sniffRow),
        panel(head('虚拟网卡'),tunRow,section),
        warn,el('div','ip-actions',help('此处只保存配置。下一次启动内核时应用。'),saveButton(()=>{
          const next={...current,port:num(port.value.trim(),1,65535,'本机端口'),tun:tun.checked,mtu:tun.checked?num(mtu.value,1280,9000,'MTU'):current.mtu,
            sniff:sniff.checked,strictRoute:strict.checked,tunDNS:dns.checked,tunIPv6:ipv6.checked}
          inboundPlan(next)
          return next
        })))
      return root
    }
    if(tab==='dns'){
      const type=pick([['local','系统解析'],['udp','UDP'],['tcp','TCP'],['tls','TLS (DoT)'],['https','HTTPS (DoH)']],current.dnsType)
      const addr=input(current.dnsAddress)
      const local=el('textarea','ip-input')
      local.rows=3
      local.value=current.dnsSystemSuffixes
      local.placeholder='example.com, example.org'
      const panelDNS=el('div','ip-nested',field('服务器地址',addr,'支持自定义端口。服务器域名先用系统 DNS 解析。'),
        field('系统 DNS 例外',local,'按域名后缀匹配，用逗号或换行分隔。'))
      const show=()=>{
        panelDNS.hidden=type.value==='local'
        addr.placeholder=type.value==='https'?'https://dns.example.org/dns-query':type.value==='tls'?'dns.example.org:853':'192.0.2.1:53'
      }
      show();type.addEventListener('change',show)
      const strategy=pick(strategies,current.strategy)
      const [cacheRow,cache]=check('启用缓存','cache','在内核中复用未过期的解析结果。')
      const [resolveRow,resolve]=check('在 IP 规则前解析域名','resolveIPs','匹配首条 IP 规则前发起解析，可能增加 DNS 请求和等待时间。')
      root.append(panel(head('DNS 解析'),field('解析方式',type),panelDNS,field('地址偏好',strategy),cacheRow),
        panel(head('规则匹配'),resolveRow),warn,el('div','ip-actions',help('仅影响内核处理的 DNS。应用自行解析和代理端解析不受这些分流规则控制。'),saveButton(()=>{
          const next={...current,dnsType:type.value,dnsAddress:addr.value.trim(),dnsSystemSuffixes:local.value.trim(),
            strategy:strategy.value,cache:cache.checked,resolveIPs:resolve.checked}
          dnsPlan(next)
          return next
        })))
      return root
    }

    if(tab!=='rules')throw new Error('未知策略页面')
    const rules=Array.isArray(current.rules)?[...current.rules]:[]
    const destination=(value,final=false)=>{
      const opts=options.filter(([key])=>!final||key!=='REJECT')
      if(!opts.some(([key])=>key===value))opts.unshift(['','请选择有效出口'])
      return pick(opts,opts.some(([key])=>key===value)?value:'')
    }
    const fall=destination(current.final,true)
    const editor=el('div','ip-editor')
    const list=el('div','ip-list')
    const add=button('添加规则',()=>edit(-1),'ip-main')

    const sets=Array.isArray(current.ruleSets)?current.ruleSets:[]
    const setEditor=el('div','ip-set-editor')
    const setList=el('div','ip-set-list')
    const setWarn=el('p','ip-set-error')
    setWarn.setAttribute('role','alert')
    const setAdd=button('添加规则集',()=>editSet(-1),'ip-main')
    function editSet(index){
      editor.replaceChildren()
      warn.textContent=''
      setWarn.textContent=''
      const saved=sets[index]||{format:'binary',interval:24}
      const tag=input(saved.tag,'例如 常用站点')
      const url=input(saved.url,'https://example.org/rules.srs')
      const format=pick([['binary','二进制 · SRS'],['source','源文件 · JSON']],saved.format)
      const interval=input(saved.interval,'24',true)
      function save(){
        const next={tag:tag.value.trim(),url:url.value.trim(),format:format.value,interval:Number(interval.value)}
        const ruleSets=[...sets]
        if(index<0)ruleSets.push(next)
        else ruleSets[index]=next
        try{remoteSets(ruleSets)}
        catch(err){setWarn.textContent=err.message;return}
        const renamed=index>=0&&next.tag!==saved.tag
        function rename(c){return c.type==='rule_set'&&c.value===saved.tag?{...c,value:next.tag}:c}
        const changed=renamed?rules.map(r=>r.type==='logical'?{...r,conditions:conditions(r).map(rename)}:rename(r)):rules
        attempt(()=>({...current,rules:changed,ruleSets}))
      }
      setEditor.replaceChildren(field('规则集名称',tag),field('公网 HTTPS 网址',url),field('文件格式',format,'请使用 sing-box 规则集，不能直接填写 Clash YAML 或完整配置。'),
        field('更新间隔（小时）',interval,'1 至 8760 小时。运行规则模式后生效。'),
        el('div','ip-right',button('取消',()=>{setEditor.replaceChildren();setWarn.textContent=''}),button('保存规则集',save,'ip-main')))
      tag.focus()
    }
    for(const [i,s] of sets.entries()){
      const remove=button('删除',()=>{
        if(rules.some(r=>conditions(r).some(c=>c.type==='rule_set'&&c.value===s.tag))){
          setWarn.textContent='存在引用该规则集的路由规则，请先更换或移除对应条件。'
          return
        }
        if(window.confirm('删除规则集「'+s.tag+'」？'))attempt(()=>({...current,ruleSets:sets.filter((_,j)=>i!==j)}))
      },'ip-danger')
      let description
      try{description=new URL(publicURL(s.url)).host+' · '+(s.format==='source'?'JSON':'SRS')+' · 每 '+s.interval+' 小时'}
      catch{description='网址无效，请编辑'}
      setList.append(el('div','ip-set-row',el('div','ip-key',s.tag,help(description)),
        el('div','ip-ops',button('编辑',()=>editSet(i)),remove)))
    }
    const setPanel=panel(head('远程规则集',setAdd),
      help('规则模式启动后下载并定期更新。只添加可信来源，独立运行导出的配置时将直连该网址。添加后在上方路由规则中选择「远程规则集」。'),
      setEditor,setWarn,setList)

    function edit(index){
      setEditor.replaceChildren()
      setWarn.textContent=''
      warn.textContent=''
      const existing=index>=0
      const r=existing?rules[index]:{type:'domain_suffix',value:'',target:'PROXY',enabled:true}
      const choices=Object.entries(types).map(([k,[title]])=>[k,title])
      function basic(state,allowLogical){
        const opts=allowLogical?[...choices,['logical','复合条件']]:choices
        const type=pick(opts,state.type)
        const val=input(state.type==='rule_set'?'':state.value)
        const set=pick([['','请选择规则集'],...sets.map(s=>[s.tag,s.tag])],state.type==='rule_set'?state.value:'')
        const matchRow=field('匹配值',val),setRow=field('规则集',set,sets.length?'':'请先在本页下方添加远程规则集。')
        const invert=pick([['no','符合'],['yes','不符合']],state.invert===true?'yes':'no')
        const invertRow=field('匹配方式',invert)
        function describe(){
          matchRow.hidden=['logical','ip_is_private','rule_set'].includes(type.value)
          setRow.hidden=type.value!=='rule_set'
          invertRow.hidden=type.value==='logical'
          val.placeholder=types[type.value]?.[1]||''
        }
        type.onchange=describe
        describe()
        const rows=[field('匹配条件',type),matchRow,setRow,invertRow]
        function read(){
          const next={type:type.value,value:type.value==='rule_set'?set.value:matchRow.hidden?'':val.value.trim()}
          if(!invertRow.hidden&&invert.value==='yes')next.invert=true
          return next
        }
        return {type,val,rows,read}
      }
      const main=basic(r,true)
      const target=destination(r.target)
      const mode=pick([['and','全部满足 · AND'],['or','任一满足 · OR']],r.mode||'and')
      const entries=[]
      const clauses=el('div','ip-clauses')
      function addChild(state={type:'domain_suffix',value:''}){
        const child=basic(state,false)
        const remove=button('移除',()=>{
          entries.splice(entries.indexOf(child),1)
          box.remove()
          sync()
        },'ip-danger')
        child.remove=remove
        child.label=el('b','')
        const box=el('div','ip-clause',el('div','ip-title',child.label,remove),...child.rows)
        entries.push(child)
        clauses.append(box)
        sync()
      }
      function sync(){
        entries.forEach((entry,i)=>{
          entry.label.textContent='条件 '+(i+1)
          entry.remove.disabled=entries.length<=2
        })
        addCondition.disabled=entries.length>=64
      }
      const addCondition=button('添加条件',()=>addChild())
      const logical=el('div','ip-logical',field('组合方式',mode),clauses,addCondition)
      function display(){
        logical.hidden=main.type.value!=='logical'
        if(!logical.hidden&&!entries.length){
          if(r.type==='logical')conditions(r).forEach(addChild)
          if(!entries.length)addChild()
          if(entries.length<2)addChild({type:'network',value:'tcp'})
        }
      }
      main.type.addEventListener('change',display)
      display()
      function saveRule(){
        attempt(()=>{
          requireValue(target.value,'请选择有效出口')
          const next={...main.read(),target:target.value,enabled:r.enabled!==false}
          if(next.type==='logical'){
            next.mode=mode.value
            next.conditions=entries.map(c=>c.read())
          }
          clause(next,sets)
          const changed=[...rules]
          if(existing)changed[index]=next
          else changed.push(next)
          return {...current,rules:changed}
        })
      }
      const close=button('取消',()=>{editor.replaceChildren();warn.textContent='';add.focus()})
      editor.replaceChildren(head(existing?'编辑规则':'添加规则'),...main.rows,logical,field('出站策略',target),
        el('div','ip-right',close,button('保存规则',saveRule,'ip-main')))
      editor.onkeydown=e=>{if(e.key==='Escape')close.click()}
      main.val.addEventListener('keydown',e=>{if(e.key==='Enter')saveRule()})
      main.type.focus()
      editor.scrollIntoView({block:'nearest'})
    }
    const search=input('','搜索规则或出口')
    search.setAttribute('aria-label','搜索规则或出口')
    search.type='search'
    search.classList.add('ip-search')
    const tableHead=el('div','ip-row ip-captions',...['启用','条件','匹配值','出口','操作'].map(t=>el('span','',t)))
    function redraw(){
      const query=search.value.trim().toLowerCase()
      list.replaceChildren()
      for(const [i,r] of rules.entries()){
        const caption=r.type==='logical'?(r.mode==='or'?'任一满足':'全部满足'):types[r.type]?.[0]||'未知条件'
        const value=conditions(r).map(c=>(c.invert?'排除 ':'')+(r.type==='logical'?types[c.type]?.[0]+' ':'')+(c.type==='ip_is_private'?'私有地址':c.value)).join(r.mode==='or'?' 或 ':' 且 ')
        const dest=options.find(([k])=>k===r.target)?.[1]
        if(![caption,value,dest,r.target].join(' ').toLowerCase().includes(query))continue
        const toggle=el('input','ip-switch')
        toggle.type='checkbox';toggle.checked=r.enabled!==false
        toggle.setAttribute('aria-label',`启用第 ${i+1} 条规则`)
        toggle.addEventListener('change',()=>attempt(()=>({...current,rules:rules.map((a,j)=>j===i?{...a,enabled:toggle.checked}:a)})))
        const shift=step=>{
          const b=button(step<0?'↑':'↓',()=>attempt(()=>{
            const next=[...rules]
            next.splice(i+step,0,...next.splice(i,1))
            return {...current,rules:next}
          }))
          b.disabled=!!query||!rules[i+step]
          b.setAttribute('aria-label',(step<0?'上移':'下移')+`第 ${i+1} 条规则`)
          return b
        }
        const remove=button('删除',()=>{
          if(window.confirm('删除此规则？'))attempt(()=>({...current,rules:rules.filter((_,j)=>j!==i)}))
        },'ip-danger')
        list.append(el('div','ip-row',toggle,el('span','ip-condition',caption),el('span','ip-value',value),
          el('span',dest?'ip-target':'ip-danger',dest||'出口已失效'),
          el('div','ip-ops',shift(-1),shift(1),button('编辑',()=>edit(i)),remove)))
      }
      if(!list.children.length)list.append(el('p','ip-blank',query?'没有匹配的规则':'暂未配置规则，流量将使用默认出口。'))
    }
    search.addEventListener('input',redraw)
    redraw()
    root.append(panel(head('路由规则',add),help('仅在规则模式下从上到下匹配，首条命中生效。进程匹配需要系统支持和访问权限。'),
      editor,warn,search,tableHead,list),panel(field('默认出口',fall,'未命中规则时使用。')),setPanel)
    fall.addEventListener('change',()=>attempt(()=>{
      requireValue(fall.value,'请选择有效出口')
      return {...current,final:fall.value}
    }))
    return root
  }


})()

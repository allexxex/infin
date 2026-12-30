// Runtime-independent configuration builder. Every value from a saved profile
// is validated again when it becomes a sing-box setting.
const InfinPolicy = (() => {
  const types = {
    domain:['完整域名','www.example.com'],
    domain_suffix:['域名后缀','example.com'],
    domain_keyword:['域名关键词','example'],
    domain_wildcard:['域名通配符','*.example.com'],
    hostname_type:['主机名类型','IPv4、IPv6、DOMAIN 或 SIMPLE'],
    user_agent:['HTTP · User-Agent','例如 Demo* 或 App/1.?，区分大小写'],
    url_regex:['HTTP · 网址正则','例如 ^http://example\\.org/media/'],
    protocol:['识别协议','http、tls、quic、stun 等'],
    source_ip_cidr:['来源 IP / CIDR','192.168.0.0/16'],
    source_port:['来源端口','443'],
    source_port_range:['来源端口范围','40000-65535'],
    in_port:['入站端口','2080'],
    in_port_range:['入站端口范围','2000-3000'],
    source_mac_address:['来源 MAC','00:11:22:33:44:55'],
    source_hostname:['设备主机名','living-room'],
    network_type:['接入类型','wifi、ethernet 或 cellular'],
    default_interface_address:['当前接口网段','192.168.1.0/24'],
    interface:['出口接口名','Ethernet 或 Wi-Fi'],
    wifi_ssid:['无线网络名称','Office-*'],
    wifi_bssid:['无线接入点','00:11:22:33:44:55'],
    gateway_ip:['默认网关','192.168.0.1'],
    ip_cidr:['目标 IP / CIDR','192.0.2.0/24'],
    geoip:['IP 地区（离线）','两位地区代码或 UNKNOWN'],
    ip_asn:['IP 自治系统','AS13335、13335 或 UNKNOWN'],
    ip_is_private:['私有 IP',''],
    process_name:['进程名称或路径','firefox*、/Applications/…/ 或 C:\\Apps\\*.exe'],
    port:['目标端口','443'],
    port_range:['端口范围','8000-8080'],
    network:['网络协议','tcp 或 udp'],
    rule_set:['远程规则集','选择规则集']
  }
  const defaultTargets = [['PROXY','代理'], ['DIRECT','直连'], ['REJECT','拒绝']]
  const strategies = [['','自动'],['prefer_ipv4','优先 IPv4'],['prefer_ipv6','优先 IPv6'],['ipv4_only','仅 IPv4'],['ipv6_only','仅 IPv6']]
  const defaults = () => ({
    port:2080, tun:false, tunIPv6:false, tunDNS:false, tunDomains:true, strictRoute:false, mtu:1500, sniff:false,
    final:'PROXY', ruleSets:[], rules:[{type:'ip_is_private',value:'',target:'DIRECT',enabled:true}],
    smartDNS:false, dnsType:'local', dnsAddress:'', dnsSystemSuffixes:'', strategy:'', cache:true, resolveIPs:false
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
  // Only compile our own bounded wildcard grammar. The preview recovers
  // the wildcard tokens, never executes a script-supplied regular expression.
  function processPattern(v){
    if(!/[\/\\*?]/.test(v))return {process_name:[v]}
    const absolute=/^(?:\/|[A-Za-z]:[\\/])/.test(v)
    requireValue(absolute||!/[\/\\]/.test(v),'进程路径请使用绝对路径')
    requireValue(!/(?:^|[\\/])\.{1,2}(?:[\\/]|$)/.test(v)&&v.length<=512,'请勿在进程路径中使用 . 或 .. 目录')
    const win=/^[A-Za-z]:[\\/]/.test(v)
    let pattern=absolute?(win?'(?i)^':'^'):'(?:^|[\\\\/])'
    for(const char of v){
      if(char==='*')pattern+='.*'
      else if(char==='?')pattern+='.'
      else if(win&&(char==='/'||char==='\\'))pattern+='[\\\\/]'
      else pattern+=(/[\.\[\]{}()^$|+\\]/.test(char)?'\\':'')+char
    }
    if(!/[\\/]$/.test(v))pattern+='$'
    return {process_path_regex:[pattern]}
  }
  function match(type,value){
    requireValue(owns(types,type),'不支持该匹配类型')
    if(type==='ip_is_private')return {ip_is_private:true}
    const v=String(value??'').trim()
    requireValue(v.length>0&&v.length<=512&&!/[\u0000-\u001f\u007f]/.test(v),'请填写有效匹配值')
    if(type==='domain_wildcard'){
      requireValue(/^[a-z0-9*?._-]{1,253}$/i.test(v)&&!v.includes('..')&&/[*?]/.test(v),'域名通配符只支持 * 和 ?')
      return {domain_regex:['^'+v.toLowerCase().replaceAll('.','\\.').replaceAll('*','.*').replaceAll('?','.')+'$']}
    }
    if(type==='hostname_type'){
      requireValue(['IPv4','IPv6','DOMAIN','SIMPLE'].includes(v),'请输入 IPv4、IPv6、DOMAIN 或 SIMPLE')
      return v.startsWith('IPv')?{ip_version:Number(v.slice(-1))}:{domain_regex:[v==='SIMPLE'?'^[^.]+$':'^.+\\..+$']}
    }
    if(type==='user_agent')return {infin_http_agent:v}
    if(type==='url_regex'){
      // Syntax check only. A provider-supplied expression is never executed
      // by the JS engine. The local Go runtime is the final validator.
      requireValue(!/\(\?[=!<]|\\[1-9]|\\k<|\(\?>/.test(v),'网址正则使用 Go RE2 语法，不支持环视、回溯引用或原子分组')
      try{new RegExp(v.replace(/^\(\?[ismU-]+\)/,'').replace(/\(\?[ismU-]+:/g,'(?:'))}
      catch{throw Error('请检查网址正则表达式，使用 Go RE2 兼容语法')}
      return {infin_http_url:v}
    }
    if(type==='protocol'){
      requireValue(['tls','http','quic','dns','stun','bittorrent','dtls','ssh','rdp','ntp'].includes(v.toLowerCase()),'请选用内核支持的识别协议')
      return {protocol:[v.toLowerCase()]}
    }
    if(type==='source_ip_cidr'||type==='default_interface_address'){
      return {[type]:match('ip_cidr',v).ip_cidr}
    }
    if(type==='source_port')return {source_port:match('port',v).port}
    if(type==='source_port_range')return {source_port_range:match('port_range',v).port_range}
    if(type==='in_port'||type==='in_port_range'){
      const ports=type==='in_port'?match('port',v).port:match('port_range',v).port_range
      return {infin_in_port:String(ports[0])}
    }
    if(type==='network_type'){
      requireValue(['wifi','ethernet','cellular','other'].includes(v.toLowerCase()),'可用接入类型为 wifi、ethernet、cellular、other')
      return {network_type:[v.toLowerCase()]}
    }
    if(type==='source_mac_address'||type==='wifi_bssid'){
      requireValue(type==='wifi_bssid'&&/^[a-f\d:*?]{1,24}$/i.test(v)&&/[*?]/.test(v)||/^([a-f\d]{2}:){5}[a-f\d]{2}$/i.test(v),'MAC 地址请使用冒号分隔的六组十六进制')
      if(/[*?]/.test(v))return {infin_network:'bssid:'+v.toLowerCase()}
      return {[type]:[v.toLowerCase()]}
    }
    if(type==='gateway_ip'){
      requireValue(ipVersion(v),'请输入有效的网关 IP')
      return {infin_network:'gateway:'+v.toLowerCase()}
    }
    if(type==='interface'||type==='wifi_ssid'){
      requireValue(v.length<=96,'接口或无线网络名过长')
      if(type==='interface'||/[*?]/.test(v))return {infin_network:(type==='interface'?'interface:':'ssid:')+v}
    }
    if(type==='geoip'){
      requireValue(/^(?:[a-z]{2}|unknown)$/i.test(v),'地区请填写两位字母代码或 UNKNOWN')
      return {infin_geoip:[v.toUpperCase()]}
    }
    if(type==='ip_asn'){
      const n=v.replace(/^as/i,'')
      requireValue(/^unknown$/i.test(v)||/^\d{1,10}$/.test(n)&&Number(n)>0&&Number(n)<=4294967295,'ASN 请填写 1 至 4294967295，或 UNKNOWN')
      return {infin_asn:[/^unknown$/i.test(v)?'UNKNOWN':'AS'+Number(n)]}
    }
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
    if(type==='process_name')return processPattern(v)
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
      if(['surge','domains','inline'].includes(item.format)){
        if(item.format!=='inline')publicURL(item.url)
        return {tag:item.tag,...compileSet(item.entries)}
      }
      requireValue(['source','binary'].includes(item.format),'规则集格式应为 JSON 或 SRS')
      return {tag:item.tag,type:'remote',format:item.format,url:publicURL(item.url),
        update_interval:num(item.interval,1,8760,'更新间隔')+'h',http_client:{version:1}}
    })
  }
  function conditions(r){
    return r?.type==='logical'?(Array.isArray(r.conditions)?r.conditions:[]):[r]
  }
  function flatConditions(r,depth=0){
    requireValue(r&&depth<10,'组合条件嵌套无效')
    return r.type==='logical'?conditions(r).flatMap(c=>flatConditions(c,depth+1)):[r]
  }
  function needsResolution(c,settings,sets=[]){
    if(c.type==='rule_set'){
      const item=sets.find(s=>s.tag===c.value)
      if(item?.compiled&&!item.needsIP)return false
    }
    if(['geoip','ip_asn','ip_cidr','ip_is_private','rule_set'].includes(c.type)&&c.noResolve!==undefined)return !c.noResolve
    if(c.type==='geoip'||c.type==='ip_asn')return true
    return settings.resolveIPs===true&&['geoip','ip_asn','ip_cidr','ip_is_private','rule_set'].includes(c.type)
  }
  const domainTypes=new Set(['domain','domain_suffix','domain_keyword','domain_wildcard'])
  const preTypes=new Set([...domainTypes,'ip_cidr','ip_is_private','geoip','ip_asn','source_ip_cidr','port','port_range','source_port','source_port_range','network_type','interface','wifi_ssid','wifi_bssid','default_interface_address','gateway_ip','rule_set'])
  function canPreMatch(rule,sets=[]){return flatConditions(rule).every(c=>preTypes.has(c.type)&&(c.type!=='rule_set'||!sets.find(x=>x.tag===c.value)?.requiresPayload))}
  function routeOrder(s,sets){
    const early=[],normal=[]
    for(const [index,row] of s.rules.entries()){
      if(row?.enabled===false)continue
      if(row?.preMatch)early.push([index,row])
      else normal.push([index,row])
    }
    const cached=new Map()
    function needsReplay(c){
      if(c.extended)return true
      if(c.type!=='rule_set')return false
      if(!cached.has(c.value)){
        const set=(sets||s.ruleSets||[]).find(x=>x.tag===c.value)
        cached.set(c.value,sets?!!set?.sniff:!!set?.entries?.some(r=>flatConditions(r).some(a=>a.extended||['protocol','url_regex','user_agent'].includes(a.type))))
      }
      return cached.get(c.value)
    }
    const alsoAfter=early.filter(([,r])=>flatConditions(r).some(needsReplay))
    return {early,normal,alsoAfter}
  }
  function byName(cond,mode){
    if(!mode)return cond
    if(cond.type==='logical')return {...cond,rules:cond.rules.map(c=>byName(c,mode))}
    if(cond.infin_http_url&&mode==='either')return {...cond,infin_http_alternate:true}
    if(cond.infin_domain||!['domain','domain_suffix','domain_keyword','domain_regex'].some(k=>cond[k]))return cond
    return {...cond,infin_domain:mode}
  }
  // DNS can reject an entire condition only when every part is about a
  // hostname. Never project one branch of a port/IP/logical rule into DNS.
  function dnsNameCondition(cond){
    if(cond.type==='logical'){
      const rules=cond.rules.map(dnsNameCondition)
      return rules.every(Boolean)?{...cond,rules}:null
    }
    const {infin_domain,...plain}=cond
    return ['domain','domain_suffix','domain_keyword','domain_regex'].some(k=>plain[k])?plain:null
  }
  function clause(rule,sets,depth=0){
    requireValue(depth<10&&rule,'复合条件嵌套无效')
    if(rule.extended!==undefined)requireValue(typeof rule.extended==='boolean'&&(domainTypes.has(rule.type)||rule.type==='rule_set'||rule.type==='url_regex'),'仅域名、网址及规则集支持扩展匹配')
    if(rule.type==='logical'){
      requireValue(['and','or'].includes(rule.mode),'请选择复合规则匹配方式')
      const parts=conditions(rule)
      requireValue(parts.length>=2&&parts.length<=64,'复合规则需要 2 至 64 个条件')
      return {type:'logical',mode:rule.mode,rules:parts.map(c=>clause(c,sets,depth+1)),...(rule.invert?{invert:true}:{})}
    }
    requireValue(owns(types,rule.type),'不支持该匹配条件')
    if(['geoip','ip_asn','ip_cidr','ip_is_private','rule_set'].includes(rule.type))
      requireValue(rule.noResolve===undefined||typeof rule.noResolve==='boolean','IP 规则的域名解析选项无效')
    if(rule.type==='rule_set'){
      const item=sets.find(s=>s.tag===rule.value)
      requireValue(item,'请选择有效的远程规则集')
      if(item.compiled){
        const compiled=rule.invert?{...item.compiled,invert:!item.compiled.invert}:item.compiled
        return rule.extended?byName(compiled,'either'):compiled
      }
      requireValue(!rule.extended,'外部二进制规则集不能使用扩展匹配，请导入可预览的域名或规则列表')
    }
    const cond=match(rule.type,rule.value)
    if(rule.invert===true)cond.invert=true
    return rule.extended?byName(cond,'either'):cond
  }
  function compileSet(items){
    requireValue(Array.isArray(items)&&items.length>0&&items.length<=60000,'规则集内容无效或过大')
    const packed=new Map(),other=[]
    let needsIP=false,sniff=false,extended=false,requiresPayload=false
    for(const row of items){
      for(const part of flatConditions(row)){
        if(!preTypes.has(part.type))requiresPayload=true
        if(['protocol','url_regex','user_agent'].includes(part.type))sniff=true
        if(part.extended){sniff=true;extended=true}
        if(['geoip','ip_asn','ip_cidr','ip_is_private'].includes(part.type)&&!part.noResolve)needsIP=true
      }
      const cond=clause(row,[])
      const key=Object.keys(cond)[0],packKey=cond.infin_domain?'ext:'+key:key
      if(Object.keys(cond).length===(cond.infin_domain?2:1)&&Array.isArray(cond[key])&&key!=='domain_regex'){
        if(!packed.has(packKey))packed.set(packKey,new Set())
        for(const value of cond[key])packed.get(packKey).add(value)
      }else other.push(cond)
    }
    const rules=[...packed].map(([key,values])=>key.startsWith('ext:')?{[key.slice(4)]:[...values],infin_domain:'either'}:{[key]:[...values]}).concat(other)
    requireValue(rules.length<=4096,'复合规则集过大，请拆分列表')
    return {compiled:rules.length===1?rules[0]:{type:'logical',mode:'or',rules},needsIP,sniff,...(requiresPayload?{requiresPayload:true}:{}),...(extended?{extended:true}:{})}
  }
  function resolver(type,address) {
    const v=String(address??'').trim()
    requireValue(['https','tls','udp','tcp','h3','quic'].includes(type),'请选择有效的 DNS 类型')
    requireValue(v&&!/[\s@\\?#]/.test(v),'请输入有效的 DNS 地址，不含凭据或查询串')
    const link=v.includes('://')?v:`${type}://${ipVersion(v)===6?'['+v+']':v}`
    // Parse DNS transports without depending on non-special URL support.
    const parts=/^([a-z0-9]+):\/\/(\[[0-9a-f:.]+\]|[\p{L}\p{N}._-]+)(?::(\d{1,5}))?(\/.*)?$/iu.exec(link)
    requireValue(parts&&parts[1].toLowerCase()===type,'地址与 DNS 类型不匹配')
    let url
    try {url=new URL('https://'+link.slice(parts[1].length+3))}catch{throw new Error('DNS 地址无效')}
    requireValue(url.hostname&&!url.username&&!url.password,'DNS 地址无效')
    const host=url.hostname.replace(/^\[|\]$/g,'')
    const isIP=ipVersion(host)
    const entry={type,tag:'custom',server:isIP?host:domain(host)}
    if(!isIP) entry.domain_resolver='system'
    if(parts[3]&&(type!=='https'||+parts[3]!==443))entry.server_port=num(parts[3],1,65535,'DNS 端口')
    if(type==='https'||type==='h3')entry.path=!url.pathname||url.pathname==='/'?'/dns-query':url.pathname
    else requireValue(!parts[4]||parts[4]==='/','该解析类型不支持 URL 路径')
    return entry
  }
  const dnsTypes=[['local','系统解析'],['udp','UDP'],['tcp','TCP'],['tls','TLS (DoT)'],['https','HTTPS (DoH)'],['h3','HTTP/3 (DoH3)'],['quic','QUIC (DoQ)']]
  const dnsConditions=['interface','network_type','wifi_ssid','wifi_bssid','default_interface_address','gateway_ip','domain_suffix','domain']
  // Only data directives survive the import. Unknown flags never grant
  // permission to skip TLS verification, install scripts, or change the OS.
  function profileDNS(sections) {
    const ignored=[],parts=[]
    for(const key of ['general','host','ssid setting']){
      const lines=[]
      for(const {n,line} of sections.get(key)||[]){
        if(key==='general'&&!/^(?:dns-server|encrypted-dns-server|always-real-ip)\s*=/i.test(line)){
          ignored.push('第 '+n+' 行 · [General] 未导入此选项。');continue
        }
        if(key==='ssid setting'&&!/(?:^|[,\s])(?:encrypted-)?dns-server\s*=/i.test(line)){
          ignored.push('第 '+n+' 行 · [SSID Setting] 未导入此选项。');continue
        }
        if(key==='host'&&/=\s*script:/i.test(line)){
          ignored.push('第 '+n+' 行 · 不运行 DNS 脚本。');continue
        }
        lines.push(line)
      }
      if(lines.length)parts.push('['+key+']\n'+lines.join('\n'))
    }
    const text=parts.join('\n')
    if(!text)return {text,ignored}
    const d={servers:[{type:'local',tag:'system'}],final:'system'}
    const info=applyProfileDNS(d,text)
    return {text,ignored,count:info.rules.length,networks:info.real.length,extra:requiresLookupRules(text)||d.servers.some(v=>v.type==='infin-profile'||v.type==='h3'||v.type==='quic')}
  }
  function requiresLookupRules(text){return /^\[(?:host|ssid setting)\]\s*$/im.test(String(text||''))}
  function applyProfileDNS(dns,text) {
    requireValue(typeof text==='string'&&text.length<=65536,'DNS 覆盖内容最多 64 KiB')
    const lines=text.split(/\r?\n/),general=new Map(),hosts=[],scopes=[],rules=[],real=[]
    let section=''
    const split=v=>v.split(',').map(x=>x.trim())
    const parseKV=(row,where)=>{
      const pos=row.indexOf('=')
      requireValue(pos>0&&pos<row.length-1,where+' 应按 名称 = 值 填写')
      return [row.slice(0,pos).trim(),row.slice(pos+1).trim()]
    }
    for(const raw of lines){
      const line=raw.trim()
      if(!line||/^(?:#|;|\/\/)/.test(line))continue
      if(/^\[(general|host|ssid setting)\]$/i.test(line)){section=line.slice(1,-1).toLowerCase();continue}
      requireValue(line.length<=3000&&!/[\x00-\x08\x0b-\x1f]/.test(line),'DNS 配置行过长或包含控制字符')
      if(section==='general'){
        const [key,val]=parseKV(line,'[General]'),k=key.toLowerCase()
        requireValue(['dns-server','encrypted-dns-server','always-real-ip'].includes(k)&&!general.has(k)&&val,'重复或不支持的 General 选项')
        general.set(k,val)
      }else if(section==='host'){
        hosts.push(parseKV(line,'[Host]'))
      }else if(section==='ssid setting'){
        const m=/^(SSID|BSSID|SUBNET):("[^"\n]+"|\S+)\s+(.+)$/i.exec(line)
        requireValue(m,'按网络解析须指定 SSID、BSSID 或 SUBNET')
        const type={ssid:'wifi_ssid',bssid:'wifi_bssid',subnet:'default_interface_address'}[m[1].toLowerCase()]
        const condition=match(type,m[2].replace(/^"|"$/g,''))
        const settings=new Map()
        for(const item of m[3].split(/,\s*(?=[\w-]+\s*=)/)){
          const [k,v]=parseKV(item,'[SSID Setting]')
          requireValue(/^(encrypted-)?dns-server$/i.test(k)&&!settings.has(k.toLowerCase()),'只支持每个网络单独的 DNS 选项')
          settings.set(k.toLowerCase(),v)
        }
        scopes.push([condition,settings])
      }else throw Error('仅支持 DNS 相关的 [Host]、[General] 和 [SSID Setting] 内容')
    }
    requireValue(hosts.length<=256&&scopes.length<=32,'最多导入 256 条域名映射和 32 个网络')
    const cache=new Map()
    const register=item=>{
      const key=JSON.stringify(item)
      if(cache.has(key))return cache.get(key)
      requireValue(cache.size<320,'解析器和域名覆盖过多')
      const tag='profile-dns-'+(cache.size+1)
      cache.set(key,tag);dns.servers.push({...item,tag})
      return tag
    }
    const aggregate=(servers,alias='')=>servers.length===1&&!alias?servers[0]:register({type:'infin-profile',servers,...(alias?{alias}:{})})
    const resolverList=(value,kind,bootstrap='system')=>{
      const parts=split(value)
      requireValue(parts.length<=8&&parts.every(Boolean),'每条配置需要 1 至 8 个 DNS 服务器')
      return [...new Set(parts.map(raw=>{
        if(/^(system|syslib|force-syslib)$/i.test(raw)&&kind!=='secure')return 'system'
        const scheme=(/^([a-z0-9]+):\/\//i.exec(raw)?.[1]||'udp').toLowerCase()
        const secure=['quic','tls','https','h3'].includes(scheme)
        requireValue((kind!=='secure'||secure)&&(kind!=='plain'||!secure),'请核对普通 DNS 和加密 DNS 的地址格式')
        const item=resolver(scheme,raw)
        if(item.type==='udp')requireValue(ipVersion(item.server),'UDP 解析器须填写 IP 地址')
        if(item.domain_resolver&&secure)item.domain_resolver=bootstrap
        delete item.tag
        return register(item)
      }))]
    }
    const def=(settings,base)=>{
      const legacy=settings.get('dns-server'),enc=settings.get('encrypted-dns-server')
      const plain=legacy?resolverList(legacy,'plain'):base
      if(!enc||enc.toLowerCase()==='off')return plain
      return resolverList(enc,'secure',aggregate(plain))
    }
    const plain=general.has('dns-server')?resolverList(general.get('dns-server'),'plain'):['system']
    const userDefault=general.has('dns-server')||general.has('encrypted-dns-server')
    const base=userDefault?def(general,plain):[dns.final]
    if(userDefault)dns.final=aggregate(base)
    const matcher=pattern=>{
      const normalized=pattern.toLowerCase().replace(/\.$/,'')
      if(!/[*?]/.test(normalized))return {domain:[domain(normalized)]}
      requireValue(/^[\da-z*?.-]{1,253}$/.test(normalized)&&!normalized.includes('..'),'域名通配符仅支持 * 和 ?')
      const regex=normalized.replace(/\./g,'\\.').replace(/\*/g,'.*').replace(/\?/g,'.')
      return {domain_regex:['(?i)^'+regex+'$']}
    }
    for(const [pattern,val] of hosts){
      const matchDomain=matcher(pattern),parts=split(val)
      let target
      if(parts.every(ipVersion)){
        requireValue(parts.length<=16,'每个域名最多 16 个 IP')
        target=register({type:'infin-profile',addresses:[...new Set(parts)]})
      }else{
        const alias=/^server:/i.test(parts[0])?'':domain(parts.shift())
        requireValue(!alias||alias!==matchDomain.domain?.[0],'别名不能指向自身')
        let servers=base
        if(parts.length){
          requireValue(/^server:/i.test(parts[0]),'别名后只能跟 server: 指定的解析器')
          servers=resolverList(parts.join(',').replace(/^server:/i,''),'host',aggregate(plain))
        }
        target=aggregate(servers,alias)
      }
      rules.push({...matchDomain,action:'route',server:target})
    }
    for(const [condition,settings] of scopes)real.push({...condition,action:'route',server:aggregate(def(settings,plain))})
    if(general.has('always-real-ip')){
      const names=split(general.get('always-real-ip'))
      requireValue(names.length<=128,'真实 IP 例外最多 128 条')
      for(const item of names)rules.push({...matcher(item),action:'route',server:dns.final})
    }
    return {rules,real}
  }
  function dnsPlan(s) {
    requireValue(s.smartDNS===undefined||typeof s.smartDNS==='boolean','智能 DNS 开关无效')
    const dns={servers:[{type:'local',tag:'system'}],final:'system'},rules=[]
    requireValue(strategies.some(([id])=>id===s.strategy),'DNS 地址偏好无效')
    if(s.strategy)dns.strategy=s.strategy
    if(s.cache===false)dns.disable_cache=true
    if(s.dnsType!=='local'){
      dns.servers.push(resolver(s.dnsType,s.dnsAddress))
      dns.final='custom'
    }
    const aliases=Object.create(null)
    for(const item of String(s.dnsHosts||'').trim().split(/\n/)){
      if(!item.trim()||item.trim().startsWith('#'))continue
      const [host,...ips]=item.trim().split(/[\s,，]+/)
      const key=domain(host)
      requireValue(!(key in aliases)&&ips.length>=1&&ips.length<=16&&ips.every(ip=>ipVersion(ip)),'本地映射须逐行填写唯一域名及 IP 地址')
      aliases[key]=ips
    }
    if(Object.keys(aliases).length){
      requireValue(Object.keys(aliases).length<=512,'本地地址最多 512 条')
      dns.servers.push({type:'hosts',tag:'static',predefined:aliases})
      rules.push({domain:Object.keys(aliases),query_type:['A','AAAA'],action:'route',server:'static'})
    }
    const list=String(s.dnsSystemSuffixes||'').split(/[\s,，]+/).filter(Boolean).map(v=>domain(v,true))
    if(list.length)rules.push({domain_suffix:[...new Set(list)],action:'route',server:'system'})
    const overlay=s.dnsProfile?applyProfileDNS(dns,s.dnsProfile):null
    if(overlay)rules.push(...overlay.rules)
    if(s.fakeIP===true){
      dns.servers.push({type:'fakeip',tag:'virtual',inet4_range:'198.18.0.0/15',inet6_range:'2001:2::/48'})
      rules.push({query_type:['A','AAAA'],action:'route',server:'virtual'})
    }
    const choices=s.dnsPolicies??[]
    requireValue(Array.isArray(choices)&&choices.length<=32,'最多 32 条自定义解析规则')
    for(const [index,item] of choices.entries()){
      requireValue(dnsConditions.includes(item?.condition)&&typeof item.value==='string','解析规则条件无效')
      const expression=match(item.condition,item.value)
      let target='system'
      if(item.type!=='local'){
        target='scope-'+(index+1)
        dns.servers.push({...resolver(item.type,item.address),tag:target})
      }
      rules.push({...expression,action:'route',server:target})
    }
    if(overlay)rules.push(...overlay.real)
    if(rules.length)dns.rules=rules
    return dns
  }
  // A DNS question does not carry the future connection's port, process
  // or destination IP. Preserve precedence by postponing such decisions:
  // issue a lease, then let the ordinary route table decide at connect time.
  function smartDNSPlan(s,route,outbounds,original){
    const servers=[{type:'local',tag:'system'},
      {type:'https',tag:'smart-cn',server:'223.5.5.5',path:'/dns-query'},
      {type:'fakeip',tag:'virtual',inet4_range:'198.18.0.0/15',inet6_range:'2001:2::/48'}]
    const rules=(original.rules||[]).filter(r=>r.action==='reject')
    const dns={servers,rules,final:'smart-cn',reverse_mapping:true}
    if(s.strategy)dns.strategy=s.strategy
    if(s.cache===false)dns.disable_cache=true
    // Pinned hosts and deliberate system exceptions remain local. Imported
    // providers and manual DNS policies stay stored for the manual mode.
    const hosts=original.servers.find(item=>item.tag==='static')
    if(hosts){
      servers.push(hosts)
      rules.push({domain:Object.keys(hosts.predefined),query_type:['A','AAAA'],action:'route',server:'static'})
    }
    const local=String(s.dnsSystemSuffixes||'').split(/[\s,，]+/).filter(Boolean).map(v=>domain(v,true))
    rules.push({domain_suffix:[...new Set(['localhost','local','lan','home.arpa','internal','in-addr.arpa','ip6.arpa',...local])],
      domain_regex:['^[^.]+$'],action:'route',server:'system'})
    const byTag=new Map(outbounds.map(o=>[o.tag,o]))
    const paths=new Map([['DIRECT','direct'],['REJECT','reject']])
    function path(tag){
      if(paths.has(tag))return paths.get(tag)
      const ob=byTag.get(tag)
      paths.set(tag,'defer')
      if(ob?.type==='direct'||ob?.type==='block'){
        const kind=ob.type==='direct'?'direct':'reject'
        paths.set(tag,kind)
        return kind
      }
      const members=ob?.outbounds
      const kinds=new Set(members?.length?members.map(path):['proxy'])
      const kind=kinds.size===1?[...kinds][0]:'defer'
      paths.set(tag,kind)
      return kind
    }
    // A group with a live DIRECT choice must never become the DNS tunnel.
    // Static IPs avoid resolving either DoH server via itself.
    const detour=[route.final,'PROXY',...outbounds.map(o=>o.tag)].find(tag=>byTag.has(tag)&&path(tag)==='proxy')
    if(detour)servers.push({type:'https',tag:'smart-remote',server:'1.1.1.1',path:'/dns-query',detour})
    const remote=detour?'smart-remote':null
    const decision=(match,kind)=>{
      const any=!match
      const scope=match||{domain_regex:['.+']}
      if(kind==='reject'){rules.push({...scope,action:'reject'});return}
      if(kind==='direct'||(!remote&&kind==='defer'&&route.final==='DIRECT'&&outbounds.every(o=>path(o.tag)!=='proxy'))){
        if(any)dns.final='smart-cn'
        else rules.push({...scope,action:'route',server:'smart-cn'})
        return
      }
      const typed=query_type=>any?{query_type}:{type:'logical',mode:'and',rules:[match,{query_type}]}
      rules.push({...typed(['A','AAAA']),action:'route',server:'virtual'})
      // Suppress alternate addresses in HTTPS/SVCB answers. Internal real
      // lookups skip FakeIP and continue at the same priority, via the node.
      rules.push({...typed(['HTTPS','SVCB']),action:'predefined',rcode:'NOERROR'})
      if(!remote)rules.push({...scope,action:'reject'})
      else if(any)dns.final=remote
      else rules.push({...scope,action:'route',server:remote})
    }
    let resolving=false,done=false
    for(const row of route.rules){
      if(row.action==='resolve'){resolving=true;continue}
      if(!['route','reject'].includes(row.action))continue
      const {action,outbound,infin_notice,method,no_drop,...cond}=row
      const name=dnsNameCondition(cond)
      if(name){decision(name,action==='reject'?'reject':path(outbound));continue}
      // An un-resolved IP predicate cannot match a restored domain.
      if(!resolving&&!cond.invert&&(cond.ip_cidr||cond.ip_is_private||cond.infin_geoip||cond.infin_asn))continue
      // Retain the necessary domain terms of an AND as a guard, never
      // promote a partial condition to permission for direct resolution.
      const names=cond.type==='logical'&&cond.mode==='and'&&!cond.invert?cond.rules.map(dnsNameCondition).filter(Boolean):[]
      if(names.length){decision(names.length===1?names[0]:{type:'logical',mode:'and',rules:names},'defer');continue}
      decision(null,'defer');done=true;break
    }
    if(!done)decision(null,path(route.final))
    return dns
  }
  function inboundPlan(s){
    const mixed={tag:'mixed-in',type:'mixed',listen:'127.0.0.1',listen_port:num(s.port,1,65535,'本机端口')}
    const ins=[mixed]
    if(s.tun===true){
      const address=['172.19.0.1/30']
      if(s.tunIPv6===true)address.push('fdfe:dcba:9876::1/126')
      ins.push({type:'tun',tag:s.tunDomains?'infin-tun-web':'tun-in',stack:'system',address,mtu:num(s.mtu,1280,9000,'MTU'),auto_route:true,
        strict_route:s.strictRoute===true,dns_mode:s.tunDNS===true?'hijack':'disabled'})
    }
    return ins
  }
  function ruleNotice(value,rule){
    if(value===undefined)return undefined
    const {text,seconds}=value||{}
    requireValue(typeof text==='string'&&text.trim()&&[...text].length<=160&&!/[\p{Cc}\p{Cf}\u2028\u2029]/u.test(text),'规则提醒须为 1 至 160 个可见字符')
    requireValue(Number.isInteger(seconds)&&seconds>=0&&seconds<=31536000,'提醒间隔请填 0 到 31536000 秒的整数')
    return {rule,text:text.trim(),seconds}
  }
  function apply(config,settings,mode=0){
    requireValue(config&&Array.isArray(config.outbounds),'请先生成有效出站')
    requireValue([0,1,2].includes(mode),'出站模式无效')
    const s={...defaults(),...settings}
    if(s.smartDNS===true){s.tunDNS=true;s.tunDomains=true}
    const tags=new Set(config.outbounds.map(x=>x?.tag))
    const inbounds=inboundPlan(s),dns=dnsPlan(s)
    const bindPorts=condition=>{
      if(condition.type==='logical')return {...condition,rules:condition.rules.map(bindPorts)}
      if(!condition.infin_in_port)return condition
      const [low,high=low]=condition.infin_in_port.split(':').map(Number)
      const listeners=inbounds.filter(b=>b.listen_port>=low&&b.listen_port<=high&&b.tag).map(b=>b.tag)
      return {inbound:listeners.length?listeners:['infin-unused-listener'],...(condition.invert?{invert:true}:{})}
    }
    const rules=[],route={rules,default_domain_resolver:dns.final}
    if(s.lookupByRule===true||requiresLookupRules(s.dnsProfile))route.infin_dns_rules=true
    if(s.tun===true){
      route.auto_detect_interface=true
      if(s.tunDNS===true&&s.tunDomains&&mode===0)dns.reverse_mapping=true
    }
    if(s.fakeIP===true||s.smartDNS===true)rules.push({port:[53],action:'hijack-dns'})
    const sniffTunWeb=()=>{
      const tun=inbounds.find(x=>x.type==='tun')
      if(tun&&s.tunDomains)rules.push({inbound:[tun.tag],action:'sniff',sniffer:['tls','http','quic'],timeout:'300ms'})
    }
    if(mode===0){
      requireValue(Array.isArray(s.rules),'规则列表无效')
      requireValue(s.dnsFailed===undefined||typeof s.dnsFailed==='boolean','解析失败时的处理方式无效')
      const sets=remoteSets(s.ruleSets)
      const downloads=sets.filter(s=>!s.compiled)
      if(downloads.length)route.rule_set=downloads
      const {early,normal,alsoAfter}=routeOrder(s,sets)
      const enabled=[...early,...normal]
      const useExtended=enabled.some(([,r])=>flatConditions(r).some(c=>c.extended||c.type==='rule_set'&&sets.some(set=>set.tag===c.value&&set.extended)))
      const sniff=s.sniff===true||useExtended||sets.some(x=>x.sniff)||enabled.some(([,r])=>flatConditions(r).some(c=>['protocol','url_regex','user_agent'].includes(c.type)))
      const block=(r,condition)=>{
        requireValue(!r.rejectMethod||r.rejectMethod==='drop'||r.rejectMethod==='no-drop','拒绝方式无效')
        return {...condition,action:'reject',...(r.rejectMethod==='drop'?{method:'drop'}:r.rejectMethod==='no-drop'?{no_drop:true}:{})}
      }
      const annotate=(action,row,index)=>row.notice===undefined?action:{...action,infin_notice:ruleNotice(row.notice,index+1)}
      if(s.finalNotice!==undefined)route.infin_final_notice=ruleNotice(s.finalNotice,0)
      const preDNS=[]
      for(const pair of early){
        const [index,r]=pair
        requireValue(r.preMatch===true&&r.target==='REJECT'&&canPreMatch(r,sets),'第 '+(index+1)+' 条提前匹配只能使用无需读取首包的拒绝条件')
        const cond=bindPorts(clause(r,sets))
        rules.push(annotate(block(r,cond),r,index))
        const simple=dnsNameCondition(cond)
        if(simple)preDNS.push(annotate(block(r,simple),r,index))
      }
      if(preDNS.length)dns.rules=preDNS.concat(dns.rules||[])
      if(sniff)rules.push({action:'sniff'})
      else sniffTunWeb()
      let resolved=false
      for(const [index,r] of [...alsoAfter,...normal]){
        requireValue(r&&typeof r==='object','第 '+(index+1)+' 条规则无效')
        const condition=byName(bindPorts(clause(r,sets)),useExtended?'request':'')
        if(!resolved&&flatConditions(r).some(c=>needsResolution(c,s,sets))){
          rules.push({action:'resolve',...(s.dnsFailed?{infin_dns_failed:true}:{})});resolved=true
        }
        if(r.target==='REJECT')rules.push(annotate(block(r,condition),r,index))
        else{
          requireValue(!r.rejectMethod&&!r.preMatch,'提前匹配和拒绝方式只能用于拒绝策略')
          requireValue(tags.has(r.target)&&r.target,'第 '+(index+1)+' 条规则的出口已失效，请重新选择')
          rules.push(annotate({...condition,action:'route',outbound:r.target},r,index))
        }
      }
    }else if(s.sniff===true)rules.push({action:'sniff'})
    else if(mode===1)sniffTunWeb()
    route.final=mode===2?'DIRECT':mode===1?'PROXY':s.final
    let outbounds=config.outbounds
    if(route.final==='REJECT'||outbounds.some(row=>row?.infin_subnet&&row.outbounds?.includes('REJECT'))){
      // A new final handler must be present even if DNS resolution failed
      // before evaluating the rest of the table. Never fall through to PROXY.
      const named=outbounds.filter(t=>t?.tag==='REJECT')
      requireValue(!named.length||named.length===1&&named[0].type==='block','REJECT 名称被其他出口占用')
      if(!named.length)outbounds=[...outbounds,{type:'block',tag:'REJECT'}]
    }
    if(route.final!=='REJECT')requireValue(route.final&&tags.has(route.final),'默认出口已失效，请重新选择')
    if(s.smartDNS===true){
      route.infin_smart_dns=true
      // Proxy hostnames bootstrap independently. A lookup through the very
      // proxy being established would cause a circular dependency.
      route.default_domain_resolver='smart-cn'
      delete route.infin_dns_rules
      return {...config,outbounds,inbounds,dns:smartDNSPlan(s,route,outbounds,dns),route}
    }
    return {...config,outbounds,inbounds,dns,route}
  }
  function describeRule(item,withType=true){
    const prefix=item.invert?'排除 ':''
    const options=(item.notice?' · 命中提醒':'')+(item.preMatch?' · 提前匹配':'')+(item.rejectMethod==='drop'?' · 丢弃':item.rejectMethod==='no-drop'?' · 明确拒绝':'')
    if(item.type==='logical')return prefix+'（'+conditions(item).map(c=>describeRule(c)).join(item.mode==='or'?' 或 ':' 且 ')+'）'+options
    const name=withType&&item.type!=='ip_is_private'?(types[item.type]?.[0]||'条件')+' ':''
    return prefix+name+(item.type==='ip_is_private'?'私有地址':item.value)+(item.noResolve===true?' · no-resolve':'')+(item.extended?' · 扩展匹配':'')+options
  }
  function ruleIdentity(r){
    function part(c){return [c.type,c.value,c.mode,!!c.invert,c.noResolve,c.type==='logical'?conditions(c).map(part):null,...(c.extended||c.preMatch?[!!c.extended,!!c.preMatch]:[])]}
    return JSON.stringify(part(r))
  }
  return {defaults,apply,view,match,profileDNS,dnsPlan,compileSet,canPreMatch,routeOrder,flatConditions,publicURL,ruleIdentity,describeRule}

  // All dynamic strings, including labels supplied by subscriptions, are text nodes.
  function view(settings,tab,names,onSave,liveSwitches=false,regexContext,serverMode=false){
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
      const [dnsRow,dns]=check('接管系统 DNS','tunDNS',current.smartDNS?'由智能 DNS 分流启用。关闭智能分流后恢复手动选择。':'使用内核 DNS，启用系统 DNS 设置与 53 端口接管。')
      const [domainsRow,domains]=check('TUN 域名分流','tunDomains','识别网页域名并匹配规则。走代理时，增强内核将 80 和 443 端口识别到的网站域名交给节点解析。直连保留原地址。')
      if(current.smartDNS)for(const field of [dns,domains]){field.checked=true;field.disabled=true}
      const [strictRow,strict]=check('严格路由','strictRoute',(liveSwitches?'启用后仍需以管理员身份运行 infin。':'')+'可能影响局域网访问与其他 VPN。')
      if(liveSwitches)strict.id='st-strict-route'
      const [sniffRow,sniff]=check('识别连接域名','sniff','根据协议中的主机名匹配域名规则，部分加密流量无法识别。')
      const section=el('div','ip-nested',domainsRow,ipv6Row,dnsRow,strictRow,field('MTU',mtu,'可设为 1280 至 9000'))
      const show=()=>{section.hidden=!liveSwitches&&!tun.checked}
      show()
      tun.addEventListener('change',show)
      const gateway=button('设备与网关',()=>{});gateway.dataset.act='gateway'
      const lab=button('HTTP 调试',()=>{});lab.dataset.act='lab'
      const mesh=button('跨网互联',()=>{});mesh.dataset.act='mesh'
      const tls=button('HTTPS 调试',()=>{});tls.dataset.act='https-debug'
      root.append(panel(serverMode?head('服务器代理'):head('本机代理',gateway,mesh),field('混合端口',port,'HTTP 和 SOCKS 共用，仅监听 127.0.0.1。'),sniffRow),
        ...(serverMode?[help('服务只为 Linux 主机上的应用提供代理。不会改动系统路由、SSH 或浏览器所在设备的网络设置。')]:[
        panel(head('调试工具',lab,tls),help('仅在授权测试时开启。HTTPS 调试需单独配置测试客户端，结束时销毁临时证书私钥。')),
        panel(head('虚拟网卡'),liveSwitches?help('从概览或托盘开启 TUN 模式，通过虚拟网卡接管系统路由。'):tunRow,section)]),
        warn,el('div','ip-actions',help('此处只保存配置。下一次启动内核时应用。'),saveButton(()=>{
          const next={...current,port:num(port.value.trim(),1,65535,'本机端口'),tun:tun.checked,mtu:tun.checked||liveSwitches?num(mtu.value,1280,9000,'MTU'):current.mtu,
            sniff:sniff.checked,strictRoute:strict.checked,tunDNS:current.smartDNS?current.tunDNS:dns.checked,tunDomains:current.smartDNS?current.tunDomains:domains.checked,tunIPv6:ipv6.checked}
          inboundPlan(next)
          return next
        })))
      return root
    }
    if(tab==='dns'){
      const [smartRow,smart]=check('智能 DNS 分流','smartDNS','跟随当前模式和路由规则。使用 TUN 时自动接管系统 DNS 和经过内核的 53 端口查询。')
      smart.setAttribute('aria-label','智能 DNS 分流')
      const type=pick(dnsTypes,current.dnsType)
      const addr=input(current.dnsAddress)
      const local=el('textarea','ip-input')
      local.rows=2
      local.value=current.dnsSystemSuffixes
      local.placeholder='example.com, example.org'
      const panelDNS=field('服务器地址',addr,'支持自定义端口。服务器域名先用系统 DNS 解析。')
      const show=()=>{
        panelDNS.hidden=type.value==='local'
        addr.placeholder=type.value==='https'?'https://dns.example.org/dns-query':type.value==='tls'?'dns.example.org:853':'192.0.2.1:53'
      }
      show();type.addEventListener('change',show)
      const strategy=pick(strategies,current.strategy)
      const [cacheRow,cache]=check('启用缓存','cache','在内核中复用未过期的解析结果。')
      const [lookupRow,lookup]=check('代理服务器域名也按规则解析','lookupByRule','需要增强内核。配置含 [Host] 或 [SSID Setting] 时自动开启。手动指定的加密解析器仍使用独立的引导解析。')
      const [resolveRow,resolve]=check('在 IP 规则前解析域名','resolveIPs','适用于跟随 DNS 设置的规则。单条 IP 规则可另选是否发起解析。')
      const [fakeRow,fake]=check('虚拟地址与域名还原','fakeIP','接管经过代理的 53 端口 DNS。A 和 AAAA 返回临时地址，连接时还原域名。仅对交给内核的查询生效，内核重启会重建映射。')
      const hosts=el('textarea','ip-input')
      hosts.rows=3;hosts.placeholder='server.home 192.168.1.2';hosts.value=current.dnsHosts||''
      const list=el('div','ip-dns-scope'),items=[]
      const draw=()=>{
        list.replaceChildren()
        for(const [i,entry] of items.entries()){
          const up=button('上移',()=>{items.splice(i-1,0,...items.splice(i,1));draw()})
          up.disabled=i===0
          const del=button('移除',()=>{items.splice(i,1);draw()},'ip-danger')
          list.append(el('div','ip-clause',el('div','ip-title',el('b','','规则 '+(i+1)),up,del),...entry.fields))
        }
        if(!items.length)list.append(help('未设置单独的解析规则。'))
      }
      const add=item=>{
        const condition=pick(dnsConditions.map(v=>[v,types[v][0]]),item.condition)
        const val=input(item.value),kind=pick(dnsTypes,item.type),address=input(item.address)
        const server=field('服务器',address)
        const update=()=>{server.hidden=kind.value==='local';val.placeholder=types[condition.value]?.[1]||''}
        condition.onchange=kind.onchange=update;update()
        items.push({fields:[field('条件',condition),field('匹配值',val),field('解析方式',kind),server],
          read:()=>({condition:condition.value,value:val.value.trim(),type:kind.value,address:kind.value==='local'?'':address.value.trim()})})
      }
      ;(current.dnsPolicies||[]).forEach(add);draw()
      const addRule=button('添加解析规则',()=>{
        if(items.length>=32)return
        add({condition:'network_type',value:'wifi',type:'local'});draw()
        list.lastElementChild.scrollIntoView({block:'nearest'})
      })
      const imported=el('textarea','ip-input')
      imported.rows=5;imported.spellcheck=false;imported.maxLength=65536
      imported.value=current.dnsProfile||''
      let manualLookup=lookup.checked
      lookup.addEventListener('change',()=>{manualLookup=lookup.checked})
      function syncLookup(){lookup.disabled=requiresLookupRules(imported.value.trim());lookup.checked=lookup.disabled||manualLookup}
      imported.addEventListener('input',syncLookup);syncLookup()
      const pane=el('details','ip-dns-profile',el('summary','',imported.value?'配置中的 DNS 覆盖 · 已启用':'从配置导入的 DNS 设置'),
        help('留空沿用本机设置。普通与加密 DNS 列表内会并行请求。加密 DNS 启用后，普通 DNS 只负责解析服务器域名。'),
        field('配置内容',imported,'本机地址映射、系统解析例外优先，之后按 [Host] 顺序匹配。[General] 可覆盖默认解析器。'),
        button('移除覆盖',()=>{imported.value='';syncLookup();imported.focus()},'ip-danger'))
      const diagnose=button('解析诊断',()=>{})
      diagnose.dataset.act='dns-check'
      const leak=button('DNS 泄露检测',()=>{})
      leak.dataset.act='dns-leak'
      const flow=(name,text)=>el('div','ip-dns-path',el('b','',name),el('span','',text))
      const summary=el('div','ip-dns-summary',
        flow('直连','阿里公共 DNS · 加密查询'),
        flow('代理','分配虚拟地址，连接时交给节点解析'),
        flow('拒绝','命中拒绝域名时在本机拦截'),
        help('若需真实 IP 判断地区或地址族，通过代理向 Cloudflare 加密查询。局域网名称和指定的系统例外仍用系统解析。'),
        help('仅开启系统代理时，应用自行发起的 DNS 查询可能绕过内核。手动解析器、导入的 DNS 覆盖和自定义解析规则已保留，关闭智能分流后恢复。'))
      const manual=el('div','ip-nested',field('默认解析',type),panelDNS)
      const custom=panel(head('按网络或域名解析',addRule),help('从上到下匹配。接口名、网关和无线通配符需增强内核。系统不提供无线名称时不会猜测。虚拟地址还原后的本机查询仍使用实际解析器。'),list)
      const diagnostics=panel(head('检测与诊断'),help('检测系统查询是否到达当前内核，或输入域名查看实际解析结果。订阅下载使用独立设置。'),el('div','ip-dns-tools',leak,diagnose))
      const syncSmart=()=>{
        summary.hidden=!smart.checked
        for(const item of [manual,lookupRow,pane,fakeRow,custom])item.hidden=smart.checked
      }
      smart.addEventListener('change',syncSmart);syncSmart()
      root.append(panel(head('业务 DNS'),smartRow,summary,manual,field('地址偏好',strategy),cacheRow,resolveRow,lookupRow,pane),
        diagnostics,panel(head('域名和地址'),field('本地地址映射',hosts,'每行填写域名，再用空格分隔 IPv4 或 IPv6 地址。优先级最高。'),
          field('始终使用系统解析',local,'按域名后缀匹配，用逗号或换行分隔。即使走代理，这些域名也会交给系统解析。'),fakeRow),custom,
        warn,el('div','ip-actions',help('远端代理自行解析、应用内置的加密 DNS 可使用独立路径。'),saveButton(()=>{
          const next={...current,smartDNS:smart.checked,dnsType:type.value,dnsAddress:addr.value.trim(),dnsSystemSuffixes:local.value.trim(),
            strategy:strategy.value,cache:cache.checked,lookupByRule:manualLookup,resolveIPs:resolve.checked,fakeIP:fake.checked,dnsProfile:imported.value.trim(),dnsHosts:hosts.value,dnsPolicies:items.map(e=>e.read())}
          dnsPlan(next)
          return next
        })))
      return root
    }
    if(tab!=='rules')throw new Error('未知策略页面')
    const rules=Array.isArray(current.rules)?[...current.rules]:[]
    const destination=value=>{
      const opts=options.slice()
      if(regexContext)opts.splice(defaultTargets.length,0,['\x01regex','按节点名正则匹配…'])
      if(!opts.some(([key])=>key===value))opts.unshift(['','请选择有效出口'])
      return pick(opts,opts.some(([key])=>key===value)?value:'')
    }
    function regexPicker(select,saved,onSubmit){
      const box=el('div','ip-regex')
      box.hidden=true
      const active=()=>select.value==='\x01regex'
      if(!regexContext)return {box,active,read:()=>select.value}
      const current=regexContext.groups.find(g=>g.tag===saved&&g.ruleRegex&&g.type==='smart')
      const pattern=input(current?.filter,'日本|新加坡|🇯🇵|🇸🇬|^(JP|SG)[- _]')
      pattern.maxLength=128
      const result=help('')
      result.setAttribute('aria-live','polite')
      const read=()=>{
        if(!active())return select.value
        const raw=pattern.value.trim()
        const members=InfinGroups.regexMembers(raw,regexContext.tags)
        result.textContent='匹配 '+members.length+' 个节点 · '+members.slice(0,4).join('、')+(members.length>4?'…':'')
        return 'REGEX('+raw+')'
      }
      const preview=()=>{
        try{read()}catch(e){result.textContent=e.message}
      }
      box.append(field('节点名正则',pattern,'用 | 分隔多个地区，Smart 会从匹配节点中选路。'),result)
      if(onSubmit)box.append(button('保存默认出口',onSubmit,'ip-main'))
      select.addEventListener('change',()=>{
        box.hidden=!active()
        if(active()){pattern.focus();preview()}
      })
      pattern.addEventListener('input',preview)
      return {box,active,read}
    }
    function noticeFields(saved,final=false){
      const box=el('details','ip-notice')
      const text=input(saved?.text,'可选，例如已命中视频规则')
      text.setAttribute('aria-label',final?'默认出口提醒文字':'规则提醒文字')
      const seconds=input(saved?.seconds??300,'300',true)
      seconds.setAttribute('aria-label',final?'默认出口提醒间隔':'规则提醒间隔')
      box.append(el('summary','',(final?'默认出口':'')+'命中提醒'+(saved?' · 已开启':'')),
        field('提醒文字',text,'本机增强内核使用。留空关闭，最多 160 个字符。'),
        field('最短间隔（秒）',seconds,'0 表示每次提醒，默认同一条规则每 5 分钟最多提醒一次。'))
      return {box,read(){
        if(!text.value.trim())return undefined
        requireValue(/^\d{1,8}$/.test(seconds.value.trim()),'提醒间隔请填非负整数')
        const notice={text:text.value.trim(),seconds:Number(seconds.value)}
        ruleNotice(notice,0)
        return notice
      }}
    }
    const finalNotice=noticeFields(current.finalNotice,true)
    finalNotice.box.append(button('保存默认提醒',()=>attempt(()=>({...current,finalNotice:finalNotice.read()}))))
    const fall=destination(current.final)
    const finalRegex=regexPicker(fall,current.final,saveFinal)
    const [fallbackRow,fallback]=check('IP 规则解析失败时使用默认出口','dnsFailed','仅在规则匹配需要 DNS 且解析失败时生效。原域名会交给默认出口，需使用增强内核。')
    fallback.addEventListener('change',()=>attempt(()=>({...current,dnsFailed:fallback.checked})))
    const editor=el('div','ip-editor')
    const list=el('div','ip-list')
    const add=button('添加规则',()=>edit(-1),'ip-main')

    const sets=Array.isArray(current.ruleSets)?current.ruleSets:[]
    const setEditor=el('div','ip-set-editor')
    const setList=el('div','ip-set-list')
    const setWarn=el('p','ip-set-error')
    setWarn.setAttribute('role','alert')
    const setAdd=button('添加规则集',()=>editSet(-1),'ip-main')
    function describe(item,withType=false){return describeRule(item,withType)}
    function editedOrigin(r){
      const key=r.overridesRule||(r.origin==='surge'&&ruleIdentity(r))
      return key?{origin:'local',overridesRule:key}:{}
    }
    function editSet(index){
      editor.replaceChildren()
      warn.textContent=''
      setWarn.textContent=''
      const saved=sets[index]||{format:'binary',interval:24}
      if(['inline','surge','domains'].includes(saved.format)){
        const seconds=input(saved.seconds,'86400',true)
        const live=el('input','ip-switch')
        live.type='checkbox';live.checked=!!saved.live
        const info=el('div','ip-set-preview')
        const query=input('','筛选前 100 条匹配的条件')
        function show(){
          const term=query.value.trim().toLowerCase()
          info.replaceChildren()
          let count=0
          for(const entry of saved.entries){
            const line=describe(entry,true)
            if(!line.toLowerCase().includes(term))continue
            info.append(el('div','',line))
            if(++count===100)break
          }
          if(!count)info.append(help('没有匹配的条件。'))
        }
        query.oninput=show;show()
        const close=button('关闭',()=>{setEditor.replaceChildren();setWarn.textContent=''})
        const remote=saved.format!=='inline'
        const apply=button('保存设置',()=>{
          const interval=Number(seconds.value)
          if(!/^\d+$/.test(seconds.value)||interval!==0&&(interval<60||interval>2592000)){setWarn.textContent='请输入 60 至 2592000 之间的整数，填 0 关闭定时更新。';return}
          attempt(()=>({...current,ruleSets:sets.map((s,i)=>i===index?{...s,seconds:interval,live:live.checked}:s)}))
        },'ip-main')
        setEditor.replaceChildren(head(saved.tag),help('共 '+saved.entries.length+' 条。重新导入配置可以更换此列表。'),query,info,
          ...(remote?[field('刷新间隔（秒）',seconds,'0 表示仅手动刷新'),field('自动应用兼容的变更',live,'仅限已在运行的增强内核，不会重启或修改系统设置。')]:[]),
          el('div','ip-right',close,...(remote?[apply]:[])))
        query.focus()
        return
      }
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
        const visit=r=>r.type==='logical'?{...r,conditions:conditions(r).map(visit)}:rename(r)
        const changed=renamed?rules.map(visit):rules
        attempt(()=>({...current,rules:changed,ruleSets}))
      }
      setEditor.replaceChildren(field('规则集名称',tag),field('公网 HTTPS 网址',url),field('文件格式',format,'请使用 sing-box 规则集，不能直接填写 Clash YAML 或完整配置。'),
        field('更新间隔（小时）',interval,'1 至 8760 小时。运行规则模式后生效。'),
        el('div','ip-right',button('取消',()=>{setEditor.replaceChildren();setWarn.textContent=''}),button('保存规则集',save,'ip-main')))
      tag.focus()
    }
    for(const [i,s] of sets.entries()){
      const remove=button('删除',()=>{
        if(rules.some(r=>flatConditions(r).some(c=>c.type==='rule_set'&&c.value===s.tag))){
          setWarn.textContent='存在引用该规则集的路由规则，请先更换或移除对应条件。'
          return
        }
        if(window.confirm('删除规则集「'+s.tag+'」？'))attempt(()=>({...current,ruleSets:sets.filter((_,j)=>i!==j)}))
      },'ip-danger')
      let description
      const actions=[]
      const time=value=>new Date(value).toLocaleString('zh-CN',{hour12:false})
      try{
        if(s.format==='inline')description='配置内联 · '+s.entries.length+' 条'
        else if(['domains','surge'].includes(s.format)){
          description=new URL(publicURL(s.url)).host+' · '+(s.format==='domains'?'DOMAIN-SET':'RULE-SET')+' · '+s.entries.length+' 条 · '+(s.seconds?'每 '+s.seconds+' 秒':'手动更新')
          if(s.at)description+=' · 成功 '+time(s.at)
          if(s.changedAt)description+=' · 变更 '+time(s.changedAt)
          if(s.failedAt)description+=' · '+time(s.failedAt)+' 更新失败，沿用上次内容'
          const refresh=button('刷新',()=>{})
          refresh.dataset.act='rule-refresh:'+i
          actions.push(refresh)
        }else description=new URL(publicURL(s.url)).host+' · '+(s.format==='source'?'JSON':'SRS')+' · 每 '+s.interval+' 小时'
      }catch{description='网址无效，请编辑'}
      setList.append(el('div','ip-set-row',el('div','ip-key',s.tag,help(description)),
        el('div','ip-ops',...actions,button(s.format==='inline'?'查看':'编辑',()=>editSet(i)),remove)))
    }
    const setPanel=panel(head('规则集和来源',setAdd),
      help('导入的文本列表可定时刷新。JSON 和 SRS 在规则模式运行时更新。独立运行导出的配置时会直连远程网址。'),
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
        const resolve=pick([['default','跟随 DNS 设置'],['resolve','按需解析'],['skip','不发起解析 · no-resolve']],
          state.noResolve===true?'skip':state.noResolve===false?'resolve':'default')
        const resolveRow=field('域名解析',resolve,'已有 IP 可以直接匹配。')
        const extend=pick([['off','仅请求域名'],['on','请求域名、TLS SNI 或 HTTP Host']],state.extended?'on':'off')
        const httpHint=help('仅识别可见的明文 HTTP 请求。HTTPS 只支持显式 CONNECT 携带的 User-Agent。经 SOCKS 或 TUN 的长连接按首个请求分流。')
        const extendRow=field('域名匹配范围',extend,'扩展匹配会启用首包识别，无法读取已加密的主机名。')
        function describe(){
          matchRow.hidden=['logical','ip_is_private','rule_set'].includes(type.value)
          setRow.hidden=type.value!=='rule_set'
          extendRow.hidden=!domainTypes.has(type.value)&&!['rule_set','url_regex'].includes(type.value)
          invertRow.hidden=false
          resolveRow.hidden=!['geoip','ip_asn','ip_cidr','ip_is_private','rule_set'].includes(type.value)
          httpHint.hidden=!['url_regex','user_agent'].includes(type.value)
          val.placeholder=types[type.value]?.[1]||''
        }
        type.onchange=describe
        describe()
        const rows=[field('匹配条件',type),matchRow,setRow,invertRow,resolveRow,extendRow,httpHint]
        function read(){
          const next={type:type.value,value:type.value==='rule_set'?set.value:matchRow.hidden?'':val.value.trim()}
          if(!invertRow.hidden&&invert.value==='yes')next.invert=true
          if(!extendRow.hidden&&extend.value==='on')next.extended=true
          if(!resolveRow.hidden&&resolve.value!=='default')next.noResolve=resolve.value==='skip'
          return next
        }
        return {type,val,rows,read}
      }
      function tree(state,depth=0){
        const branch=basic(state,depth<9)
        const mode=pick([['and','全部满足 · AND'],['or','任一满足 · OR']],state.mode||'and')
        const entries=[]
        const clauses=el('div','ip-clauses')
        function sync(){
          entries.forEach((entry,i)=>{
            entry.label.textContent='条件 '+(i+1)
            entry.remove.disabled=entries.length<=2
          })
          addCondition.disabled=entries.length>=64
        }
        function addChild(item={type:'domain_suffix',value:''}){
          const child=tree(item,depth+1)
          child.label=el('b','')
          child.remove=button('移除',()=>{
            entries.splice(entries.indexOf(child),1)
            box.remove();sync()
          },'ip-danger')
          const box=el('div','ip-clause',el('div','ip-title',child.label,child.remove),...child.rows)
          entries.push(child)
          clauses.append(box)
          sync()
        }
        const addCondition=button('添加条件',()=>addChild())
        const logical=el('div','ip-logical',field('组合方式',mode),clauses,addCondition)
        function display(){
          logical.hidden=branch.type.value!=='logical'
          if(!logical.hidden&&!entries.length){
            if(state.type==='logical')conditions(state).forEach(addChild)
            if(!entries.length)addChild()
            if(entries.length<2)addChild({type:'network',value:'tcp'})
          }
        }
        branch.type.addEventListener('change',display)
        display()
        return {...branch,rows:[...branch.rows,logical],read(){
          const next=branch.read()
          if(next.type==='logical'){
            next.mode=mode.value
            next.conditions=entries.map(c=>c.read())
          }
          return next
        }}
      }
      const target=destination(r.target)
      const regex=regexPicker(target,r.target)
      const main=tree(r)
      const alertFields=noticeFields(r.notice)
      const phase=pick([['off','按列表顺序'],['on','提前拒绝']],r.preMatch?'on':'off')
      const reject=pick([['default','自动'],['drop','丢弃'],['no-drop','明确拒绝']],r.rejectMethod||'default')
      const phaseRow=field('匹配时机',phase,'提前拒绝优先于普通规则。纯域名条件也用于内核 DNS。')
      const rejectRow=field('拒绝方式',reject)
      const showReject=()=>{phaseRow.hidden=rejectRow.hidden=target.value!=='REJECT'}
      target.addEventListener('change',showReject)
      showReject()
      function saveRule(){
        attempt(()=>{
          requireValue(target.value,'请选择有效出口')
          const next={...main.read(),target:regex.read(),enabled:r.enabled!==false}
          if(target.value==='REJECT'){
            if(reject.value!=='default')next.rejectMethod=reject.value
            if(phase.value==='on'){
              requireValue(canPreMatch(next),'此条件不能提前匹配')
              next.preMatch=true
            }
          }
          const notice=alertFields.read()
          if(notice)next.notice=notice
          Object.assign(next,editedOrigin(r))
          clause(next,sets)
          const changed=[...rules]
          if(existing)changed[index]=next
          else changed.push(next)
          return {...current,rules:changed}
        })
      }
      const close=button('取消',()=>{editor.replaceChildren();warn.textContent='';add.focus()})
      editor.replaceChildren(head(existing?'编辑规则':'添加规则'),...main.rows,field('出站策略',target),regex.box,phaseRow,rejectRow,alertFields.box,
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
        const value=describe(r)
        const origin=r.origin==='surge'?'配置'+(r.sourceLine?' · 第 '+r.sourceLine+' 行':''):r.overridesRule?'本机覆盖':'本机'
        const dest=options.find(([k])=>k===r.target)?.[1]
        if(![caption,value,dest,r.target,origin].join(' ').toLowerCase().includes(query))continue
        const toggle=el('input','ip-switch')
        toggle.type='checkbox';toggle.checked=r.enabled!==false
        toggle.setAttribute('aria-label',`启用第 ${i+1} 条规则`)
        toggle.addEventListener('change',()=>attempt(()=>({...current,rules:rules.map((a,j)=>j===i?{...a,...editedOrigin(a),enabled:toggle.checked}:a)})))
        const shift=step=>{
          const b=button(step<0?'↑':'↓',()=>attempt(()=>{
            const next=[...rules]
            const [item]=next.splice(i,1);next.splice(i+step,0,{...item,...editedOrigin(item)})
            return {...current,rules:next}
          }))
          b.disabled=!!query||!rules[i+step]
          b.setAttribute('aria-label',(step<0?'上移':'下移')+`第 ${i+1} 条规则`)
          return b
        }
        const remove=button('删除',()=>{
          if(window.confirm('删除此规则？'))attempt(()=>({...current,rules:rules.filter((_,j)=>j!==i)}))
        },'ip-danger')
        list.append(el('div','ip-row',toggle,el('span','ip-condition',caption,help(origin)),el('span','ip-value',value),
          el('span',dest?'ip-target':'ip-danger',dest||'出口已失效'),
          el('div','ip-ops',shift(-1),shift(1),button('编辑',()=>edit(i)),remove)))
      }
      if(!list.children.length)list.append(el('p','ip-blank',query?'没有匹配的规则':'暂未配置规则，流量将使用默认出口。'))
    }
    search.addEventListener('input',redraw)
    redraw()
    root.append(panel(head('路由规则',add),help('规则模式先执行提前拒绝，再从上到下匹配，首条命中生效。进程匹配需要系统支持和访问权限。'),
      editor,warn,search,tableHead,list),panel(field('默认出口',fall,'未命中规则时使用。'),finalRegex.box,fallbackRow,finalNotice.box),setPanel)
    function saveFinal(){
      attempt(()=>{
        requireValue(fall.value,'请选择有效出口')
        return {...current,final:finalRegex.read()}
      })
    }
    fall.addEventListener('change',()=>{if(!finalRegex.active())saveFinal()})
    return root
  }


})()

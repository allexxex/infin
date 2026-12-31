// Explicit, data-only reader. Nothing here executes scripts or resolves URLs.
// Node fields pass through InfinCodec's allowlist a second time.
const InfinProxyProfile=(()=>{
 'use strict'
 const header=/^\[([^\]]+)\]\s*(?:(?:#|;|\/\/).*)?$/
 const protocols=['socks','socks5','socks5-tls','socks4','socks4a','http','https','h2-connect','masque','trust-tunnel','ss','shadowsocks','vmess','vless','trojan','hysteria2','hy2','tuic-v5','tuic','snell','anytls','ssh','wireguard']
 const check=(ok,m='无效参数')=>{if(!ok)throw Error(m)}
 const bool=s=>{check(/^(?:true|false|0|1)$/i.test(s),'布尔值须为 true 或 false');return /^(?:true|1)$/i.test(s)}
 function recognize(text){
  if(!text||text[0]==='{'||text.startsWith('[{'))return false
  const lines=text.split(/\r?\n/)
  if(lines.some(line=>/^\[\s*proxy\s*\]\s*(?:(?:#|;|\/\/).*)?$/i.test(line.trim())))return true
  const first=lines.map(s=>s.trim()).find(s=>s&&!/^(?:#|;|\/\/)/.test(s))||''
  const i=first.indexOf('=')
  return i>0&&i<=121&&first.includes(',')&&protocols.includes(first.slice(i+1).split(',',1)[0].toLowerCase().trim())
 }
 const nodeSection=/^(?:proxy|wireguard .+|keystore)$/
 function sections(text,subscription=false){
  check(typeof text==='string'&&new TextEncoder().encode(text).length<=4194304,'配置超过 4 MiB')
  const lines=text.replace(/^\uFEFF/,'').split(/\r\n?|\n/)
  const blocks=new Map()
  let current=''
  for(let i=0;i<lines.length;i++){
   let line=lines[i].trim()
   if(!line)continue
   const h=header.exec(line)
   if(h){
    current=h[1].trim().replace(/\s+/g,' ').toLowerCase()
    check(current&&current.length<=160&&!/[\x00-\x1f]/.test(current),'第 '+(i+1)+' 行 · 段名无效')
    if(!blocks.has(current))blocks.set(current,[])
    else check(!nodeSection.test(current)&&(subscription||!['proxy group','rule'].includes(current)),'第 '+(i+1)+' 行 · 重复的配置段')
    continue
   }
   if(/^[#;]|^\/\//.test(line))continue
   if(subscription&&current&&!nodeSection.test(current))continue
   if(!blocks.has(current))blocks.set(current,[])
   blocks.get(current).push({line,n:i+1})
  }
  return blocks
 }
 // Preserve quoted credentials and commas. Never reflect a value in errors.
 function split(text){
  const fields=[]
  let buf='',quote='',depth=0
  const finish=()=>{fields.push(buf.trim());buf='';check(fields.length<=128,'参数过多')}
  for(let j=0;j<text.length;j++){
   const c=text[j],next=text[j+1]
   if(quote){
    if(c==='\\'&&(next===quote||next==='\\')){buf+=next;j++}
    else if(c===quote){if(next===c){buf+=c;j++}else quote=''}
    else buf+=c
   }else if((c==='"'||c==="'")&&(!buf.trim()||/=\s*$/.test(buf)))quote=c
   else if(/\s/.test(text[j-1])&&(c==='#'||c===';'||c==='/'&&next==='/'))break
   else if(c===','&&!depth)finish()
   else{
    if(c==='(')depth++
    if(c===')')depth--
    check(depth>=0&&depth<=12,'括号不匹配')
    buf+=c
   }
  }
  check(!quote&&!depth,'请核对引号和括号')
  finish()
  return fields
 }
 function pair(v){
  const i=v.indexOf('=')
  check(i>0,'应使用 名称 = 值')
  return [v.slice(0,i).trim(),v.slice(i+1).trim()]
 }
 function params(parts,allowed){
  const out=Object.create(null),known=new Set(allowed.split(' '))
  for(const part of parts){
   const [key,value]=pair(part),k=key.toLowerCase()
   check(known.has(k),'含不支持的参数'+(/^[a-z][a-z0-9-]{0,39}$/.test(k)?' · '+k:''))
   check(!Object.hasOwn(out,k)&&value,'参数缺失或重复')
   out[k]=value
  }
  return out
 }
 function wg(label,section,blocks){
  const def=blocks.get('wireguard '+section.toLowerCase())
  check(def?.length,'找不到对应的 WireGuard 段')
  const row={type:'wireguard',tag:label,address:[],peers:[]},keys=new Set()
  for(const {line} of def){
   const [key,raw]=pair(line),k=key.toLowerCase()
   check(k==='peer'||!keys.has(k),'WireGuard 参数重复')
   keys.add(k)
   if(k==='peer'){
    const match=/^\((.*)\)\s*(?:(?:#|;|\/\/).*)?$/.exec(raw)
    check(match,'peer 应使用括号')
    const v=params(split(match[1]),'public-key allowed-ips endpoint keepalive pre-shared-key preshared-key reserved')
    const end=/^(\[[a-f\d:.]+\]|[^:]+):(\d+)$/i.exec(v.endpoint||'')
    check(end&&v['public-key']&&v['allowed-ips'],'请核对 WireGuard 端点、公钥和允许路由')
    row.peers.push({address:end[1],port:end[2],public_key:v['public-key'],allowed_ips:v['allowed-ips'].split(/\s*,\s*/),pre_shared_key:v['pre-shared-key']||v['preshared-key'],persistent_keepalive_interval:v.keepalive,reserved:v.reserved?.split(/\s*,\s*/)})
   }else{
    const [v,...extra]=split(raw);check(!extra.length,'请核对 WireGuard 参数')
    if(k==='private-key')row.private_key=v
    else if(k==='self-ip'||k==='self-ip-v6'||k==='self-ipv6')row.address.push(v)
    else if(k==='mtu')row.mtu=v
    else if(k==='dns-server')row.infin_dns=v
    else check(false,'不支持此 WireGuard 参数')
   }
  }
  return row
 }
 function secret(name,blocks){
  const entry=blocks.get('keystore')?.find(r=>pair(r.line)[0]===name)
  check(entry,'请在 [Keystore] 中提供引用的内联私钥')
  const opts=params(split(pair(entry.line)[1]),'type base64')
  check(opts.type==='openssh-private-key'&&opts.base64?.length<=65536,'私钥格式或长度不符')
  try{return new TextDecoder('utf-8',{fatal:true}).decode(Uint8Array.from(atob(opts.base64),x=>x.charCodeAt(0)))}
  catch{throw Error('内联私钥编码有误')}
 }
 function proxy(line,blocks,subscription){
  const [name,right]=pair(line)
  check(name.length<=120&&!/[\x00-\x1f<>&"'\u202a-\u202e\u2066-\u2069]|:\/\//.test(name),'节点名称无效')
  const [raw,...parts]=split(right)
  const type=raw.toLowerCase()
  check(protocols.includes(type),'不支持的节点协议')
  if(type==='wireguard'){
   const arg=params(parts,'section-name test-url test-timeout')
   check(arg['section-name'],'请指定 WireGuard section-name')
   return [name,wg(name,arg['section-name'],blocks)]
  }
  const server=parts.shift(),port=parts.shift()
  check(server&&port,'缺少服务器或端口')
  const n={type:type==='tuic-v5'?'tuic':type,name,server,port}
  const tls=' tls sni skip-cert-verify alpn server-cert-fingerprint-sha256 server-cert-verify-name'
  const transports=' ws ws-path ws-headers grpc grpc-service-name'
  let allowed='udp-relay underlying-proxy test-url test-timeout'
  if(['http','https','h2-connect','masque','trust-tunnel','socks5','socks5-tls','socks4','socks4a','socks'].includes(type)){
   allowed+=' username password'+(['https','h2-connect','masque','trust-tunnel','socks5-tls'].includes(type)?tls:'')
   if(['http','https','h2-connect','trust-tunnel','masque'].includes(type))allowed+=' headers'
   if(['h2-connect','trust-tunnel'].includes(type))allowed+=' max-streams'
   if(type==='trust-tunnel')allowed+=' h3'
   if(parts.length&&(!parts[0].includes('=')||!parts[0])){
    n.username=parts.shift()
    check(parts.length&&!/^(?:underlying-proxy|test-url|test-timeout)\s*=/i.test(parts[0]),'请完整指定用户名和密码')
    n.password=parts.shift()
   }
  }else if(type==='ssh')allowed+=' username password private-key private-key-passphrase server-fingerprint host-key'
  else if(type==='snell')allowed+=' version psk reuse obfs obfs-host userkey mode'
  else if(type==='ss'||type==='shadowsocks')allowed+=' encrypt-method password'
  else{
   allowed+=tls
   if(type==='vless'||type==='vmess')allowed+=' username uuid flow encrypt-method alter-id'+transports
   else if(type==='trojan')allowed+=' password'+transports
   else if(type==='anytls')allowed+=' password'
   else if(type==='tuic'||type==='tuic-v5')allowed+=' uuid password congestion-controller udp-relay-mode'
   else allowed+=' password download-bandwidth upload-bandwidth port-hopping salamander-password'
  }
  const standard=allowed.split(' ')
  if(subscription){
   allowed+=' udp tfo'
   if(allowed.includes(' sni '))allowed+=' peer allowinsecure'
   if(type==='ss'||type==='shadowsocks')allowed+=' method obfs obfsparam plugin'
   if(['vmess','vless','trojan'].includes(type))allowed+=' password obfs obfsparam path'
   if(type==='vmess')allowed+=' method alterid'
   if(type==='vless')allowed+=' xtls pbk sid'
   if(type==='tuic')allowed+=' user'
   if(type==='hy2'||type==='hysteria2')allowed+=' auth upmbps downmbps'
  }
  const args=params(parts,allowed)
  const shadowrocket=subscription&&Object.keys(args).some(k=>!standard.includes(k))
  if(shadowrocket){
   const alias=(from,to)=>{
    if(!Object.hasOwn(args,from))return
    check(!Object.hasOwn(args,to),'参数重复')
    args[to]=args[from];delete args[from]
   }
   alias('udp','udp-relay');alias('peer','sni');alias('allowinsecure','skip-cert-verify')
   alias('method','encrypt-method');alias('alterid','alter-id')
   alias('user','uuid');alias('auth','password')
   alias('upmbps','upload-bandwidth');alias('downmbps','download-bandwidth')
   if(type==='vmess'||type==='vless'){
    alias('password','uuid')
    check(!args.uuid||!args.username,'参数重复')
   }
   if(args.tfo!==undefined)args.tfo=bool(args.tfo)
   if(args.sid||args.pbk){
    check(args.pbk,'请核对 REALITY 公钥')
    n.reality={public_key:args.pbk,short_id:args.sid}
   }
  }
  check(!Object.hasOwn(n,'username')||args.username===undefined&&args.password===undefined,'请勿重复指定登录信息')
  for(const [k,value] of Object.entries(args))if(!['underlying-proxy','test-url','test-timeout'].includes(k))n[k]=value
  if(args.headers){
   const headers=Object.create(null)
   for(const part of args.headers.split(';')){
    const colon=part.indexOf(':'),key=part.slice(0,colon).trim()
    check(colon>0&&!Object.hasOwn(headers,key),'代理请求头无效')
    headers[key]=part.slice(colon+1).trim()
   }
   n.headers=headers
  }
  if(args.h3!==undefined)n.h3=bool(args.h3)
  if(args['udp-relay']!==undefined)n.udp=bool(args['udp-relay'])
  if(args.tls!==undefined)n.tls=bool(args.tls)
  if(['http','https'].includes(type))check(!n.udp,'普通 HTTP CONNECT 不支持 UDP，请使用 h2-connect 或 masque')
  if(['socks','socks5','socks5-tls'].includes(type)&&n.udp===undefined)n.udp=false
  if(args['skip-cert-verify']!==undefined)n['skip-cert-verify']=bool(args['skip-cert-verify'])
  if(type==='snell')check(['4','6'].includes(n.version),'Snell 请明确填写 version=4 或 version=6')
  if(type==='ssh'){
   check(args['server-fingerprint']||args['host-key'],'SSH 须提供 OpenSSH 格式的服务器公钥以核对身份')
   if(args['private-key'])n['private-key']=secret(args['private-key'],blocks)
  }
  if(type==='vmess'||type==='vless'){
   n.uuid=args.username||args.uuid
   if(args['alter-id'])n.alterId=args['alter-id']
  }
  if(args['encrypt-method'])n.cipher=args['encrypt-method']
  if(args['port-hopping'])n.ports=args['port-hopping'].replaceAll(';',',')
  if(args['salamander-password']){n.obfs='salamander';n['obfs-password']=args['salamander-password']}
  if(args['download-bandwidth'])n.down=args['download-bandwidth']
  if(args['upload-bandwidth'])n.up=args['upload-bandwidth']
  const useWS=args.ws&&bool(args.ws),useGRPC=args.grpc&&bool(args.grpc)
  check(!(useWS&&useGRPC),'不能同时指定 WebSocket 和 gRPC')
  if(useWS){
   n.network='ws'
   const headers=Object.create(null)
   for(const part of args['ws-headers']?.split('|')||[]){
    const colon=part.indexOf(':'),key=part.slice(0,colon).trim()
    check(colon>0&&!Object.hasOwn(headers,key),'WebSocket 请求头无效')
    headers[key]=part.slice(colon+1).trim()
   }
   n['ws-opts']={path:args['ws-path'],headers:Object.keys(headers).length?headers:undefined}
   delete n['ws-path']
   delete n['ws-headers']
  }else check(!args['ws-path']&&!args['ws-headers'],'使用 ws-path 或 ws-headers 时请指定 ws=true')
  if(useGRPC){n.network='grpc';n.serviceName=args['grpc-service-name']}
  else check(!args['grpc-service-name'],'使用 grpc-service-name 时请指定 grpc=true')
  if(shadowrocket&&['vmess','vless','trojan','ss','shadowsocks'].includes(type)){
   check(!args.plugin||args.plugin==='none','不支持的插件选项')
   const {obfs,obfsparam:obfsParam,path,xtls}=args
   InfinCodec.rocketOptions(n,{obfs,obfsParam,path,xtls})
  }
  return [name,n,args['underlying-proxy'],shadowrocket]
 }
 // Dependency names are data, never addresses. Validate the full graph after
 // forward references and the reserved PROXY alias have been resolved.
 function withDetour(node,detour){
  if(detour===undefined)return node
  detour=globalThis.InfinGroups?.configTag(detour)??detour
  check(node.type!=='wireguard'&&typeof detour==='string'&&detour.length>0&&detour.length<=120&&detour.trim()===detour&&
   !/[\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]|:\/\//.test(detour)&&!['DIRECT','REJECT','AUTO','GLOBAL','MATCH','BLOCK'].includes(detour),'underlying-proxy 需要有效的前置节点或组名')
  check(detour!==node.tag,'underlying-proxy 存在循环引用')
  return {...node,detour}
 }
 function decode(text,subscription=false){
  const blocks=sections(text,subscription),rows=blocks.get('proxy')||(![...blocks.keys()].some(k=>k)?blocks.get(''):null)
  check(rows?.length&&rows.length<=5000,'请提供 1 至 5000 个节点')
  const outbounds=[],names=new Set(),warnings=new Set()
  let format='Surge 节点'
  for(const {line,n} of rows){
   try{
    const [name,data,detour,shadowrocket]=proxy(line,blocks,subscription)
    if(shadowrocket)format='Shadowrocket'
    const r=InfinCodec.parse(JSON.stringify(data),{proxyProfile:true})
    check(r.outbounds.length===1&&!r.skipped,'节点参数无效，请核对协议、端口、密钥和传输选项')
    const node=r.outbounds[0]
    check(node.tag===name&&!names.has(name),'节点名称重复或与内置策略冲突')
    names.add(name)
    outbounds.push(withDetour(node,detour))
    for(const warn of r.warnings)warnings.add(warn)
   }catch(e){throw Error('第 '+n+' 行 · '+e.message)}
  }
  const nodesOnly=subscription&&[...blocks.keys()].some(k=>k&&k!=='proxy')
  if(nodesOnly)warnings.add('仅提取独立节点，不载入原配置的入站、DNS、路由和策略组。')
  return {outbounds,warnings:[...warnings],format,skipped:0,...(nodesOnly?{nodesOnly}: {})}
 }
 return {sections,decode,recognize,split,pair,withDetour}
})()

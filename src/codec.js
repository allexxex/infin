// Offline, data-only subscription decoder. Never import third-party route, DNS or inbound settings.
const InfinCodec=(()=>{
 'use strict'
 const types=['vmess','vless','shadowsocks','trojan','hysteria2','tuic','socks','http','snell','anytls','ssh','wireguard']
 const aliases=new Map([['ss','shadowsocks'],['hy2','hysteria2'],['socks5','socks'],['socks5-tls','socks'],['socks5+tls','socks'],['socks4','socks'],['socks4a','socks'],['https','http'],['h2-connect','http'],['masque','http'],['trust-tunnel','http'],['trusttunnel','http']])
 const enabled=v=>v===true||v===1||typeof v==='string'&&/^(?:true|1|tls|reality)$/i.test(v)
 const disabled=v=>v===false||v===0||typeof v==='string'&&/^(?:false|0|none)$/i.test(v)
 const flag=v=>v===true||v===1||typeof v==='string'&&/^(?:true|1)$/i.test(v)
 const tagPart=(text,limit=120)=>text.slice(0,limit).replace(/[\uD800-\uDBFF]$/,'').trimEnd()
 const tlsKeys=['enabled','server_name','insecure','disable_sni','alpn','utls','reality','min_version','max_version','infin_cert_sha256','infin_verify_name','certificate_public_key_sha256']
 const tlsVersions=['1.0','1.1','1.2','1.3']
 const tlsGuard=(ok,warn)=>{
   if(!ok){warn('已跳过无法完整保留 TLS 安全设置的节点，请检查版本、证书、指纹或加密参数。');guard(false)}
 }
 const object=v=>!!v&&typeof v==='object'&&!Array.isArray(v)
 function guard(ok){if(!ok)throw new Error('invalid')}
 function str(v,max=4096){
   guard(typeof v==='string'||typeof v==='number'&&Number.isFinite(v))
   const s=String(v)
   guard(s&&s.length<=max&&!/[\0-\x1f\x7f]/.test(s))
   return s
 }
 const optional=(v,max)=>v==null||v===''?'':str(v,max)
 function num(v,max=65535,min=0){
   const s=str(v,10)
   guard(/^\d+$/.test(s)&&+s>=min&&+s<=max)
   return +s
 }
 // Hysteria 2 share links may carry "mport=10000-20000,443".
 // sing-box expects colon-delimited intervals, including for single ports.
 function hoppingPorts(raw){
   const ranges=Array.isArray(raw)?raw:str(raw,4096).split(',')
   guard(ranges.length>0&&ranges.length<=128)
   const parsed=ranges.map(value=>{
     const match=/^(\d{1,5})(?:[-:](\d{1,5}))?$/.exec(str(value,24).trim())
     guard(match)
     const start=num(match[1],65535,1),end=match[2]?num(match[2],65535,1):start
     guard(start<=end)
     return [start,end]
   })
   // Avoid expanding unbounded/overlapping ranges in the core.
   const sorted=parsed.slice().sort((a,b)=>a[0]-b[0])
   for(let i=1;i<sorted.length;i++)guard(sorted[i][0]>sorted[i-1][1])
   return parsed.map(([start,end])=>start+':'+end)
 }
 function b64(s){
   s=s.replace(/\s+/g,'').replace(/-/g,'+').replace(/_/g,'/')
   guard(/^[\da-zA-Z+/]+={0,2}$/.test(s))
   const bytes=atob(s)
   return new TextDecoder('utf-8',{fatal:true}).decode(Uint8Array.from(bytes,c=>c.charCodeAt(0)))
 }
 function encode64(s){
   const bytes=new TextEncoder().encode(s)
   let raw=''
   for(const n of bytes)raw+=String.fromCharCode(n)
   return btoa(raw)
 }
 // Only the subscription entry point may unwrap an address. parse() stays
 // offline even when a downloaded list contains another subscription.
 function subscriptionURL(value){
   const raw=String(value??'').trim()
   if(!/^sub:/i.test(raw))return raw
   try{
     guard(/^sub:\/\//i.test(raw)&&raw.length<=32768&&!/[\0-\x1f\x7f\\]/.test(raw))
     // Split before decoding so outer remarks cannot alter a signed query.
     // A literal '+' belongs to the Base64 alphabet, not a form-encoded space.
     const payload=decodeURIComponent(raw.slice(6).split(/[?#]/,1)[0])
     guard(/^[a-zA-Z0-9+/_-]+={0,2}$/.test(payload)&&!(/[+/]/.test(payload)&&/[-_]/.test(payload)))
     const data=payload.replace(/-/g,'+').replace(/_/g,'/')
     const decoded=b64(data),padded=encode64(decoded)
     guard(data===padded||data===padded.replace(/=+$/,''))
     const target=/^https%3a%2f%2f/i.test(decoded)?decodeURIComponent(decoded):decoded
     guard(new TextEncoder().encode(target).length<=8192&&/^https:\/\/[^/?#]+/i.test(target))
     guard(!/[\s\0-\x1f\x7f\\#]|%(?![\da-f]{2})/i.test(target)&&!/[@%]|:$/.test(target.slice(8).split(/[/?]/,1)[0]))
     const url=new URL(target)
     guard(url.hostname&&!url.username&&!url.password&&url.port!=='0')
     return target
   }catch{
     throw Object.assign(new Error('sub:// 链接无效。请提供只封装一个 HTTPS 订阅地址的链接。'),{safe:true})
   }
 }
 function host(raw){
   let value=str(raw,255).trim()
   if(value.startsWith('[')&&value.endsWith(']'))value=value.slice(1,-1)
   guard(value&&!/[^\p{L}\p{N}._:-]/u.test(value))
   const url=new URL('http://'+(value.includes(':')?'['+value+']':value))
   return url.hostname.replace(/^\[|\]$/g,'')
 }
 // A server's full leaf fingerprint and its SPKI fingerprint are not interchangeable.
 function identityOf(q,warn){
   const entries=Object.entries(q)
   const unique=names=>{
     const found=entries.filter(([k])=>names.includes(k.toLowerCase()))
     tlsGuard(found.length<=1&&(!found.length||typeof found[0][1]==='string'&&found[0][1].length>0),warn)
     return found[0]?.[1]
   }
   const pin=unique(['pinsha256','pcs','server-cert-fingerprint-sha256'])
   const verify=unique(['vcn','server-cert-verify-name'])
   tlsGuard(!entries.some(([k])=>/^(?:pin|server[-_]cert|infin_(?:cert|verify)|cert(?:ificate)?[-_]public[-_]key[-_]sha|public[-_]key[-_]sha)/i.test(k)&&!/^(?:pinsha256|server-cert-fingerprint-sha256|server-cert-verify-name)$/i.test(k)),warn)
   return {...(pin?{'server-cert-fingerprint-sha256':pin}:{}),...(verify?{'server-cert-verify-name':verify}:{})}
 }
 // Shadowrocket uses the same transport parameters in links and [Proxy]
 // entries. Map them to the regular input schema before validating the node.
 function rocketOptions(o,q){
   const type=aliases.get(o.type)||o.type
   if(q.udp!==undefined){guard(flag(q.udp)||disabled(q.udp));o.udp=flag(q.udp)}
   if(q.tfo!==undefined&&flag(q.tfo))o.tfo=true
   const mode=q.obfs?.toLowerCase(),param=q.obfsParam
   if(type==='shadowsocks'){
     if(o.plugin==='none')delete o.plugin
     if(mode&&mode!=='none'){
       guard(!o.plugin&&['http','tls'].includes(mode))
       o.plugin='obfs'
       o['plugin-opts']={mode,host:param}
     }
     return
   }
   if(!['vmess','vless','trojan'].includes(type))return
   if(q.alterId!==undefined){guard(type==='vmess');o.alterId=q.alterId}
   if(q.xtls!==undefined&&q.xtls!=='0'){
     guard(type==='vless'&&q.xtls==='2'&&(!o.flow||o.flow==='xtls-rprx-vision'))
     o.flow='xtls-rprx-vision'
   }
   if(!mode||mode==='none')return
   const net=mode==='websocket'?'ws':mode
   guard(['ws','grpc','http','h2','httpupgrade'].includes(net)&&(!o.network||o.network===net))
   o.network=net
   if(q.path)o.path=q.path
   if(param&&param!=='null'){
     if(param.startsWith('{')){
       const headers=JSON.parse(param)
       guard(net==='ws'&&object(headers)&&!o.host&&!o['ws-opts'])
       o['ws-opts']={headers}
     }else if(net==='grpc')o.serviceName=o.serviceName||o.path||param
     else {guard(!o.host||o.host===param);o.host=param}
   }
 }
 function unpack(uri,warn){
   guard(uri.length<=32768)
   const m=/^([a-z0-9+-]+):\/\/(.+)$/i.exec(uri)
   guard(m)
   const scheme=m[1].toLowerCase()
   const [body,label]=m[2].split('#')
   const name=label?decodeURIComponent(label):''
   let spec=body,legacyAuth,cipher
   const address=body.split('?',1)[0]
   if(['vmess','vless','socks','socks5'].includes(scheme)&&!address.includes('@')&&!address.includes(':')){
     const raw=b64(decodeURIComponent(address.replace(/\/$/,'')))
     if(scheme==='vmess'&&raw.trimStart().startsWith('{')){
       guard(address===body)
       const v=JSON.parse(raw)
       guard(object(v)&&(!v.type||v.type==='none'||v.net==='grpc'&&v.type==='gun'))
       tlsGuard(!v.ech&&!v.pinnedPeerCertificateChainSha256,warn)
       return {...identityOf(v,warn),type:'vmess',server:v.add,port:v.port,name:name||v.ps,uuid:v.id,alterId:v.aid,cipher:v.scy,
         network:v.net,path:v.path,host:v.host,tls:v.tls,sni:v.sni||v.host,alpn:v.alpn,fp:v.fp,insecure:v.allowInsecure??v.insecure}
     }
     // Unlike v2rayN JSON, these links encode [cipher:]user@host:port.
     // Never interpret an encoded host as a URL with a second query/fragment.
     const end=raw.lastIndexOf('@')
     guard(!/[?#\\\x00-\x1f\x7f]/.test(raw)&&end!==0)
     legacyAuth=end<0?'':raw.slice(0,end)
     if(scheme==='vmess'||scheme==='vless'){
       const i=legacyAuth.indexOf(':')
       if(i>0){
         cipher=legacyAuth.slice(0,i)
         legacyAuth=legacyAuth.slice(i+1)
         guard(scheme==='vmess'||['auto','none'].includes(cipher))
       }
     }
     spec=raw.slice(end+1)+body.slice(address.length)
   }
   if(scheme==='ss'&&!body.split('?')[0].includes('@')){
     const [data,extra]=body.split('?')
     const decoded=b64(decodeURIComponent(data)),end=decoded.lastIndexOf('@')
     guard(end>0)
     legacyAuth=decoded.slice(0,end)
     spec='legacy'+decoded.slice(end)+(extra?'?'+extra:'')
   }
   let portList
   const hy=scheme==='hysteria2'||scheme==='hy2'
   if(hy){
     const authority=spec.split(/[/?]/,1)[0]
     const range=/^(.+@(?:\[[^\]]+\]|[^@:/?#]+):)([\d,-]+)$/.exec(authority)
     if(range&&/[-,]/.test(range[2])){
       portList=range[2]
       spec=range[1]+hoppingPorts(portList)[0].split(':')[0]+spec.slice(authority.length)
     }
   }
   // Older Android WebViews treat unregistered URL schemes as opaque
   // strings. Parse only the syntax with HTTPS, never fetch this URL.
   // Keep the explicit port even if URL normalizes :443 to an empty string.
   const auth=spec.split(/[/?]/,1)[0],at=auth.lastIndexOf('@')
   const endpoint=/^(\[[0-9A-Fa-f:.]+\]|[\p{L}\p{N}._-]+):(\d{1,5})$/u.exec(auth.slice(at+1))
   guard(endpoint&&!/[\\\0-\x1f\x7f]/.test(auth))
   const url=new URL('https://'+spec)
   const port=num(endpoint[2],65535,1)
   guard(url.hostname&&+(url.port||443)===port)
   const q=Object.fromEntries(url.searchParams)
   for(const name of Object.keys(q))if(/^(?:pin|pcs$|vcn$|server-cert-|cert|infin_)/i.test(name))tlsGuard(url.searchParams.getAll(name).length===1,warn)
   for(const key of ['security','tls','insecure','allowInsecure','sni','serverName','fp','pbk','sid','disable_sni','disable-sni','peer','obfs','obfsParam','alterId','xtls','udp']){
     tlsGuard(url.searchParams.getAll(key).length<=1,warn)
   }
   tlsGuard(!q.insecure||!q.allowInsecure||flag(q.insecure)===flag(q.allowInsecure),warn)
   tlsGuard(!q.peer||!(q.sni||q.serverName)||q.peer===(q.sni||q.serverName),warn)
   tlsGuard(!Object.keys(q).some(k=>/^(?:ech|cert|ca$|client[_-]?(?:key|cert)|(?:min|max)[_-]?version|cipher[_-]?suites)/i.test(k)&&q[k]),warn)
   tlsGuard(!q.tls||enabled(q.tls)||disabled(q.tls),warn)
   tlsGuard(!q.security||!q.tls||enabled(q.security)===enabled(q.tls),warn)
   tlsGuard(!q.pbk||!q.security||q.security==='reality',warn)
   let user=legacyAuth??(at<0?'':decodeURIComponent(auth.slice(0,at)))
   const o={...identityOf(q,warn),type:scheme,name:name||q.remarks||q.remark,server:url.hostname,port,tls:q.security||q.tls,
     sni:q.sni||q.serverName||q.peer,insecure:q.insecure||q.allowInsecure,alpn:q.alpn,fp:q.fp,network:q.type||q.net,
     'disable-sni':q.disable_sni||q['disable-sni'],
     host:q.host,path:q.path,serviceName:q.serviceName,flow:q.flow,packet_encoding:q.packetEncoding}
   if(/^reality$/i.test(o.tls)||q.pbk)o.reality={public_key:q.pbk,short_id:q.sid}
   guard(!q.headerType||q.headerType==='none')
   guard(!q.security||['reality','tls','none'].includes(q.security))
   guard(!q.splitHttp)
   if(url.searchParams.has('mport')){
     guard(hy&&portList===undefined&&url.searchParams.getAll('mport').length===1)
     portList=q.mport
   }
   if(scheme==='ss'){
     if(!user.includes(':'))user=b64(user)
     const split=user.indexOf(':')
     guard(split>0)
     o.cipher=user.slice(0,split);o.password=user.slice(split+1)
     if(q.plugin){const [plugin,...options]=q.plugin.split(';');o.plugin=plugin;o.plugin_opts=options.join(';')}
   }else if(scheme==='vmess'||scheme==='vless'){
     guard(!q.encryption||q.encryption==='none'||scheme==='vmess')
     o.uuid=user
     if(scheme==='vmess'){
       guard(!cipher||!q.encryption||q.encryption===cipher)
       o.cipher=q.encryption||cipher
     }
   }else if(scheme==='trojan'||scheme==='hy2'||scheme==='hysteria2'){
     if(portList!==undefined)o.ports=portList
     o.password=user;o.obfs=q.obfs;o['obfs-password']=q['obfs-password']
   }else if(scheme==='anytls'){o.password=user
   }else if(scheme==='tuic'){
     o.uuid=decodeURIComponent(url.username);o.password=decodeURIComponent(url.password)
     o.congestion_control=q.congestion_control;o.udp_relay_mode=q.udp_relay_mode
   }else if(['socks','socks5','socks5-tls','socks5+tls','socks4','socks4a','http','https'].includes(scheme)){
     if(scheme==='socks5-tls'||scheme==='socks5+tls'){
       guard(!url.pathname||url.pathname==='/')
       for(const key of url.searchParams.keys())guard(['sni','pinSHA256','server-cert-fingerprint-sha256','server-cert-verify-name','udp'].includes(key)&&url.searchParams.getAll(key).length===1)
       if(q.udp!==undefined){guard(['1','0','true','false'].includes(q.udp));o.udp=flag(q.udp)}
     }else{
       guard(!url.pathname||url.pathname==='/')
       guard(['','/'].includes(spec.slice(auth.length).split('?',1)[0]))
       for(const key of url.searchParams.keys())guard(['remarks','remark','group'].includes(key)&&url.searchParams.getAll(key).length===1)
     }
     if(user&&!user.includes(':')&&scheme==='socks'){
       try{const raw=b64(user);if(raw.includes(':'))user=raw}catch{}
     }
     if(user){
       const colon=user.indexOf(':')
       o.username=colon<0?user:user.slice(0,colon)
       if(colon>=0)o.password=user.slice(colon+1)
     }
   }
   rocketOptions(o,q)
   return o
 }
 function tlsFor(o,type,native,warn){
   const t=object(o.tls)?o.tls:{}
   const reality=t.reality||o['reality-opts']||o.reality
   const required=['hysteria2','tuic','anytls'].includes(type)
   // Reject unrepresentable TLS settings before considering a plaintext fallback.
   // In particular, do not remove trust anchors, client certificates or pinning.
   const check=ok=>tlsGuard(ok,warn)
   check(!o.fingerprint&&!o.ca&&!o['ca-str']&&!o.certificate&&!o['client-cert']&&!o['client-key']&&!o['ech-opts'])
   if(object(o.tls)){
     check(Object.keys(t).every(k=>tlsKeys.includes(k)))
     for(const key of ['enabled','disable_sni','insecure'])check(t[key]===undefined||typeof t[key]==='boolean')
     check(t.enabled||Object.keys(t).every(k=>k==='enabled'))
     if(t.utls!==undefined){
       check(object(t.utls)&&typeof t.utls.enabled==='boolean'&&Object.keys(t.utls).every(k=>['enabled','fingerprint'].includes(k)))
       check(!t.utls.enabled||!required)
     }
     if(t.reality!==undefined)check(object(t.reality)&&typeof t.reality.enabled==='boolean'&&Object.keys(t.reality).every(k=>['enabled','public_key','short_id'].includes(k)))
   }else check(o.tls==null||o.tls===''||enabled(o.tls)||disabled(o.tls))
   if(reality)check(object(reality)&&(!required||reality.enabled===false))
   const off=disabled(o.tls)||t.enabled===false
   check(!off||(!required&&o.type!=='https'&&(!reality||reality.enabled===false)))
   check(typeof o.tls!=='string'||!/^reality$/i.test(o.tls)||reality&&reality.enabled!==false)
   const tls=required||enabled(t.enabled)||enabled(o.tls)||o.type==='https'||(type==='trojan'&&!native&&!off)||reality&&reality.enabled!==false
   const sourcePin=o['server-cert-fingerprint-sha256'],verifyName=o['server-cert-verify-name']
   const checks=[sourcePin,t.infin_cert_sha256,verifyName,t.infin_verify_name,t.certificate_public_key_sha256].filter(x=>x!==undefined)
   check(!checks.length||checks.length===1&&tls&&(!reality||reality.enabled===false))
   if(!tls)return undefined
   guard(type!=='shadowsocks')
   const conf={enabled:true}
   for(const k of ['min_version','max_version']){
     if(t[k]!==undefined){check(tlsVersions.includes(t[k]));conf[k]=t[k]}
   }
   check(!conf.min_version||!conf.max_version||conf.min_version<=conf.max_version)
   const name=t.server_name||o.servername||o.sni
   if(name)conf.server_name=host(name)
   for(const v of [o.insecure,o['skip-cert-verify'],o['disable-sni']])check(v==null||v===''||flag(v)||disabled(v))
   if(checks.length){
     const checkValue=checks[0]
     check(!flag(t.disable_sni)&&!flag(o['disable-sni']))
     if(sourcePin!==undefined||t.infin_cert_sha256!==undefined){
       check(typeof checkValue==='string'&&(/^[0-9a-f]{64}$/i.test(checkValue)||/^(?:[a-f0-9]{2}:){31}[a-f0-9]{2}$/i.test(checkValue)))
       conf.infin_cert_sha256=checkValue.replaceAll(':','').toLowerCase()
       warn('证书指纹已固定。更换证书时请核对并更新指纹。该节点需要 infin 增强内核。')
     }else if(t.certificate_public_key_sha256!==undefined){
       const pins=Array.isArray(checkValue)?checkValue:[checkValue]
       check(pins.length>0&&pins.length<=16&&pins.every(v=>typeof v==='string'&&/^[a-z0-9+/]{43}=$/i.test(v)&&btoa(atob(v))===v))
       conf.certificate_public_key_sha256=[...new Set(pins)]
     }else{
       check(!flag(t.insecure)&&!flag(o.insecure)&&!flag(o['skip-cert-verify'])&&typeof checkValue==='string'&&!!checkValue.trim())
       conf.infin_verify_name=host(checkValue)
       warn('此节点独立指定了证书校验域名，需使用 infin 增强内核。')
     }
     if(flag(t.insecure)||flag(o.insecure)||flag(o['skip-cert-verify']))warn('保留了指定的指纹校验，已忽略跳过验证选项。')
   }else if(flag(t.insecure)||flag(o.insecure)||flag(o['skip-cert-verify'])){
     conf.insecure=true;warn('部分节点关闭 TLS 证书验证，请核对来源。')
   }
   if(flag(t.disable_sni)||flag(o['disable-sni']))conf.disable_sni=true
   const alpn=t.alpn||o.alpn
   if(alpn){
     const list=Array.isArray(alpn)?alpn:str(alpn).split(',')
     guard(list.length<=16)
     if(list.length)conf.alpn=list.map(x=>str(x,64).trim())
   }
   let fp=t.utls?.enabled?t.utls.fingerprint||'chrome':o['client-fingerprint']||o.fp
   if(reality&&reality.enabled!==false){
     check(t.utls?.enabled!==false&&fp!=='none')
     const key=str(reality.public_key||reality['public-key'],44)
     const sid=optional(reality.short_id??reality['short-id'],16)
     guard(/^[a-zA-Z0-9_-]{43}$/.test(key)&&/^(?:[a-f0-9]{2}){0,8}$/i.test(sid))
     conf.reality={enabled:true,public_key:key,short_id:sid}
     fp=fp||'chrome'
   }
   if(fp&&!required&&fp!=='none'){
     guard(['chrome','firefox','edge','safari','ios','android','360','qq','random','randomized'].includes(fp))
     conf.utls={enabled:true,fingerprint:fp}
   }
   return conf
 }
 // V2Ray-format links use a query parameter for WebSocket early data.
 // Keep the exact spelling/order of other parameters, including signed paths.
 function wsEarlyData(out){
   if(!out.path?.includes('?'))return
   const mark=out.path.indexOf('?'),parts=out.path.slice(mark+1).split('&')
   const early=parts.filter(p=>p.startsWith('ed='))
   if(!early.length)return
   guard(early.length===1)
   const limit=num(early[0].slice(3))
   guard(out.max_early_data===undefined||out.max_early_data===limit)
   out.max_early_data=limit
   if(limit&&!out.early_data_header_name)out.early_data_header_name='Sec-WebSocket-Protocol'
   const query=parts.filter(p=>!p.startsWith('ed=')).join('&')
   out.path=(out.path.slice(0,mark)||'/')+(query?'?'+query:'')
 }
 function transportFor(o,native,warn){
   const legacy=!native&&(o['ws-path']!=null||o['ws-headers']!=null)
   const t=native?o.transport?.type:o.network||(legacy||o['ws-opts']?'ws':'')
   if(native&&o.transport!=null)guard(object(o.transport)&&t)
   if(legacy&&t!=='ws')warn('网络类型不是 WebSocket，已忽略旧版 WS 参数。')
   if(!t||t==='tcp'||t==='raw'||t==='none')return undefined
   const type=t==='h2'?'http':t
   guard(['ws','http','httpupgrade','grpc','quic'].includes(type))
   const opts=(native?o.transport:o[t+'-opts'])||{}
   guard(object(opts))
   const out={type}
   if(native){
     const extra={ws:['path','headers','max_early_data','early_data_header_name'],http:['host','headers','path','method'],
       grpc:['service_name'],httpupgrade:['headers','host','path'],quic:[]}
     if(Object.keys(opts).some(k=>k!=='type'&&!extra[type].includes(k)))
       warn('传输配置含未适配的附加选项，请核对导入后的节点。')
   }
   if(type==='grpc'){
     guard(!flag(opts['grpc-multi-mode'])&&!flag(opts.multiMode)&&!opts.authority)
     out.service_name=optional(opts.service_name||opts['grpc-service-name']||o.serviceName||o.path)
   }else if(type!=='quic'){
     const path=opts.path??(legacy&&type==='ws'?o['ws-path']:undefined)??o.path
     if(legacy&&type==='ws'&&opts.path!=null&&o['ws-path']!=null&&opts.path!==o['ws-path'])
       warn('新旧 WebSocket 路径不一致，已采用 ws-opts.path。')
     if(Array.isArray(path)&&path.length>1)warn('多个传输路径仅采用第一个。')
     if(path)out.path=str(Array.isArray(path)?path[0]:path)
     const domain=opts.host||o.host
     if(domain&&type==='http'){
       const domains=Array.isArray(domain)?domain:str(domain).split(',')
       guard(domains.length<=32)
       out.host=domains.map(h=>str(h,255))
     }else if(domain&&type==='httpupgrade')out.host=str(domain,255)
     if(type==='http'&&opts.method)out.method=str(opts.method,16)
     const previous=legacy&&type==='ws'?o['ws-headers']:undefined
     if(opts.headers||previous||type==='ws'&&domain){
       const headers=Object.create(null)
       const names=new Map()
       for(const source of [previous,opts.headers]){
         if(source==null)continue
         guard(object(source))
         const seen=new Set()
         for(const [key,value] of Object.entries(source)){
           const lower=key.toLowerCase()
           guard(/^[A-Za-z0-9-]{1,64}$/.test(key)&&!seen.has(lower))
           seen.add(lower)
           guard(!Array.isArray(value)||value.length<=16)
           const clean=Array.isArray(value)?value.map(v=>str(v)):str(value)
           if(names.has(lower)){
             const old=names.get(lower)
             if(JSON.stringify(headers[old])!==JSON.stringify(clean))warn('新旧 WebSocket 请求头不一致，已采用 ws-opts.headers 中的同名项。')
             delete headers[old]
           }
           const name=lower==='host'?'Host':key
           headers[name]=clean;names.set(lower,name)
         }
       }
       if(type==='ws'&&domain&&!headers.Host)headers.Host=str(domain)
       guard(Object.keys(headers).length<=32&&JSON.stringify(headers).length<=32768)
       out.headers=headers
     }
     if(type==='ws'){
       const early=opts.max_early_data??opts['max-early-data']
       if(early!=null)out.max_early_data=num(early)
       const header=opts.early_data_header_name||opts['early-data-header-name']
       if(header)out.early_data_header_name=str(header,64)
       if(!native)wsEarlyData(out)
       if(flag(opts['v2ray-http-upgrade'])){
         guard(!out.max_early_data&&!out.early_data_header_name&&!flag(opts['v2ray-http-upgrade-fast-open']))
         out.type='httpupgrade'
         if(out.headers?.Host){
           out.host=str(out.headers.Host,255)
           delete out.headers.Host
           if(!Object.keys(out.headers).length)delete out.headers
         }
       }
     }
   }
   return out
 }


 const values=v=>Array.isArray(v)?v:[v]
 const key32=raw=>{
  const k=str(raw,44)
  guard(/^[a-zA-Z0-9+/]{43}=$/.test(k)&&atob(k).length===32&&btoa(atob(k))===k&&!/^A{43}=$/.test(k))
  return k
 }
 function networkPrefix(raw,allowHost=false){
  const [address,mask,...extra]=str(raw,72).split('/')
  const ip=host(address)
  guard(!extra.length&&(/^\d+(\.\d+){3}$/.test(ip)||ip.includes(':'))&&address.toLowerCase()===ip.toLowerCase()||!extra.length&&ip.includes(':')&&address.includes(':'))
  const max=ip.includes(':')?128:32
  return ip+'/'+(allowHost&&mask===undefined?max:num(mask,max))
 }
 function wireguardFile(text){
  const config={type:'wireguard',peers:[]}
  let current,fields
  const header={privatekey:'private_key',address:'address',dns:'infin_dns',mtu:'mtu'}
  const peer={publickey:'public_key',presharedkey:'pre_shared_key',allowedips:'allowed_ips',endpoint:'endpoint',persistentkeepalive:'persistent_keepalive_interval'}
  for(const raw of text.split(/\r?\n/)){
   const line=raw.split('#')[0].trim()
   if(!line)continue
   if(/^\[interface\]$/i.test(line)){guard(!current);current=config;fields=header;continue}
   if(/^\[peer\]$/i.test(line)){guard(current);current={};fields=peer;config.peers.push(current);continue}
   const parts=/^([a-z]+)\s*=\s*(.+)$/i.exec(line)
   guard(current&&parts&&Object.hasOwn(fields,parts[1].toLowerCase()))
   const key=fields[parts[1].toLowerCase()],val=parts[2].trim()
   if(['address','allowed_ips','infin_dns'].includes(key)){
    current[key]=[...(current[key]||[]),...val.split(',').map(v=>v.trim())]
   }else if(key==='endpoint'){
    const m=/^(\[[a-f\d:]+\]|[^\s:]+):(\d+)$/i.exec(val)
    guard(m&&!current.address)
    current.address=m[1];current.port=m[2]
   }else{guard(!(key in current));current[key]=val}
  }
  return {outbounds:[wireguardNode(config,true)],warnings:[],format:'WireGuard',skipped:0}
 }
 function wireguardNode(o,native){
  guard(o.system!==true&&!o.name?.startsWith?.('/')&&!o.listen_port&&!o.interface_name&&!o.bind_interface&&!o.detour)
  const address=values(o.address||[o.ip,o.ipv6].filter(Boolean)).map(a=>networkPrefix(a,true))
  guard(address.length>0&&address.length<=8)
  const private_key=key32(o.private_key||o['private-key'])
  const raw=o.peers||[{address:o.server,port:o.port,public_key:o['public-key'],pre_shared_key:o['pre-shared-key'],allowed_ips:o['allowed-ips']||address.map(k=>k.includes(':')?'::/0':'0.0.0.0/0'),reserved:o.reserved,persistent_keepalive_interval:o['persistent-keepalive']}]
  guard(Array.isArray(raw)&&raw.length&&raw.length<=16)
  const owned=new Set()
  const peers=raw.map(p=>{
   guard(object(p))
   const dest=host(p.address||p.server),port=num(p.port,65535,1)
   const allowed_ips=values(p.allowed_ips||p['allowed-ips']).map(x=>networkPrefix(x))
   guard(allowed_ips.length>0&&allowed_ips.length<=256)
   for(const prefix of allowed_ips){guard(!owned.has(prefix));owned.add(prefix)}
   const peer={address:dest,port,public_key:key32(p.public_key||p['public-key']),allowed_ips}
   const preshared=p.pre_shared_key||p['pre-shared-key']||p['preshared-key']
   if(preshared)peer.pre_shared_key=key32(preshared)
   const keep=p.persistent_keepalive_interval??p['persistent-keepalive']
   if(keep!=null)peer.persistent_keepalive_interval=num(keep)
   if(p.reserved!=null){guard(Array.isArray(p.reserved)&&p.reserved.length===3);peer.reserved=p.reserved.map(n=>num(n,255))}
   return peer
  })
  let tag=tagPart(optional(o.tag||o.name,1024).replace(/[<>&"'\u202a-\u202e\u2066-\u2069]/g,'').trim())||'WireGuard '+peers[0].address
  if(/^(?:__proto__|constructor|prototype|direct|block|reject|proxy|auto|global|selector|dns)$/i.test(tag))tag='节点 '+tag
  const n={type:'wireguard',tag,address,private_key,peers}
  if(o.mtu!=null)n.mtu=num(o.mtu,9000,576)
  if(o.infin_dns||o.dns){const dns=values(o.infin_dns||o.dns);guard(dns.length===1);n.infin_dns=networkPrefix(dns[0],true).split('/')[0]}
  return n
 }
 function sshNode(o,n){
  guard(!o.private_key_path&&!o['private-key-path']&&!o.tls&&!o.transport&&!o.host_key_algorithms&&!o.agent)
  const hosts=values(o.host_key||o['host-key']||o['server-fingerprint'])
  guard(hosts.length>0&&hosts.length<=16)
  n.host_key=hosts.map(value=>{
   const k=str(value,8192).trim()
   guard(/^(?:ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(?:256|384|521)) [A-Za-z0-9+/]{16,}={0,2}(?: [^,\n]*)?$/.test(k))
   return k.split(' ').slice(0,2).join(' ')
  })
  n.user=str(o.user||o.username,256)
  if(o.password)n.password=str(o.password)
  if(o.private_key||o['private-key']){
   const lines=values(o.private_key||o['private-key']).join('\n').trim().split(/\r?\n/)
   guard(lines.length<=1024&&lines.every(l=>l.length<4096&&!/[\0\r]/.test(l))&&/^-----BEGIN (?:OPENSSH |EC |RSA |ENCRYPTED )?PRIVATE KEY-----$/.test(lines[0])&&lines.at(-1)===lines[0].replace('BEGIN','END'))
   n.private_key=lines
   if(o.private_key_passphrase||o['private-key-passphrase'])n.private_key_passphrase=str(o.private_key_passphrase||o['private-key-passphrase'])
  }
  guard(n.password||n.private_key)
  return n
 }
 function snellNode(o,n){
  n.psk=str(o.psk)
  n.version=num(o.version,6,4)
  guard([4,6].includes(n.version)&&!o.tls&&!o.transport)
  if(o.userkey)n.userkey=str(o.userkey)
  if(o.reuse!=null){guard(flag(o.reuse)||disabled(o.reuse));n.reuse=flag(o.reuse)}
  const mode=o.obfs_mode||o['obfs-opts']?.mode||o.obfs
  if(mode&&mode!=='none'){
   guard(n.version===4&&['http','tls'].includes(mode))
   n.obfs_mode=mode
   const obfsHost=o.obfs_host||o['obfs-opts']?.host||o['obfs-host']
   if(obfsHost)n.obfs_host=host(obfsHost)
  }
  if(o.mode){guard(n.version===6&&['default','unshaped'].includes(o.mode));n.mode=o.mode}
 }

 // Keep the transport independent of type=http so ordinary CONNECT cannot
 // accidentally replace a multiplexed or datagram-capable proxy on reimport.
 function connectMode(o,proto,type,native,warn){
   const opt=['infin_connect','infin_udp','infin_streams'].some(k=>Object.hasOwn(o,k))
   if(opt)guard(type==='http'&&proto==='http'&&['h2','masque','trust-h2','trust-h3'].includes(o.infin_connect))
   if(type!=='http')return ''
   const trust=['trust-tunnel','trusttunnel'].includes(proto)
   const h3=o.h3??o.quic
   guard(o.h3===undefined||o.quic===undefined)
   if(h3!==undefined)guard(trust&&(flag(h3)||disabled(h3)))
   const mode=o.infin_connect||(trust?(flag(h3)?'trust-h3':'trust-h2'):proto==='masque'?'masque':proto==='h2-connect'?'h2':'')
   if(mode){
     tlsGuard((!native&&o.tls===undefined||object(o.tls)&&o.tls.enabled===true||!native&&enabled(o.tls)),warn)
     guard(!o.path&&!o.transport&&!o.network&&!o['port-hopping']&&!o['port-hopping-interval']&&!o['client-random-auth-key']&&!o['client-random-prefix'])
   }
   return mode
 }
 function proxyHeaders(fields){
   guard(object(fields)&&Object.keys(fields).length>0&&Object.keys(fields).length<=24)
   const banned=new Set('host proxy-authorization authorization connection proxy-connection keep-alive content-length transfer-encoding trailer te upgrade capsule-protocol cookie __proto__ constructor prototype'.split(' '))
   const out=Object.create(null)
   for(const [k,raw] of Object.entries(fields)){
     const name=k.toLowerCase()
     guard(/^[a-zA-Z0-9!#$%&'*+.^_\x60|~-]{1,80}$/.test(k)&&!banned.has(name))
     banned.add(name)
     const v=Array.isArray(raw)&&raw.length===1?raw[0]:raw
     guard(typeof v==='string'&&v===v.trim()&&!/<random-string\s*\(/i.test(v)&&new TextEncoder().encode(str(v,2048)).length<=2048)
     out[k]=v
   }
   return out
 }
 function httpTransport(n,o,mode,warn){
   if(o.headers!==undefined)n.headers=proxyHeaders(o.headers)
   if(!mode){
     guard(o['max-streams']===undefined)
     return
   }
   guard(!n.username?.includes(':')&&(!n.password||n.username))
   const h3=mode==='masque'||mode==='trust-h3',tls=n.tls
   tlsGuard(tls?.enabled&&!tls.reality&&(!h3||!tls.utls&&(!tls.max_version||tls.max_version==='1.3'))&&
     (!tls.alpn||tls.alpn.length===1&&tls.alpn[0]===(h3?'h3':'h2')),warn)
   n.infin_connect=mode
   guard(o.infin_streams===undefined||o['max-streams']===undefined)
   const count=o.infin_streams??o['max-streams']
   if(count!==undefined)n.infin_streams=num(count,1024,1)
   guard(o.infin_udp===undefined||typeof o.infin_udp==='boolean'&&o.udp===undefined)
   guard(o.udp===undefined||flag(o.udp)||disabled(o.udp))
   const udp=o.infin_udp??(o.udp!==undefined?flag(o.udp):o.infin_connect===undefined&&mode==='masque')
   if(mode.startsWith('trust-'))guard(n.username&&n.password&&!udp)
   if(udp)n.infin_udp=true
 }
 function protocolName(o){
   const mode=o?.infin_connect
   if(mode==='h2')return 'H2 CONNECT'
   if(mode==='masque')return 'MASQUE · HTTP/3'
   if(mode==='trust-h3'||mode==='trust-h2')return 'Trust Tunnel · HTTP/'+(mode==='trust-h3'?'3':'2')
   if(o.type==='socks'&&o.tls?.enabled)return 'SOCKS5 · TLS'
   if(o.type==='http'&&o.tls?.enabled)return 'HTTPS'
   return o.type.toUpperCase()
 }
 function hopSeconds(v){
   const m=/^(\d+)(s|m|h)?$/.exec(str(v,16))
   guard(m)
   const seconds=Number(m[1])*({h:3600,m:60}[m[2]]||1)
   guard(seconds===0||seconds>=5&&seconds<=2147483647)
   return seconds
 }
 function node(o,native,warn,restore,link){
   guard(object(o))
   guard(!native||(!o.transport||object(o.transport)&&typeof o.transport.type==='string')&&(!o.tls||object(o.tls)))
   const proto=str(o.type,20).toLowerCase(),type=aliases.get(proto)||proto
   guard(types.includes(type)&&!o.detour&&!o['dialer-proxy']&&!Object.hasOwn(o,'underlying-proxy'))
   // Apply the same checks to structured imports and URI imports. A misspelled
   // or misplaced pin must not turn into an unpinned or plaintext connection.
   const identity=identityOf(o,warn)
   const httpMode=connectMode(o,proto,type,native,warn)
   if(httpMode)o={...o,tls:o.tls??true}
   const socksSecure=proto==='socks5-tls'||proto==='socks5+tls'
   if(socksSecure){
     tlsGuard(o.version===undefined||String(o.version)==='5',warn)
     tlsGuard(o.tls===undefined||object(o.tls)&&o.tls.enabled===true||enabled(o.tls),warn)
     o={...o,tls:o.tls??true}
   }
   if(['ssh','snell','wireguard','shadowsocks'].includes(type)){
     tlsGuard(!Object.keys(identity).length&&(!o.tls||disabled(o.tls)),warn)
   }else if(Object.keys(identity).length)o={...o,...identity}
   if(type==='wireguard')return wireguardNode(o,native)
   let ranges
   if(o.ports!=null||o.server_ports!=null){
     guard(type==='hysteria2'&&(native?o.ports==null:o.server_ports==null))
     ranges=hoppingPorts(native?o.server_ports:o.ports)
   }
   const server=host(o.server),server_port=num((native?o.server_port:o.port)??ranges?.[0].split(':')[0],65535,1)
   let tag=tagPart(optional(native?o.tag:o.name,1024).replace(/[<>&"'\u202a-\u202e\u2066-\u2069]/g,'').trim())
   if(!tag)tag=tagPart(`${type} ${server}:${server_port}`)
   if(/^(?:__proto__|constructor|prototype|direct|block|reject|proxy|auto|global|selector|dns)$/i.test(tag))tag='节点 '+tag
   const n={type,tag,server,server_port}
   if(type==='ssh')return sshNode(o,n)
   if(type==='snell')snellNode(o,n)
   if(type==='anytls')n.password=str(o.password)
   if(ranges)n.server_ports=ranges
   if(['vmess','vless','tuic'].includes(type)){
     n.uuid=str(o.uuid,36)
     guard(/^(?:[\da-f]{32}|[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12})$/i.test(n.uuid))
   }
   if(type==='vless'&&o.encryption)guard(o.encryption==='none')
   if(type==='vmess'){
     n.security=str(o.security||o.cipher||'auto',32).toLowerCase()
     guard(['auto','none','zero','aes-128-gcm','chacha20-poly1305','aes-128-cfb'].includes(n.security)||restore&&n.security==='aes-128-ctr')
     n.alter_id=num(o.alter_id??o.alterId??o['alter-id']??0)
     for(const key of ['global_padding','authenticated_length']){
       const v=o[key]??o[key.replace('_','-')]
       if(v!=null){guard(flag(v)||disabled(v));n[key]=flag(v)}
     }
   }
   if(type==='vless'&&o.flow!=null&&o.flow!==''){guard(o.flow==='xtls-rprx-vision');n.flow=o.flow}
   if(type==='vless'||type==='vmess'){
     const enc=o.packet_encoding||o['packet-encoding']
     if(enc){guard(['xudp','packetaddr'].includes(enc));n.packet_encoding=enc}
   }
   if(['vless','vmess','trojan'].includes(type)){
     const transport=transportFor(o,native,warn)
     if(transport)n.transport=transport
   }
   if(['shadowsocks','trojan','hysteria2','tuic'].includes(type))n.password=str(o.password)
   if(type==='shadowsocks'){
     n.method=str(o.method||o.cipher,64).toLowerCase()
     if(n.method==='chacha20-poly1305')n.method='chacha20-ietf-poly1305'
     guard(/^(?:2022-blake3-(?:aes-(?:128|256)-gcm|chacha20-poly1305)|none|aes-(?:128|192|256)-(?:gcm|cfb|ctr)|x?chacha20-ietf-poly1305|rc4-md5|chacha20-ietf|xchacha20)$/.test(n.method)||restore&&n.method==='chacha20')
     if(o.plugin){
       guard(['obfs','obfs-local','v2ray-plugin'].includes(o.plugin))
       n.plugin=o.plugin==='obfs'?'obfs-local':o.plugin
       if(o['plugin-opts']){
         const p=o['plugin-opts']
         guard(n.plugin==='obfs-local'&&['http','tls'].includes(p.mode))
         n.plugin_opts='obfs='+p.mode+(p.host?';obfs-host='+host(p.host):'')
       }else n.plugin_opts=str(o.plugin_opts)
     }
   }
   if(type==='tuic'){
     const c=o.congestion_control||o['congestion-controller']
     if(c){guard(['new_reno','cubic','bbr'].includes(c));n.congestion_control=c}
     const udp=o.udp_relay_mode||o['udp-relay-mode']
     if(udp){guard(['native','quic'].includes(udp));n.udp_relay_mode=udp}
     for(const k of ['udp_over_stream','zero_rtt_handshake']){
       const v=o[k]??o[k.replaceAll('_','-')]
       if(v!=null){guard(flag(v)||disabled(v));n[k]=flag(v)}
     }
     guard(!n.udp_over_stream||!udp)
   }
   if(type==='hysteria2'){
     const interval=o.hop_interval??o['hop-interval'],maximum=o.hop_interval_max??o['hop-interval-max']
     if(interval!=null||maximum!=null){
       const min=hopSeconds(interval),max=maximum==null?0:hopSeconds(maximum)
       guard(!max||min&&min<=max)
       n.hop_interval=min+'s'
       if(max)n.hop_interval_max=max+'s'
     }
     if(o.obfs){
       const alg=object(o.obfs)?o.obfs.type:o.obfs
       guard(alg==='salamander')
       n.obfs={type:alg,password:str(o.obfs?.password||o['obfs-password'])}
     }
     for(const k of ['up','down']){
       const v=o[k+'_mbps']??o[k]
       if(v!=null)n[k+'_mbps']=num(str(v).replace(/\s*mbps$/i,''),1000000)
     }
   }
   if(type==='http'||type==='socks'){
     if(o.username)n.username=str(o.username)
     if(o.password)n.password=str(o.password)
     if(type==='socks'){
       n.version=socksSecure?'5':String(o.version||proto.slice(5)||'5')
       guard(['4','4a','5'].includes(n.version))
     }
   }
   const tls=tlsFor(o,type,native,warn)
   if(!native&&!link&&tls&&!tls.server_name&&!tls.disable_sni&&n.transport?.type==='ws'&&n.transport.headers?.Host){
     const h=n.transport.headers.Host
     const value=Array.isArray(h)?h[0]:h
     if(value)tls.server_name=host(value.replace(/^([^:]+):\d+$/,'$1'))
   }
   if(tls)n.tls=tls
   if(type==='http')httpTransport(n,o,httpMode,warn)
   if(native&&Array.isArray(o.network)){
     const networks=o.network
     guard(networks.length>=1&&networks.length<=2&&new Set(networks).size===networks.length&&networks.every(v=>['tcp','udp'].includes(v)))
     if(networks.length===1)o={...o,network:networks[0]}
   }
   if(type==='socks'&&tls){
     tlsGuard(n.version==='5'&&!tls.reality,warn)
     const both=Array.isArray(o.network)&&o.network.length===2&&o.network.includes('tcp')&&o.network.includes('udp')
     guard(!o.network||o.network==='tcp'||both)
     guard(o.udp===undefined||flag(o.udp)||disabled(o.udp))
     guard(!(o.network==='tcp'&&flag(o.udp))&&!(both&&disabled(o.udp)))
     n.network=both||flag(o.udp)?['tcp','udp']:'tcp'
     if(both||flag(o.udp))warn('SOCKS5 的 TLS 只加密控制连接和 TCP，已显式开启的 UDP 数据报不受这层 TLS 保护。')
   }else if(native&&o.network&&type!=='http'){
     guard(Array.isArray(o.network)||['tcp','udp'].includes(o.network))
     n.network=o.network
   }else if((o.udp===false||o.udp==='false')&&type!=='http')n.network='tcp'
   if(type==='anytls'&&n.network&&!restore){
     if(!Array.isArray(n.network)){
       warn('当前内核不支持 AnyTLS 单独限制 TCP 或 UDP，已跳过该节点。')
       guard(false)
     }
     delete n.network
   }
   if(o.multiplex||o.smux||o.mux||o.headers&&!n.headers||o.tfo||o.bind_interface||o.tls?.fragment||o.domain_resolver)
     warn('仅保留节点常用参数，复用、拨号等附加设置未导入。')
   return n
 }
 // Diagnostics never include raw lines, exception messages, server names,
 // credentials, unknown schemes or user-supplied labels.
 function explainEntry(raw,detail){
   const scheme=typeof raw==='string'?/^([a-z0-9+-]{1,24}):\/\//i.exec(raw)?.[1]:raw?.type
   if(!scheme||typeof scheme!=='string')return '缺少协议或分享链接格式不完整'
   const proto=scheme.toLowerCase(),kind=aliases.get(proto)||proto
   if(kind==='infin')return '本机分享链接的内容无效或版本不兼容'
   if(!types.includes(kind))return '暂不支持此协议'
   const label=kind.toUpperCase()+' · '
   if(typeof raw==='string'&&raw.length>32768)return label+'单条分享链接过长'
   if(!object(detail))return label+'请核对链接格式、编码和端口'
   if(detail.detour||detail['dialer-proxy'])return label+'不能当作独立节点导入，请检查上游代理依赖'
   if(kind==='wireguard')return label+'请检查接口地址、密钥和对端配置'
   if(typeof detail.server!=='string'||!detail.server.trim())return label+'缺少服务器地址'
   const port=detail.server_port??detail.port
   if(!detail.server_ports&&!detail.ports&&(!['string','number'].includes(typeof port)||!/^\d{1,10}$/.test(port)||+port<1||+port>65535))return label+'端口应为 1 至 65535'
   if(['vmess','vless','tuic'].includes(kind)&&(typeof detail.uuid!=='string'||!/^(?:[\da-f]{32}|[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12})$/i.test(detail.uuid)))return label+'请核对 UUID'
   if(kind==='ssh')return label+'请核对主机公钥、用户名和登录方式'
   if(kind==='vmess'&&String(detail.security||detail.cipher).toLowerCase()==='aes-128-ctr')return label+'内核不支持 aes-128-ctr，请向服务商核对加密方式'
   if(kind==='shadowsocks'&&String(detail.method||detail.cipher).toLowerCase()==='chacha20')return label+'内核不支持旧版 chacha20，请向服务商核对加密方式'
   if(detail.plugin||detail.plugin_opts)return label+'请核对插件及其参数'
   return label+'请核对地址、凭据、TLS 和传输参数'
 }
 function loadYAML(input){
   const yaml=globalThis.jsyaml
   guard(yaml)
   // Keep FAILSAFE scalar spelling for passwords, TLS flags and IDs. Only
   // plain YAML nulls get a temporary marker, so quoted "null" remains an
   // unsupported flow. Restore the original spelling even across aliases.
   const plainNull=new yaml.Type('tag:yaml.org,2002:null',{
     kind:'scalar',resolve:yaml.types.null.resolve,construct:value=>new String(value)
   })
   const schema=yaml.FAILSAFE_SCHEMA.extend({implicit:[plainNull]})
   return yaml.load(input,{schema,maxDepth:40,maxTotalMergeKeys:0,listener(event,state){
     if(event!=='close'||!['mapping','sequence'].includes(state.kind))return
     const entry=state.result
     for(const key of Object.keys(entry)){
       if(!(entry[key] instanceof String))continue
       const flow=key==='flow'&&typeof entry.type==='string'&&entry.type.toLowerCase()==='vless'
       entry[key]=flow?null:String(entry[key])
     }
   }})
 }
 // Xray uses both flat settings and the older vnext/users or servers arrays.
 // Import a single independent endpoint only. Reject ambiguous or unsupported
 // transport and TLS options before handing off to the native node validator.
 function fromXray(row,warn){
   const fields=(o,keys)=>{
     const allowed=keys.split(' ')
     guard(object(o)&&Object.keys(o).every(k=>allowed.includes(k)||o[k]==null||o[k]===''||Array.isArray(o[k])&&!o[k].length))
     return o
   }
   const one=list=>{guard(Array.isArray(list)&&list.length===1&&object(list[0]));return list[0]}
   fields(row,'protocol tag settings streamSettings mux remarks')
   const type=row.protocol,settings=row.settings,hy=type==='hysteria'
   guard(['vmess','vless','trojan','shadowsocks','hysteria'].includes(type)&&object(settings))
   const n={type:hy?'hysteria2':type,tag:row.tag||row.remarks},vm=type==='vmess',uuid=vm||type==='vless'
   let server=settings,user=settings
   if(uuid&&settings.vnext!=null){
     fields(settings,'vnext multiplex packetEncoding')
     server=fields(one(settings.vnext),'address port users')
     user=one(server.users)
   }else if(!uuid&&!hy&&settings.servers!=null){
     fields(settings,'servers multiplex')
     server=user=one(settings.servers)
   }
   const common=(server===user?'address port ':'')+'email level multiplex '
   fields(user,common+(hy?'version':vm?'id alterId security experiments globalPadding authenticatedLength packetEncoding':
     uuid?'id encryption flow packetEncoding':type==='trojan'?'password':'password method ota uot'))
   n.server=server.address;n.server_port=server.port
   if(uuid){
     n.uuid=user.id
     const packet=user.packetEncoding||settings.packetEncoding
     if(packet){
       guard(!user.packetEncoding||!settings.packetEncoding||user.packetEncoding===settings.packetEncoding)
       n.packet_encoding=packet
     }
     if(vm){
       n.security=user.security||'auto';n.alter_id=user.alterId??0
       if(user.experiments){
         guard(/^AuthenticatedLength\|?$/.test(str(user.experiments))&&user.authenticatedLength!==false)
         n.authenticated_length=true
       }
       if(user.authenticatedLength!=null)n.authenticated_length=user.authenticatedLength
       if(user.globalPadding!=null)n.global_padding=user.globalPadding
     }else{
       guard(!user.encryption||user.encryption==='none')
       if(user.flow)n.flow=user.flow
     }
   }else if(!hy){
     n.password=user.password
     if(type==='shadowsocks'){
       guard(!user.ota&&!user.uot)
       n.method=user.method
     }
   }
   const s=row.streamSettings??{},network=s.network||'tcp',security=s.security||'none'
   const tcp=network==='tcp'||network==='raw'
   guard(hy?network==='hysteria'&&security==='tls':tcp||['ws','grpc','httpupgrade'].includes(network))
   guard(['none','tls','reality'].includes(security))
   guard(type!=='shadowsocks'||tcp&&security==='none')
   guard(type!=='trojan'||security!=='none')
   const active=tcp?'tcpSettings rawSettings':network+'Settings'
   fields(s,'network security finalmask '+active+(security==='none'?'':' '+security+'Settings'))
   if(s.finalmask!=null)fields(s.finalmask,'')
   if(hy){
     const h=fields(s.hysteriaSettings,'version auth')
     guard(num(settings.version)===2&&num(h.version)===2)
     n.password=str(h.auth)
   }else if(tcp){
     guard(!s.tcpSettings||!s.rawSettings)
     const conf=fields(s.tcpSettings??s.rawSettings??{},'header acceptProxyProtocol')
     guard(!conf.acceptProxyProtocol)
     if(conf.header!=null)guard(fields(conf.header,'type').type==='none')
   }else if(network==='grpc'){
     const g=fields(s.grpcSettings??{},'serviceName multiMode authority idle_timeout health_check_timeout permit_without_stream initial_windows_size')
     guard(!g.multiMode&&!g.authority&&!g.idle_timeout&&!g.health_check_timeout&&!g.permit_without_stream&&!g.initial_windows_size)
     n.transport={type:'grpc',service_name:g.serviceName||''}
   }else{
     const w=fields(s[network+'Settings']??{},'host path headers acceptProxyProtocol heartbeatPeriod')
     guard(!w.acceptProxyProtocol&&!w.heartbeatPeriod&&object(w.headers??{}))
     const headers={...w.headers},keys=Object.keys(headers).filter(k=>k.toLowerCase()==='host')
     guard(keys.length<=1)
     const header=keys.length?headers[keys[0]]:undefined
     if(keys.length){
       guard(typeof header==='string'&&header&&(!w.host||w.host===header))
       delete headers[keys[0]]
     }
     const transport={type:network,path:w.path||'/'},domain=w.host||header
     if(network==='ws'){
       if(domain)headers.Host=domain
       wsEarlyData(transport)
     }else if(domain)transport.host=domain
     if(Object.keys(headers).length)transport.headers=headers
     n.transport=transport
   }
   if(security!=='none'){
     const reality=security==='reality',t=fields(s[security+'Settings']??{},'serverName fingerprint '+(reality?
       'publicKey password shortId show spiderX':'alpn allowInsecure minVersion maxVersion'))
     const tls={enabled:true}
     if(t.serverName)tls.server_name=t.serverName
     if(t.fingerprint&&t.fingerprint!=='none')tls.utls={enabled:true,fingerprint:t.fingerprint}
     if(reality){
       guard(t.fingerprint!=='none'&&(!t.password||!t.publicKey||t.password===t.publicKey))
       tls.reality={enabled:true,public_key:t.publicKey||t.password,short_id:t.shortId??''}
       if(t.spiderX)warn('当前内核不支持 Reality 的 spiderX，已略过该选项。')
     }else{
       if(t.allowInsecure!=null)tls.insecure=t.allowInsecure
       if(t.alpn)tls.alpn=t.alpn
       if(t.minVersion)tls.min_version=t.minVersion
       if(t.maxVersion)tls.max_version=t.maxVersion
     }
     n.tls=tls
   }
   if([row.mux,settings.multiplex,user.multiplex].some(m=>m&&m.enabled!==false))warn('已提取独立节点，未导入 Xray 的多路复用设置。')
   return n
 }
 // Match Mihomo on the core's architecture, even for a remote web console.
 let clashVMessCipher='aes-128-gcm'
 function setCoreArch(arch){
   if(typeof arch==='string'&&arch)clashVMessCipher=['amd64','arm64','s390x'].includes(arch)?'aes-128-gcm':'chacha20-poly1305'
 }
 function resolveClashVMess(node){
   if(node.type!=='vmess'||node.security!=='auto')return false
   node.security=clashVMessCipher
   return true
 }
 function parse(text,options){
   const outbounds=[],warnings=new Set(),names=new Set(),count=new Map()
   const warn=note=>warnings.add(note)
   let format='未知',failed=0,ignored=0,size=0,nodesOnly=false
   const positions=[],notes=[]
   try{
     guard(typeof text==='string'&&text.length<=4*1024*1024)
     let input=text.trim(),native=false,rows,source=text,xray=false
     guard(input)
     if(!input.includes('://')&&/^[\da-zA-Z+/=_\s-]+$/.test(input)){
       source=b64(input);input=source.trim();format='Base64'
     }
     // A complete YAML export can start with a document marker, comments
     // or a provider containing URLs. Those URLs are never subscription links.
     const clash=/^[ \t]*['"]?(?:proxies|Proxy|proxy-providers|proxy-groups|rule-providers|rules)['"]?[ \t]*:(?!\/\/)/m.test(input)
     if(!clash&&/^[ \t]*\[interface\][ \t]*\r?$/im.test(input))return {ignored:0,...wireguardFile(input)}
     if(!clash&&typeof InfinProxyProfile!=='undefined'&&InfinProxyProfile.recognize(input))return {ignored:0,...InfinProxyProfile.decode(input,true)}
     if(!clash&&(/^(?:(?:#|;|\/\/).*\n\s*)*(?:[\w+-]+:\/\/|STATUS=)/.test(input)||(!/^[{[]|^[^:\n]+:\s/.test(input)&&input.includes('://')))){
       if(format!=='Base64')format='分享链接'
       // A physical line limit discards valid entries after comments. Scan
       // the bounded input once and store only the first 5000 candidates.
       rows=[]
       let start=0,line=0
       const end=/\r\n?|\n/g
       while(start<source.length){
         const sep=end.exec(source),item=source.slice(start,sep?sep.index:source.length).trim()
         line++
         if(!rows.length&&!ignored&&/^STATUS=[^\0-\x1f\x7f]{1,4096}$/.test(item)){
           ignored++;format='Shadowrocket';nodesOnly=true
         }else if(item&&!/^(?:#|;|\/\/)/.test(item)){
           if(/[?&](?:remarks|obfsParam|alterId)=/.test(item))format='Shadowrocket'
           if(rows.length<5000){rows.push(item);positions.push(line)}
           else failed++
         }
         if(!sep)break
         start=end.lastIndex
       }
       if(failed)warn('节点数量超过 5000，仅处理前 5000 项。')
     }else{
       let obj
       try{obj=JSON.parse(input)}
       catch{obj=loadYAML(input)}
       const docs=Array.isArray(obj)?obj:[obj]
       // 3X-UI may return one Xray profile per endpoint. Do not dispatch
       // arbitrary Xray settings as sing-box nodes, even in mixed documents.
       xray=docs.some(d=>object(d)&&(typeof d.protocol==='string'||Array.isArray(d.outbounds)&&d.outbounds.some(r=>object(r)&&typeof r.protocol==='string')))
       if(xray){
         native=true;nodesOnly=true;rows=[]
         for(const doc of docs){
           const items=Array.isArray(doc?.outbounds)?doc.outbounds:[doc]
           const limit=Math.min(items.length,5000-rows.length)
           failed+=items.length-limit
           for(let j=0;j<limit;j++){
             const r=items[j]
             rows.push(object(r)&&doc.remarks&&(!r.tag||r.tag==='proxy')?{...r,tag:doc.remarks}:r)
           }
         }
         if(failed)warn('节点数量超过 5000，仅处理前 5000 项。')
       }
       else if(object(obj)&&(Array.isArray(obj.outbounds)||Array.isArray(obj.endpoints))){native=true;rows=[...(obj.outbounds||[]),...(obj.endpoints||[])]}
       else if(object(obj)&&(Array.isArray(obj.proxies)||Array.isArray(obj.Proxy)||object(obj['proxy-providers']))){
         const local=obj.proxies||obj.Proxy||[]
         guard(Array.isArray(local)&&!(obj.proxies&&obj.Proxy))
         rows=local.slice()
         // Only local inline entries. Never follow a URL, file, rule provider
         // or health check from a third-party configuration.
         const providers=obj['proxy-providers']
         if(Array.isArray(obj['proxy-groups']))ignored+=obj['proxy-groups'].length
         if(object(providers))for(const provider of Object.values(providers)){
           if(provider?.type!=='inline'||!Array.isArray(provider.payload)){ignored++;continue}
           const count=Math.min(provider.payload.length,Math.max(0,5000-rows.length))
           rows.push(...provider.payload.slice(0,count))
           failed+=provider.payload.length-count
         }
         if(failed)warn('节点数量超过 5000，仅处理前 5000 项。')
         if(!rows.length&&object(providers))warn('此 Clash 配置没有内联节点，请直接导入节点订阅地址或带有 proxies 的文件。')
         nodesOnly=Object.keys(obj).some(key=>!['proxies','Proxy'].includes(key))
       }
       else if(object(obj)&&obj.type){native=!!(obj.server_port||obj.server_ports);rows=[obj]}
       else if(Array.isArray(obj)){rows=obj;native=rows.some(o=>object(o)&&(o.server_port||o.server_ports))}
       guard(rows)
       format=xray?'Xray JSON':native?'sing-box JSON':'Clash YAML'
       if(obj?.route||obj?.rules||obj?.inbounds||obj?.dns||obj?.['proxy-groups'])nodesOnly=true
       if(nodesOnly)warn('仅提取独立节点，不载入原配置的入站、DNS、路由和策略组。')
     }
     if(rows.length>5000)failed+=rows.length-5000
     if(rows.length>5000)warn('节点数量超过 5000，仅处理前 5000 项。')
     for(const [index,raw] of rows.slice(0,5000).entries()){
       let detail=raw
       try{
         if(xray){
           if(['freedom','blackhole','dns','loopback'].includes(raw?.protocol)){ignored++;continue}
           detail=fromXray(raw,warn)
         }
         if(object(raw)&&(native?['selector','urltest','block','direct','dns']:['direct','reject','reject-drop','pass','compatible']).includes(raw.type)){
           ignored++
           nodesOnly=true
           warn('已略过内置出站和策略组。')
           continue
         }
         const local=typeof raw==='string'&&raw.startsWith('infin://node/')
         if(typeof raw==='string')detail=local?JSON.parse(b64(raw.slice(13))):unpack(raw,warn)
         const parsed=node(detail,typeof raw==='string'?local:native,warn,options?.restore===true&&native&&!xray,typeof raw==='string')
         if(format==='Clash YAML'&&object(raw)&&!options?.proxyProfile)resolveClashVMess(parsed)
         const key=parsed.tag
         let id=count.get(key)||1
         while(names.has(parsed.tag)){
           const suffix=' ('+(++id)+')'
           parsed.tag=tagPart(key,120-suffix.length)+suffix
         }
         count.set(key,id)
         size+=JSON.stringify(parsed).length
         if(size>8*1024*1024){failed+=Math.min(5000,rows.length)-index;warn('转换结果过大，后续节点已略过。');break}
         names.add(parsed.tag);outbounds.push(parsed)
       }catch{
         failed++
         if(notes.length<6){
           const place=positions.length?'第 '+positions[index]+' 行':'第 '+(index+1)+' 项'
           notes.push(place+' · '+(xray?'Xray 出站不兼容，请检查协议、传输、TLS 或上游代理依赖':explainEntry(raw,detail)))
         }
       }
     }
   }catch{warn('无法识别内容，请检查编码、格式及文件大小（上限 4 MiB）。')}
   if(failed){
     for(const note of notes)warn(note)
     warn('已跳过 '+failed+' 项无效、超限或暂不支持的节点。')
   }
   if(!outbounds.length)warn('未找到受支持的独立节点。')
   return {outbounds,warnings:[...warnings],format,skipped:failed,ignored,...(nodesOnly?{nodesOnly}: {})}
 }

 function canonical(value){
   if(Array.isArray(value))return value.map(canonical)
   if(!object(value))return value
   return Object.fromEntries(Object.keys(value).sort().map(k=>[k,canonical(value[k])]))
 }
 function share(o){
   try{
     const t=o.transport||{},tls=o.tls||{},type=o.type
     if(o.infin_connect||o.headers||['snell','ssh','wireguard'].includes(type)||type==='socks'&&tls.enabled||tls.certificate_public_key_sha256||tls.infin_cert_sha256||tls.infin_verify_name){
       const link='infin://node/'+encode64(JSON.stringify(o)).replaceAll('+','-').replaceAll('/','_').replace(/=+$/,'')
       const restored=parse(link).outbounds[0]
       return JSON.stringify(canonical(restored))===JSON.stringify(canonical(o))?link:''
     }
     const server=o.server.includes(':')?'['+o.server+']':o.server
     const address=server+':'+o.server_port
     const q=new URLSearchParams()
     let auth='',scheme=type,uri
     const encode=encodeURIComponent
     if(type==='vmess'){
       uri='vmess://'+encode64(JSON.stringify({v:'2',ps:o.tag,add:o.server,port:String(o.server_port),id:o.uuid,aid:String(o.alter_id||0),scy:o.security,
         net:t.type||'tcp',type:'none',host:t.headers?.Host||t.host||'',path:t.path||t.service_name||'',tls:tls.enabled?'tls':'',sni:tls.server_name||'',alpn:tls.alpn?.join(',')||'',fp:tls.utls?.fingerprint||''}))
     }else{
       if(type==='shadowsocks'){
         scheme='ss'
         auth=encode64(o.method+':'+o.password).replace(/\+/g,'-').replace(/\//g,'_').replace(/=+$/,'')
         if(o.plugin)q.set('plugin',o.plugin+';'+o.plugin_opts)
       }else if(type==='socks'||type==='http'){
         if(o.username||o.password)auth=encode(o.username||'')+':'+encode(o.password||'')
         if(type==='socks')scheme='socks'+(o.version||'5')
         else if(tls.enabled)scheme='https'
       }else if(type==='vless'){
         auth=o.uuid;q.set('encryption','none')
         if(o.flow)q.set('flow',o.flow)
         if(o.packet_encoding)q.set('packetEncoding',o.packet_encoding)
       }else if(type==='tuic'){
         auth=o.uuid+':'+encode(o.password)
         if(o.congestion_control)q.set('congestion_control',o.congestion_control)
         if(o.udp_relay_mode)q.set('udp_relay_mode',o.udp_relay_mode)
       }else if(type==='anytls'||type==='trojan'||type==='hysteria2'){
         auth=encode(o.password)
         if(type==='hysteria2'&&o.server_ports)q.set('mport',o.server_ports.map(p=>p.replace(':','-')).join(','))
         if(o.obfs){q.set('obfs',o.obfs.type);q.set('obfs-password',o.obfs.password)}
       }else return ''
       if(t.type)q.set('type',t.type)
       if(t.headers?.Host||t.host)q.set('host',t.headers?.Host||t.host)
       if(t.path)q.set('path',t.path)
       if(t.service_name)q.set('serviceName',t.service_name)
       if(tls.enabled){
         if(type==='vless'||type==='trojan')q.set('security',tls.reality?.enabled?'reality':'tls')
         if(tls.server_name)q.set('sni',tls.server_name)
         if(tls.utls?.fingerprint)q.set('fp',tls.utls.fingerprint)
         if(tls.insecure)q.set(type==='hysteria2'?'insecure':'allowInsecure','1')
         if(tls.alpn)q.set('alpn',tls.alpn.join(','))
         if(tls.reality?.enabled){q.set('pbk',tls.reality.public_key);q.set('sid',tls.reality.short_id||'')}
       }
       uri=scheme+'://'+(auth?auth+'@':'')+address+(q.size?'?'+q:'')+'#'+encode(o.tag)
     }
     // A lossy conversion must fall back to the native JSON export.
     const restored=parse(uri).outbounds[0]
     return JSON.stringify(canonical(restored))===JSON.stringify(canonical(o))?uri:''
   }catch{return ''}
 }
 return {parse,share,protocolName,rocketOptions,subscriptionURL,canonical,resolveClashVMess,setCoreArch}

})()

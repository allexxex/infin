// Offline, data-only subscription decoder. Never import third-party route, DNS or inbound settings.
const InfinCodec=(()=>{
 'use strict'
 const types=['vmess','vless','shadowsocks','trojan','hysteria2','tuic','socks','http']
 const aliases=new Map([['ss','shadowsocks'],['hy2','hysteria2'],['socks5','socks'],['socks4','socks'],['socks4a','socks'],['https','http']])
 const enabled=v=>v===true||v===1||typeof v==='string'&&/^(?:true|1|tls|reality)$/i.test(v)
 const disabled=v=>v===false||v===0||typeof v==='string'&&/^(?:false|0|none)$/i.test(v)
 const flag=v=>v===true||v===1||typeof v==='string'&&/^(?:true|1)$/i.test(v)
 const tagPart=(text,limit=120)=>text.slice(0,limit).replace(/[\uD800-\uDBFF]$/,'').trimEnd()
 const tlsKeys=['enabled','server_name','insecure','disable_sni','alpn','utls','reality','min_version','max_version']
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
 function host(raw){
   let value=str(raw,255).trim()
   if(value.startsWith('[')&&value.endsWith(']'))value=value.slice(1,-1)
   guard(value&&!/[^\p{L}\p{N}._:-]/u.test(value))
   const url=new URL('http://'+(value.includes(':')?'['+value+']':value))
   return url.hostname.replace(/^\[|\]$/g,'')
 }
 function unpack(uri,warn){
   guard(uri.length<=32768)
   const m=/^([a-z0-9]+):\/\/(.+)$/i.exec(uri)
   guard(m)
   const scheme=m[1].toLowerCase()
   const [body,label]=m[2].split('#')
   const name=label?decodeURIComponent(label):''
   if(scheme==='vmess'&&!body.includes('@')){
     const v=JSON.parse(b64(body))
     guard(object(v)&&(!v.type||v.type==='none'||v.net==='grpc'&&v.type==='gun'))
     tlsGuard(!v.ech&&!v.pinSHA256&&!v.pinnedPeerCertificateChainSha256,warn)
     return {type:'vmess',server:v.add,port:v.port,name:name||v.ps,uuid:v.id,alterId:v.aid,cipher:v.scy,
       network:v.net,path:v.path,host:v.host,tls:v.tls,sni:v.sni||v.host,alpn:v.alpn,fp:v.fp,insecure:v.allowInsecure??v.insecure}
   }
   let spec=body,legacyAuth
   if(scheme==='ss'&&!body.split('?')[0].includes('@')){
     const [data,extra]=body.split('?')
     const decoded=b64(decodeURIComponent(data)),end=decoded.lastIndexOf('@')
     guard(end>0)
     legacyAuth=decoded.slice(0,end)
     spec='legacy'+decoded.slice(end)+(extra?'?'+extra:'')
   }
   const url=new URL('proxy://'+spec)
   const q=Object.fromEntries(url.searchParams)
   for(const key of ['security','tls','insecure','allowInsecure','sni','serverName','fp','pbk','sid','disable_sni','disable-sni']){
     tlsGuard(url.searchParams.getAll(key).length<=1,warn)
   }
   tlsGuard(!q.insecure||!q.allowInsecure||flag(q.insecure)===flag(q.allowInsecure),warn)
   tlsGuard(!Object.keys(q).some(k=>/^(?:pin|ech|cert|ca$|client[_-]?(?:key|cert)|(?:min|max)[_-]?version|cipher[_-]?suites)/i.test(k)&&q[k]),warn)
   tlsGuard(!q.tls||enabled(q.tls)||disabled(q.tls),warn)
   tlsGuard(!q.security||!q.tls||enabled(q.security)===enabled(q.tls),warn)
   tlsGuard(!q.pbk||!q.security||q.security==='reality',warn)
   const auth=spec.split(/[/?]/)[0],at=auth.lastIndexOf('@')
   let user=legacyAuth??(at<0?'':decodeURIComponent(auth.slice(0,at)))
   const o={type:scheme,name,server:url.hostname,port:url.port,tls:q.security||q.tls,
     sni:q.sni||q.serverName||q.peer,insecure:q.insecure||q.allowInsecure,alpn:q.alpn,fp:q.fp,network:q.type||q.net,
     'disable-sni':q.disable_sni||q['disable-sni'],
     host:q.host,path:q.path,serviceName:q.serviceName,flow:q.flow,packet_encoding:q.packetEncoding}
   if(/^reality$/i.test(o.tls)||q.pbk)o.reality={public_key:q.pbk,short_id:q.sid}
   guard(!q.headerType||q.headerType==='none')
   guard(!q.security||['reality','tls','none'].includes(q.security))
   guard(!q.mport&&!q.splitHttp)
   if(scheme==='ss'){
     if(!user.includes(':'))user=b64(user)
     const split=user.indexOf(':')
     guard(split>0)
     o.cipher=user.slice(0,split);o.password=user.slice(split+1)
     if(q.plugin){const [plugin,...options]=q.plugin.split(';');o.plugin=plugin;o.plugin_opts=options.join(';')}
   }else if(scheme==='vmess'||scheme==='vless'){
     guard(!q.encryption||q.encryption==='none'||scheme==='vmess')
     o.uuid=user
     if(scheme==='vmess')o.cipher=q.encryption
   }else if(scheme==='trojan'||scheme==='hy2'||scheme==='hysteria2'){
     o.password=user;o.obfs=q.obfs;o['obfs-password']=q['obfs-password']
   }else if(scheme==='tuic'){
     o.uuid=decodeURIComponent(url.username);o.password=decodeURIComponent(url.password)
     o.congestion_control=q.congestion_control;o.udp_relay_mode=q.udp_relay_mode
   }else if(['socks','socks5','socks4','socks4a','http','https'].includes(scheme)){
     guard(!url.search&&(!url.pathname||url.pathname==='/')&&url.port)
     if(user&&!user.includes(':')&&scheme==='socks'){
       try{const raw=b64(user);if(raw.includes(':'))user=raw}catch{}
     }
     if(user){
       const colon=user.indexOf(':')
       o.username=colon<0?user:user.slice(0,colon)
       if(colon>=0)o.password=user.slice(colon+1)
     }
   }
   return o
 }
 function tlsFor(o,type,native,warn){
   const t=object(o.tls)?o.tls:{}
   const reality=t.reality||o['reality-opts']||o.reality
   const required=['hysteria2','tuic'].includes(type)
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
   if(!tls)return undefined
   guard(type!=='socks'&&type!=='shadowsocks')
   const conf={enabled:true}
   for(const k of ['min_version','max_version']){
     if(t[k]!==undefined){check(tlsVersions.includes(t[k]));conf[k]=t[k]}
   }
   check(!conf.min_version||!conf.max_version||conf.min_version<=conf.max_version)
   const name=t.server_name||o.servername||o.sni
   if(name)conf.server_name=host(name)
   for(const v of [o.insecure,o['skip-cert-verify'],o['disable-sni']])check(v==null||v===''||flag(v)||disabled(v))
   if(flag(t.insecure)||flag(o.insecure)||flag(o['skip-cert-verify'])){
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
 function transportFor(o,native){
   const t=native?o.transport?.type:o.network
   if(!t||t==='tcp'||t==='raw'||t==='none')return undefined
   const type=t==='h2'?'http':t
   guard(['ws','http','httpupgrade','grpc','quic'].includes(type))
   const opts=(native?o.transport:o[t+'-opts'])||{}
   guard(object(opts))
   const out={type}
   if(type==='grpc'){
     out.service_name=optional(opts.service_name||opts['grpc-service-name']||o.serviceName||o.path)
   }else if(type!=='quic'){
     const path=opts.path||o.path
     if(path)out.path=str(Array.isArray(path)?path[0]:path)
     const domain=opts.host||o.host
     if(domain&&type==='http'){
       const domains=Array.isArray(domain)?domain:str(domain).split(',')
       guard(domains.length<=32)
       out.host=domains.map(h=>str(h,255))
     }else if(domain&&type==='httpupgrade')out.host=str(domain,255)
     if(type==='http'&&opts.method)out.method=str(opts.method,16)
     if(opts.headers||type==='ws'&&domain){
       const source=opts.headers||{Host:domain}
       guard(object(source))
       const headers=Object.create(null)
       let headerBytes=0
       for(const [key,value] of Object.entries(source)){
         guard(/^[A-Za-z0-9-]{1,64}$/.test(key)&&Object.keys(headers).length<32)
         guard(!Array.isArray(value)||value.length<=16)
         headers[key]=Array.isArray(value)?value.map(v=>str(v)):str(value)
         headerBytes+=JSON.stringify(headers[key]).length
         guard(headerBytes<=32768)
       }
       out.headers=headers
     }
     if(type==='ws'){
       const early=opts.max_early_data??opts['max-early-data']
       if(early!=null)out.max_early_data=num(early)
       const header=opts.early_data_header_name||opts['early-data-header-name']
       if(header)out.early_data_header_name=str(header,64)
     }
   }
   return out
 }

 function node(o,native,warn){
   guard(object(o))
   guard(!native||(!o.transport||object(o.transport)&&typeof o.transport.type==='string')&&(!o.tls||object(o.tls)))
   const proto=str(o.type,20).toLowerCase(),type=aliases.get(proto)||proto
   guard(types.includes(type)&&!o.detour&&!o['dialer-proxy']&&!o.ports&&!o.server_ports)
   const server=host(o.server),server_port=num(native?o.server_port:o.port,65535,1)
   let tag=tagPart(optional(native?o.tag:o.name,1024).replace(/[<>&"'\u202a-\u202e\u2066-\u2069]/g,'').trim())
   if(!tag)tag=tagPart(`${type} ${server}:${server_port}`)
   if(/^(?:__proto__|constructor|prototype|direct|block|reject|proxy|auto|global|selector|dns)$/i.test(tag))tag='节点 '+tag
   const n={type,tag,server,server_port}
   if(['vmess','vless','tuic'].includes(type)){
     n.uuid=str(o.uuid,36)
     guard(/^(?:[\da-f]{32}|[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12})$/i.test(n.uuid))
   }
   if(type==='vless'&&o.encryption)guard(o.encryption==='none')
   if(type==='vmess'){
     n.security=o.security||o.cipher||'auto'
     guard(['auto','none','zero','aes-128-gcm','chacha20-poly1305','aes-128-ctr'].includes(n.security))
     n.alter_id=num(o.alter_id??o.alterId??0)
   }
   if(type==='vless'&&o.flow){guard(o.flow==='xtls-rprx-vision');n.flow=o.flow}
   if(type==='vless'||type==='vmess'){
     const enc=o.packet_encoding||o['packet-encoding']
     if(enc){guard(['xudp','packetaddr'].includes(enc));n.packet_encoding=enc}
   }
   if(['vless','vmess','trojan'].includes(type)){
     const transport=transportFor(o,native)
     if(transport)n.transport=transport
   }
   if(['shadowsocks','trojan','hysteria2','tuic'].includes(type))n.password=str(o.password)
   if(type==='shadowsocks'){
     n.method=str(o.method||o.cipher,64).toLowerCase()
     if(n.method==='chacha20-poly1305')n.method='chacha20-ietf-poly1305'
     guard(/^(?:2022-blake3-(?:aes-(?:128|256)-gcm|chacha20-poly1305)|none|aes-(?:128|192|256)-(?:gcm|cfb|ctr)|x?chacha20-ietf-poly1305|rc4-md5|chacha20(-ietf)?|xchacha20)$/.test(n.method))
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
   }
   if(type==='hysteria2'){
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
       n.version=String(o.version||proto.slice(5)||'5')
       guard(['4','4a','5'].includes(n.version))
     }
   }
   const tls=tlsFor(o,type,native,warn)
   if(tls)n.tls=tls
   if(native&&o.network&&type!=='http'){
     guard(['tcp','udp'].includes(o.network))
     n.network=o.network
   }else if((o.udp===false||o.udp==='false')&&type!=='http')n.network='tcp'
   if(o.multiplex||o.smux||o.mux||o.headers||o.tfo||o.bind_interface||o.tls?.fragment||o.domain_resolver)
     warn('仅保留节点常用参数，复用、拨号等附加设置未导入。')
   return n
 }
 function parse(text){
   const outbounds=[],warnings=new Set(),names=new Set(),count=new Map()
   const warn=note=>warnings.add(note)
   let format='未知',failed=0,size=0
   try{
     guard(typeof text==='string'&&text.length<=4*1024*1024)
     let input=text.trim(),native=false,rows
     guard(input)
     if(!input.includes('://')&&/^[\da-zA-Z+/=_\s-]+$/.test(input)){
       input=b64(input).trim();format='Base64'
     }
     if(/^(?:#.*\n\s*)*[\w+-]+:\/\//.test(input)||(!/^[{[]|^[^:\n]+:\s/.test(input)&&input.includes('://'))){
       if(format!=='Base64')format='分享链接'
       rows=input.split(/\r?\n/,5001).map(s=>s.trim()).filter(s=>s&&!s.startsWith('#'))
     }else{
       let obj
       try{obj=JSON.parse(input)}
       catch{
         guard(globalThis.jsyaml)
         obj=globalThis.jsyaml.load(input,{schema:globalThis.jsyaml.FAILSAFE_SCHEMA,maxDepth:40,maxTotalMergeKeys:0})
       }
       if(object(obj)&&Array.isArray(obj.outbounds)){native=true;rows=obj.outbounds}
       else if(object(obj)&&Array.isArray(obj.proxies)){rows=obj.proxies}
       else if(object(obj)&&obj.type){native=!!obj.server_port;rows=[obj]}
       else if(Array.isArray(obj)){rows=obj;native=rows.some(o=>object(o)&&o.server_port)}
       guard(rows)
       format=native?'sing-box JSON':'Clash YAML'
       if(obj?.route||obj?.rules||obj?.inbounds||obj?.dns||obj?.['proxy-groups'])warn('仅提取独立节点，不载入原配置的入站、DNS、路由和策略组。')
     }
     if(rows.length>5000)failed+=rows.length-5000
     if(rows.length>5000)warn('节点数量超过 5000，仅处理前 5000 项。')
     for(const raw of rows.slice(0,5000)){
       try{
         if(native&&object(raw)&&['selector','urltest','block','direct','dns'].includes(raw.type)){
           warn('已略过内置出站和策略组。')
           continue
         }
         const parsed=typeof raw==='string'?node(unpack(raw,warn),false,warn):node(raw,native,warn)
         const key=parsed.tag
         let id=count.get(key)||1
         while(names.has(parsed.tag)){
           const suffix=' ('+(++id)+')'
           parsed.tag=tagPart(key,120-suffix.length)+suffix
         }
         count.set(key,id)
         size+=JSON.stringify(parsed).length
         if(size>8*1024*1024){failed++;warn('转换结果过大，后续节点已略过。');break}
         names.add(parsed.tag);outbounds.push(parsed)
       }catch{failed++}
     }
   }catch{warn('无法识别内容，请检查编码、格式及文件大小（上限 4 MiB）。')}
   if(failed)warn(`已跳过 ${failed} 项无效或暂不支持的节点、策略组。`)
   if(!outbounds.length)warn('未找到受支持的独立节点。')
   return {outbounds,warnings:[...warnings],format,skipped:failed}
 }

 function canonical(value){
   if(Array.isArray(value))return value.map(canonical)
   if(!object(value))return value
   return Object.fromEntries(Object.keys(value).sort().map(k=>[k,canonical(value[k])]))
 }
 function share(o){
   try{
     const t=o.transport||{},tls=o.tls||{},type=o.type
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
       }else if(type==='trojan'||type==='hysteria2'){
         auth=encode(o.password)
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
 return {parse,share}

})()

;(()=>{
  'use strict'
  const kinds=new Map([
    ['DOMAIN','domain'],['DOMAIN-SUFFIX','domain_suffix'],['DOMAIN-KEYWORD','domain_keyword'],
    ['GEOIP','geoip'],['IP-ASN','ip_asn'],['IP-CIDR','ip_cidr'],['IP-CIDR6','ip_cidr'],['PROCESS-NAME','process_name'],
    ['USER-AGENT','user_agent'],['URL-REGEX','url_regex'],['DEST-PORT','port'],['PROTOCOL','network'],['SRC-IP','source_ip_cidr'],['SRC-PORT','source_port'],
    ['IN-PORT','in_port'],['DEVICE-NAME','source_hostname'],['MAC-ADDRESS','source_mac_address'],
    ['DOMAIN-WILDCARD','domain_wildcard'],['HOSTNAME-TYPE','hostname_type']
  ])
  const section=/^\[([^\]]+)\]\s*(?:(?:#|;|\/\/).*)?$/
  function check(ok,message){if(!ok)throw new Error(message)}
  // Split only outside quoted values. Inline comments must follow whitespace.
  function fields(line){
    const parts=[]
    let value='',quote='',closed=false
    function push(){
      const v=closed?value:value.trim()
      check(parts.length<12,'规则参数过多，请检查分隔符并为含逗号的名称加引号')
      check(v&&v===v.trim(),'匹配值和出站策略不能为空或以空格开头、结尾')
      check(!/[\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]/.test(v),'规则字段含不可见的控制字符')
      parts.push(v)
      value='';closed=false
    }
    for(let i=0;i<line.length;i++){
      const c=line[i],next=line[i+1]
      if(quote){
        if((c==='\\'||c===quote)&&next===quote){value+=quote;i++}
        else if(c===quote){closed=true;quote=''}
        else value+=c
        continue
      }
      if(/\s/.test(line[i-1])&&(c==='#'||c===';'||c==='/'&&next==='/'))break
      if(c===',')push()
      else if(closed)check(/\s/.test(c),'引号结束后请用逗号分隔')
      else if(!value&&/\s/.test(c))continue
      else if((!value||/^notification-text=$/i.test(value))&&(c==='"'||c==="'"))quote=c
      else if(c==='\\'&&next===','){value+=next;i++}
      else value+=c
    }
    check(!quote,'引号未闭合')
    push()
    return parts
  }
  function expressionFields(raw){
    if(!/^(?:AND|OR|NOT)\s*,/i.test(raw))return fields(raw)
    const comma=raw.indexOf(','),rest=raw.slice(comma+1).trimStart()
    check(rest[0]==='(','组合条件缺少括号')
    let quote='',depth=0
    for(let i=0;i<rest.length;i++){
      const c=rest[i]
      if(quote){if(c==='\\')i++;else if(c===quote)quote='';continue}
      if(c==='"'||c==="'"){quote=c;continue}
      if(c==='(')depth++
      if(c===')'&&!--depth){
        const tail=rest.slice(i+1).trim()
        check(!tail||tail.startsWith(','),'组合条件后缺少逗号')
        return [raw.slice(0,comma).trim(),rest.slice(1,i),...tail?fields(tail.slice(1)):[]]
      }
    }
    throw Error('组合条件括号没有闭合')
  }
  function children(text){
    let quote='',depth=0,start=0,separated=true
    const parts=[]
    for(let i=0;i<text.length;i++){
      const c=text[i]
      if(quote){if(c==='\\')i++;else if(c===quote)quote='';continue}
      if(!depth){
        if(/\s/.test(c))continue
        if(c===','&&!separated){separated=true;continue}
        check(c==='('&&separated,'每个子条件须放在括号中并用逗号分开')
        start=i+1;separated=false;depth++;continue
      }
      if(c==='"'||c==="'")quote=c
      else if(c==='(')depth++
      else if(c===')'&&!--depth){parts.push(text.slice(start,i).trim());check(parts.length<=64,'组合条件过多')}
    }
    check(!quote&&!depth&&!separated,'组合条件格式有误')
    return parts
  }
  function portValue(raw){
    const test=/^(<=?|>=?)\s*(\d{1,5})$/.exec(raw)
    if(!test)return raw
    const [,sign,n]=test
    check(+n>0&&+n<=65535,'端口应为 1 至 65535')
    const low=sign[0]==='>'?+n+(sign==='>'?1:0):1,high=sign[0]==='<'?+n-(sign==='<'?1:0):65535
    check(high>=low,'端口范围为空')
    return low===high?String(low):low+'-'+high
  }
  function resourceOptions(options){
    const seen=new Set()
    let seconds=86400
    for(const item of options){
      const field=item.toLowerCase(),key=field.split('=')[0]
      check(!seen.has(key),'远程规则参数重复')
      seen.add(key)
      if(/^update-interval=-?\d+$/.test(field)){
        seconds=Number(field.split('=')[1])
        check(Number.isSafeInteger(seconds)&&(seconds<0||seconds>=60&&seconds<=2592000),'更新间隔应为 60 至 2592000 秒，负数表示不自动更新')
      }else check(field==='no-resolve','不支持此远程规则参数')
    }
    return {seconds:Math.max(0,seconds),noResolve:seen.has('no-resolve')}
  }
  const extendKinds=new Set(['URL-REGEX','DOMAIN','DOMAIN-SUFFIX','DOMAIN-KEYWORD','DOMAIN-WILDCARD','RULE-SET','DOMAIN-SET'])
  function condition(kind,value,options,settings={},depth=0){
    const extended=options.some(item=>/^extended-matching$/i.test(item))
    if(!extended)return parseCondition(kind,value,options,settings,depth)
    check(extendKinds.has(kind)&&value!=='LAN','extended-matching 只能用于域名、网址条件或规则集')
    const rest=options.filter(item=>!/^extended-matching$/i.test(item))
    check(options.length===rest.length+1,'extended-matching 重复')
    return {...parseCondition(kind,value,rest,settings,depth),extended:true}
  }
  function parseCondition(kind,value,options,settings={},depth=0){
    check(depth<10,'条件最多嵌套 10 层')
    check(typeof value==='string'&&value.length,'缺少匹配值')
    if(['AND','OR','NOT'].includes(kind)){
      check(!options.length,'组合条件不能包含附加选项')
      const items=children(value).map(s=>{
        const [name,v,...extra]=expressionFields(s)
        return condition(name.toUpperCase(),v,extra,settings,depth+1)
      })
      if(kind==='NOT'){
        check(items.length===1,'NOT 只能包含一个条件')
        return {...items[0],invert:!items[0].invert}
      }
      check(items.length>=2,'AND 和 OR 至少需要两个子条件')
      return {type:'logical',value:'',mode:kind.toLowerCase(),conditions:items}
    }
    if(kind==='RULE-SET'||kind==='DOMAIN-SET'){
      const {noResolve,seconds}=resourceOptions(options)
      if(kind==='RULE-SET'&&value==='LAN'){
        check(!options.length||options.length===1&&noResolve,'LAN 不支持下载选项')
        return {type:'ip_is_private',value:'',noResolve}
      }
      const set=settings.resolveSet?.(kind,value,seconds)
      check(set?.tag,'规则集尚未授权或未找到，请使用完整配置导入')
      return {type:'rule_set',value:set.tag,noResolve}
    }
    let type=kinds.get(kind)
    if(kind==='PROTOCOL'&&!/^(?:tcp|udp)$/i.test(value)){
      check(settings.protocols&&/^(?:http|https|quic|stun|tls|dns|ssh|ntp|bittorrent|dtls|rdp)$/i.test(value),'此协议需要启用协议识别或不受支持')
      type='protocol'
      value=value.toLowerCase().replace(/^https$/,'tls')
    }
    if(kind==='SUBNET'){
      const at=value.indexOf(':')
      const name=value.slice(0,at).toUpperCase()
      value=value.slice(at+1)
      check(at>0&&value,'SUBNET 缺少网络条件或值')
      if(name==='TYPE'){
        type='network_type'
        value=({WIFI:'wifi',WIRED:'ethernet',ETHERNET:'ethernet',CELLULAR:'cellular',OTHER:'other'})[value.toUpperCase()]
        check(value,'不支持此接入类型')
      }else if(name==='SSID')type='wifi_ssid'
      else if(name==='BSSID')type='wifi_bssid'
      else if(name==='IP-CIDR'||name==='IP-CIDR6')type='default_interface_address'
      else if(name==='ROUTER')type='gateway_ip'
      else if(name==='INTERFACE')type='interface'
      else throw Error('不支持此网络环境表达式')
    }
    check(type,'暂不支持此规则类型'+(/^[A-Z][A-Z0-9-]{0,35}$/.test(kind)?' · '+kind:''))
    const ip=['ip_cidr','geoip','ip_asn'].includes(type)
    check(!options.length||ip&&options.length===1&&/^no-resolve$/i.test(options[0]),
      '不支持此规则参数。仅 IP 条件或规则集可加 no-resolve')
    if(type==='ip_cidr')check(value.includes(':')===(kind==='IP-CIDR6'),kind+' 的 IP 地址族不正确')
    if(['port','source_port','in_port'].includes(type)){
      value=portValue(value)
      if(value.includes('-'))type+='_range'
    }
    if(type==='network'||type==='domain_keyword')value=value.toLowerCase()
    if(type==='geoip')value=value.toUpperCase()
    if(type==='ip_asn')value=InfinPolicy.match(type,value).infin_asn[0]
    InfinPolicy.match(type,value)
    return {type,value,...(ip?{noResolve:options.length>0}:{})}
  }

  function notification(args){
    let text,seconds
    const options=[]
    for(const part of args){
      const m=/^notification-(text|interval)=(.*)$/iu.exec(part)
      if(!m){options.push(part);continue}
      if(m[1].toLowerCase()==='text'){
        check(text===undefined,'notification-text 重复')
        text=m[2].trim()
        check(text&&[...text].length<=160&&!/[\p{Cc}\p{Cf}\u2028\u2029]/u.test(text),'提醒文字须为 1 至 160 个可见字符')
      }else{
        check(seconds===undefined,'notification-interval 重复')
        check(/^\d{1,8}$/.test(m[2])&&Number(m[2])<=31536000,'提醒间隔请填 0 到 31536000 秒的整数')
        seconds=Number(m[2])
      }
    }
    check(text||seconds===undefined,'请同时填写 notification-text')
    return {options,...(text?{notice:{text,seconds:seconds??300}}:{})}
  }

  function sourceList(text){
    const resources=[]
    let active=false
    for(const [i,raw] of text.split(/\r\n?|\n/).entries()){
      const line=raw.trim(),heading=section.exec(line)
      if(heading){active=/^rule$/i.test(heading[1].trim());continue}
      if(!active||!line||/^(?:#|;|\/\/)/.test(line))continue
      const visit=(s,top,depth)=>{
        check(depth<10,'条件嵌套过深')
        const [k,v,...rest]=expressionFields(s),kind=k.toUpperCase()
        if(kind==='RULE-SET'||kind==='DOMAIN-SET'){
          if(/^https?:\/\//i.test(v))resources.push({kind,url:v,n:i+1,...resourceOptions((top?notification(rest.slice(1)).options:rest).filter(s=>!/^(?:extended-matching|pre-matching)$/i.test(s)))})
        }else if(['AND','OR','NOT'].includes(kind))for(const child of children(v))visit(child,false,depth+1)
      }
      try{visit(line,true,0)}catch(e){throw Error('第 '+(i+1)+' 行 · '+e.message)}
    }
    return resources
  }
  function readSet(text,domains=false){
    check(typeof text==='string'&&new TextEncoder().encode(text).length<=4194304,'规则集上限为 4 MiB')
    const rows=[],seen=new Set()
    for(const [i,raw] of text.replace(/^\uFEFF/,'').split(/\r\n?|\n/).entries()){
      const line=raw.trim()
      if(!line||/^(?:#|;|\/\/)/.test(line))continue
      try{
        const [kind,value,...options]=domains?[line.startsWith('.')?'DOMAIN-SUFFIX':'DOMAIN',line.replace(/^\./,'')]:expressionFields(line)
        check(!/^(?:RULE-SET|DOMAIN-SET|FINAL|SCRIPT)$/i.test(kind),'规则集内不允许其他资源、出口或脚本')
        const row=condition(kind.toUpperCase(),value,options,{protocols:true})
        const key=JSON.stringify(row)
        if(!seen.has(key)){seen.add(key);rows.push(row)}
        check(rows.length<=60000,'单个外部列表上限为 60000 条')
      }catch(e){throw Error('规则集第 '+(i+1)+' 行 · '+e.message)}
    }
    check(rows.length,'规则集为空')
    return rows
  }
  function parse(text,alias='',targets,settings={}){
    check(typeof text==='string'&&new TextEncoder().encode(text).length<=4194304,'请提供 4 MiB 以内的配置文本')
    const names=targets==null?null:new Set([...targets,'PROXY','DIRECT','REJECT'])
    function target(value,kind){
      const name=value==='PROXY'&&alias?alias:globalThis.InfinGroups?.configTag(value)??value
      check(typeof name==='string'&&name&&!name.includes('://'),'请填写本地节点或策略组名称')
      if(names&&!names.has(name)){
        if(/^REGEX\(/i.test(name)&&settings.resolveRegex){
          check(name.endsWith(')'),'节点名正则缺少右括号，请使用 REGEX(日本|新加坡)')
          return settings.resolveRegex(name.slice(6,-1))
        }
        const label=name.length<=120&&!/(?:password|token|secret)\s*=/i.test(name)?'「'+name+'」':''
        throw new Error(kind+' 未找到出站策略'+label+'，请检查节点或策略组名称'+(settings.resolveRegex?'，也可改用 REGEX(…)':''))
      }
      return name
    }
    const rules=[]
    let active=false,header=0,final='',dnsFailed=false,finalNotice
    for(const [n,raw] of text.split(/\r\n?|\n/).entries()){
      const line=raw.trim()
      if(!line)continue
      try{
        const heading=section.exec(line)
        if(heading){
          const name=heading[1].trim()
          active=/^rule$/i.test(name)
          check(active||!/^rules?\b/i.test(name),'请使用 [Rule] 段名')
          if(active){
            check(!header,'[Rule] 段重复，请合并到同一段')
            header=n+1
          }
          continue
        }
        check(!/^\[\s*rules?\b/i.test(line),'[Rule] 段名格式有误')
        if(!active)continue
        check(!/^#(?:!\s*)?(?:include|managed-config)(?:\s|=|$)/i.test(line),'不支持外部规则来源，请粘贴本地规则')
        if(/^(?:#|;|\/\/)/.test(line))continue
        const [rawKind,value,policy,...params]=expressionFields(line)
        const kind=rawKind.toUpperCase()
        check(!final,kind==='FINAL'?'FINAL 重复':'请将 FINAL 放在所有规则之后')
        if(kind==='FINAL'){
          const n=notification(policy?[policy,...params]:[])
          check(value&&n.options.length<=1&&n.options.every(s=>/^dns-failed$/i.test(s)),'请使用「FINAL,出站策略」或附加 dns-failed')
          dnsFailed=n.options.length===1
          finalNotice=n.notice
          final=target(value,kind)
          continue
        }
        check(policy,'请使用「条件,匹配值,出站策略」')
        const {options,notice}=notification(params)
        const pre=options.filter(s=>/^pre-matching$/i.test(s))
        check(pre.length<=1,'pre-matching 重复')
        const method=policy==='REJECT-DROP'?'drop':policy==='REJECT-NO-DROP'?'no-drop':''
        const tag=method?'REJECT':target(policy,kind)
        const row=condition(kind,value,options.filter(s=>!/^pre-matching$/i.test(s)),settings)
        if(pre.length){
          check(tag==='REJECT','pre-matching 仅支持拒绝策略')
          check(InfinPolicy.canPreMatch(row),'此条件不能在首包前匹配')
        }
        rules.push({...row,target:tag,enabled:true,...(notice?{notice}:{}),...(method?{rejectMethod:method}:{}),...(pre.length?{preMatch:true}:{}),...(settings.provenance?{sourceLine:n+1}:{})})
      }catch(err){throw new Error('第 '+(n+1)+' 行 · '+err.message)}
    }
    check(!header||rules.length||final,'第 '+header+' 行 · [Rule] 段没有可导入的规则')
    return {present:!!header,rules,final,...(finalNotice?{finalNotice}:{}),...(dnsFailed?{dnsFailed:true}:{})}
  }
  globalThis.InfinSurgeRules=Object.freeze({parse,sourceList,readSet})
})()

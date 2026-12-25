
;(() => {
  'use strict'
  const builtins=new Set(['PROXY','DIRECT','REJECT','AUTO','GLOBAL','MATCH','BLOCK'])
  const smartBuiltins=new Set(['DIRECT','REJECT','REJECT-DROP','REJECT-TINYGIF','REJECT-NO-DROP','CELLULAR','CELLULAR-ONLY','HYBRID','NO-HYBRID'])
  const reserved=[...builtins,'REJECT-DROP','REJECT-TINYGIF','PASS','COMPATIBLE','__PROTO__','PROTOTYPE','CONSTRUCTOR']
  const key=s=>s.trim().normalize('NFKC').toUpperCase()
  // The Clash API reserves the exact tag GLOBAL for its virtual selector.
  // Normalize only policy identifiers, never the user's source text.
  const configTag=s=>typeof s==='string'&&/^global$/i.test(s)?'Global':s
  function globalTag(groups){
    return groups.find(g=>configTag(g.tag)==='Global')?.tag||
      groups.find(g=>g.tag==='全局')?.tag||'' // pre-0.3.4 profiles
  }
  // Only use on freshly parsed groups, never on live workspace objects.
  function mapReferences(g,resolve){
    g.outbounds=g.outbounds.map(resolve)
    if(g.default)g.default=resolve(g.default)
    if(g.underlyingProxy)g.underlyingProxy=resolve(g.underlyingProxy)
    if(g.subnet)for(const r of g.subnet)r.target=resolve(r.target)
    if(g.includes)g.includes=g.includes.map(resolve)
  }
  const validName=s=>typeof s==='string'&&s.trim()===s&&s.length>0&&!/[\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]/.test(s)
  const testURL='https://www.gstatic.com/generate_204'
  function requireValue(ok,why){if(!ok)throw new Error(why)}
  function nodes(tags){
    requireValue(Array.isArray(tags),'缺少节点列表')
    const names=new Set()
    for(const name of tags){
      requireValue(validName(name)&&!names.has(name)&&!builtins.has(name),'节点名称无效或重复，请先检查代理节点')
      names.add(name)
    }
    return names
  }

  const kinds=new Map([['selector','手动选择'],['subnet','按网络选择 · Subnet'],['urltest','自动优选 · URLTest'],['fallback','故障转移 · Fallback'],['load-balance','负载均衡 · Load Balance'],['smart','智能优选 · Smart'],['chain','链式代理']])
  const nested=t=>t==='selector'||t==='urltest'
  const canReference=(parent,child)=>parent==='chain'?child==='smart':nested(parent)&&nested(child)||['selector','subnet'].includes(parent)&&['smart','fallback','load-balance','chain','urltest','selector','subnet'].includes(child)
  const managed=t=>['fallback','load-balance','smart'].includes(t)

  // Only check syntax in the editor. Never run a user expression on names
  // with the browser's backtracking matcher. Go's RE2 compiler is authoritative.
  function priority(raw=''){
    requireValue(typeof raw==='string','Smart 权重需要填写文本')
    raw=raw.trim()
    if(!raw)return ''
    requireValue(new TextEncoder().encode(raw).length<=4096,'Smart 权重最长 4096 字节')
    const rules=raw.split(';')
    requireValue(rules.length<=32,'Smart 权重最多 32 条')
    rules.forEach((rule,i)=>{
      const cut=rule.lastIndexOf(':'),pattern=rule.slice(0,cut).trim(),value=rule.slice(cut+1).trim()
      const msg='Smart 权重第 '+(i+1)+' 条'
      requireValue(cut>0&&pattern,msg+'需要节点名正则和系数，例如 Premium:0.9')
      requireValue(/^(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$/.test(value)&&Number.isFinite(+value)&&+value>0,msg+'的系数必须是正数，例如 0.9')
      // Translate common RE2-only constructs for an offline syntax check.
      const syntax=pattern.replace(/\\Q.*?(?:\\E|$)|\\[pP]\{[^}]+\}|\\x\{[\da-fA-F]+\}|\\[0-7]{2,3}|\\./g,s=>{
        requireValue(!/^\\(?:[1-9]|k)$/.test(s),msg+'不支持反向引用')
        return 'x'
      }).replace(/\[\[:\^?[a-z]+:\]\]/g,'x')
        .replace(/\(\?[imsU-]+([:)])/g,(_,end)=>end===')'?'':'(?:')
        .replace(/\(\?P?<[\w]+>/g,'(?:')
      requireValue(!/\(\?(?:[!=]|<[!=])/.test(syntax),msg+'不支持前瞻或后顾断言')
      try{new RegExp(syntax)}catch{throw new Error(msg+'的正则格式有误，请使用 RE2 语法')}
    })
    return raw
  }

  // Compile a bounded regular expression to an NFA. Only one-character tests
  // reach RegExp, so an imported pattern cannot trigger recursive backtracking.
  function filterNodes(raw,tags){
    if(raw==null||raw==='')return []
    if(raw==='.*')return tags
    requireValue(typeof raw==='string'&&raw.length<=128,'正则最长 128 个字符')
    const chars=Array.from(raw.replace(/^\(\?i\)/,''))
    let i=0
    const node=()=>({next:[]})
    const link=(from,to,test)=>from.next.push({to,test})
    const syntax='正则格式有误。支持分组、竖线、字符类、锚点及 * + ?，不支持断言、反向引用或大括号'
    function expression(){
      const start=node(),end=node()
      for(;;){
        let prev=start
        while(i<chars.length&&![')', '|'].includes(chars[i])){
          let c=chars[i++],a=node(),b=node()
          if(c==='('){
            if(chars[i]==='?'&&chars[i+1]===':')i+=2
            const sub=expression()
            requireValue(chars[i++]===')',syntax)
            a=sub.start;b=sub.end
          }else if(c==='^'||c==='$')link(a,b,c)
          else{
            requireValue(!['*','+','?','{','}',']'].includes(c),syntax)
            if(c==='['){
              while(i<chars.length&&chars[i]!==']'){
                if(chars[i]==='\\')c+=chars[i++]
                if(i<chars.length)c+=chars[i++]
              }
              requireValue(chars[i++]===']',syntax)
              c+=']'
            }else if(c==='\\'){
              requireValue(i<chars.length&&!/[0-9bBpPkxu]/.test(chars[i]),syntax)
              c+=chars[i++]
            }
            let atom
            try{atom=new RegExp(c,'iu')}catch{throw new Error(syntax)}
            link(a,b,atom)
          }
          link(prev,a)
          const op=chars[i]
          if(['*','+','?'].includes(op)){
            requireValue(c!=='^'&&c!=='$',syntax)
            if(op!=='?')link(b,a)
            if(op!=='+')link(prev,b)
            i++
          }
          prev=b
        }
        link(prev,end)
        if(chars[i]!=='|')break
        i++
      }
      return {start,end}
    }
    const {start,end}=expression()
    requireValue(i===chars.length,syntax)
    return tags.filter(tag=>{
      const text=Array.from(tag)
      let active=new Set()
      for(let j=0;j<=text.length;j++){
        active.add(start)
        const next=new Set()
        for(const state of active){
          if(state===end)return true
          for(const {to,test} of state.next){
            if(!test||(test==='^'&&!j)||(test==='$'&&j===text.length))active.add(to)
            else if(j<text.length&&test instanceof RegExp&&test.test(text[j]))next.add(to)
          }
        }
        active=next
      }
      return false
    })
  }

  // Rule destinations use the same bounded matcher as policy-regex-filter.
  // Keep the filter so membership is recomputed on every subscription update.
  function regexMembers(pattern,tags){
    requireValue(validName(pattern)&&!pattern.includes('://'),'请在 REGEX(…) 中填写节点名正则')
    requireValue(pattern==='.*'||!filterNodes(pattern,['']).length,'正则可匹配空串，请检查分组和竖线。匹配所有节点可用 .*')
    const matches=filterNodes(pattern,tags)
    requireValue(matches.length,'正则「'+pattern+'」未匹配到节点，请检查已启用订阅的节点名称')
    requireValue(matches.length<=1024,'正则匹配超过 1024 个节点，请缩小范围')
    return matches
  }
  function regexTargets(batch,tags){
    const cache=new Map()
    return pattern=>{
      if(cache.has(pattern))return cache.get(pattern)
      const existing=batch.merged.find(g=>g.ruleRegex&&g.type==='smart'&&g.filter===pattern&&
        !limited(g)&&!g.outbounds.length&&!g.includes&&!g.externalId&&!g.proxyScope&&!g.underlyingProxy)
      if(!existing)requireValue(batch.merged.filter(g=>managed(g.type)||g.onDemand).length<48,'最多使用 48 个动态组，请合并重复的节点正则')
      regexMembers(pattern,tags)
      let tag=existing?.tag
      if(!tag){
        const names=new Set([...tags,...batch.merged.map(g=>g.tag)].map(key))
        const base='Regex · '+(pattern.length<=46?pattern:pattern.slice(0,45).replace(/[\uD800-\uDBFF]$/,'')+'…')
        tag=base
        for(let n=2;names.has(key(tag));n++)tag=base+' ('+n+')'
        const group={tag,type:'smart',outbounds:[],filter:pattern,interval:300,tolerance:50,scheduled:true,ruleRegex:true}
        batch.added.push(group)
        batch.merged.push(group)
      }
      cache.set(pattern,tag)
      return tag
    }
  }

  // The network group is a live selector. Its rules contain member references
  // only. Resolving them at import time would freeze the current network.
  const subnetLabels={type:'TYPE',gateway:'ROUTER',ssid:'SSID',bssid:'BSSID',cidr:'IP-CIDR',interface:'INTERFACE',legacy:''}
  function checkedSubnet(test){
    const i=typeof test==='string'?test.indexOf(':'):-1
    requireValue(i>0,'请填写接入条件')
    const kind=test.slice(0,i),value=test.slice(i+1)
    requireValue(Object.hasOwn(subnetLabels,kind)&&validName(value)&&new TextEncoder().encode(value).length<=256&&!value.includes('://'),'接入条件无效')
    if(kind==='type')requireValue(['wifi','ethernet','cellular','other'].includes(value),'网络类型可用 WIFI、WIRED、CELLULAR 或 OTHER')
    if(kind==='bssid')requireValue(/^(?:[a-f0-9]{2}:){5}[a-f0-9]{2}$/.test(value)||/^[a-f0-9:*?]{1,24}$/.test(value)&&/[*?]/.test(value),'无线接入点格式无效')
    if(kind==='gateway'||kind==='cidr'){
      requireValue(kind==='gateway'?!value.includes('/'):/\/[0-9]{1,3}$/.test(value),'请填写有效网关或接口网段')
      const [address,bits]=value.split('/')
      const v4=address.split('.').length===4&&address.split('.').every(t=>/^(0|[1-9]\d{0,2})$/.test(t)&&+t<256)
      const v6=/^[a-f\d:]+$/i.test(address)&&address.includes(':')&&!address.includes(':::')&&address.split('::').length<=2&&address.split(':').every(t=>t.length<=4)&&
       (address.includes('::')?address.split(':').filter(Boolean).length<8:address.split(':').length===8&&address.split(':').every(Boolean))
      requireValue((v4||v6)&&(bits===undefined||+bits<=(v4?32:128)),'网关或接口网段格式无效')
      if(typeof InfinPolicy!=='undefined')InfinPolicy.match(kind==='cidr'?'default_interface_address':'gateway_ip',value)
    }
    return test
  }
  function networkTest(raw){
    const pos=raw.indexOf(':')
    if(pos<0||/^(?:[a-f0-9]{2}:){5}[a-f0-9]{2}$/i.test(raw)||/^[a-f\d]*:[a-f\d:]*:/i.test(raw))return checkedSubnet('legacy:'+raw)
    const key=raw.slice(0,pos).trim().toLowerCase(),v=raw.slice(pos+1).trim()
    const kind=({router:'gateway',type:'type',ssid:'ssid',bssid:'bssid','ip-cidr':'cidr','ip-cidr6':'cidr',interface:'interface'})[key]
    requireValue(typeof kind==='string',key==='mccmnc'?'此平台无法核实运营商编号，请用 TYPE:CELLULAR 或单独的网络组':'无法识别接入条件')
    return checkedSubnet(kind+':'+(kind==='type'&&v.toLowerCase()==='wired'?'ethernet':['type','bssid'].includes(kind)?v.toLowerCase():v))
  }
  function subnetLabel(test){
    const ix=test.indexOf(':'),k=test.slice(0,ix),raw=test.slice(ix+1)
    const value=k==='type'?(raw==='ethernet'?'WIRED':raw.toUpperCase()):raw
    return (k==='legacy'?'':subnetLabels[k]+':')+value
  }
  function networkGroup(name,items,settings){
    const subnet=[],seen=new Set(),g={type:'subnet',tag:name,subnet,interval:300,tolerance:50}
    let cellular=''
    for(const item of items){
      requireValue(validName(item.name)&&validName(item.value),'请按「接入条件 = 目标」填写网络策略')
      const k=item.name.toLowerCase(),value=configTag(item.value)
      if(k==='default'){requireValue(!g.default,'默认出口重复');g.default=value;continue}
      if(k==='cellular'){requireValue(!cellular,'蜂窝网络入口重复');cellular=value;continue}
      if(['category','icon-url','hidden'].includes(k)){
        requireValue(!k.startsWith('hidden')||/^(true|false)$/i.test(value),'hidden 只能填 true 或 false')
        g.omittedStyle=true
        continue
      }
      requireValue(!['interval','tolerance','strategy','policy-path','include-all-proxies','include-other-group','policy-regex-filter','policy-priority','no-alert','update-interval','evaluate-before-use','timeout','url','test-url','persistent','timeout-ms','underlying-proxy','external-policy-modifier','external-policy-name-prefix'].includes(k),'按网络选择不支持前置代理、测速参数或其他成员来源')
      const test=networkTest(item.name)
      requireValue(!seen.has(test),'重复的网络条件')
      seen.add(test)
      subnet.push({test,target:value})
    }
    if(cellular){
      const j=subnet.findIndex(v=>v.test==='type:cellular')
      if(j>=0)subnet.splice(j,1)
      subnet.unshift({test:'type:cellular',target:cellular})
    }
    requireValue(g.default,'网络策略组必须指定 default 默认出口')
    requireValue(subnet.length>0&&subnet.length<=128,'网络策略组需 1 至 128 个接入条件')
    g.outbounds=[...new Set([g.default,...subnet.map(v=>v.target)])]
    for(const t of g.outbounds)requireValue(validName(t)&&!t.includes('://')&&(!builtins.has(t)||t==='PROXY'||settings?.allowDirect&&['DIRECT','REJECT'].includes(t)),'网络策略的目标需为节点、策略组、DIRECT 或 REJECT')
    return g
  }
  function subnetEntries(g){
    const a=g.subnet
    requireValue(Array.isArray(a)&&a.length>0&&a.length<=128&&validName(g.default)&&Array.isArray(g.outbounds),'网络策略缺少有效条件或默认出口')
    requireValue(!g.filter&&!g.includes&&!g.externalId&&!g.includeAll&&!g.scheduled&&!g.priority&&!g.onDemand&&!g.strategy,'网络策略存在冲突的来源或组参数')
    const seen=new Set(),targets=new Set([g.default])
    const rows=a.map(r=>{
      requireValue(validName(r?.target)&&!seen.has(r.test),'接入条件重复或目标无效')
      seen.add(r.test);targets.add(r.target)
      return {test:checkedSubnet(r.test),target:r.target}
    })
    requireValue(targets.size===g.outbounds.length&&g.outbounds.every(t=>targets.has(t))&&new Set(g.outbounds).size===targets.size,'条件目标与成员列表不符')
    return rows
  }

  const exitCodes='AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW'.split(' ')
  const exitKeys=['includeExitCountries','excludeExitCountries']
  function exitFields(group){
    const result={}
    for(const key of exitKeys){
      if(group[key]===undefined)continue
      requireValue(['smart','chain'].includes(group.type),'出口地区限制仅支持 Smart 或 chain')
      const list=group[key]
      requireValue(Array.isArray(list)&&list.length,'出口地区列表不能为空')
      result[key]=[...new Set(list.map(v=>{
        const code=typeof v==='string'&&/^[a-z]{2}$/i.test(v.trim())?v.trim().toUpperCase():''
        requireValue(exitCodes.includes(code),'出口地区须填写有效的 ISO 两位代码，例如 HK、MO、TW')
        return code
      }))]
    }
    return result
  }
  function limited(g){return !!(g&&exitKeys.some(k=>g[k]!==undefined))}
  function exitIntersection(chain,smart){
    const result={},include=chain.includeExitCountries||smart?.includeExitCountries
    const deny=new Set([...(chain.excludeExitCountries||[]),...(smart?.excludeExitCountries||[])])
    // Keep an empty intersection explicit by denying the entire first list.
    if(include){
      result.includeExitCountries=include
      if(smart?.includeExitCountries)for(const cc of include)if(!smart.includeExitCountries.includes(cc))deny.add(cc)
    }
    if(deny.size)result.excludeExitCountries=[...deny]
    return result
  }
  // A restricted chain compiles to a guarded selector over fully pinned
  // native paths. Never re-run the entry Smart group while probing a path.
  function restrictedChain(g,allocate,derived){
    const policies=exitIntersection(g,g.smart),members=g.smart?.outbounds||[null]
    const routes=[]
    for(const member of members){
      const hops=g.outbounds.map((name,i)=>i===g.smartIndex?member:name)
      const steps=[]
      let previous=''
      for(const [i,source] of hops.entries()){
        const tag=allocate(g.tag+' · path '+(routes.length+1)+' · '+(i+1))
        requireValue(derived.size<4096,'完整代理链超过 4096 个派生节点，请缩小候选范围')
        derived.set(tag,{source,...(previous?{detour:previous}:{})})
        steps.push(tag)
        previous=tag
      }
      routes.push({hops,steps})
    }
    const outbounds=routes.map(r=>r.steps.at(-1))
    g.routes=routes
    g.exitPlan={...(g.smart||{type:'chain'}),...policies,tag:g.tag,outbounds,default:outbounds[0]}
    if(g.smart)g.exitPlan.exitSources=members.slice()
  }
  function graph(groups,tags,derived=new Map()){
    requireValue(Array.isArray(groups),'策略组数据无效')
    const names=nodes(tags),index=new Map(),counts=new Map()
    const nodeKeys=new Set(tags.map(key))
    for(const g of groups)if(validName(g?.tag)){
      counts.set(key(g.tag),(counts.get(key(g.tag))||0)+1)
      index.set(g.tag,g)
    }
    const cache=new Map(),visiting=new Set()
    const taken=new Set([...reserved,...nodeKeys,...counts.keys()])
    function via(name,relay){
      // Keep the original node intact. Another group or a rule can use it
      // without this group-level override, or with a different first hop.
      const source=derived.get(name)?.source||name
      requireValue(source!==relay,'underlying-proxy 不能让节点通过自身连接')
      const tag=source+' (via '+relay+')'
      const prev=derived.get(tag)
      if(prev)requireValue(prev.source===source&&prev.detour===relay,'前置代理的派生节点重名')
      else{
        requireValue(!taken.has(key(tag)),'前置代理的派生节点与现有策略重名')
        requireValue(derived.size<5000,'前置代理派生节点超过 5000 个')
        taken.add(key(tag))
        derived.set(tag,{source,detour:relay})
      }
      return tag
    }
    function resolve(g){
      if(cache.has(g))return cache.get(g)
      requireValue(g&&validName(g.tag)&&g.tag.length<=64,'请填写 1 至 64 个字符的策略组名称')
      const id=key(g.tag)
      const system=reserved.includes(id)&&!(configTag(g.tag)==='Global'&&g.tag!=='GLOBAL')
      requireValue(!system&&!nodeKeys.has(id)&&counts.get(id)===1,'名称已被节点、其他策略组或系统占用')
      requireValue(kinds.has(g.type)&&Array.isArray(g.outbounds),'策略组类型或成员无效')
      requireValue(!visiting.has(g),'存在循环引用，请检查嵌套组和 include-other-group')
      requireValue(visiting.size<64,'策略组嵌套过深')
      visiting.add(g)
      try{
       requireValue(g.type==='subnet'||g.subnet===undefined,'此类型不能携带网络条件')
       const subnet=g.type==='subnet'?subnetEntries(g):null
       const relay=g.underlyingProxy
       if(relay!==undefined){
         requireValue(g.type!=='subnet'&&g.type!=='chain'&&validName(relay)&&!relay.includes('://')&&(names.has(relay)||index.has(relay)),'underlying-proxy 需要已启用的前置节点或策略组')
         if(index.has(relay))resolve(index.get(relay))
       }
       const selected=new Set()
       let smartIndex=-1
       let preferred=g.default
       function add(tag,explicit=false){
         const child=index.get(tag)
         if(g.type==='chain'&&child){
           requireValue(child.type==='smart','第 '+(selected.size+1)+' 跳只能引用节点或 Smart 组')
           requireValue(smartIndex<0,'每条代理链只能有一端使用 Smart，请固定另一端')
           smartIndex=selected.size
           requireValue(!smartIndex||smartIndex===g.outbounds.length-1,'Smart 只能放在入口或出口，中转请使用固定节点')
         }
         if(!explicit&&g.type==='smart'&&g.physicalOnly===true&&(child||tag==='DIRECT'))return
         if(child&&g.type==='smart')throw new Error('Smart 只能直接使用节点，不能引用其他策略组')
         const direct=tag==='DIRECT'&&g.type==='selector'&&g.allowDirect||g.type==='subnet'&&['DIRECT','REJECT'].includes(tag)
         const nestedAllowed=child&&canReference(g.type,child.type)&&!g.onDemand
         const physical=names.has(tag)||!explicit&&derived.has(tag)
         requireValue(physical||direct||nestedAllowed,'第 '+(selected.size+1)+' 个成员不存在或不允许嵌套'+(validName(tag)&&tag.length<=120&&!tag.includes('://')?' · 「'+tag+'」':'')+'，请检查已启用的节点和策略组')
         if(physical&&relay){
           const mapped=via(tag,relay)
           if(tag===g.default)preferred=mapped
           tag=mapped
         }
         if(explicit)requireValue(!selected.has(tag),'同一成员不能重复添加')
         if(child)resolve(child)
         selected.add(tag)
       }
       for(const tag of g.outbounds)add(tag,true)
       if(g.type==='chain'){
         requireValue(!g.filter&&!g.includes&&!g.externalId&&!g.includeAll&&!g.proxyScope&&selected.size>=2,'链式代理至少需要两个不同的节点，不能使用正则或自动添加成员')
         requireValue(selected.size<=64,'链式代理最多支持 64 跳')
       }else{
         const inherited=[]
         requireValue(!g.includes||(Array.isArray(g.includes)&&g.includes.length<=64),'引用组列表无效')
         for(const ref of g.includes||[]){
           requireValue(index.has(ref),'include-other-group 指定了不存在的策略组')
           const source=resolve(index.get(ref))
           for(const member of source.outbounds)inherited.push(member)
           requireValue(inherited.length<=32768,'引入的组成员过多')
         }
         if(g.includeAll||g.filter&&!g.includes&&!g.externalId)inherited.push(...(g.proxyScope?g.proxyTags:tags))
         for(const name of g.filter?filterNodes(g.filter,[...new Set(inherited)]):inherited)add(name)
         if(g.externalId){
           requireValue(Array.isArray(g.externalTags)&&g.externalTags.length>0,'外部来源已停用或没有可用节点')
           // Surge filters the unprefixed subscription names, before applying
           // a prefix. Explicit members and included groups keep their names.
           const prefix=g.externalPrefix
           const raw=g.externalTags.map(tag=>prefix&&tag.startsWith(prefix)?tag.slice(prefix.length):tag)
           const matched=g.filter?new Set(filterNodes(g.filter,raw)):null
           g.externalTags.forEach((tag,j)=>{if(!matched||matched.has(raw[j]))add(tag)})
         }
       }
       requireValue(selected.size,g.filter&&g.filter!=='.*'?'正则「'+g.filter+'」未匹配到节点，请检查正则匹配结果':'请至少选择一个节点，或检查正则匹配结果')
       if(g.type==='selector')requireValue(selected.has(preferred)||(!preferred&&(g.filter||g.includes||g.externalId||g.includeAll)),'请选择组内有效的默认节点')
       if(g.type==='urltest'||managed(g.type)){
         requireValue(Number.isInteger(g.interval)&&g.interval>=30&&g.interval<=86400,'检测间隔应为 30 至 86400 秒的整数')
         requireValue(Number.isInteger(g.tolerance)&&g.tolerance>=0&&g.tolerance<=10000,'切换容差应为 0 至 10000 毫秒的整数')
       }
       const outbounds=[...selected],weight=priority(g.priority)
       requireValue(!weight||g.type==='smart','只有 Smart 组支持节点权重')
       for(const k of ['evaluateBeforeUse','onDemand','scheduled','noAlert'])requireValue(g[k]===undefined||typeof g[k]==='boolean','首次测速和其他策略组选项应为开关')
       requireValue(!g.evaluateBeforeUse||g.type==='smart'||g.onDemand,'Smart 以外须启用按需检测')
       requireValue(!g.onDemand||['urltest','fallback','load-balance'].includes(g.type),'此策略不支持按需检测')
       requireValue(!g.scheduled||g.type==='smart','仅 Smart 支持固定周期检测')
       requireValue(g.timeoutMS===undefined||Number.isInteger(g.timeoutMS)&&g.timeoutMS>0&&g.timeoutMS<=600000&&g.onDemand,'可用性上限须为 0.001 至 600 秒')
       requireValue(!g.strategy||g.type==='load-balance'&&['persistent','random','round-robin'].includes(g.strategy),'不支持的负载均衡方式')
       const spec={tag:g.tag,type:g.type,outbounds,default:(g.type==='selector'||g.type==='subnet')&&preferred||outbounds[0],interval:g.scheduled?300:g.interval,tolerance:g.tolerance}
       Object.assign(spec,exitFields(g))
       if(smartIndex>=0){
         const smart=resolve(index.get(outbounds[smartIndex]))
         requireValue(smart.outbounds.every(n=>names.has(n)),'链内 Smart 组只能使用原始节点，不能再设置前置代理')
         const members=smart.outbounds.filter(n=>!selected.has(n))
         requireValue(members.length,'Smart 组「'+smart.tag+'」排除固定节点后没有可用候选，请调整筛选条件或更换固定节点')
         spec.smartIndex=smartIndex
         spec.smart={...smart,outbounds:members,default:members[0]}
       }
       if(subnet)spec.subnet=subnet
       if(weight)spec.priority=weight
       for(const k of ['strategy','timeoutMS','onDemand','scheduled','noAlert','evaluateBeforeUse'])if(g[k])spec[k]=g[k]
       cache.set(g,spec)
       return spec
      }finally{visiting.delete(g)}
    }
    return resolve
  }
  function expand(groups,tags,derived=new Map(),positions){
    const resolve=graph(groups,tags,derived)
    const resolved=Array.from(groups,(g,i)=>{
      try{return resolve(g)}
      catch(err){
        const line=positions?.get(g)
        throw new Error((line?'第 '+line+' 行 · ':'')+`策略组「${typeof g?.tag==='string'?g.tag:i+1}」${err.message}`)
      }
    })
    // The host's plans and the core configuration must agree on the exact
    // private tags. Resolve every group before allocating any chain names.
    const taken=new Set([...reserved,...tags,...resolved.map(g=>g.tag),...derived.keys()].map(key))
    function allocate(base){
      let name=base
      while(taken.has(key(name)))name+='_'
      taken.add(key(name))
      return name
    }
    for(const g of resolved)if(g.type==='chain'){
      if(limited(g)||limited(g.smart)){restrictedChain(g,allocate,derived);continue}
      g.steps=g.outbounds.map((n,i)=>i===g.outbounds.length-1?g.tag:allocate(g.tag+' · hop '+(i+1)))
      if(!g.smart)continue
      const i=g.smartIndex
      // Entry selection is scoped to this path. Exit selection instead
      // measures a private copy of each exit through the fixed prefix.
      g.smart.tag=g.steps[i]
      if(i){
        const detour=g.steps[i-1]
        g.smart.outbounds=g.smart.outbounds.map(source=>{
          requireValue(derived.size<5000,'前置代理派生节点超过 5000 个')
          const name=allocate(source+' (via '+detour+')')
          derived.set(name,{source,detour})
          return name
        })
        g.smart.default=g.smart.outbounds[0]
      }
    }
    return resolved
  }
  function managedPlans(resolved){
    return resolved.flatMap(g=>g.exitPlan?[g.exitPlan]:g.smart?[g.smart]:managed(g.type)||g.onDemand?[g]:[])
  }
  function plan(groups=[],tags=[]){
    return managedPlans(expand(groups,tags))
  }
  function originTags(groups=[],tags=[]){
    const derived=new Map()
    if(groups.some(g=>g.underlyingProxy!==undefined||g.type==='chain'))expand(groups,tags,derived)
    return new Map([...derived].map(([tag,info])=>[tag,info.source]))
  }

  // Read one assignment followed by comma-separated members or options.
  // Quoted commas and regex escapes must survive the round trip to the editor.
  function configFields(line){
    const fields=[]
    let left=null,value='',quote='',closed=false
    function take(){
      const text=closed?value:value.trim()
      requireValue(text.trim(),'组名、成员或参数值不能为空')
      value='';closed=false
      return text
    }
    function push(){
      fields.push({name:left,value:take()})
      left=null
    }
    for(let i=0;i<line.length;i++){
      const c=line[i],next=line[i+1]
      if(quote){
        if(c==='\\'&&next==='\\'){value+='\\\\';i++}
        else if(c==='\\'&&next===quote){value+=next;i++}
        else if(c===quote&&next===quote){value+=quote;i++}
        else if(c===quote){quote='';closed=true}
        else value+=c
        continue
      }
      if(/\s/.test(line[i-1])&&(c==='#'||c==='/'&&next==='/'||
        c===';'&&(closed||left?.toLowerCase()!=='policy-priority')))break
      if(c==='='&&left===null)left=take()
      else if(c===',')push()
      else if(closed)requireValue(/\s/.test(c),'引号结束后应使用逗号分隔')
      else if(!value&&/\s/.test(c))continue
      else if(!value&&(c==='"'||c==="'"))quote=c
      else if(c==='\\'&&next===','){value+=next;i++}
      else value+=c
    }
    requireValue(!quote,'引号未闭合')
    push()
    return fields
  }

  // External rewrites are deliberately limited to data we can validate.
  // Never execute or silently drop an unknown modifier from a subscription.
  function externalOptions(items){
    const opts={}
    for(const {name,value} of items){
      const k=name?.toLowerCase()
      if(k==='external-policy-name-prefix'){
        requireValue(!opts.externalPrefix&&validName(value.trim())&&value===value.trimStart()&&value.length<=64&&!/[=<>&"']|:\/\//.test(value),'external-policy-name-prefix 前缀无效或重复')
        opts.externalPrefix=value
      }
      if(k==='external-policy-modifier'){
        const m=/^underlying-proxy\s*=\s*([^,=]+)$/i.exec(value.trim())
        requireValue(!opts.externalRelay&&m&&validName(m[1])&&m[1].length<=120&&!m[1].includes('://'),'external-policy-modifier 目前只支持 underlying-proxy=前置策略')
        opts.externalRelay=m[1]
      }
    }
    return opts
  }
  function configGroup(line,settings={}){
    const [header,...allItems]=configFields(line)
    requireValue(header.name!==null,'请使用「组名 = 类型, 成员」格式')
    requireValue(validName(header.name)&&header.name.length<=64&&!header.name.includes('://'),'请填写 1 至 64 个字符的策略组名称')
    const kind=header.value.toLowerCase()
    const tag=configTag(header.name)
    const raw={type:kind==='relay'?'chain':kind}
    const items=allItems.filter(({name,value})=>{
      const key=({'include-exit-country':'includeExitCountries','exclude-exit-country':'excludeExitCountries'})[name?.toLowerCase()]
      if(typeof key!=='string')return true
      requireValue(!raw[key],'参数重复 · '+name)
      raw[key]=value.split(',')
      return false
    })
    const exit=exitFields(raw)
    if(kind==='subnet'||kind==='ssid')return networkGroup(tag,items,settings)
    if(kind==='chain'||kind==='relay'){
      requireValue(items.length>=2&&items.length<=64,'链式代理需要按顺序填写 2 至 64 个节点')
      const outbounds=items.map(({name,value},index)=>{
        requireValue(name===null&&validName(value)&&!value.includes('://'),'第 '+(index+1)+' 跳应填写节点名，包含等号时请加引号')
        return configTag(value)
      })
      return {tag,type:'chain',outbounds,...exit}
    }
    const type=new Map([['smart','smart'],['select','selector'],['url-test','urltest'],['fallback','fallback'],['load-balance','load-balance']]).get(kind)
    requireValue(type,'仅支持 smart、select、url-test、fallback、load-balance、chain、subnet')
    const standard=type!=='smart'&&type!=='selector'
    const g={tag,type,...exit,outbounds:[],interval:standard?600:300,tolerance:standard?100:50}
    if(standard)g.onDemand=true
    if(type==='smart'&&settings.scheduled)g.scheduled=true
    if(type==='load-balance')g.strategy='random'
    const options=new Set(),external=externalOptions(items)
    let all=false
    for(const {name,value} of items){
      requireValue(!(name??value).includes('://'),'不支持把外链当作成员')
      if(name===null){
        const member=configTag(value)
        if(type==='smart'&&settings.surgeSmart&&smartBuiltins.has(member)){
          g.outbounds.push(member)
          continue
        }
        if(member==='DIRECT'&&type==='selector'&&settings.allowDirect)g.allowDirect=true
        else requireValue(!builtins.has(member)||member==='PROXY','不支持内置策略作为成员 · '+member)
        g.outbounds.push(member)
        continue
      }
      const option=name.toLowerCase()
      requireValue(/^[a-z][a-z0-9-]*$/.test(option)&&option.length<=48,'参数名无效，含等号的节点名请加引号')
      requireValue(!options.has(option),'参数重复 · '+option)
      options.add(option)
      const flag=()=>{
        requireValue(/^(true|false)$/i.test(value),option+' 只能填 true 或 false')
        return value.toLowerCase()==='true'
      }
      if(['category','hidden','icon-url'].includes(option)){
        if(option==='hidden')flag()
        g.omittedStyle=true
      }else if(option==='include-all-proxies')all=flag()
      else if(option==='underlying-proxy'){
        requireValue(validName(value)&&!value.includes('://')&&value.length<=120,'underlying-proxy 需要有效的前置节点或组名')
        g.underlyingProxy=configTag(value)
      }else if(option==='external-policy-name-prefix'||option==='external-policy-modifier')continue
      else if(option==='policy-regex-filter')g.filter=value.trim()
      else if(option==='include-other-group'){
        g.includes=value.split(',').map(t=>configTag(t.trim()))
        requireValue(g.includes.every(validName),'引用的策略组名称无效')
      }else if(option==='policy-path'){
        const source=settings.sources?.get?.(value)
        requireValue(source?.id&&source.tags?.length,'未授权或不支持的 policy-path，请在完整配置预览时确认读取外部来源')
        requireValue(external.externalPrefix===source.externalPrefix&&external.externalRelay===source.externalRelay,'外部列表的前缀或前置代理不一致，请重新预览完整配置')
        g.externalId=source.id
        g.externalTags=source.tags.slice()
        if(source.externalPrefix)g.externalPrefix=source.externalPrefix
      }else if(option==='update-interval'){
        requireValue(/^-?\d+$/.test(value)&&(+value<0||+value>=60&&+value<=2592000),'刷新间隔为 60 至 2592000 秒，负数关闭')
        g.refreshSeconds=Math.max(0,+value)
      }else if(option==='persistent'&&type==='load-balance')g.strategy=flag()?'persistent':'random'
      else if(option==='strategy'&&type==='load-balance')g.strategy=value
      else if(option==='timeout'&&standard){
        requireValue(/^\d+(\.\d{1,3})?$/.test(value),'可用性上限按秒填写')
        g.timeoutMS=Math.round(Number(value)*1000)
      }else if(option==='no-alert'&&type!=='selector')g.noAlert=flag()
      else if(option==='policy-priority'&&type==='smart')g.priority=priority(value)
      else if(option==='evaluate-before-use'&&type!=='selector')g.evaluateBeforeUse=flag()
      else if(['interval','tolerance'].includes(option)&&type!=='selector'){
        requireValue(/^\d+$/.test(value),option+' 需要非负整数')
        g[option]=Number(value)
      }else throw new Error('不支持策略组参数 · '+option)
    }
    requireValue(!g.refreshSeconds||g.externalId,'不支持没有 policy-path 的 update-interval')
    requireValue(g.externalId||!external.externalPrefix&&!external.externalRelay,'外部改写参数需要 policy-path')
    requireValue(!g.filter||all||!options.has('include-all-proxies')||g.includes||g.externalId,'正则筛选与 include-all-proxies=false 冲突')
    requireValue(!(options.has('strategy')&&options.has('persistent')),'不可同时指定 strategy 和 persistent')
    if(all&&!g.filter)g.filter='.*'
    if(all&&(g.includes||g.externalId))g.includeAll=true
    if(all&&settings.proxySource){
      g.proxyScope=settings.proxySource.id
      g.proxyTags=settings.proxySource.tags.slice()
    }
    if(g.type==='selector')g.default=g.outbounds[0]||''
    return g
  }
  // Parse groups without mutating the workspace. Callers that import rules
  // must resolve their targets against this same merged graph and PROXY alias.
  function parseBatch(text,tags,groups=[],options={}){
    requireValue(typeof text==='string'&&new TextEncoder().encode(text).length<=4194304,'请提供 4 MiB 以内的策略组文本')
    requireValue(Array.isArray(groups),'策略组数据无效')
    nodes(tags)
    const lines=text.split(/\r\n?|\n/).map(line=>line.trim())
    const section=/^\[([^\]]+)\]\s*(?:(?:#|;|\/\/).*)?$/
    let active=!lines.some(line=>section.test(line))
    const added=[],positions=new Map()
    for(const [i,line] of lines.entries()){
      const header=section.exec(line)
      if(header){active=/^proxy\s+group$/i.test(header[1].trim());continue}
      if(!active||!line)continue
      try{
        requireValue(!/^#(?:!\s*)?(?:include|managed-config)(?:\s|=|$)/i.test(line),'不支持远程配置来源，请粘贴策略组内容')
        if(/^(?:#|;|\/\/)/.test(line))continue
        const g=configGroup(line,options);positions.set(g,i+1);added.push(g)
      }catch(err){throw new Error('第 '+(i+1)+' 行 · '+err.message)}
    }
    requireValue(added.length,'未找到策略组，请粘贴 [Proxy Group] 段或独立的策略组定义')
    const replace=options?.replaceExisting===true
    // PROXY belongs to the workspace. Rename only an explicitly declared
    // group and its local references, leaving existing groups untouched.
    const proxy=added.find(g=>g.tag==='PROXY')
    let alias=''
    if(proxy){
      requireValue(added.filter(g=>g.tag==='PROXY').length===1,'PROXY 策略组重复')
      // A translated name alone cannot establish that a previous PROXY
      // declaration owns it. Only reuse an alias marked at import time.
      const previous=replace?groups.filter(g=>g?.sourceTag==='PROXY'):[]
      requireValue(previous.length<=1,'存在多个已导入的 PROXY，请先为它们分别命名')
      if(previous.length){
        alias=previous[0].tag
        requireValue(validName(alias)&&!added.some(g=>key(g.tag)===key(alias)),'PROXY 别名与本次策略组名称冲突')
      }else{
        const all=groups.concat(added)
        const taken=new Set([...tags,...all.map(g=>g?.tag).filter(validName)].map(key))
        // A missing member must not silently become a reference to the alias.
        for(const g of all)if(Array.isArray(g?.outbounds)){
          for(const tag of g.outbounds)if(validName(tag))taken.add(key(tag))
          if(validName(g.underlyingProxy))taken.add(key(g.underlyingProxy))
        }
        for(const tag of options.detourTargets||[])taken.add(key(tag))
        const base=proxy.type==='smart'?'默认智能':'默认选择'
        alias=base
        for(let i=2;taken.has(key(alias));i++)alias=base+' ('+i+')'
      }
      proxy.tag=alias
      proxy.sourceTag='PROXY'
      for(const g of added)mapReferences(g,tag=>tag==='PROXY'?alias:tag)
    }
    // Match replacements exactly. graph() rejects case/normalization
    // collisions and verifies references from unchanged parent groups too.
    const merged=groups.slice()
    const index=new Map(groups.map((g,i)=>[g?.tag,i]))
    const seen=new Set()
    for(const g of added){
      requireValue(!seen.has(g.tag),'本次配置中有重复的策略组名称')
      seen.add(g.tag)
      if(replace&&index.has(g.tag))merged[index.get(g.tag)]=g
      else merged.push(g)
    }
    requireValue(merged.filter(g=>managed(g?.type)||g?.onDemand).length<=48,'最多使用 48 个动态组')
    for(const item of added)if(item.includes?.some(tag=>!merged.some(g=>g.tag===tag)))throw new Error('第 '+positions.get(item)+' 行 · 不支持不存在的引入组')
    // Translate imported Smart definitions only. Keep the editor and the
    // runtime graph strict, and never discard an unknown node (e.g. a typo).
    const notes=[]
    if(added.some(g=>g.omittedStyle)){
      notes.push('已忽略策略组的分类、隐藏和图标设置（category、hidden、icon-url），不会下载图标。')
      for(const g of added)delete g.omittedStyle
    }
    if(added.some(g=>g.proxyScope))notes.push('include-all-proxies 仅使用此配置的 [Proxy] 节点。')
    for(const g of added)if(g.type==='subnet'){
      notes.push('「'+g.tag+'」对新连接按网络选择出口，未命中或读不到网络条件时使用 '+g.default+'。需开启 infin 增强内核。')
      if(g.subnet.some(r=>/^(ssid|bssid|legacy):/.test(r.test)))notes.push('无线网络名称和接入点信息受系统权限限制。建议核对当前网络组命中结果。')
    }
    if(options.surgeSmart){
      const known=new Set(merged.map(g=>g.tag)),physical=new Set(tags)
      for(const g of added)if(g.type==='smart'){
        const at='第 '+positions.get(g)+' 行 · Smart「'+g.tag+'」'
        const filtered=[]
        g.outbounds=g.outbounds.filter(tag=>{
          if(tag===g.tag||physical.has(tag))return true
          if(known.has(tag)||smartBuiltins.has(tag)){
            filtered.push(tag===alias?'PROXY':tag)
            return false
          }
          return true
        })
        if(filtered.length)notes.push(at+'跳过了 '+filtered.length+' 个内置策略或嵌套组（'+filtered.slice(0,6).map(t=>t.slice(0,64)).join('、')+(filtered.length>6?'…':'')+'）。')
        if(g.includes?.length){
          g.physicalOnly=true
          notes.push(at+'只从引用的组中取节点，跳过直连与嵌套策略。')
        }
        if(g.interval!==300){
          g.interval=300
          notes.push(at+'忽略自定义 interval。开启定时检测后每 5 分钟执行一次。')
        }
        requireValue(g.outbounds.length||g.filter||g.includes?.length||g.externalId,at+'没有可用节点，请至少添加一个代理节点')
      }
    }
    const plans=managedPlans(expand(merged,tags,undefined,positions))
    requireValue(plans.length<=48,'含链内 Smart 在内，最多使用 48 个动态组')
    requireValue(plans.every(g=>g.outbounds.length<=1024),'每个动态组最多 1024 个节点')
    return {added,merged,alias,...(notes.length?{notes}: {})}
  }

  function parseConfig(text,tags,groups=[],options={}){
    return parseBatch(text,tags,groups,options).added
  }

  const proxyTypes=new Set(['socks','http','vmess','vless','shadowsocks','hysteria2','tuic','trojan','anytls','ssh','snell'])
  // A Smart selector turns into a local relay at runtime. Validate every
  // possible path before that transformation hides the dependency edges.
  function checkDetours(nodes,extra,resolved){
    const rows=nodes.concat(extra)
    if(!rows.some(n=>n.detour!==undefined))return
    const entries=new Map(rows.map(n=>[n.tag,n]))
    const smart=new Map(managedPlans(resolved).filter(g=>g.type==='smart').map(g=>[g.tag,g.outbounds.length]))
    let replicas=0
    for(const n of rows)replicas+=smart.get(n.detour)||0
    requireValue(replicas<=4096,'Smart 前置代理组合超过 4096 个，请缩小前置组或出口组的范围')
    const active=new Set(),cache=new Map(),depth=new Map()
    function visit(tag){
      if(cache.has(tag)){
        requireValue(active.size+depth.get(tag)<=64,'前置代理链嵌套过深')
        return cache.get(tag)
      }
      const row=entries.get(tag)
      requireValue(row,'underlying-proxy 的前置节点或策略组不存在或未启用')
      requireValue(!active.has(tag),'underlying-proxy 与节点或策略组存在循环引用')
      requireValue(active.size<64,'前置代理链嵌套过深')
      active.add(tag)
      // All potential exits must support the next hop's transport. A group
      // with a DIRECT/REJECT choice cannot serve as a mandatory proxy.
      let networks=3,hops=1
      if(row.type==='selector'||row.type==='urltest'){
        for(const name of row.outbounds){
          networks&=visit(name)
          hops=Math.max(hops,1+depth.get(name))
        }
      }else{
        requireValue(proxyTypes.has(row.type)||row.type==='wireguard','前置代理协议不受支持')
        if(row.network==='udp')networks=2
        else if(row.network==='tcp'||row.type==='ssh'||row.type==='http'&&!row.infin_udp||
         row.type==='socks'&&(['4','4a'].includes(row.version)||row.tls?.enabled&&!row.network))networks=1
        if(row.detour!==undefined){
          requireValue(proxyTypes.has(row.type)&&row.server&&row.server_port&&validName(row.detour)&&!row.detour.includes('://'),'此节点不能设置 underlying-proxy')
          requireValue(!row.bind_interface&&!row.bind_address&&!row.routing_mark&&!row.domain_resolver&&!row.plugin,'前置代理与节点的其他拨号选项冲突')
          const upstream=visit(row.detour)
          hops=1+depth.get(row.detour)
          const udp=row.type==='hysteria2'||row.type==='tuic'||row.transport?.type==='quic'||['masque','trust-h3'].includes(row.infin_connect)
          requireValue(upstream&(udp?2:1),'前置代理的所有候选节点均须支持 '+(udp?'UDP':'TCP'))
        }
      }
      active.delete(tag)
      cache.set(tag,networks)
      depth.set(tag,hops)
      return networks
    }
    for(const n of rows)if(n.detour!==undefined)visit(n.tag)
  }
  function build(groups=[],tags=[],nodes=[]){
    const derived=new Map(),resolved=expand(groups,tags,derived)
    const sources=new Map(nodes.map(n=>[n.tag,n]))
    const extra=resolved.flatMap(g=>{
      const {tag,type,outbounds,interval,tolerance}=g
      if(type==='chain'){
        let previous=''
        if(g.exitPlan){
          for(const {hops} of g.routes)for(const [i,name] of hops.entries()){
            const node=sources.get(name)
            requireValue(node&&(i===0&&node.type==='wireguard'||proxyTypes.has(node.type)&&node.server&&node.server_port),'受限链缺少支持的代理节点')
            requireValue(!node.detour&&!node.bind_interface&&!node.bind_address&&!node.routing_mark,'受限链的节点已设置其他拨号路径')
          }
          const {outbounds,default:choice}=g.exitPlan
          return [{type:'selector',tag,outbounds,default:choice}]
        }
        return outbounds.map((name,i)=>{
          const id=g.steps[i]
          if(i===g.smartIndex){
            for(const member of g.smart.outbounds){
              const node=sources.get(i?derived.get(member).source:member)
              requireValue(node&&!node.detour&&!node.bind_interface&&!node.bind_address&&!node.routing_mark,'Smart 候选「'+(node?.tag||member)+'」已设置其他拨号路径或不可用，请调整候选范围')
              requireValue(!i||node.type!=='wireguard','WireGuard 只能作为入口，请从 Smart 出口候选中排除')
            }
            previous=id
            return {type:'selector',tag:id,outbounds:g.smart.outbounds,default:g.smart.default}
          }
          const source=sources.get(name)
          requireValue(source&&(source.type==='wireguard'&&i===0||['socks','http','vmess','vless','shadowsocks','hysteria2','tuic','trojan','anytls','ssh','snell'].includes(source.type)&&source.server&&source.server_port),`链式代理「${tag}」缺少支持的节点配置`)
          requireValue(!source.detour&&!source.bind_interface&&!source.bind_address&&!source.routing_mark,`节点「${name}」已设置其他拨号路径，无法串联`)
          const copy={...source,tag:id}
          if(i&&i-1!==g.smartIndex){
            const prev=sources.get(outbounds[i-1])
            const udp=source.type==='hysteria2'||source.type==='tuic'||source.transport?.type==='quic'||['masque','trust-h3'].includes(source.infin_connect)
            const onlyTCP=prev.type==='ssh'||prev.type==='http'&&!prev.infin_udp||prev.network==='tcp'||(prev.type==='socks'&&['4','4a'].includes(prev.version))
            requireValue(!udp||!onlyTCP,`节点「${name}」需要前一跳支持 UDP`)
            requireValue(udp||prev.network!=='udp',`节点「${name}」需要前一跳支持 TCP`)
          }
          if(i)copy.detour=previous
          previous=id
          return copy
        })
      }
      if(type==='urltest'&&!g.onDemand){
        const out={type,tag,outbounds,url:testURL,interval:interval+'s',tolerance}
        if(interval>1800)out.idle_timeout=(interval*2)+'s'
        return [out]
      }
      return [{type:'selector',tag,outbounds,default:g.default,...(g.subnet?{infin_subnet:g.subnet}:{})}]
    })
    for(const [tag,{source,detour}] of derived){
      const node=sources.get(source)
      requireValue(node,'underlying-proxy 缺少原节点配置')
      extra.push({...node,tag,...(detour?{detour}:{})})
    }
    checkDetours(nodes,extra,resolved)
    return extra
  }

  function el(tag,cls,...children){
    const node=document.createElement(tag)
    node.className=cls
    node.append(...children)
    return node
  }
  function button(label,click,style=''){
    const b=el('button','work-btn '+style,label)
    b.type='button'
    b.addEventListener('click',click)
    return b
  }
  function field(caption,control){
    return el('label','w-field',el('span','',caption),control)
  }
  function input(name,value,type='text'){
    const i=el('input','')
    i.type=type
    i.name=name
    i.value=String(value??'')
    return i
  }
  const note=s=>el('p','w-note',s)
  function exitPicker(g={}){
    const mode=el('select',''),fields=exitFields(g),sections=[]
    const box=el('section','ig-exit',field('实测出口地区',mode))
    for(const label of ['不限制','黑名单','白名单','混合'])mode.add(new Option(label,label))
    mode.selectedIndex=(fields.includeExitCountries?2:0)+(fields.excludeExitCountries?1:0)
    let zh,en
    if(typeof Intl.DisplayNames==='function'){
      zh=new Intl.DisplayNames(['zh-Hans'],{type:'region'})
      en=new Intl.DisplayNames(['en'],{type:'region'})
    }
    for(const [i,key] of exitKeys.entries()){
      const selected=new Set(fields[key]),search=input('','', 'search'),list=el('div','ig-options'),tags=el('div','ig-tags')
      search.placeholder='搜索名称或代码，如 香港、Japan、SG'
      const panel=el('div','ig-regions',field(i?'排除地区':'允许地区',search),tags,list)
      function render(){
        const term=search.value.trim().toLowerCase()
        tags.replaceChildren(...[...selected].map(code=>button(code+' ×',()=>{selected.delete(code);render()})))
        list.replaceChildren()
        for(const code of exitCodes){
          const name=code+' '+(zh?.of(code)||'')
          if(!(name+' '+(en?.of(code)||'')).toLowerCase().includes(term))continue
          const option=button(name,()=>{
            if(selected.has(code))selected.delete(code)
            else selected.add(code)
            const scroll=list.scrollTop
            render();list.scrollTop=scroll
          })
          option.setAttribute('aria-pressed',String(selected.has(code)))
          list.append(option)
        }
        if(!list.childElementCount)list.append(note('没有匹配的地区'))
      }
      search.oninput=render
      box.append(panel)
      sections.push({key,panel,selected,render})
    }
    const info=note('按整条路径的最终出口判断，黑名单优先。ipify 会看到出口 IP。IPv4 和 IPv6 分别判断，只走合格的地址族。域名使用内核 DNS 解析。受限路径拒绝未验证的 UDP。按目标分流、出口轮换和地区库差异可能导致网站看到不同的结果。')
    box.append(info)
    mode.onchange=()=>{
      info.hidden=!mode.selectedIndex
      for(const [index,s] of sections.entries()){
        s.panel.hidden=!(mode.selectedIndex & (index?1:2))
        if(!s.panel.hidden&&!s.panel.querySelector('button'))s.render()
      }
    }
    mode.onchange()
    return {box,read(){
      const obj={type:'smart'}
      for(const s of sections)if(!s.panel.hidden)obj[s.key]=[...s.selected]
      return exitFields(obj)
    }}
  }
  function priorityField(raw,evaluateBeforeUse=false){
    const control=input('priority',raw)
    control.placeholder='Premium:0.9;Backup:1.3'
    control.spellcheck=false
    control.autocomplete='off'
    control.setAttribute('autocapitalize','off')
    const hint=note('按节点名匹配 RE2 正则。用英文分号分隔，首条命中生效。系数越小越优先，未匹配时为 1。')
    const error=el('p','w-error')
    error.setAttribute('role','alert')
    const evaluate=input('evaluateBeforeUse','1','checkbox')
    evaluate.checked=evaluateBeforeUse===true
    const box=el('div','ig-priority',field('Smart 节点权重（可选）',control),hint,error,
      el('label','w-check',evaluate,'首次选路前等待测速'),
      note('即使关闭定时测试，也会通过节点访问已确认的测速地址（默认 gstatic）。如首轮全部失败，本次连接将失败，稍后有新连接时重试。'))
    function validate(){
      error.textContent=''
      try{priority(control.value)}catch(e){error.textContent=e.message}
      control.setAttribute('aria-invalid',String(!!error.textContent))
      return !error.textContent
    }
    control.oninput=validate
    return {box,control,evaluate,validate}
  }
  const actions=(...children)=>el('div','w-actions',...children)
  function subnetEditor(g,tags,children){
    const routes=el('div','ig-net-routes')
    const select=(entries,value,key)=>{
      const input=el('select','')
      input.name=key
      for(const [tag,label] of entries)input.append(new Option(label,tag))
      if(value!=null&&value!==''){
        if(!entries.some(([k])=>k===value))input.append(new Option(value+' · 已失效',value))
        input.value=value
      }
      return input
    }
    const kinds=[['type','网络类型'],['ssid','无线网络名'],['bssid','无线接入点'],['gateway','默认网关'],['cidr','接口网段'],['interface','接口名'],['legacy','兼容条件']]
    const types=[['wifi','Wi-Fi'],['ethernet','有线网络'],['cellular','蜂窝网络'],['other','其他']]
    const hints={ssid:'例如 Home*',bssid:'例如 02:11:22:33:44:55',gateway:'例如 192.168.1.1',cidr:'例如 192.168.1.0/24',interface:'例如 eth*',legacy:'网络名、接入点或网关'}
    const choices=[...[...children.keys()].map(k=>[k,'策略组 · '+k]),...tags.map(k=>[k,k]),['DIRECT','DIRECT · 直连'],['REJECT','REJECT · 拒绝']]
    // Large subscriptions share one list of completions across all rules.
    const data=el('datalist','')
    if(choices.length>160){
      data.id='ig-net-choices'
      for(const [value,label] of choices)data.append(new Option(label,value))
    }
    function dest(value,key){
      if(!data.id)return select([['','选择出口'],...choices],value,key)
      const field=input(key,value)
      field.autocomplete='off'
      field.setAttribute('list',data.id)
      field.placeholder='搜索组或节点名称'
      return field
    }
    const fallback=dest(g.type==='subnet'?g.default:'','networkDefault')
    const entries=[]
    const more=button('添加网络条件',()=>append('',true))
    const box=el('div','ig-net',data,field('默认出口',fallback),routes,actions(more),
      note('从上到下匹配首条可用条件。网络名、接入点和接口名支持 * 与 ?。无法读取或未命中时使用默认出口。'))
    function refresh(){
      entries.forEach((e,i)=>{
        e.caption.textContent='条件 '+(i+1)
        e.up.disabled=i===0;e.down.disabled=i===entries.length-1
        e.up.setAttribute('aria-label','上移第 '+(i+1)+' 条')
        e.down.setAttribute('aria-label','下移第 '+(i+1)+' 条')
        e.remove.setAttribute('aria-label','删除第 '+(i+1)+' 条')
      })
      more.disabled=entries.length>=128
    }
    function append(rule,focus){
      if(entries.length>=128)return
      const test=typeof rule?.test==='string'?rule.test:'type:wifi'
      const kind=test.slice(0,test.indexOf(':')),v=test.slice(test.indexOf(':')+1)
      const which=select(kinds,kind,'networkKind')
      const type=select(types,kind==='type'?v:'wifi','networkType')
      const value=input('networkValue',kind==='type'?'':v)
      value.spellcheck=false;value.autocomplete='off'
      const content=field('匹配内容',type)
      function change(){
        value.placeholder=hints[which.value]||''
        content.replaceChildren(el('span','','匹配内容'),which.value==='type'?type:value)
      }
      which.onchange=change;change()
      const target=dest(rule?.target,'networkTarget')
      const caption=el('span','')
      const item={caption,which,type,value,target}
      function move(step){
        const i=entries.indexOf(item),to=i+step
        if(i<0||!entries[to])return
        entries.splice(to,0,...entries.splice(i,1))
        routes.insertBefore(item.row,entries[to+1]?.row||null)
        refresh()
        which.focus({preventScroll:true})
      }
      item.up=button('↑',()=>move(-1))
      item.down=button('↓',()=>move(1))
      item.remove=button('删除',()=>{
        const pos=entries.indexOf(item)
        if(pos<0)return
        entries.splice(pos,1);item.row.remove();refresh()
        ;(entries[pos]?.which||more).focus()
      },'danger')
      item.row=el('div','ig-net-row',el('div','w-split',caption,actions(item.up,item.down,item.remove)),
        el('div','ig-fields',field('匹配方式',which),content),field('命中后使用',target))
      entries.push(item);routes.append(item.row);refresh()
      if(focus)which.focus()
    }
    for(const r of Array.isArray(g.subnet)&&g.subnet.length?g.subnet:[null])append(r)
    return {box,build(tag){
      const rows=entries.map(({which,type,value,target})=>{
        const kind=which.value
        const text=kind==='type'?type.value:value.value.trim()
        const test=checkedSubnet(kind+':'+(kind==='bssid'?text.toLowerCase():text))
        return {test,target:target.value}
      })
      const group={type:'subnet',tag,subnet:rows,default:fallback.value,interval:300,tolerance:50}
      group.outbounds=[...new Set([group.default,...rows.map(r=>r.target)])]
      requireValue(validName(group.default),'请选择默认出口')
      requireValue(rows.every(v=>validName(v.target)),'请为每条条件选择出口')
      subnetEntries(group)
      return group
    }}
  }
  function view(groups=[],tags=[],onChange,globalProbe=false,nodeRows=[]){
    const root=el('section','igroups w-block')
    const editor=el('div','ig-editor')
    const list=el('div','ig-list')
    const add=button('添加策略组',()=>edit(-1),'primary')
    root.append(el('div','w-title',el('h2','','独立策略组'),add),
      note('从已启用的订阅中选择节点，再到「路由规则」指定这些策略组为出口。'),editor,list)
    let names
    try{
      requireValue(Array.isArray(groups),'策略组数据无效')
      names=nodes(tags)
    }catch(err){
      add.disabled=true
      list.append(el('p','ig-error',err.message))
      return root
    }
    const resolve=graph(groups,tags)
    const rows=[]
    function close(){
      editor.replaceChildren()
      for(const b of rows)b.disabled=false
      add.disabled=!tags.length
    }
    function edit(index){
      const g=index<0?{}:groups[index]||{}
      const name=input('tag',typeof g.tag==='string'?g.tag:'')
      name.maxLength=64
      name.placeholder='例如 视频'
      const type=el('select','')
      type.name='type'
      for(const [k,title] of kinds)type.append(new Option(title,k))
      type.value=kinds.has(g.type)?g.type:'selector'
      const interval=input('interval',g.interval??180,'number')
      interval.min='30';interval.max='86400'
      const tolerance=input('tolerance',g.tolerance??50,'number')
      tolerance.min='0';tolerance.max='10000'
      const weight=priorityField(g.priority,g.evaluateBeforeUse)
      const regions=exitPicker(g)
      const method=el('select','');method.name='method'
      for(const [kind,label] of [['random','随机分配'],['persistent','按主机保持出口'],['round-robin','顺序轮询']])method.append(new Option(label,kind))
      method.value=g.strategy||(g.type==='load-balance'?'round-robin':'random')
      const methodBox=field('分配方式',method)
      const sample=input('onDemand','1','checkbox');sample.checked=g.onDemand??index<0
      const wait=input('waitFirst','1','checkbox');wait.checked=!!g.evaluateBeforeUse
      const timeout=input('availableTimeout',g.timeoutMS?g.timeoutMS/1000:'','number')
      timeout.step='.001';timeout.min='0.001';timeout.max='600';timeout.placeholder='不限制'
      const testBox=el('div','ig-auto',el('label','w-check',sample,'首次使用和结果过期时按需检测'),el('label','w-check',wait,'等待首轮检测完成'),field('可用性上限（秒）',timeout),
        note('通过节点访问 gstatic 检查延迟。可用性上限用于筛选已测结果，不改变请求超时时间。'))
      const schedule=input('scheduled','1','checkbox');schedule.checked=g.scheduled??index<0
      const scheduleBox=el('label','w-check',schedule,'启动时检测本组，随后每 5 分钟复测')
      const inc=input('includeGroups',g.includes?.join(', ')||'')
      inc.placeholder='例如 香港, 台湾'
      const incBox=field('引入其他组的成员（逗号分隔）',inc)
      const relay=el('select','')
      relay.name='underlyingProxy'
      relay.append(new Option('沿用各节点的连接设置',''))
      for(const child of groups)if(child!==g)relay.append(new Option('策略组 · '+child.tag,child.tag))
      for(const tag of tags)relay.append(new Option(tag,tag))
      if(g.underlyingProxy){
        relay.value=g.underlyingProxy
        if(!relay.value){relay.append(new Option(g.underlyingProxy+' · 已失效',g.underlyingProxy));relay.value=g.underlyingProxy}
      }
      const relayBox=field('前置代理（覆盖组内节点，嵌套组不变）',relay)
      const includeAll=input('all','1','checkbox');includeAll.checked=!!g.includeAll
      const allBox=el('label','w-check',includeAll,g.proxyScope?'同时加入此配置的 [Proxy] 节点，再按正则筛选':'同时加入全部启用节点，再按正则筛选')
      const extra=el('div','ig-advanced',methodBox,testBox,scheduleBox,relayBox,incBox,allBox)
      sample.onchange=schedule.onchange=weight.evaluate.onchange=()=>sync()

      const filterBox=input('pattern',g.filter??'')
      filterBox.placeholder='例如 ^(香港|日本)|SG\\d+'
      filterBox.maxLength=128
      const filterField=field('动态选组 · 节点名称正则（可选，忽略大小写）',filterBox)
      const filtered=note('')
      const auto=el('div','ig-auto',el('div','ig-fields',field('检测间隔（秒）',interval),field('切换容差（毫秒）',tolerance)))
      const details=note('')
      const pref=el('select','')
      pref.name='default'
      const manual=field('默认节点',pref)
      const selected=new Set()
      const missing=[]
      const summary=el('span','')
      const search=input('filter','','search')
      search.placeholder='搜索可选成员'
      search.setAttribute('aria-label','搜索组成员')
      const checks=el('div','ig-checks')
      const order=el('div','ig-order')
      const warning=el('p','ig-error')
      warning.setAttribute('role','alert')
      const choices=new Map()
      const children=new Map(groups.filter((child,j)=>j!==index&&validName(child?.tag)&&canReference('selector',child.type)).map(child=>[child.tag,child.type]))
      const allowed=tag=>names.has(tag)||type.value==='selector'&&tag==='DIRECT'||canReference(type.value,children.get(tag))
      const tools=el('div','ig-tools',search,summary,actions(button('全选匹配',()=>toggleMatches(true)),button('取消匹配',()=>toggleMatches(false))))
      const net=el('div','ig-net-wrap')
      let subnet
      function sync(){
        regions.box.hidden=!['smart','chain'].includes(type.value)
        const network=type.value==='subnet'
        net.hidden=!network
        tools.hidden=checks.hidden=order.hidden=extra.hidden=network
        if(network){
          if(!subnet){subnet=subnetEditor(g,tags,children);net.append(subnet.box)}
          manual.hidden=auto.hidden=weight.box.hidden=filterField.hidden=filtered.hidden=testBox.hidden=true
          details.textContent='由增强内核为每条新连接按网络选择出口，切网不重放业务请求。'
          return
        }
        const chain=type.value==='chain'
        manual.hidden=type.value!=='selector'
        auto.hidden=chain||!manual.hidden
        weight.box.hidden=type.value!=='smart'
        scheduleBox.hidden=weight.box.hidden
        methodBox.hidden=type.value!=='load-balance'
        testBox.hidden=!['urltest','fallback','load-balance'].includes(type.value)
        timeout.disabled=wait.disabled=!sample.checked
        interval.disabled=type.value==='smart'&&schedule.checked
        incBox.hidden=allBox.hidden=relayBox.hidden=chain
        if(!scheduleBox.hidden&&schedule.checked)interval.value='300'
        auto.querySelector('label:last-child').hidden=['fallback','load-balance'].includes(type.value)
        filterField.hidden=chain
        filtered.hidden=chain
        const pattern=chain?'':filterBox.value.trim()
        let dynamic=[]
        try{
          dynamic=filterNodes(pattern,g.proxyScope?g.proxyTags:tags)
          filtered.textContent=pattern?`自动匹配 ${dynamic.length} 个。${dynamic.slice(0,4).join('、')}${dynamic.length>4?'…':''}`:'匹配结果会随订阅更新，与勾选项合并去重。支持分组、竖线、字符类和 * + ?。'
        }catch(err){filtered.textContent=err.message}
        const all=new Set([...selected,...dynamic])
        const previous=pref.options.length?pref.value:g.underlyingProxy&&g.default?.endsWith(' (via '+g.underlyingProxy+')')?g.default.slice(0,-(g.underlyingProxy.length+7)):g.default
        const opts=Array.from(all,t=>new Option(t,t))
        if(pattern||inc.value||includeAll.checked||g.externalId)opts.unshift(new Option('按顺序使用首个匹配成员',''))
        pref.replaceChildren(...opts)
        if(all.has(previous))pref.value=previous
        pref.disabled=!all.size
        summary.textContent=`已选 ${selected.size} · 共 ${all.size}`
        details.textContent=chain?'按连接顺序添加节点，可在入口或出口选一个 Smart 组。Smart 会排除链内固定节点。':managed(type.value)?'由 infin 为新连接选择出口。单独导出 JSON 时仅保留手动选择器。':manual.hidden?'运行时将通过选中的节点定期访问 '+testURL+'，按延迟自动选择出口。':'手动选择可引用 Smart、URLTest 或其他手动选择组。'
        if(type.value==='smart'||!testBox.hidden){
          if(type.value==='smart'&&schedule.checked)details.textContent+=weight.evaluate.checked?' 启动时预热，首次使用会等待首轮检测完成。':' 本组独立定时检测已开启。'
          else if(!testBox.hidden&&sample.checked)details.textContent='首次使用时检测，结果到期后等新连接再检测。'
          else if(type.value!=='urltest')details.textContent+=globalProbe?' PROXY 高级设置已开启定时检测。':' 不定时检测。'
        }
        if(type.value==='fallback')details.textContent+=' 优先使用靠前的可用节点，正则匹配项排在勾选项之后。'
        order.replaceChildren()
        if(chain||type.value==='fallback'){
          const sequence=[...selected]
          sequence.forEach((tag,i)=>{
            function move(step){
              const b=button(step<0?'↑':'↓',()=>{
                sequence.splice(i+step,0,...sequence.splice(i,1))
                selected.clear()
                sequence.forEach(n=>selected.add(n))
                sync()
              })
              b.disabled=!sequence[i+step]
              b.setAttribute('aria-label',(step<0?'上移':'下移')+tag)
              return b
            }
            order.append(el('div','w-split',el('div','w-grow',(i+1)+' · '+tag),actions(move(-1),move(1))))
          })
        }
      }
      function visible(name){return allowed(name)&&key(name).includes(key(search.value))}
      function filter(){
        let shown=0
        for(const [name,box] of choices){
          box.parentNode.hidden=!visible(name)
          if(!box.parentNode.hidden)shown++
        }
        empty.hidden=!!shown
      }
      function toggleMatches(check){
        for(const [name,box] of choices)if(visible(name)){
          box.checked=check
          if(check)selected.add(name)
          else selected.delete(name)
        }
        sync()
      }
      for(const tag of new Set([...tags,...children.keys(),'DIRECT'])){
        const box=input('member',tag,'checkbox')
        box.onchange=()=>{
          if(box.checked)selected.add(tag)
          else selected.delete(tag)
          sync()
        }
        choices.set(tag,box)
        checks.append(el('label','w-check',box,el('span','',tag==='DIRECT'?'DIRECT · 直连':names.has(tag)?tag:'策略组 · '+tag)))
      }
      for(const tag of Array.isArray(g.outbounds)?g.outbounds:[]){
        if(g.type==='subnet'&&['DIRECT','REJECT'].includes(tag))continue
        if(!allowed(tag)||!choices.has(tag)){missing.push(tag);continue}
        choices.get(tag).checked=true
        selected.add(tag)
      }
      const empty=note(tags.length?'未找到匹配成员':'请先启用订阅或添加节点')
      checks.append(empty)
      search.oninput=filter
      type.onchange=()=>{
        for(const tag of selected)if(!allowed(tag)){
          choices.get(tag).checked=false
          selected.delete(tag)
        }
        filter()
        sync()
      }
      filterBox.oninput=sync
      filter()
      sync()
      const save=()=>{
        if(type.value==='smart'&&!weight.validate()){weight.control.focus();return}
        let item
        const tag=configTag(name.value.trim())
        if(type.value==='subnet'){
          try{item=subnet.build(tag)}catch(err){warning.textContent=err.message;return}
        }else{
          item={type:type.value,tag,outbounds:[...selected],default:pref.value,filter:type.value==='chain'?'':filterBox.value.trim(),
            interval:auto.hidden?180:interval.valueAsNumber,tolerance:auto.hidden||['fallback','load-balance'].includes(type.value)?50:tolerance.valueAsNumber}
          if(item.outbounds.includes('DIRECT')&&type.value==='selector')item.allowDirect=true
          if(type.value!=='chain'){
            if(relay.value)item.underlyingProxy=relay.value
            const refs=inc.value.split(',').map(t=>configTag(t.trim())).filter(Boolean)
            if(refs.length)item.includes=refs
            if(includeAll.checked)item.includeAll=true
            if(g.proxyScope){item.proxyScope=g.proxyScope;item.proxyTags=g.proxyTags}
            if(g.externalId){
              item.externalId=g.externalId;item.externalTags=g.externalTags
              if(g.refreshSeconds)item.refreshSeconds=g.refreshSeconds
              if(g.externalPrefix)item.externalPrefix=g.externalPrefix
            }
            if(g.physicalOnly&&item.type==='smart')item.physicalOnly=true
          }
          if(type.value==='load-balance')item.strategy=method.value
          if(!testBox.hidden&&sample.checked){
            item.onDemand=true
            if(wait.checked)item.evaluateBeforeUse=true
            if(timeout.value)item.timeoutMS=Math.round(timeout.valueAsNumber*1000)
          }
          if(type.value==='smart'&&schedule.checked)item.scheduled=true
          if(g.noAlert&&type.value!=='selector')item.noAlert=true
          if(type.value==='smart'&&weight.control.value.trim())item.priority=weight.control.value.trim()
          if(type.value==='smart'&&weight.evaluate.checked)item.evaluateBeforeUse=true
        }
        if(g.underlyingProxy&&!item.underlyingProxy&&!confirm('这将取消组级前置代理。确认改用各节点自己的连接设置吗？'))return
        if(g.sourceTag==='PROXY'&&item.tag===g.tag)item.sourceTag='PROXY'
        const next=groups.slice()
        if(index<0)next.push(item)
        else{
          next[index]=item
          if(g.tag!==item.tag&&(groups.some(parent=>parent.underlyingProxy===g.tag)||nodeRows.some(n=>n.detour===g.tag))){
            warning.textContent='其他组或节点将它用作前置代理。请先更新引用，再修改名称。'
            return
          }
          if(g.tag!==item.tag)for(let j=0;j<next.length;j++){
            const parent=next[j]
            if(index!==j&&(parent.outbounds.includes(g.tag)||parent.includes?.includes(g.tag))){
              next[j]={...parent,...(parent.subnet?{subnet:parent.subnet.map(r=>r.target===g.tag?{...r,target:item.tag}:r)}:{}),...(parent.includes?{includes:parent.includes.map(t=>t===g.tag?item.tag:t)}:{}),outbounds:parent.outbounds.map(t=>t===g.tag?item.tag:t),default:parent.default===g.tag?item.tag:parent.default}
            }
          }
        }
        try{
          if(!regions.box.hidden)Object.assign(item,regions.read())
          else if(limited(g)&&!confirm('此类型无法执行出口限制。确认移除地区限制吗？'))return
          requireValue(!next.some(parent=>parent!==item&&parent.outbounds.includes(item.tag)&&!canReference(parent.type,item.type)),'其他组正在引用它，请先取消嵌套')
          if(nodeRows.length)build(next,tags,nodeRows)
          else expand(next,tags)
        }catch(err){warning.textContent=err.message;return}
        onChange(next)
      }
      editor.replaceChildren(el('div','ig-fields',field('策略组名称',name),field('选择方式',type)),details,filterField,filtered,
        tools,checks,order,net)
      if(missing.length)editor.append(el('p','ig-error',`有 ${missing.length} 个失效成员，保存时会移除。`,missing.slice(0,4).filter(t=>typeof t==='string').join('、')))
      if(index>=0)editor.append(note('改名后请检查引用原组名的路由规则。'))
      editor.append(manual,auto,weight.box,regions.box,extra,warning,actions(button('取消',close),button('保存策略组',save,'primary')))
      for(const b of rows)b.disabled=true
      add.disabled=true
      name.focus()
    }
    if(!groups.length)list.append(note(tags.length?'暂未添加独立策略组。':'请先在「代理节点」添加节点或启用订阅。'))
    for(const [i,g] of groups.entries()){
      const title=typeof g?.tag==='string'&&g.tag?g.tag:`策略组 ${i+1}`
      const info=el('div','w-grow',el('b','',title))
      try{

        const out=resolve(g)
        if(g.underlyingProxy)info.append(el('small','','前置代理 · '+g.underlyingProxy))
        const desc=kinds.get(out.type)+(out.type==='subnet'?' · '+out.subnet.length+' 条条件 · 默认 '+out.default:out.type==='selector'?' · '+out.default:out.type==='chain'?' · '+out.outbounds.join(' → '):(out.onDemand?' · 按需检测，结果保留 '+out.interval+' 秒':out.scheduled?' · 每 5 分钟检测':globalProbe||out.type==='urltest'?' · 每 '+out.interval+' 秒检测':' · 无定时检测'))
        info.append(el('small','',`${out.outbounds.length} 个成员 · ${desc}${g.filter?' · 正则 '+g.filter:''}${out.evaluateBeforeUse?' · 首次测速':''}`))
      }catch(err){info.append(el('small','ig-error',err.message))}
      const change=button('编辑',()=>edit(i))
      const del=button('删除',()=>{
        if(groups.some(parent=>parent.underlyingProxy===title)||nodeRows.some(n=>n.detour===title)){
          alert('其他组或节点将它用作前置代理。请先更新引用，再删除此组。')
          return
        }
        if(confirm(`删除策略组「${title}」？请同步调整引用它的路由规则。不会删除节点。`))onChange(groups.filter((v,j)=>i!==j))
      },'danger')
      rows.push(change,del)
      const row=el('div','w-split',info,actions(change,del))
      row.dataset.policy=title
      list.append(row)
    }
    close()
    return root
  }
  globalThis.InfinGroups=Object.freeze({build,view,plan,originTags,exitFields,limited,exitPicker,exitCodes,subnetEntries,subnetLabel,configFields,externalOptions,filterNodes,regexMembers,regexTargets,parseConfig,parseBatch,priority,priorityField,configTag,globalTag,mapReferences})
})()



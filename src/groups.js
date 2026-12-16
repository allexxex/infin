
;(() => {
  'use strict'
  const builtins=new Set(['PROXY','DIRECT','REJECT','AUTO','GLOBAL','MATCH','BLOCK'])
  const reserved=[...builtins,'REJECT-DROP','REJECT-TINYGIF','PASS','COMPATIBLE','__PROTO__','PROTOTYPE','CONSTRUCTOR']
  const key=s=>s.trim().normalize('NFKC').toUpperCase()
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

  const kinds=new Map([['selector','手动选择'],['urltest','自动优选 · URLTest'],['fallback','故障转移 · Fallback'],['load-balance','负载均衡 · Load Balance'],['smart','智能优选 · Smart'],['chain','链式代理']])
  const nested=t=>t==='selector'||t==='urltest'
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

  function graph(groups,tags){
    requireValue(Array.isArray(groups),'策略组数据无效')
    const names=nodes(tags),index=new Map(),counts=new Map()
    const occupied=new Set([...reserved,...tags.map(key)])
    for(const g of groups)if(validName(g?.tag)){
      counts.set(key(g.tag),(counts.get(key(g.tag))||0)+1)
      index.set(g.tag,g)
    }
    function resolve(g){
      requireValue(g&&validName(g.tag)&&g.tag.length<=64,'请填写 1 至 64 个字符的策略组名称')
      requireValue(!occupied.has(key(g.tag))&&counts.get(key(g.tag))===1,'名称已被节点、其他策略组或系统占用')
      requireValue(kinds.has(g.type)&&Array.isArray(g.outbounds),'策略组类型或成员无效')
      const selected=new Set()
      for(const tag of g.outbounds){
        const child=index.get(tag)
        requireValue(names.has(tag)||(nested(g.type)&&child&&nested(child.type)),'有成员已失效或不允许嵌套，请重新选择')
        requireValue(!selected.has(tag),'同一成员不能重复添加')
        selected.add(tag)
      }
      if(g.type==='chain'){
        requireValue(!g.filter&&selected.size>=2,'链式代理至少需要两个不同的节点，不能使用正则')
      }else for(const tag of filterNodes(g.filter,tags))selected.add(tag)
      requireValue(selected.size,'请至少选择一个节点，或检查正则匹配结果')
      if(g.type==='selector')requireValue(selected.has(g.default)||(g.filter&&!g.default),'请选择组内有效的默认节点')
      if(g.type==='urltest'||managed(g.type)){
        requireValue(Number.isInteger(g.interval)&&g.interval>=30&&g.interval<=86400,'检测间隔应为 30 至 86400 秒的整数')
        requireValue(Number.isInteger(g.tolerance)&&g.tolerance>=0&&g.tolerance<=10000,'切换容差应为 0 至 10000 毫秒的整数')
      }
      const outbounds=[...selected]
      const weight=priority(g.priority)
      requireValue(g.evaluateBeforeUse===undefined||typeof g.evaluateBeforeUse==='boolean','首次测速选项应为开关')
      requireValue(!g.evaluateBeforeUse||g.type==='smart','仅 Smart 支持首次使用前测速')
      requireValue(!weight||g.type==='smart','只有 Smart 组支持节点权重')
      return {tag:g.tag,type:g.type,outbounds,default:g.type==='selector'&&g.default||outbounds[0],interval:g.interval,tolerance:g.tolerance,...(weight?{priority:weight}:{}),...(g.evaluateBeforeUse?{evaluateBeforeUse:true}:{})}
    }
    const visited=new Set()
    function visit(g,path=new Set()){
      if(visited.has(g))return
      requireValue(!path.has(g),'存在循环引用，请取消相互嵌套')
      requireValue(path.size<64,'策略组嵌套过深')
      path.add(g)
      for(const name of g.outbounds)if(index.has(name))visit(index.get(name),path)
      path.delete(g)
      visited.add(g)
    }
    return g=>{const rule=resolve(g);visit(g);return rule}
  }
  function expand(groups,tags){
    const resolve=graph(groups,tags)
    return Array.from(groups,(g,i)=>{
      try{return resolve(g)}
      catch(err){throw new Error(`策略组「${typeof g?.tag==='string'?g.tag:i+1}」${err.message}`)}
    })
  }
  function plan(groups=[],tags=[]){
    return expand(groups,tags).filter(g=>managed(g.type))
  }
  function build(groups=[],tags=[],nodes=[]){
    const resolved=expand(groups,tags)
    const sources=new Map(nodes.map(n=>[n.tag,n]))
    const occupied=new Set([...reserved,...tags.map(key),...resolved.map(g=>key(g.tag))])
    return resolved.flatMap(g=>{
      const {tag,type,outbounds,interval,tolerance}=g
      if(type==='chain'){
        let previous=''
        return outbounds.map((name,i)=>{
          const source=sources.get(name)
          requireValue(source&&['socks','http','vmess','vless','shadowsocks','hysteria2','tuic','trojan'].includes(source.type)&&source.server&&source.server_port,`链式代理「${tag}」缺少支持的节点配置`)
          requireValue(!source.detour&&!source.bind_interface&&!source.bind_address&&!source.routing_mark,`节点「${name}」已设置其他拨号路径，无法串联`)
          let id=tag
          if(i<outbounds.length-1){
            id=`${tag} · hop ${i+1}`
            while(occupied.has(key(id)))id+='_'
            occupied.add(key(id))
          }
          const copy={...source,tag:id}
          if(i){
            const prev=sources.get(outbounds[i-1])
            const udp=source.type==='hysteria2'||source.type==='tuic'||source.transport?.type==='quic'
            const onlyTCP=prev.type==='http'||prev.network==='tcp'||(prev.type==='socks'&&['4','4a'].includes(prev.version))
            requireValue(!udp||!onlyTCP,`节点「${name}」需要前一跳支持 UDP`)
            requireValue(udp||prev.network!=='udp',`节点「${name}」需要前一跳支持 TCP`)
            copy.detour=previous
          }
          previous=id
          return copy
        })
      }
      if(type==='urltest'){
        const out={type,tag,outbounds,url:testURL,interval:interval+'s',tolerance}
        if(interval>1800)out.idle_timeout=(interval*2)+'s'
        return [out]
      }
      return [{type:'selector',tag,outbounds,default:g.default}]
    })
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
      note('即使关闭定时测试，也会通过节点访问 gstatic。如首轮全部失败，本次连接将失败，稍后有新连接时重试。'))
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
  function view(groups=[],tags=[],onChange){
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
      const allowed=tag=>names.has(tag)||nested(type.value)
      function sync(){
        const chain=type.value==='chain'
        manual.hidden=type.value!=='selector'
        auto.hidden=chain||!manual.hidden
        weight.box.hidden=type.value!=='smart'
        auto.querySelector('label:last-child').hidden=['fallback','load-balance'].includes(type.value)
        filterField.hidden=chain
        filtered.hidden=chain
        const pattern=chain?'':filterBox.value.trim()
        let dynamic=[]
        try{
          dynamic=filterNodes(pattern,tags)
          filtered.textContent=pattern?`自动匹配 ${dynamic.length} 个。${dynamic.slice(0,4).join('、')}${dynamic.length>4?'…':''}`:'匹配结果会随订阅更新，与勾选项合并去重。支持分组、竖线、字符类和 * + ?。'
        }catch(err){filtered.textContent=err.message}
        const all=new Set([...selected,...dynamic])
        const previous=pref.options.length?pref.value:g.default
        const opts=Array.from(all,t=>new Option(t,t))
        if(pattern)opts.unshift(new Option('按顺序使用首个匹配成员',''))
        pref.replaceChildren(...opts)
        if(all.has(previous))pref.value=previous
        pref.disabled=!all.size
        summary.textContent=`已选 ${selected.size} · 共 ${all.size}`
        details.textContent=chain?'按连接顺序添加节点，第一跳连接下一跳，最后一跳访问目标。':managed(type.value)?'由 infin 为新连接选择出口。定时探测跟随上方开关，单独导出的 sing-box JSON 仅保留手动选择器。':manual.hidden?'运行时将通过选中的节点定期访问 '+testURL+'，按延迟自动选择出口。':'手动选择与 URLTest 可互相嵌套。其他类型只能选择节点。'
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
      const children=groups.filter((child,j)=>j!==index&&nested(child?.type)&&validName(child.tag)).map(child=>child.tag)
      for(const tag of new Set([...tags,...children])){
        const box=input('member',tag,'checkbox')
        box.onchange=()=>{
          if(box.checked)selected.add(tag)
          else selected.delete(tag)
          sync()
        }
        choices.set(tag,box)
        checks.append(el('label','w-check',box,el('span','',names.has(tag)?tag:'策略组 · '+tag)))
      }
      for(const tag of Array.isArray(g.outbounds)?g.outbounds:[]){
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
        const item={type:type.value,tag:name.value.trim(),outbounds:[...selected],default:pref.value,filter:type.value==='chain'?'':filterBox.value.trim(),
          interval:auto.hidden?180:interval.valueAsNumber,tolerance:auto.hidden||['fallback','load-balance'].includes(type.value)?50:tolerance.valueAsNumber}
        if(type.value==='smart'&&weight.control.value.trim())item.priority=weight.control.value.trim()
        if(type.value==='smart'&&weight.evaluate.checked)item.evaluateBeforeUse=true
        const next=groups.slice()
        if(index<0)next.push(item)
        else{
          next[index]=item
          if(g.tag!==item.tag)for(let j=0;j<next.length;j++){
            const parent=next[j]
            if(index!==j&&nested(parent.type)&&parent.outbounds.includes(g.tag)){
              next[j]={...parent,outbounds:parent.outbounds.map(t=>t===g.tag?item.tag:t),default:parent.default===g.tag?item.tag:parent.default}
            }
          }
        }
        try{
          requireValue(nested(item.type)||!next.some((parent,j)=>j!==index&&parent.outbounds.includes(item.tag)),'其他组正在引用它，请先取消嵌套')
          graph(next,tags)(item)
        }catch(err){warning.textContent=err.message;return}
        onChange(next)
      }
      editor.replaceChildren(el('div','ig-fields',field('策略组名称',name),field('选择方式',type)),details,filterField,filtered,
        el('div','ig-tools',search,summary,actions(button('全选匹配',()=>toggleMatches(true)),button('取消匹配',()=>toggleMatches(false)))),checks,order)
      if(missing.length)editor.append(el('p','ig-error',`有 ${missing.length} 个失效成员，保存时会移除。`,missing.slice(0,4).filter(t=>typeof t==='string').join('、')))
      if(index>=0)editor.append(note('改名后请检查引用原组名的路由规则。'))
      editor.append(manual,auto,weight.box,warning,actions(button('取消',close),button('保存策略组',save,'primary')))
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
        const desc=kinds.get(out.type)+(out.type==='selector'?' · '+out.default:out.type==='chain'?' · '+out.outbounds.join(' → '):` · ${g.interval} 秒`)
        info.append(el('small','',`${out.outbounds.length} 个成员 · ${desc}${g.filter?' · 正则 '+g.filter:''}${out.evaluateBeforeUse?' · 首次测速':''}`))
      }catch(err){info.append(el('small','ig-error',err.message))}
      const change=button('编辑',()=>edit(i))
      const del=button('删除',()=>{
        if(confirm(`删除策略组「${title}」？请同步调整引用它的路由规则。不会删除节点。`))onChange(groups.filter((v,j)=>i!==j))
      },'danger')
      rows.push(change,del)
      list.append(el('div','w-split',info,actions(change,del)))
    }
    close()
    return root
  }
  globalThis.InfinGroups=Object.freeze({build,view,plan,priority,priorityField})
})()



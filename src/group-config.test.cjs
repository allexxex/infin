// Offline parser and runtime checks. Run with node --test src/group-config.test.cjs.
const test=require('node:test')
const assert=require('node:assert/strict')
require('./groups.js')
const {parseConfig,parseBatch,plan,build}=globalThis.InfinGroups
const tags=['节点A','节点B','香港, 1','JP-10']

test('Global is a policy identifier, separate from the runtime GLOBAL selector',()=>{
  const groups=parseConfig('Entry = select, GLOBAL, 节点B\nglobal = smart, include-all-proxies=true\nShared = select, include-other-group=gLoBaL',tags)
  assert.deepEqual(groups.map(g=>g.tag),['Entry','Global','Shared'])
  assert.equal(groups[0].default,'Global')
  assert.equal(groups[0].outbounds[0],'Global')
  assert.deepEqual(groups[2].includes,['Global'])
  assert.equal(globalThis.InfinGroups.globalTag([{tag:'全局'},...groups]),'Global')
  assert.throws(()=>parseConfig('Global = select, 节点A\nGLOBAL = select, 节点B',tags),/重复/)
  assert.throws(()=>parseConfig('Global = select, 节点A',[...tags,'global']),/占用/)
  for(const name of ['Direct','ＲＥＪＥＣＴ','ＧＬＯＢＡＬ','auto','Match'])
    assert.throws(()=>parseConfig(name+' = select, 节点A',tags),/占用/)
  assert.throws(()=>parseConfig('Entry = select, GLOBAL',tags),/不存在/)
})

test('only Proxy Group sections are read, including forward references and comments',()=>{
  const groups=parseConfig([
    '\ufeff#!MANAGED-CONFIG https://source.invalid/private',
    '[General]','dns-server = system',
    '[Proxy]','远端 = trojan, server.invalid, 443, password=secret',
    '[Proxy Group] # 本地策略','; 一行注释','站点 = select, 加速, 节点A // 默认加速',
    '[Rule]','DOMAIN-SUFFIX,example.invalid,站点',
    '[proxy group]','加速 = smart, 节点A, 节点B, policy-priority="A:0.9;B:1.2", evaluate-before-use=true',
    '[Script]','bad = script-path=https://example.invalid/private'
  ].join('\r\n'),tags)
  assert.deepEqual(groups.map(g=>g.tag),['站点','加速'])
  const runtime=build(groups,tags)
  assert.deepEqual(runtime[0],{type:'selector',tag:'站点',outbounds:['加速','节点A'],default:'加速'})
  assert.deepEqual(runtime[1],{type:'selector',tag:'加速',outbounds:['节点A','节点B'],default:'节点A'})
  const [smart]=plan(groups,tags)
  assert.equal(smart.priority,'A:0.9;B:1.2')
  assert.equal(smart.evaluateBeforeUse,true)
  assert.doesNotMatch(JSON.stringify(groups),/secret|\.invalid|远端|script-path/)
  assert.throws(()=>parseConfig('[Proxy]\n远端 = smart, 节点A\n[Rule]\nFINAL,DIRECT',tags),/Proxy Group/)
})

test('dynamic groups expand on each build without storing subscription members',()=>{
  const groups=parseConfig(String.raw`Smart = smart, include-all-proxies=true
日本 = smart, include-all-proxies=true, policy-regex-filter="(?i)^JP-\d+$", interval=300, tolerance=0
手动 = select, policy-regex-filter=^节点
候选 = smart, 节点B, policy-regex-filter="^节点", evaluate-before-use=false`,tags)
  assert.equal(groups[0].filter,'.*')
  assert.deepEqual(groups[0].outbounds,[])
  assert.deepEqual(plan(groups,tags)[0].outbounds,tags)
  const updated=['节点C','jp-20','节点B','JP-10','香港']
  const [all,japan,candidates]=plan(groups,updated)
  assert.deepEqual(all.outbounds,updated)
  assert.deepEqual(japan.outbounds,['jp-20','JP-10'])
  assert.equal(japan.interval,300)
  assert.equal(japan.tolerance,0)
  assert.equal(build(groups,updated)[2].default,'节点C')
  assert.deepEqual(candidates.outbounds,['节点B','节点C'])
  assert.equal(candidates.evaluateBeforeUse,undefined)
  assert.throws(()=>build(groups,['节点B']),/日本/)
})

test('quoted names, punctuation and RE2 escapes survive parsing',()=>{
  const config=String.raw`"组, 1" = smart, "香港, 1", "A = B", "A # 1", "双""引号", policy-priority="^JP-\d{1,3}$:0.9;香港, 1:1.2"
站点 = select, '组, 1', 香港\, 1 ; 备注`
  const names=[...tags,'A = B','A # 1','双"引号']
  const groups=parseConfig(config,names)
  assert.deepEqual(groups[0].outbounds,['香港, 1','A = B','A # 1','双"引号'])
  assert.equal(groups[0].priority,String.raw`^JP-\d{1,3}$:0.9;香港, 1:1.2`)
  assert.deepEqual(build(groups,names)[1].outbounds,['组, 1','香港, 1'])
})

test('the reserved PROXY declaration gets a free alias and only local references change',()=>{
  const existing=parseConfig('默认选择 = smart, 节点A',tags)
  const original=structuredClone(existing)
  const names=[...tags,'默认选择 (2)']
  const added=parseConfig('[Proxy Group]\nPROXY = select, Smart, 节点A\nSmart = smart, include-all-proxies=true\n嵌套 = select, PROXY, 默认选择',names,existing)
  assert.deepEqual(added.map(g=>g.tag),['默认选择 (3)','Smart','嵌套'])
  assert.equal(added[0].default,'Smart')
  assert.equal(added[2].default,'默认选择 (3)')
  assert.deepEqual(added[2].outbounds,['默认选择 (3)','默认选择'])
  assert.deepEqual(existing,original)
  const smart=parseConfig('PROXY = smart, 节点A\n默认智能 = select, PROXY',tags)
  assert.equal(smart[0].tag,'默认智能 (2)')
  assert.equal(smart[1].default,'默认智能 (2)')
  assert.throws(()=>parseConfig('PROXY = smart, 节点A\nPROXY = select, 节点B',tags),/重复/)
  assert.throws(()=>parseConfig('站点 = select, PROXY',tags))
  assert.throws(()=>parseConfig('PROXY = smart, 节点A\n站点 = select, 默认智能',tags),/成员不存在/)
})

test('batch replacement is opt-in, stable, and validates the new graph without changing the old one',()=>{
  const old=parseConfig('出口 = select, Smart, 节点A\nSmart = smart, 节点A\n保留 = smart, 节点B',tags)
  const snapshot=structuredClone(old)
  const config='[Proxy Group]\n新增 = select, Smart\nSmart = smart, 节点B\n[Rule]\nFINAL,Smart'
  const options={replaceExisting:true}
  assert.throws(()=>parseConfig(config,tags,old),/占用/)
  const batch=parseBatch(config,tags,old,options)
  assert.equal(batch.alias,'')
  assert.deepEqual(batch.added.map(g=>g.tag),['新增','Smart'])
  assert.deepEqual(parseConfig(config,tags,old,options),batch.added)
  assert.deepEqual(batch.merged.map(g=>g.tag),['出口','Smart','保留','新增'])
  assert.deepEqual(batch.merged[1].outbounds,['节点B'])
  assert.deepEqual(parseBatch(config,tags,batch.merged,options),batch)
  assert.throws(()=>parseBatch('Smart = select, 出口',tags,old,options),/循环/)
  assert.throws(()=>parseBatch('Smart = smart, 节点A\nSmart = smart, 节点B',tags,old,options),/重复/)
  assert.throws(()=>parseBatch('sMart = smart, 节点A',tags,old,options),/占用/)
  assert.throws(()=>parseBatch('ＳＭＡＲＴ = smart, 节点B',tags,old,options),/占用/)
  assert.throws(()=>parseBatch('Smart = smart, 不存在',tags,old,options),/成员不存在/)
  assert.deepEqual(old,snapshot)
})

test('an imported PROXY retains its own alias across saves, never claiming a user-named group',()=>{
  const old=parseConfig('默认智能 = smart, 节点B',tags)
  const options={replaceExisting:true}
  const config='[Proxy Group]\nPROXY = smart, 节点A\n出口 = select, PROXY\n[Rule]\nFINAL,PROXY'
  const first=parseBatch(config,tags,old,options)
  assert.equal(first.alias,'默认智能 (2)')
  const restored=JSON.parse(JSON.stringify(first.merged))
  const next=parseBatch(config.replace('节点A','节点B'),tags,restored,options)
  assert.equal(next.alias,first.alias)
  assert.equal(next.merged.length,3)
  assert.deepEqual(next.merged[0],old[0])
  assert.equal(next.merged[2].default,next.alias)
  assert.deepEqual(next.merged[1].outbounds,['节点B'])
  assert.deepEqual(restored,first.merged)
  assert.equal(Object.hasOwn(plan(next.merged,tags)[1],'sourceTag'),false)
  assert.equal(Object.hasOwn(build(next.merged,tags)[1],'sourceTag'),false)
  assert.throws(()=>parseBatch('PROXY = smart, 节点B\n默认智能 (2) = select, 节点A',tags,restored,options),/冲突/)
  const twice=parseBatch('PROXY = smart, 节点B',tags,restored).merged
  assert.throws(()=>parseBatch(config,tags,twice,options),/多个已导入/)
})

test('the dynamic group limit applies after replacements, including retained groups',()=>{
  const old=parseConfig(Array.from({length:48},(_,i)=>'组'+i+' = smart, 节点A').join('\n'),tags)
  const options={replaceExisting:true}
  const batch=parseBatch('组2 = smart, 节点B',tags,old,options)
  assert.equal(batch.merged.length,48)
  assert.throws(()=>parseBatch('组2 = smart, 节点B\n组48 = smart, 节点B',tags,old,options),/48/)
})

test('only manual selectors may reference Smart, and Smart accepts nodes only',()=>{
  const groups=parseConfig('Smart = smart, 节点A\n手动 = select, Smart',tags)
  assert.deepEqual(plan(groups,tags).map(g=>g.tag),['Smart'])
  for(const type of ['urltest','fallback','load-balance','smart','chain']){
    const invalid={tag:'不允许',type,outbounds:['Smart','节点B'],interval:180,tolerance:50}
    assert.throws(()=>build([...groups,invalid],tags),/嵌套|Smart/)
  }
  for(const child of ['Smart','手动']){
    assert.throws(()=>parseConfig('另一组 = smart, '+child,tags,groups),/Smart/)
  }
  assert.throws(()=>parseConfig('a = select, b\nb = select, a',tags),/循环/)
  assert.throws(()=>parseConfig('ＳＭＡＲＴ = select, 节点B',tags,groups),/占用/)
})

test('unsupported sources or options reject the whole fragment without exposing values',()=>{
  for(const option of [
    'policy-path=https://source.invalid/secret','include-other-group=secret',
    'url=https://target.invalid/secret','test-url=https://test.invalid/secret',
    'update-interval=1000','unknown=true','https://example.invalid/secret','https://example.invalid/?key=secret'
  ]){
    assert.throws(()=>parseConfig('正常 = smart, 节点A\n有误 = smart, 节点B, '+option,tags),
      e=>/第 2 行.*不支持/.test(e.message)&&!/secret|\.invalid/.test(e.message))
  }
  assert.throws(()=>parseConfig('[Proxy Group]\n#!include https://source.invalid/secret\n智能 = smart, 节点A',tags),/不支持/)
  assert.throws(()=>parseConfig('组 = unknown-test, 节点A, interval=60',tags),/仅支持/)
  assert.equal(plan(parseConfig('组 = url-test, 节点A, interval=60',tags),tags)[0].type,'urltest')
})

test('malformed definitions never silently drop members, options or network behavior',()=>{
  const existing=parseConfig('保留 = smart, 节点B',tags)
  const original=structuredClone(existing)
  for(const line of [
    '缺少等号','组 = smart','组 = smart, 缺失','组 = select, 节点A, DIRECT',
    '组 = select, 节点A,','组 = smart, 节点A, 节点A','组 = smart, "节点A',
    '组 = smart, "节点A"剩余','组 = smart, include-all-proxies=yes',
    '组 = smart, include-all-proxies=true, INCLUDE-ALL-PROXIES=false',
    '组 = smart, include-all-proxies=false, policy-regex-filter=JP',
    '组 = smart, policy-regex-filter=','组 = smart, policy-regex-filter="(?=A)"',
    '组 = smart, 节点A, policy-priority="A:0"','组 = smart, 节点A, evaluate-before-use=1',
    '组 = select, 节点A, evaluate-before-use=false','组 = select, 节点A, policy-priority=A:1',
    '组 = smart, 节点A, interval=29','组 = smart, 节点A, tolerance=10001',
    '组 = smart, 节点A, interval=300s','组 = smart, 节点A, tolerance=1.5',
  ])assert.throws(()=>parseConfig(line,tags,existing),undefined,line)
  assert.deepEqual(existing,original)
  assert.throws(()=>parseConfig('组 = smart, include-all-proxies=true',Array.from({length:1025},(_,i)=>'n'+i)),/1024/)
  assert.throws(()=>parseConfig(Array.from({length:48},(_,i)=>'组'+i+' = smart, 节点A').join('\n'),tags,existing),/48/)
})

test('nested imports keep explicit order, filter only inherited names and reject cycles',()=>{
 const defs='C = select, 节点B, include-other-group="B,A", include-all-proxies=true, policy-regex-filter=^节点\nB = smart, include-other-group=A\nA = smart, JP-10, 节点A'
 const added=parseBatch(defs,tags).added
 assert.deepEqual(build(added,tags)[0].outbounds,['节点B','节点A'])
 assert.deepEqual(plan(added,tags)[0].outbounds,['JP-10','节点A'])
 assert.throws(()=>parseBatch('A = smart, include-other-group=B\nB = smart, include-other-group=A',tags),/循环/)
})
test('external members require a verified source, support type-specific options',()=>{
 const url='https://fixture.invalid/path'
 const src='F = fallback, 节点A, policy-path='+url+', timeout=1.5, evaluate-before-use=true\nB = load-balance, include-other-group=F, persistent=true\nT = url-test, include-other-group=B, tolerance=0\nS = select, DIRECT, F, T, B'
 const added=parseBatch(src,tags,[],{sources:new Map([[url,{id:'sample',tags:['JP-10','节点A']}]]),allowDirect:true}).added
 const [fallback,balance,latency]=plan(added,tags)
 assert.equal(fallback.timeoutMS,1500);assert.equal(fallback.evaluateBeforeUse,true)
 assert.equal(balance.strategy,'persistent')
 assert.equal(latency.onDemand,true);assert.equal(latency.tolerance,0)
 assert.deepEqual(latency.outbounds,['节点A','JP-10'])
 assert.equal(build(added,tags)[3].default,'DIRECT')
 assert.doesNotMatch(JSON.stringify(added),/fixture.invalid/)
 assert.throws(()=>parseBatch(src,tags),/policy-path/)
 assert.throws(()=>parseBatch('F = fallback, 节点A, timeout=-1',tags))
})

test('imported Smart skips built-ins and direct nested groups, preserving real members and useful notes',()=>{
  const opts={allowDirect:true,scheduled:true,surgeSmart:true}
  const example=['[Proxy Group]','策略 = smart, DIRECT, 节点A, 另一组, REJECT, PROXY, interval=60, 节点B',
    '另一组 = select, DIRECT, 节点A, PROXY','PROXY = select, 节点B',
    '包含 = smart, include-other-group=另一组'].join('\n')
  const batch=parseBatch(example,tags,[],opts)
  const specs=plan(batch.merged,tags)
  const primary=specs.find(r=>r.tag==='策略')
  assert.deepEqual(primary.outbounds,['节点A','节点B'])
  assert.equal(primary.interval,300)
  assert.deepEqual(specs.find(r=>r.tag==='包含').outbounds,['节点A'])
  assert.equal(batch.added[0].scheduled,true)
  assert.match(batch.notes.join(' '),/DIRECT、另一组、REJECT、PROXY/)
  assert.match(batch.notes.join(' '),/5 分钟/)
  for(const s of ['无节点 = smart, DIRECT, REJECT','坏引用 = smart, 节点A, 不存在',
      '自引用 = smart, 自引用, 节点A','全空 = smart, include-other-group=空\n空 = select, DIRECT']){
    assert.throws(()=>parseBatch(s,tags,[],opts),/节点|成员|Smart/)
  }
  assert.throws(()=>parseConfig('另一组 = smart, 节点A, DIRECT',tags),/内置/)
})

const test=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const code=['policy.js','groups.js','surge-rules.js'].map(f=>readFileSync(join(__dirname,f),'utf8')).join('\n')
const {parse,policy,groups}=runInNewContext(code+'\n;({parse:InfinSurgeRules.parse,policy:InfinPolicy,groups:InfinGroups})',{TextEncoder,URL})
const plain=x=>JSON.parse(JSON.stringify(x))
const tags=['hy2','vmess']
const config={outbounds:['PROXY','DIRECT',...tags].map(tag=>({tag}))}

test('TUN recovers web domains for rules and proxy mode, before IP fallback',()=>{
 const profile=parse('[Rule]\nDOMAIN-SUFFIX,example.org,hy2\nIP-CIDR,192.0.2.0/24,DIRECT\nFINAL,PROXY','',tags)
 const plan=(opts={},mode=0)=>plain(policy.apply(config,{...profile,tun:true,...opts},mode))
 const web=plan()
 assert.equal(web.inbounds[1].tag,'infin-tun-web')
 assert.deepEqual(web.route.rules[0],{inbound:['infin-tun-web'],action:'sniff',sniffer:['tls','http','quic'],timeout:'300ms'})
 assert.deepEqual(plan({},1).route.rules,[web.route.rules[0]])
 assert.equal(plan({tunDomains:false}).inbounds[1].tag,'tun-in')
 assert.equal(web.route.rules[1].outbound,'hy2')
 assert.equal(web.inbounds[1].dns_mode,'disabled')
 assert.equal(web.dns.reverse_mapping,undefined)
 assert.equal(plan({tunDNS:true}).dns.reverse_mapping,true)
 for(const result of [plan({tun:false}),plan({tunDomains:false}),plan({tunDomains:false},1),plan({},2)])
   assert.ok(!result.route.rules.some(r=>r.action==='sniff'))
 assert.deepEqual(plan({sniff:true}).route.rules.filter(r=>r.action==='sniff'),[{action:'sniff'}])
})

test('one profile maps two Smart groups, manual choice, direct, reject and fallback in order',()=>{
 const text=[
  '\ufeff[Proxy Group]', 'AI-Fixed = select, hy2, vmess', 'Smart = smart, hy2, vmess',
  'Video-Smart = smart, vmess, hy2', '[Rule] ; rules',
  'DOMAIN,ai.example.org,AI-Fixed',
  'DOMAIN-SUFFIX,video.example.org,Video-Smart # Media',
  'DOMAIN-SUFFIX,example.org,Smart',
  'DOMAIN-KEYWORD,TRACKER,REJECT',
  'PROCESS-NAME,"My App.exe",DIRECT',
  'DEST-PORT,80-81,hy2',
  'DEST-PORT,443,vmess',
  'PROTOCOL,TCP,Smart','PROTOCOL,UDP,Video-Smart',
  'FINAL,Smart','[Script]','bad = type=event,script-path=https://external.invalid/private'
 ].join('\r\n')
 const added=groups.parseConfig(text,tags)
 const parsed=parse(text,'',[...tags,...added.map(g=>g.tag)])
 assert.equal(parsed.present,true)
 assert.equal(parsed.rules.length,9)
 assert(parsed.rules.every(r=>r.enabled))
 const {route}=policy.apply({outbounds:config.outbounds.concat(groups.build(added,tags))},parsed)
 assert.equal(route.final,'Smart')
 assert.deepEqual(plain(route.rules),[
  {domain:['ai.example.org'],action:'route',outbound:'AI-Fixed'},
  {domain_suffix:['video.example.org'],action:'route',outbound:'Video-Smart'},
  {domain_suffix:['example.org'],action:'route',outbound:'Smart'},
  {domain_keyword:['tracker'],action:'reject'},
  {process_name:['My App.exe'],action:'route',outbound:'DIRECT'},
  {port_range:['80:81'],action:'route',outbound:'hy2'},
  {port:[443],action:'route',outbound:'vmess'},
  {network:['tcp'],action:'route',outbound:'Smart'},
  {network:['udp'],action:'route',outbound:'Video-Smart'}
 ])
})

test('only the Rule section is imported, quoted commas and inline comments are preserved',()=>{
 const targets=new Set(['A, B','M # 02',"It's","B, C"])
 const text=['[General]','FINAL,ignored','[RuLe] // local',
  '# disabled','; disabled','// disabled','DOMAIN,app.test,"A, B" // trailing',
  "DOMAIN,api.test,'M # 02' ; note","DOMAIN,api.test,'It''s'",'FINAL,B\\, C',
  '[Ruleset Test]','RULE-SET,bad,REJECT'].join('\r')
 const got=parse(text,'',targets)
 assert.equal(got.final,'B, C')
 assert.deepEqual(plain(got.rules.map(r=>r.target)),['A, B','M # 02',"It's"])
 assert.deepEqual(plain(parse('[Proxy Group]\nSmart = smart, hy2')),{present:false,rules:[],final:''})
 assert.equal(parse('[Rule]\nDOMAIN,app.test,DIRECT').final,'')
 assert.deepEqual(plain(parse('[Rule]\nFINAL,DIRECT')),{present:true,rules:[],final:'DIRECT'})
})

test('PROXY alias applies only to exact targets when explicitly declared',()=>{
 const text='[Proxy Group]\nPROXY = select, hy2, vmess\n[Rule]\nDOMAIN,proxy.test,PROXY\nFINAL,PROXY'
 const {alias}=groups.parseBatch(text,tags,[])
 const named=parse(text,alias,[alias])
 assert.equal(named.final,alias)
 assert.equal(named.rules[0].target,alias)
 assert.equal(named.rules[0].value,'proxy.test')
 assert.equal(parse(text,'',tags).final,'PROXY')
 assert.throws(()=>parse(text,alias,tags),/第 4 行.*出站策略/)
})

test('no-resolve skips unresolved domains until the first lookup, once, even with opposite DNS defaults',()=>{
 const parsed=parse('[Rule]\nIP-CIDR,192.0.2.0/24,DIRECT,no-resolve\nIP-CIDR6,2001:db8::,hy2\nIP-CIDR,198.51.100.25,REJECT\nFINAL,vmess')
 assert.deepEqual(plain(parsed.rules.map(c=>c.noResolve)),[true,false,false])
 for(const resolveIPs of [false,true]){
  const {route}=policy.apply(config,{...parsed,resolveIPs})
  assert.deepEqual(plain(route.rules),[
   {ip_cidr:['192.0.2.0/24'],action:'route',outbound:'DIRECT'},
   {action:'resolve'},
   {ip_cidr:['2001:db8::/128'],action:'route',outbound:'hy2'},
   {ip_cidr:['198.51.100.25/32'],action:'reject'}
  ])
 }
 const [skip,need]=parsed.rules
 const old={type:'ip_cidr',value:skip.value,target:'DIRECT'}
 const actions=(resolveIPs,rules)=>plain(policy.apply(config,{rules,resolveIPs}).route.rules.map(r=>r.action))
 assert.deepEqual(actions(true,[old]),['resolve','route'])
 assert.deepEqual(actions(false,[old]),['route'])
 assert.deepEqual(actions(true,[skip,{...need,enabled:false}]),['route'])
 assert.throws(()=>actions(true,[old,{...skip,noResolve:'no'}]),/解析选项/)
})

test('invalid values, external sources, options, names and malformed endpoints are rejected by line',()=>{
 const head='[Proxy Group]\nSmart = smart, hy2\n[Rule]\n'
 for(const line of [
  'DOMAIN,https://host.invalid/token,PROXY','DOMAIN-SUFFIX,*.example.org,DIRECT',
  'DOMAIN,example.org,missing','DOMAIN,example.org,PROXY,extended-matching,extended-matching','DOMAIN,example.org,DIRECT,pre-matching',
  'DOMAIN,example.org,PROXY,no-resolve','DOMAIN,example.org,PROXY,',
  'PROTOCOL,QUIC,PROXY','DEST-PORT,65536,PROXY','DEST-PORT,9-3,DIRECT',
  'IP-CIDR6,192.0.2.1,DIRECT','IP-CIDR,::1,DIRECT','IP-CIDR,192.0.2.1/44,DIRECT',
  'IP-CIDR6,::1,PROXY,no-resolve,no-resolve','PROCESS-NAME,"C:Apps\\App.exe",DIRECT',
  'PROCESS-NAME,../browser*,REJECT','DOMAIN,"abc.test,DIRECT','DOMAIN,"abc.test"x,DIRECT',
  'DOMAIN,x.test,"bad\u202etag"','DOMAIN,,PROXY','FINAL','FINAL,REJECT,invalid','FINAL,Unknown',
  'FINAL,DIRECT,dns-failed,extra','FINAL,DIRECT,bad-option','RULE-SET,https://example.org/private,PROXY',
  '#!include https://example.org/private','[Rule]','[Rules]','[Rule]oops','[Rule media]'
 ]){
  assert.throws(()=>parse(head+line,'',tags),e=>/^第 4 行 · /.test(e.message)&&!e.message.includes('https://'),line)
 }
 for(const rest of ['FINAL,vmess','DOMAIN,example.org,DIRECT']){
  assert.throws(()=>parse(head+'FINAL,hy2\n'+rest),/第 5 行.*FINAL/)
 }
 assert.throws(()=>parse(head+'# empty\n[Proxy]'),/第 3 行/)
 assert.throws(()=>parse('[Rules]\nFINAL,hy2'),/第 1 行/)
 assert.throws(()=>parse('a'.repeat(4*1024*1024+1)),/4 MiB/)
})

test('IP-ASN and GEOIP support UNKNOWN, no-resolve, nested expressions and one resolution boundary',()=>{
 const result=parse('[Rule]\nIP-ASN,13335,hy2,no-resolve\nGEOIP,unknown,DIRECT,no-resolve\nAND,((GEOIP,us),(IP-ASN,AS15169)),vmess\nGEOIP,jp,hy2\nFINAL,PROXY','',tags)
 const compiled=policy.apply(config,{...policy.defaults(),rules:result.rules,final:result.final},0)
 const rows=plain(compiled.route.rules)
 assert.equal(rows.filter(r=>r.action==='resolve').length,1)
 assert.equal(rows[2].action,'resolve')
 assert.deepEqual(rows[0].infin_asn,['AS13335'])
 assert.deepEqual(rows[1].infin_geoip,['UNKNOWN'])
 assert.deepEqual(rows[3].rules,[{infin_geoip:['US']},{infin_asn:['AS15169']}])
 for(const line of ['IP-ASN,0','IP-ASN,4294967296','GEOIP,China','IP-ASN,AS-1','IP-ASN,ASUNKNOWN','GEOIP,ZZZ']){
  assert.throws(()=>parse('[Rule]\n'+line+',DIRECT','',tags))
 }
 const process=parse('[Rule]\nPROCESS-NAME,"C:\\Program Files\\Zoom*.exe",DIRECT\nPROCESS-NAME,chrome*,hy2\nFINAL,vmess','',tags)
 assert.equal(process.rules.length,2)
})

test('early rejection stays before sniff and IP resolution. Do not widen network conditions to DNS',()=>{
 const opts=parse('[Rule]\nDOMAIN,allowed.test,hy2\nIP-CIDR,192.0.2.0/24,vmess\nDOMAIN,allowed.test,REJECT-DROP,pre-matching\nAND,((DOMAIN,else.test),(DEST-PORT,443)),REJECT-NO-DROP,pre-matching\nFINAL,PROXY,dns-failed','',tags)
 assert.equal(opts.dnsFailed,true)
 const model={...policy.defaults(),...opts,fakeIP:true,sniff:true}
 const {route,dns}=plain(policy.apply(config,model,0))
 assert.deepEqual(route.rules.map(r=>r.action),['hijack-dns','reject','reject','sniff','route','resolve','route'])
 assert.equal(route.rules[1].method,'drop')
 assert.equal(route.rules[2].no_drop,true)
 assert.equal(route.rules[5].infin_dns_failed,true)
 assert.equal(dns.rules.length,2)
 assert.deepEqual(dns.rules[0],{domain:['allowed.test'],action:'reject',method:'drop'})
 assert.equal(dns.rules[1].server,'virtual')
 for(const mode of [1,2]){
  const active=plain(policy.apply(config,model,mode))
  assert(!active.route.rules.some(r=>r.action==='resolve'||r.action==='reject'))
  assert.equal(active.dns.rules.length,1)
 }
 for(const text of ['DOMAIN,x.test,PROXY,pre-matching','PROCESS-NAME,a.exe,REJECT,pre-matching','IP-CIDR,10.0.0.1/24,DIRECT,extended-matching','OR,((DOMAIN,y.test,pre-matching),(DOMAIN,x.test)),REJECT','FINAL,DIRECT,dns-failed,dns-failed']){
  assert.throws(()=>parse('[Rule]\n'+text,'',tags),/第 2 行/)
 }
})
test('request and inspected names remain independent across logical, inline lists and mandatory DNS checks',()=>{
 const table=parse('[Rule]\nDOMAIN,x.test,hy2\nDOMAIN-SUFFIX,z.test,vmess,extended-matching\nDOMAIN-SET,local,DIRECT,extended-matching,no-resolve\nAND,((DOMAIN-KEYWORD,media,extended-matching),(PROTOCOL,TCP)),hy2\nFINAL,PROXY','',tags,{resolveSet:()=>({tag:'local'})})
 const sets=[{tag:'local',format:'inline',entries:[{type:'domain',value:'a.test'},{type:'domain',value:'b.test'}]}]
 const r=plain(policy.apply(config,{...policy.defaults(),...table,ruleSets:sets},0)).route.rules
 assert.equal(r[0].action,'sniff')
 assert.equal(r[1].infin_domain,'request')
 assert.equal(r[2].infin_domain,'either')
 assert.equal(r[3].infin_domain,'either')
 assert.deepEqual(r[3].domain,['a.test','b.test'])
 assert.equal(r[4].rules[0].infin_domain,'either')
 assert.equal(r[4].rules[1].infin_domain,undefined)
 assert.equal(r.length,5)
 const mix=policy.compileSet([{type:'domain',value:'z.test',extended:true},{type:'domain',value:'b.test'}])
 assert.equal(mix.compiled.rules.length,2)
 assert.equal(mix.compiled.rules[0].infin_domain,'either')
 assert.equal(mix.compiled.rules[1].infin_domain,undefined)
})

test('FINAL REJECT is a real terminal block even when a negative DNS answer skips all remaining predicates',()=>{
 const spec=parse('[Rule]\nDOMAIN,safe.test,DIRECT\nIP-CIDR,192.0.2.1/32,hy2\nFINAL,REJECT,dns-failed','',tags)
 const out=policy.apply(config,spec,0)
 assert.equal(out.route.final,'REJECT')
 assert.deepEqual(plain(out.outbounds.at(-1)),{type:'block',tag:'REJECT'})
 assert.ok(out.route.rules.some(r=>r.infin_dns_failed))
 assert.equal(config.outbounds.some(x=>x.tag==='REJECT'),false)
 assert.equal(policy.apply(config,spec,1).route.final,'PROXY')
 assert.equal(policy.apply(config,spec,2).route.final,'DIRECT')
 assert.throws(()=>policy.apply({outbounds:[...config.outbounds,{tag:'REJECT',type:'direct'}]},spec,0),/占用/)
})

test('local notification metadata follows DNS rejects, logical matches and FINAL without leaking into other modes',()=>{
 const raw='[Rule]\nDOMAIN,ads.invalid,REJECT,notification-text="测试,已拦截",pre-matching\nOR,((DOMAIN,b.test),(DOMAIN,a.test)),hy2,notification-interval=0,notification-text=第一组\nFINAL,DIRECT,notification-text=余下的,notification-interval=12,dns-failed'
 const out=parse(raw,'',tags)
 assert.deepEqual(plain(out.rules[0].notice),{text:'测试,已拦截',seconds:300})
 assert.deepEqual(plain(out.finalNotice),{text:'余下的',seconds:12})
 assert.equal(out.dnsFailed,true)
 const opts={...policy.defaults(),...out}
 const active=policy.apply(config,opts)
 assert.deepEqual(plain(active.route.rules[0].infin_notice),{rule:1,text:'测试,已拦截',seconds:300})
 assert.deepEqual(active.dns.rules[0].infin_notice,active.route.rules[0].infin_notice)
 const logical=active.route.rules.find(r=>r.type==='logical')
 assert.deepEqual(plain(logical.infin_notice),{rule:2,text:'第一组',seconds:0})
 assert.equal(logical.rules[0].infin_notice,undefined)
 assert.deepEqual(plain(active.route.infin_final_notice),{rule:0,text:'余下的',seconds:12})
 for(const mode of [1,2])assert.doesNotMatch(JSON.stringify(policy.apply(config,opts,mode)),/infin_(final_)?notice/)
 for(const option of ['notification-interval=3','notification-text=','notification-text=x,notification-text=y','notification-text=x,notification-interval=-1','notification-text=x,notification-interval=1.2','notification-text=x,notification-interval=31536001','notification-text=x,notification-interval=12,notification-interval=3','notification-text='+'a'.repeat(161),'notification-text=x\u200cy']){
  for(const spec of ['DOMAIN,foo.test,DIRECT','FINAL,DIRECT'])assert.throws(()=>parse('[Rule]\n'+spec+','+option,'',tags))
 }
 const source=runInNewContext(code+'\n;InfinSurgeRules.sourceList',{TextEncoder,URL})
 const resource='[Rule]\nDOMAIN-SET,https://example.org/d,DIRECT,notification-text=已直连,update-interval=3600'
 assert.equal(source(resource).length,1)
 assert.throws(()=>policy.apply(config,{...opts,finalNotice:{text:'demo',seconds:-1}}))
})

test('visible HTTP URL and User-Agent are scoped to the flow, with RE2 and pre-match safeguards',()=>{
 const rule='^http://example\\.org/v[0-9]{1,4}/'
 const spec=parse('[Rule]\nUSER-AGENT,Demo? Client*,hy2\nURL-REGEX,"'+rule+'",vmess,extended-matching\nFINAL,DIRECT','',tags)
 const {route}=plain(policy.apply(config,spec))
 assert.deepEqual(route.rules,[
  {action:'sniff'},
  {action:'route',infin_http_agent:'Demo? Client*',outbound:'hy2'},
  {action:'route',infin_http_url:rule,infin_http_alternate:true,outbound:'vmess'}
 ])
 const local={tag:'Browsers',format:'inline',entries:spec.rules.slice(0,1)}
 const opts={ruleSets:[local],rules:[{type:'rule_set',value:'Browsers',target:'REJECT',preMatch:true}]}
 assert.throws(()=>policy.apply(config,opts),/提前/)
 for(const bad of ['URL-REGEX,(?=x),hy2','URL-REGEX,[,hy2','URL-REGEX,([ab])\\1,hy2','URL-REGEX,a,REJECT,pre-matching','USER-AGENT,Demo*,hy2,extended-matching','USER-AGENT,*,REJECT,pre-matching']){
  assert.throws(()=>parse('[Rule]\n'+bad+'\nFINAL,DIRECT','',tags),bad)
 }
})

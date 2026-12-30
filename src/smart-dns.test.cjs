const test=require('node:test')
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {runInNewContext}=require('node:vm')
const p=runInNewContext(fs.readFileSync(require.resolve('./policy.js'),'utf8')+';InfinPolicy',{URL})
const outs=[{tag:'DIRECT',type:'direct'},{tag:'PROXY',type:'selector',outbounds:['Node']},{tag:'Node',type:'socks'},
 {tag:'Hybrid',type:'selector',outbounds:['DIRECT','Node']},{tag:'Office',type:'direct'}]
function build(rules=[],extra={},mode=0,outbounds=outs){
 return JSON.parse(JSON.stringify(p.apply({outbounds},{...p.defaults(),tun:true,smartDNS:true,rules,...extra},mode)))
}
const row=(value,target='PROXY',type='domain_suffix')=>({type,value,target})
test('Smart DNS takes over TUN, keeps bootstrap independent, restores manual settings',()=>{
 const original={tunDomains:false,tunDNS:false,dnsType:'https',dnsAddress:'https://old.example.org/dns-query',lookupByRule:true}
 const cfg=build([],original)
 assert.equal(cfg.inbounds[1].dns_mode,'hijack')
 assert.equal(cfg.inbounds[1].tag,'infin-tun-web')
 assert.deepEqual(cfg.route.rules[0],{port:[53],action:'hijack-dns'})
 assert.equal(cfg.route.default_domain_resolver,'smart-cn')
 assert.equal(cfg.route.infin_dns_rules,undefined)
 assert.equal(cfg.route.infin_smart_dns,true)
 assert.equal(cfg.dns.servers.find(s=>s.tag==='smart-remote').detour,'PROXY')
 assert.equal(cfg.dns.servers.some(s=>s.tag==='custom'),false)
 const manual=build([],{...original,smartDNS:false})
 assert.equal(manual.inbounds[1].dns_mode,'disabled')
 assert.equal(manual.dns.final,'custom')
 assert.equal(manual.route.infin_dns_rules,true)
 assert.equal(manual.route.infin_smart_dns,undefined)
 assert.throws(()=>build([],{smartDNS:'yes'}))
})
test('Rule order, named outbounds, host overrides and disabled rules',()=>{
 const rules=[row('deny.example.org','REJECT'),row('cloud.example.org'),row('example.org','Office'),
   row('corp.example','Office'),{...row('ignored.net','DIRECT'),enabled:false}]
 const {dns}=build(rules,{dnsHosts:'mapped.lan 192.168.1.1',dnsSystemSuffixes:'intranet.dev'})
 assert.equal(dns.rules[0].server,'static')
 assert.ok(dns.rules[1].domain_suffix.includes('intranet.dev'))
 assert.equal(dns.rules[2].action,'reject')
 assert.equal(dns.rules[3].server,'virtual')
 assert.equal(dns.rules[4].action,'predefined')
 assert.equal(dns.rules[5].server,'smart-remote')
 assert.deepEqual(dns.rules.filter(r=>r.server==='smart-cn').map(r=>r.domain_suffix[0]),['example.org','corp.example'])
 assert.ok(!JSON.stringify(dns).includes('ignored.net'))
 assert.equal(dns.final,'smart-remote')
 const pre=build([{...row('deny.example','REJECT'),preMatch:true}],{dnsSystemSuffixes:'deny.example'})
 assert.equal(pre.dns.rules[0].action,'reject')
})
test('Unknown IP, process or port predicates never disclose a later direct name',()=>{
 for(const r of [row('US','PROXY','geoip'),row('browser','PROXY','process_name'),row('80','PROXY','port')]){
  const {dns}=build([r,row('public.example','DIRECT')],{final:'DIRECT'})
  assert.ok(dns.rules.some(r=>r.server==='virtual'))
  assert.equal(dns.final,'smart-remote')
  assert.ok(!dns.rules.some(r=>r.server==='smart-cn'))
 }
 const guarded={type:'logical',mode:'and',conditions:[row('work.example'),row('443','PROXY','port')],target:'DIRECT'}
 const {dns}=build([guarded,row('rest.example','DIRECT')],{final:'Hybrid'})
 assert.equal(dns.rules[1].server,'virtual')
 assert.ok(dns.rules.some(r=>r.server==='smart-cn'&&r.domain_suffix[0]==='rest.example'))
 assert.equal(dns.servers.find(x=>x.tag==='smart-remote').detour,'PROXY')
})
test('Inline sets, nested logical conditions, mode changes and final reject',()=>{
 const ruleSets=[{format:'inline',tag:'China',entries:[row('a.example'),row('b.example')]}]
 const rules=[row('China','DIRECT','rule_set'),{type:'logical',mode:'or',conditions:[row('x.org'),row('y.org')],target:'REJECT'}]
 const {dns}=build(rules,{ruleSets,final:'REJECT'})
 assert.deepEqual(dns.rules[1].domain_suffix,['a.example','b.example'])
 assert.equal(dns.rules[2].action,'reject')
 assert.equal(dns.rules.at(-1).action,'reject')
 assert.equal(build(rules,{ruleSets},1).dns.final,'smart-remote')
 assert.equal(build(rules,{ruleSets},2).dns.final,'smart-cn')
 const direct=build([],{},2,[outs[0],{tag:'PROXY',type:'selector',outbounds:['DIRECT']}])
 assert.ok(!direct.dns.servers.some(x=>x.detour))
})

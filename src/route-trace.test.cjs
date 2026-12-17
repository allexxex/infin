const {test}=require('node:test')
const {readFileSync}=require('node:fs')
const {join}=require('node:path')
const {runInNewContext}=require('node:vm')
const assert=require('node:assert/strict')
const src=['policy','route-trace'].map(name=>readFileSync(join(__dirname,name+'.js'),'utf8')).join('\n')
const {InfinPolicy,traceRoute}=runInNewContext(src+'\n;({InfinPolicy,traceRoute})',{URL})
function check(rows,host,options={}){
 const {mode=0,network='tcp',port=443,process='',resolveIPs=false}=options
 const policy={...InfinPolicy.defaults(),resolveIPs,dnsFailed:options.enableFallback===true,rules:rows.map(r=>({enabled:true,target:'Smart',...r}))}
 const config=InfinPolicy.apply({outbounds:[{tag:'PROXY',type:'selector',default:'Manual'},{tag:'Manual',type:'selector',default:'Smart'},{tag:'Smart',type:'selector',default:'A'},{tag:'DIRECT',type:'direct'}]},policy,mode)
 return JSON.parse(JSON.stringify(traceRoute(config,[{tag:'Smart',type:'smart'}],{mode,policy},{...options,host,port,network,process})))
}
test('first enabled rule, exact suffix boundary, two networks and selector nesting',()=>{
 const rules=[{type:'domain_keyword',value:'test',enabled:false},{type:'domain_suffix',value:'example.test',target:'DIRECT'},{type:'network',value:'udp',target:'REJECT'}]
 const one=check(rules,'www.example.test')
 assert.match(one.why,/第 2 条/)
 assert.deepEqual(one.path,['DIRECT'])
 assert.deepEqual(check(rules,'badexample.test',{network:'udp'}).path,['REJECT'])
 const fallback=check(rules,'badexample.test')
 assert.deepEqual(fallback.path,['PROXY','Manual','Smart'])
 assert.equal(fallback.group.type,'smart')
 assert.match(fallback.why,/FINAL/)
 assert.deepEqual(check(rules,'www.example.test',{mode:1}).path,['PROXY','Manual','Smart'])
 assert.deepEqual(check(rules,'badexample.test',{mode:2}).path,['DIRECT'])
})
test('exact IPv4 and IPv6 prefix checks, direct and reject',()=>{
 const rules=[{type:'ip_is_private',target:'DIRECT'},{type:'ip_cidr',value:'2001:db8::/35',target:'REJECT'},{type:'ip_cidr',value:'192.0.2.128/25'}]
 for(const address of ['::1','fe80::2','192.168.50.1','172.23.0.1','fc01::1'])assert.deepEqual(check(rules,address).path,['DIRECT'])
 assert.deepEqual(check(rules,'2001:db8:1200::1').path,['REJECT'])
 assert.match(check(rules,'2001:db8:2200::1').why,/FINAL/)
 assert.deepEqual(check(rules,'192.0.2.129').path,['Smart'])
 assert.match(check(rules,'192.0.2.127').why,/FINAL/)
})
test('resolution and process conditions are unknown unless supplied, no-resolve stays local',()=>{
 const ip={type:'ip_cidr',value:'192.0.2.1/32'}
 assert.equal(check([{...ip,noResolve:false}],'example.com').unknown,true)
 assert.match(check([{...ip,noResolve:true}],'example.com',{resolveIPs:true}).why,/FINAL/)
 const rule={type:'process_name',value:'a.exe'}
 assert.match(check([rule],'example.com').why,/进程名/)
 assert.deepEqual(check([rule],'example.com',{process:'a.exe'}).path,['Smart'])
})
test('logical expressions are three-valued and handle inversion',()=>{
 const spec={type:'logical',mode:'or',conditions:[{type:'process_name',value:'demo'},{type:'port_range',value:'440-445'}]}
 assert.deepEqual(check([spec],'example.com').path,['Smart'])
 assert.equal(check([spec],'example.com',{port:80}).unknown,true)
 assert.match(check([{...spec,mode:'and'}],'example.com',{port:80}).why,/FINAL/)
 assert.deepEqual(check([{type:'port',value:'80',invert:true}],'example.com').path,['Smart'])
})

test('DNS origins stay separate, network options coexist with virtual DNS, invalid settings fail closed',()=>{
 const policy={...InfinPolicy.defaults(),dnsType:'https',dnsAddress:'https://resolver.example.org/dns-query',dnsHosts:'home.example 192.0.2.1 2001:db8::5',
  dnsSystemSuffixes:'office.example, internal.example',fakeIP:true,dnsPolicies:[
   {condition:'network_type',value:'wifi',type:'local'},
   {condition:'interface',value:'Test*',type:'udp',address:'127.0.0.1:5353'},
   {condition:'gateway_ip',value:'192.0.2.1',type:'tls',address:'dns.example.org'}
  ]}
 const apply=opt=>InfinPolicy.apply({outbounds:[{tag:'PROXY'},{tag:'DIRECT'}]},{...policy,...opt})
 const result=apply({})
 assert.equal(result.dns.rules.map(r=>r.server).join(','),'static,system,virtual,system,scope-2,scope-3')
 assert.equal(result.dns.servers.find(r=>r.tag==='scope-2').server_port,5353)
 assert.equal(result.route.rules[0].action,'hijack-dns')
 assert.equal(traceRoute(result,[],{policy,mode:0},{host:'video.test',network:'udp',port:53}).path[0],'DNS')
 assert.equal(traceRoute(result,[],{policy,mode:0},{host:'192.168.1.1',network:'tcp',port:443}).ruleIndex,1)
 assert.throws(()=>apply({dnsHosts:'home.example nonsense'}))
 assert.throws(()=>apply({dnsPolicies:[{condition:'bad',value:'wifi',type:'local'}]}))
 assert.throws(()=>apply({dnsAddress:'https://user:pass@resolver.example.org/path'}))
})
test('unknown wireless or gateway facts never imply a match',()=>{
 for(const [type,value,q] of [['wifi_ssid','Lab-*',{ssid:'Lab-5'}],['wifi_bssid','aa:bb:cc:*',{bssid:'aa:bb:cc:00:00:00'}],['gateway_ip','192.0.2.1',{gateway:'192.0.2.1'}],['default_interface_address','192.0.2.0/24',{interfaceIP:'192.0.2.30'}]]){
  const policy={...InfinPolicy.defaults(),rules:[{type,value,target:'DIRECT',enabled:true}]}
  const config=InfinPolicy.apply({outbounds:[{tag:'DIRECT'},{tag:'PROXY'}]},policy)
  const trace=extra=>traceRoute(config,[],{policy,mode:0},{host:'video.example.org',network:'tcp',port:443,...extra})
  assert.equal(trace({}).unknown,true)
  assert.equal(trace(q).path[0],'DIRECT')
 }
})

test('local GeoIP and ASN results are distinct from a pending resolution or missing database',()=>{
 const rule={type:'geoip',value:'US',target:'DIRECT'}
 const asn={type:'ip_asn',value:'13335',target:'Smart'}
 const unknown={type:'ip_asn',value:'UNKNOWN',target:'REJECT',noResolve:true}
 const addressInfo={region:'US',asn:'AS13335'}
 assert.deepEqual(check([rule],'1.1.1.1',{addressInfo}).path,['DIRECT'])
 assert.deepEqual(check([asn],'2606:4700:4700::1111',{addressInfo}).path,['Smart'])
 assert.match(check([unknown],'noresolve.test').why,/FINAL/)
 assert.equal(check([unknown],'192.0.2.61').unknown,true)
 assert.deepEqual(check([unknown],'192.0.2.61',{addressInfo:{}}).path,['REJECT'])
 assert.deepEqual(check([rule],'name.test',{resolvedIP:'1.1.1.1',addressInfo}).path,['DIRECT'])
 assert.match(check([rule],'name.test').why,/需要 DNS/)
})
test('process matching supports globs, path prefix, Windows path separators and literal regex characters',()=>{
 const route=(value,process)=>check([{type:'process_name',value,target:'DIRECT'}],'example.org',{process})
 assert.deepEqual(route('Foo+*.exe','C:\\tools\\Foo+12.exe').path,['DIRECT'])
 assert.deepEqual(route('C:\\Apps\\*.exe','c:/apps/App.EXE').path,['DIRECT'])
 assert.deepEqual(route('/usr/bin/','/usr/bin/curl').path,['DIRECT'])
 assert.deepEqual(route('/opt/[dev]/cli?','/opt/[dev]/cli2').path,['DIRECT'])
 assert.deepEqual(route('App.exe','C:\\apps\\App.exe').path,['DIRECT'])
 assert.match(route('App*.exe','NotApp.exe').why,/FINAL/)
 assert.match(route('/apps/bin/','/apps/binaries/app').why,/FINAL/)
 assert.match(route('/apps/bin/app','app').why,/完整路径/)
})

test('simulation distinguishes requested name, inspected host, original rule position and DNS failure',()=>{
 const rules=[{type:'domain',value:'service.example',target:'DIRECT'},{type:'domain',value:'other.example',extended:true},{type:'domain',value:'deny.example',preMatch:true,target:'REJECT',extended:true}]
 assert.deepEqual(check(rules,'outside.example',{sniffedHost:'service.example'}).path,['PROXY','Manual','Smart'])
 assert.deepEqual(check(rules,'service.example',{sniffedHost:'other.example'}).path,['DIRECT'])
 assert.deepEqual(check(rules,'203.0.113.5',{sniffedHost:'other.example'}).path,['Smart'])
 const early=check(rules,'deny.example')
 assert.equal(early.ruleIndex,0);assert.match(early.why,/第 3 条/)
 const again=check(rules,'service.example',{sniffedHost:'deny.example'})
 assert.equal(again.ruleIndex,2);assert.match(again.why,/第 3 条/)
 assert.deepEqual(again.path,['REJECT'])
 const ip=[{type:'ip_cidr',value:'192.0.2.1/32',noResolve:false,target:'DIRECT'}]
 assert.equal(check(ip,'missing.example',{dnsFailed:true}).failed,true)
 assert.match(check(ip,'missing.example',{dnsFailed:true,enableFallback:true}).why,/解析失败.*FINAL/)
 assert.deepEqual(check(ip,'192.0.2.1',{dnsFailed:true,enableFallback:true}).path,['DIRECT'])
})

test('HTTP predictions distinguish no data, missing headers, CONNECT, cleartext, UDP and alternate hosts',()=>{
 const rows=[{type:'user_agent',value:'Demo? Client*',target:'REJECT'},{type:'url_regex',value:'^http://video',extended:true,target:'DIRECT'}]
 const trace=q=>check(rows,'example.org',q)
 assert(trace({}).unknown)
 assert(trace({httpAgent:''}).unknown)
 assert.equal(trace({httpAgent:'DemoZ Client Android'}).path[0],'REJECT')
 assert.equal(trace({httpAgent:'DemoZ Client Android',httpConnect:true,protocol:'tls'}).path[0],'REJECT')
 const sample={httpAgent:'demoz Client',httpMatches:new Map([['^http://video',{original:false,alternate:true}]])}
 assert.equal(trace(sample).path[0],'DIRECT')
 for(const q of [{...sample,httpConnect:true},{...sample,protocol:'tls'},{...sample,network:'udp'}])assert.equal(trace(q).path[0],'PROXY')
 rows[1].extended=false
 assert.equal(trace(sample).path[0],'PROXY')
})
test('tracing URLs batches native patterns, preserves ports and never executes expressions in JS',async()=>{
 const calls=[]
 const run=runInNewContext(src+'\n;traceHTTPMatches',{URL,token:'fake',api:async(name,x)=>{
  assert.equal(name,'http-match');calls.push(x)
  return {matches:x.patterns.map(()=>false),alternate:x.patterns.map(()=>true)}
 }})
 const group={type:'logical',rules:Array.from({length:256},(_,i)=>({infin_http_url:'(a+)+$'+i}))}
 const result=await run([group,group],'2001:db8::2',8010,'inside.test','/v?x=1',()=>true)
 assert.equal(result.size,256);assert.equal(calls.length,2)
 assert.equal(calls[0].url,'http://[2001:db8::2]:8010/v?x=1');assert.equal(calls[1].alternate,'http://inside.test/v?x=1')
 assert.equal(result.get('(a+)+$42').alternate,true)
 await run([group],'a.test',80,'','/demo',()=>calls.length===2)
 assert.equal(calls.length,3);assert.equal(calls[2].url,'http://a.test/demo');assert.equal(calls[2].alternate,'')
})

test('network rule previews refuse stale wireless metadata on a wired or mobile route',()=>{
 for(const [type,value] of [['wifi_ssid','Lab-5'],['wifi_ssid','Lab-*'],['wifi_bssid','aa:bb:cc:00:00:00'],['wifi_bssid','aa:bb:cc:*']]){
  const policy={...InfinPolicy.defaults(),rules:[{type,value,target:'DIRECT',enabled:true}]}
  const config=InfinPolicy.apply({outbounds:[{tag:'DIRECT'},{tag:'PROXY'}]},policy)
  const trace=(networkType,fields={})=>traceRoute(config,[],{policy,mode:0},{host:'video.example.org',network:'tcp',port:443,networkType,...fields})
  const wifi={ssid:'Lab-5',bssid:'aa:bb:cc:00:00:00'}
  assert.equal(trace('wifi',wifi).path[0],'DIRECT')
  assert.equal(trace('wifi').unknown,true)
  for (const network of ['ethernet','cellular','other']) for (const data of [{},wifi]) {
   assert.equal(trace(network,data).path[0],'PROXY')
   assert.ok(!trace(network,data).unknown)
  }
 }
})


// Node 20+. Offline tests only. Does not run sing-box or change any proxy settings.
const assert=require('node:assert/strict')
const path=require('node:path'),fs=require('node:fs'),vm=require('node:vm')
const ctx=vm.createContext({URL,URLSearchParams,TextEncoder,TextDecoder,atob,btoa})
for(const src of ['assets/js-yaml.min.js','src/codec.js','src/groups.js','src/policy.js']){
 vm.runInContext(fs.readFileSync(path.join(__dirname,src),'utf8'),ctx,{filename:src})
}
const {InfinCodec:codec,InfinGroups:groups,InfinPolicy:policy}=vm.runInContext('({InfinCodec,InfinGroups,InfinPolicy})',ctx)
const yaml=`proxies:
  - {name: Primary, type: trojan, server: hk.example.org, password: example-password, port: 443, sni: hk.example.org}
  - {name: Spare, type: socks5, server: jp.example.org, port: 1080}
rules:
  - MATCH,DIRECT`
const parsed=codec.parse(yaml)
assert.equal(parsed.outbounds.length,2)
assert(parsed.warnings.length>0)
assert(!parsed.route)
const url=codec.share(parsed.outbounds[0])
assert(url.startsWith('trojan://'))
assert.equal(codec.parse(btoa(url)).outbounds[0].password,'example-password')
assert.equal(codec.parse('broken input').outbounds.length,0)
const dangerous={...parsed.outbounds[0],tls:{enabled:true,client_key:'example'}}
assert.equal(codec.parse(JSON.stringify({outbounds:[dangerous]})).outbounds.length,0)
const tags=parsed.outbounds.map(o=>o.tag)
const selection={tag:'Media',type:'selector',outbounds:tags,default:tags[1]}
const test={tag:'Fast',type:'urltest',outbounds:tags,interval:7200,tolerance:50}
const custom=groups.build([selection,test],tags)
assert.equal(custom[1].interval,'7200s')
assert.equal(custom[0].default,'Spare')
assert.throws(()=>groups.build([selection],['Primary']))
assert.throws(()=>groups.build([selection,selection],tags))
const cfg={outbounds:[...parsed.outbounds,...custom,{type:'direct',tag:'DIRECT'},{type:'selector',tag:'PROXY',outbounds:tags}]}
const options=policy.defaults()
options.rules.push({type:'domain_suffix',value:'media.example.org',target:'Media',enabled:true})
const built=policy.apply(cfg,options,0)
assert.equal(built.route.rules.at(-1).outbound,'Media')
assert.equal(built.inbounds.length,1)
assert.equal(built.inbounds[0].listen,'127.0.0.1')
assert(!built.inbounds[0].set_system_proxy)
assert.equal(policy.apply(cfg,options,1).route.final,'PROXY')
assert.equal(policy.apply(cfg,options,2).route.final,'DIRECT')
assert.throws(()=>policy.apply(cfg,{...options,port:0},0))
assert.throws(()=>policy.apply(cfg,{...options,final:'Removed'},0))
console.log('infin · subscription, credential handling, group validation, routing and safe defaults passed')


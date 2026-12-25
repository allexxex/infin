// Build a reproducible input disk from explicit QA artifacts. No checkout
// credentials, host configuration or real device profiles are read.
'use strict'
const fs=require('node:fs')
const path=require('node:path')
const zlib=require('node:zlib')
const {createHash}=require('node:crypto')
const {tar}=require('../build.cjs')
const digest=b=>createHash('sha256').update(b).digest('hex')
const [,,firmware,qemuDir]=process.argv
const packed=fs.readFileSync(firmware)
const imageHash='5b854a7a2909a0b21887ba9be773b0964eb28fef81d6b8399d32a0f270a5d8ff'
const rawHash='a3801b9a2ee2becb0dd7faafb8c5219e752d90d5199ae18defe098b867438e4f'
if(digest(packed)!==imageHash) throw Error('Requires the pinned OpenWrt 24.10.5 x86-64 ext4 image')
// Factory image includes a 34-byte fwtool trailer after the gzip member.
const image=zlib.gunzipSync(packed.subarray(0,packed.length-34))
if(digest(image)!==rawHash) throw Error('Wrong expanded factory disk')
fs.writeFileSync('factory.img',image,{flag:'wx'})
for(const file of ['bios-256k.bin','kvmvapic.bin']) fs.copyFileSync(path.join(qemuDir,'share',file),file)
// Releases use the sibling packer's ustar archive. Never extract arbitrary
// names to disk. Read only the single expected executable after validating
// the bounded archive and the presence of both offline guides.
function routerFromArchive(filename) {
  const archive=zlib.gunzipSync(fs.readFileSync(filename),{maxOutputLength:96*1024*1024})
  const names=new Set()
  let binary
  let offset=0
  while (offset+512<=archive.length) {
    const h=archive.subarray(offset,offset+512)
    if(h.every(x=>x===0))break
    const name=h.subarray(0,100).toString().split('\0')[0]
    if(!['infin-router-core','README.md','luci.png','OpenWrt-gateway.md'].includes(name)||names.has(name)||h[156]!==48) {
      throw Error('Unexpected OpenWrt archive member')
    }
    const size=parseInt(h.subarray(124,136).toString('ascii'),8)
    if(!Number.isSafeInteger(size)||size<1||offset+512+size>archive.length) throw Error('Invalid router tar length')
    const data=archive.subarray(offset+512,offset+512+size)
    if(name==='infin-router-core') binary=data
    if(name==='README.md'&&!data.toString('utf8').includes('](OpenWrt-gateway.md)')) throw Error('Broken gateway guide link')
    names.add(name)
    offset+=512+Math.ceil(size/512)*512
  }
  if(names.size!==4||!binary)throw Error('Incomplete OpenWrt router archive')
  return binary
}
if(fs.existsSync('router.tar.gz'))fs.writeFileSync('router',routerFromArchive('router.tar.gz'),{flag:'wx'})
const peers=['A','B']
const outbounds=peers.map((tag,i)=>({type:'socks',version:'5',tag,server:'127.0.0.1',server_port:18081+i}))
const smartProbe={url:'https://www.google.com/generate_204',timeoutMS:1250,nodes:{A:{url:'https://cp.cloudflare.com/generate_204'},B:{timeoutMS:500}}}
const plans=[{type:'smart',tag:'Smart',outbounds:peers,interval:180,tolerance:50,smartProbe}]
const back={type:'selector',tag:'Back',outbounds:['Exit'],default:'Exit'}
// Only the inner test responder recognizes the unbound endpoint on 18083.
const exit={type:'socks',tag:'Exit',version:'5',server:'127.0.0.1',server_port:18083,detour:'Smart'}
const chained={type:'smart',tag:'Back',outbounds:['Exit'],interval:180,tolerance:50}
const config={inbounds:[{type:'tun',auto_route:true}],outbounds:[{type:'selector',tag:'Smart',outbounds:peers,default:'A'},...outbounds,{type:'direct',tag:'DIRECT'}],route:{rules:[],final:'Smart'}}
const dns={
  disable_cache:true,
  servers:['one','two'].map((tag,i)=>({type:'udp',tag,server:'192.0.2.53',server_port:5051+i})),
  rules:[{infin_network:'gateway:192.168.43.1',action:'route',server:'one'}],final:'two',
}
const subnet={type:'selector',tag:'ByNetwork',default:'A',outbounds:peers,infin_subnet:[
  {test:'gateway:192.168.43.1',target:'B'},
  {test:'interface:dummy1',target:'A'},
]}
const profile={
  format:'infin-runtime-v1',plans:[...plans,chained],probe:false,
  config:{...config,dns,outbounds:[...config.outbounds,subnet,back,exit],route:{rules:[
    {network:'udp',port:[53],action:'hijack-dns'},
    {network:'tcp',port:[5443],action:'route',outbound:'ByNetwork'},
    {network:'tcp',port:[6443],action:'route',outbound:'Back'},
  ],final:'Smart',default_domain_resolver:'two'}},
}
function detour(target){
 return {...profile,config:{...profile.config,outbounds:profile.config.outbounds.map(o=>o.tag==='A'?{...o,detour:target}:o)}}
}
function testPlan(options){
 return {...profile,plans:[{...plans[0],...options},chained]}
}
// Restricted chains must be pinned all the way to a physical entry.
// A raw detour via a selector cannot prove the final egress.
function exitPlan(codes){
 const outbounds=profile.config.outbounds.map(o=>o.tag==='Exit'?{...o,detour:'A'}:o)
 return {...profile,config:{...profile.config,outbounds},plans:[
   {...plans[0],includeExitCountries:codes,excludeExitCountries:['US']},
   {type:'chain',tag:'Back',outbounds:['Exit'],includeExitCountries:['JP']},
 ]}
}
const samples={
 'exit-region.json':exitPlan(['JP','SG']),
 'bad-region.json':exitPlan(['ZZ']),
 'profile.json':config,
 'runtime.json':profile,
 'chain.json':detour('B'),
 'bad-chain.json':detour('Smart'),
 'bad-detour.json':detour('missing'),
 'bad-timeout.json':testPlan({smartProbe:{timeoutMS:99}}),
 'bad-url.json':testPlan({smartProbe:{nodes:{A:{url:'https://127.0.0.1/generate_204'}}}}),
 'bad-node.json':testPlan({smartProbe:{nodes:{missing:{timeoutMS:500}}}}),
 'bad-policy.json':testPlan({type:'fallback'}),
 'bad-group.json':testPlan({outbounds:['A','missing']}),
 'bad-subnet.json':{...profile,config:{...profile.config,outbounds:[...config.outbounds,{...subnet,infin_subnet:[{test:'gateway:192.168.43.1',target:'missing'}]},back,exit]}},
 'bad-probe.json':{...profile,probe:'false'},
 'bad-launch.json':{...config,experimental:{clash_api:{external_controller:'0.0.0.0:9090'}}},
}
const inputs=[['fixture-id','infin.handoff=isolated-v1']]
for(const file of ['fixture','sing-box','router','integration']) {
 const data=fs.readFileSync(file)
 if(data.readUInt32BE()!==0x7f454c46||data.readUInt16LE(18)!==62) throw Error('Not an amd64 Linux binary: '+file)
 inputs.push([file,data,0o755])
}
inputs.push(['router.ipk',fs.readFileSync('router.ipk')])
if(fs.existsSync('previous.ipk')){
 const prior=fs.readFileSync('previous.ipk')
 if(digest(prior)!=='ecdcdb36d9d70ee588a380de6990b9ef1efe5261baf44623975e30613360fce8')throw Error('Expected 0.2.0-1 upgrade control')
 inputs.push(['previous.ipk',prior])
}
for(const file of ['lease.sh','check.sh']) inputs.push([file,fs.readFileSync(path.join(__dirname,file),'utf8').replace(/\r\n/g,'\n'),0o755])
for(const [name,value] of Object.entries(samples))inputs.push([name,JSON.stringify(value)])
fs.writeFileSync('fixture.tar',tar(inputs),{flag:'wx'})

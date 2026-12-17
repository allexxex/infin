// SPDX-License-Identifier: GPL-3.0-or-later
'use strict'
const {test}=require('node:test')
const assert=require('node:assert/strict')
const vm=require('node:vm'),fs=require('node:fs'),path=require('node:path')
const src=name=>fs.readFileSync(path.join(__dirname,name+'.js'),'utf8')
const c=vm.createContext({issue(message){throw Error(message)}})
vm.runInContext(src('gateway')+'\n;'+src('services')+'\n;globalThis.bytes=gatewayView.bytes',c)
const key=n=>Buffer.alloc(32,n).toString('base64')
const localPublicKey=key(2),localEndpoint='192.168.30.1:51820'
const peer={ip:'10.247.48.2',id:'two',label:'demo'}
const status={connected:true,ids:['two'],peers:[peer],publicKey:key(3),endpoint:'203.0.113.8:51821',localPublicKey,localEndpoint}
const conf=['[Interface]','Address = '+peer.ip+'/32','PrivateKey = '+key(1),'MTU = 1340','','[Peer]','PublicKey = '+localPublicKey,'Endpoint = '+localEndpoint,'AllowedIPs = 192.168.30.7/32','PersistentKeepalive = 25',''].join('\n')
test('mesh QR changes only two peer fields, preserves narrow route, never needs a network call',()=>{
 for(const txt of [conf,conf.replaceAll('\n','\r\n'),conf.replace('MTU =','DNS = 1.1.1.1\nMTU =').replace('192.168.30.7/32','0.0.0.0/0')]){
  const result=c.meshProfile(txt,status)
  assert.equal(result.text,txt.replace(localPublicKey,status.publicKey).replace(localEndpoint,status.endpoint))
  assert.equal(result.label,'demo')
 }
 assert.equal(c.bytes(2048),'2 KiB')
})
test('mesh QR rejects unselected, disconnected, stale, paused and expired devices',()=>{
 for(const diff of [{ids:[]},{connected:false},{localPublicKey:key(4)},{localEndpoint:'192.168.31.1:51820'},{peers:[{...peer,paused:true}]},{peers:[{...peer,expired:true}]},{publicKey:key(4)+'\n'},{endpoint:'not an endpoint'}]){
  assert.throws(()=>c.meshProfile(conf,{...status,...diff}),/WireGuard/)
 }
})
test('mesh QR rejects multiple peers, scripts, mismatched addresses and unsupported fields',()=>{
 for(const file of [conf+conf,conf+'PostUp = test',conf+'Address = 10.247.48.3/32',conf+'AllowedIPs = 0.0.0.0/0',conf.replace(peer.ip,'10.247.48.99'),conf.replace('PrivateKey','PostUp'),conf.replace('/32\nPersistent','/8\nPersistent'),conf.replace('1340','0'),conf.replace('[Peer]','')]){
  assert.throws(()=>c.meshProfile(file,status),/WireGuard/)
 }
})
test('debug domain allowlist accepts exact names and hostname notation only',()=>{
 assert.deepEqual([...c.svcExactHosts('[MITM]\nhostname = A.example.org,a.example.org，b.example.org')],['a.example.org','b.example.org'])
 for(const bad of ['','*','*.example.org','x.example.org:443','https://example.org','127.0.0.1','::1','a..org','a.org\nca-p12 = injected','-test.example.org',Array.from({length:9},(_,i)=>i+'.example.org').join(',')])assert.throws(()=>c.svcExactHosts(bad))
})

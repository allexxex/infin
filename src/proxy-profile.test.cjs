const {test}=require('node:test')
const assert=require('node:assert/strict')
const {readFileSync}=require('node:fs')
const {runInNewContext}=require('node:vm')
const {join}=require('node:path')
const {generateKeyPairSync}=require('node:crypto')
const pair=()=>generateKeyPairSync('x25519')
const key=(k,priv=false)=>k.export({type:priv?'pkcs8':'spki',format:'der'}).subarray(-32).toString('base64')
const {InfinCodec:c,InfinProxyProfile:p}=runInNewContext(['codec','proxy-profile'].map(f=>readFileSync(join(__dirname,f+'.js'),'utf8')).join('\n')+'\n;({InfinCodec,InfinProxyProfile})',{URL,URLSearchParams,TextDecoder,TextEncoder,atob,btoa})
const config=`[Proxy]
v4 = snell, 127.0.0.1, 8044, version=4, psk="qa,secret", reuse=true
v6 = snell, 127.0.0.1, 8066, version=6, psk=fixture
AT = anytls, 127.0.0.1, 8043, password=fixture, sni=example.org
SSH = ssh, 127.0.0.1, 2222, username=demo, password=fixture, server-fingerprint=ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI${key(pair().publicKey).slice(1)}
WG = wireguard, section-name=office
[WireGuard office]
private-key = ${key(pair().privateKey,true)}
self-ip = 10.2.3.4
dns-server = 10.2.3.1
mtu=1280
peer = (public-key=${key(pair().publicKey)}, allowed-ips="10.2.3.0/24,192.168.1.0/24", endpoint=127.0.0.1:12000, keepalive=25)
[Rule]
FINAL,DIRECT`
test('profile protocols round-trip with explicit native sharing fallback',()=>{
 const parsed=p.decode(config)
 assert.equal(parsed.outbounds.length,5)
 assert.equal(c.parse(config).outbounds.length,5)
 assert.equal(parsed.outbounds[0].psk,'qa,secret')
 for(const node of parsed.outbounds){
  const link=c.share(node)
  assert.ok(link,node.tag)
  assert.deepEqual(c.parse(link).outbounds[0],node)
 }
 const wg=parsed.outbounds.at(-1)
 assert.deepEqual(c.parse(JSON.stringify({endpoints:[wg]})).outbounds[0],wg)
 assert.equal(wg.peers[0].persistent_keepalive_interval,25)
 assert.equal(wg.peers[0].allowed_ips.length,2)
 assert.equal(wg.infin_dns,'10.2.3.1')
})
test('unsupported and unpinned options fail with source location but no secrets',()=>{
 for(const def of ['A = ssh, host, 22, username=test, password=secret','B = unknown, host, 22, password=secret','C = snell,host,44,psk=secret,version=3','D = trojan,host,443,password=secret,unknown=secret']){
  assert.throws(()=>p.decode('[Proxy]\n'+def),e=>e.message.includes('第 2 行')&&!e.message.includes('secret'))
 }
 const n=p.decode(config).outbounds[4]
 assert.equal(c.parse(JSON.stringify({...n,system:true})).outbounds.length,0)
 assert.equal(c.parse(JSON.stringify({...n,private_key:'invalid'})).outbounds.length,0)
})
test('external policy lists and profile data never merge unrelated settings',()=>{
 const list=`# any
A = https,example.org,443
B = vmess, localhost, 443, username=0233d11c-15a4-47d3-ade3-48ffca0ce119, ws=true,ws-path=/one, ws-headers=Host:example.org, tls=true
C = hysteria2, example.org, 443, password=q, download-bandwidth=42, port-hopping=8090;9001-9012`
 const out=c.parse(list).outbounds
 assert.equal(out.length,3)
 assert.equal(out[1].transport.headers.Host,'example.org')
 assert.equal(out[2].server_ports[1],'9001:9012')
 assert.equal(out[2].down_mbps,42)
})

test('a paired WireGuard QR profile is importable as an application endpoint and rejects scripts',()=>{
 const conf=`[Interface]
Address = 10.247.84.2/32
PrivateKey = ${key(pair().privateKey,true)}
MTU = 1340

[Peer]
PublicKey = ${key(pair().publicKey)}
Endpoint = 192.168.1.2:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 25
`
 const decoded=c.parse(conf)
 assert.equal(decoded.outbounds[0].type,'wireguard')
 assert.equal(decoded.outbounds[0].peers[0].port,51820)
 assert.equal(c.parse(conf+'PostUp = unsupported').outbounds.length,0)
 assert.equal(c.parse(conf.replace('Address = ','Address = localhost/')).outbounds.length,0)
})

test('server certificate fingerprint and public-key pins stay distinct in imported nodes and native shares',()=>{
 const pin='ab'.repeat(32),spki=Buffer.alloc(32,0x9f).toString('base64')
 const uri='hysteria2://synthetic@loopback.invalid:443/?'
 const cases=[
  [uri+'insecure=1&pinSHA256='+pin.toUpperCase(),'infin_cert_sha256',pin],
  [uri+'pcs='+pin.match(/../g).join(':'),'infin_cert_sha256',pin],
  ['[Proxy]\nTest = https, 127.0.0.1, 443, server-cert-fingerprint-sha256='+pin,'infin_cert_sha256',pin],
  ['[Proxy]\nTest = trojan, 127.0.0.1, 443, password=synthetic, sni=outer.invalid, server-cert-verify-name=cert.invalid','infin_verify_name','cert.invalid'],
  [uri+'sni=outer.invalid&vcn=cert.invalid','infin_verify_name','cert.invalid'],
  [JSON.stringify({outbounds:[{tag:'Demo',type:'hysteria2',server:'127.0.0.1',server_port:443,password:'synthetic',tls:{enabled:true,certificate_public_key_sha256:spki}}]}),'certificate_public_key_sha256',[spki]]
 ]
 for(const [text,key,expected] of cases){
  const r=c.parse(text),node=r.outbounds[0]
  assert.ok(node,JSON.stringify(r.warnings))
  assert.equal(node.tls.insecure,undefined)
  assert.deepEqual(JSON.parse(JSON.stringify(node.tls[key])),expected)
  assert.equal(c.share(node).startsWith('infin://node/'),true)
  assert.deepEqual(c.parse(c.share(node)).outbounds[0],node)
 }
 for(const tail of ['pinSHA256=','pinSHA256=wrong','pinSHA256='+spki,'pinSHA256='+pin+'&pcs='+pin,'pcs='+pin+'&pcs='+pin,'pcs='+pin+'&vcn=sni.invalid','vcn=foo.test&insecure=1','pinpeer='+pin,'vcn=https%3A%2F%2Fbad.test','pcs='+pin+'&disable-sni=true']){
  assert.equal(c.parse(uri+tail).outbounds.length,0)
 }
})

test('structured imports cannot drop or silently downgrade certificate requirements',()=>{
 const pin='ab'.repeat(32), base={name:'Demo',type:'hysteria2',server:'127.0.0.1',port:443,password:'fixture'}
 const parse=fields=>c.parse(JSON.stringify({proxies:[{...base,...fields}]})).outbounds
 for(const key of ['pinSHA256','pcs','Server-Cert-Fingerprint-SHA256']){
  assert.equal(parse({[key]:pin})[0].tls.infin_cert_sha256,pin)
 }
 for(const fields of [{pcs:''},{pcs:pin,pinSHA256:pin},{pcs:pin,vcn:'dns.invalid'},{infin_verify_name:'alt.invalid'},{certificate_public_key_sha256:pin},{'server_cert_fingerprint_sha256':pin},{'certificate-public-key-sha256':pin},{pinSHA256:pin,type:'socks5'},{pcs:pin,type:'http'},{pcs:pin,type:'snell',version:4,psk:'synthetic'}]){
  assert.equal(parse(fields).length,0,JSON.stringify(fields))
 }
 for(const tail of ['pcs=','vcn=','vcn=a.test&VCN=b.test','pcs='+pin+'&PCS='+pin,'pcs='+pin+'&server_cert_verify_name=dns.invalid']){
  assert.equal(c.parse('hy2://fixture@127.0.0.1:443/?'+tail).outbounds.length,0)
 }
})

test('SOCKS5-TLS is never downgraded, credentials, verification and explicit UDP round trip',()=>{
 const pin='bc'.repeat(32)
 const config='[Proxy]\nSecure = socks5-tls, 127.0.0.1, 8443, qa, "password,one", sni=example.org, server-cert-fingerprint-sha256='+pin+'\nSecond = socks5-tls, localhost, 4443, username=qa, password=demo, udp-relay=true'
 const parsed=p.decode(config)
 const [first,both]=parsed.outbounds
 assert.equal(first.type,'socks')
 assert.equal(first.version,'5')
 assert.equal(first.network,'tcp')
 assert.equal(first.password,'password,one')
 assert.equal(first.tls.enabled,true)
 assert.equal(first.tls.server_name,'example.org')
 assert.equal(first.tls.infin_cert_sha256,pin)
 assert.equal(both.network.join(','),'tcp,udp')
 assert.ok(parsed.warnings.some(x=>x.includes('不受这层 TLS')))
 for(const n of [first,both]){
  const link=c.share(n);assert.match(link,/^infin:\/\/node\//)
  assert.deepEqual(c.parse(link).outbounds[0],n)
 }
 for(const scheme of ['socks5-tls','socks5+tls']){
  const [n]=c.parse(scheme+'://qa:demo@localhost:443?sni=example.org&pinSHA256='+pin+'#Mobile').outbounds
  assert.equal(n.tls.infin_cert_sha256,pin)
  assert.equal(n.network,'tcp')
 }
 for(const bad of ['socks5-tls://localhost:443?tls=0','socks5+tls://localhost:443?udp=x',JSON.stringify({...first,version:'4a'}),JSON.stringify({type:'socks5-tls',server:'example.org',port:443,tls:false})]){
  assert.equal(c.parse(bad).outbounds.length,0)
 }
 assert.throws(()=>p.decode('[Proxy]\nA = socks5-tls, example.org, 443, tls=false'))
 const clash=c.parse(JSON.stringify({proxies:[{name:'TLS',type:'socks5',server:'example.org',port:443,tls:true,udp:false}]})).outbounds[0]
 assert.equal(clash.tls.enabled,true);assert.equal(clash.network,'tcp')
})

test('H2 CONNECT, MASQUE, Trust Tunnel H2/H3, HTTPS headers retain TLS, scope and UDP settings',()=>{
 const hash='a9'.repeat(32)
 const fields=['H2 = h2-connect, example.org, 443, demo, "hello,world", max-streams=3, headers=X-First:test;X-Key:one:two, udp-relay=true, server-cert-fingerprint-sha256='+hash,
  'H2Base = h2-connect, example.org,443',
  'H3 = masque, example.org, 443, username=demo, password=sample, alpn=h3',
  'H3TCP = masque, example.org,443,udp-relay=false',
  'Trust = trust-tunnel, example.org, 443, username=demo,password=sample, max-streams=8, headers=X-App:trial',
  'Trust3 = trust-tunnel, example.org,443,demo,sample, h3=true',
  'Web = https, example.org, 443, headers=X-Client:test']
 const r=p.decode('[Proxy]\n'+fields.join('\n'))
 assert.equal(r.outbounds.length,7)
 assert.equal(r.warnings.length,1)
 assert.match(r.warnings[0],/证书指纹已固定/)
 const [h2,plain,h3,tcp,trust,trust3,web]=r.outbounds
 assert.equal(h2.tls.infin_cert_sha256,hash)
 assert.equal(h2.password,'hello,world')
 assert.equal(h2.infin_streams,3)
 assert.equal(h2.headers['X-Key'],'one:two')
 assert.equal(h2.infin_udp,true)
 assert.equal(plain.infin_udp,undefined)
 assert.equal(plain.infin_connect,'h2')
 assert.equal(h3.infin_udp,true)
 assert.equal(h3.infin_connect,'masque')
 assert.equal(tcp.infin_udp,undefined)
 assert.equal(trust.infin_connect,'trust-h2')
 assert.equal(trust.infin_streams,8)
 assert.equal(trust3.infin_connect,'trust-h3')
 assert.equal(web.headers['X-Client'],'test')
 assert.match(c.protocolName(h3),/MASQUE/)
 assert.match(c.protocolName(trust3),/HTTP\/3/)
 for(const n of r.outbounds) {
  assert.equal(n.tls.enabled,true)
  const link=c.share(n)
  assert.match(link,/^infin:\/\/node\//)
  assert.deepEqual(c.parse(link).outbounds[0],n)
 }
 const [yaml]=c.parse(JSON.stringify({proxies:[{type:'trusttunnel',server:'127.0.0.1',port:8443,username:'demo',password:'sample',quic:true,name:'ThirdParty'}]})).outbounds
 assert.equal(yaml.infin_connect,'trust-h3')
})
test('reject malformed credentials, conflicting TLS, unsafe headers and unsupported modes without leaking a secret',()=>{
 for(const bad of ['trust-tunnel,host,443','trust-tunnel,h,443,user,password,udp-relay=true','masque,h,443,tls=false',
 'masque,h,443,alpn=h2','h2-connect,h,443,max-streams=0','h2-connect,h,443,max-streams=1025','h2-connect,h,443,a:b,x',
 'h2-connect,h,443,headers=Proxy-Authorization:secret','h2-connect,h,443,headers=X-a:1;x-A:2','trust-tunnel,h,443,u,p,headers=X-Value:<random-string(16-32)>',
 'h2-connect,h,443,headers=CapSule-Protocol:secret','http,h,443,headers=Host:h','trust-tunnel,h,443,u,p,username=w']){
   assert.throws(()=>p.decode('[Proxy]\nN = '+bad),e=>e.message.includes('第 2 行')&&!e.message.includes('secret'),bad)
 }
 const n={type:'http',infin_connect:'masque',tag:'B',server:'example.org',server_port:443,tls:{enabled:true}}
 for(const diff of [{infin_udp:'true'},{tls:null},{tls:{enabled:false}},{type:'socks'},{infin_connect:'other'},{infin_connect:undefined,infin_udp:true},
  {tls:{...n.tls,max_version:'1.2'}},{tls:{...n.tls,utls:{enabled:true}}},{headers:{Cookie:'q'}},{headers:{'X-value':'a\r\nb'}},{headers:{'X': ['1','2']}},
  {headers:{'X-value':'测'.repeat(700)}},{headers:{'x-name':'\t'}},{path:'/path'},{password:'not-alone'}]){
   assert.equal(c.parse(JSON.stringify({...n,...diff})).outbounds.length,0)
 }
})

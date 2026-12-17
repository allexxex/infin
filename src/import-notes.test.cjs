const test=require('node:test'),assert=require('node:assert/strict')
const fs=require('node:fs'), vm=require('node:vm'), path=require('node:path')
const ctx=vm.createContext({URL, URLSearchParams, TextEncoder, TextDecoder, atob, btoa})
for(const file of ['assets/js-yaml.min.js','src/codec.js'])vm.runInContext(fs.readFileSync(path.join(__dirname,'..',file),'utf8'),ctx)
const codec=vm.runInContext('InfinCodec',ctx)
const link='socks5://127.0.0.1:39000#Local'
test('count subscription entries after blank lines and comments, even near the limit',()=>{
 const text=link+'\r\n'+('   # sample\r\n\r\n').repeat(2600)+link.replace('Local','Last')
 for(const input of [text,btoa(text)]){
  const r=codec.parse(input)
  assert.equal(r.skipped,0)
  assert.deepEqual(Array.from(r.outbounds,n=>n.tag),['Local','Last'])
 }
 const r=codec.parse((link+'\n').repeat(5004))
 assert.equal(r.outbounds.length,5000)
 assert.equal(r.skipped,4)
 assert.match(r.warnings.join(' '),/5000/)
})
test('bad lines are identified without echoing authentication, addresses or unknown schemes',()=>{
 const raw='\r\n# source\r\n'+link+'\r\n\r\nSecretScheme://TOKEN@private.invalid:80#Hidden\r\nvless://TOKEN@private.invalid:443#Hidden'
 for(const input of [raw,btoa(raw)]){
  const r=codec.parse(input),notes=r.warnings.join(' ')
  assert.equal(r.skipped,2)
  assert.equal(r.outbounds.length,1)
  assert.match(notes,/第 5 行.*协议/)
  assert.match(notes,/第 6 行.*VLESS.*UUID/)
  assert.doesNotMatch(notes,/SecretScheme|TOKEN|private|Hidden/i)
 }
})
test('structured imports use entry number and bound diagnostic volume',()=>{
 const rows=[{type:'socks',tag:'ok',server:'127.0.0.1',server_port:39001}, {type:'selector'},...Array(40).fill({type:'socks',server:'sensitive.invalid',server_port:'token'})]
 const r=codec.parse(JSON.stringify({outbounds:rows}))
 assert.equal(r.skipped,40)
 assert.equal(r.outbounds.length,1)
 assert.match(r.warnings.join(' '),/第 3 项.*端口/)
 assert.doesNotMatch(r.warnings.join(' '),/sensitive|token/)
 assert.ok(r.warnings.length<12)
 assert.match(r.warnings.join(' '),/40/)
})
test('a malformed untrusted scheme never becomes text in an import warning',()=>{
 const r=codec.parse('keysecret://opaque@host.invalid:443')
 assert.equal(r.outbounds.length,0)
 assert.match(r.warnings[0],/第 1 行.*协议/)
 assert.doesNotMatch(r.warnings.join(' '),/keysecret|opaque|host\.invalid/i)
})

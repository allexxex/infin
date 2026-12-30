'use strict'
const {test}=require('node:test')
const assert=require('node:assert/strict')
const {gzipSync}=require('node:zlib')
const {validatePin,select,discover,archivePin,updateFiles,nextServer}=require('./server-upstream.cjs')
const current={version:'1.14.9',commit:'a'.repeat(40),sha256:'b'.repeat(64)}
const fresh={version:'1.14.12',commit:'c'.repeat(40),sha256:'d'.repeat(64)}
const release=v=>({tag_name:'v'+v,published_at:'2026-01-01',prerelease:false,draft:false})
test('Choose the highest newer supported patch, never previews or other series',()=>{
  const ignored=['1.14.9','1.14.8','1.15.0','1.14.013','1.14.13-beta','1.14.14+build','1.14.15/x','2.0.0'].map(release)
  ignored.push({...release('1.14.21'),draft:true},{...release('1.14.22'),prerelease:true},{...release('1.14.23'),published_at:null})
  assert.equal(select(ignored,current.version),null)
  assert.equal(select([...ignored,release('1.14.12'),release('1.14.10')],current.version),'1.14.12')
  assert.equal(nextServer('0.3.99'),'0.3.100')
  assert.throws(()=>nextServer('0.3.9999999'))
  for(const p of [{version:'1.15.0'},{commit:'../bad'},{sha256:'a'},{url:'https://example.org'}]){
    assert.throws(()=>validatePin({...fresh,...p}))
  }
})
test('Archive must be bound to the exact tagged Git commit',()=>{
  const tar=Buffer.alloc(1024)
  tar.write('g',156)
  tar.write('52 comment='+fresh.commit+'\n',512)
  const bytes=gzipSync(tar)
  assert.equal(archivePin(fresh.version,fresh.commit,bytes).commit,fresh.commit)
  assert.throws(()=>archivePin(fresh.version,current.commit,bytes))
})
test('No update is a no-op. Do not publish pending manual changes as automatic releases',async()=>{
  const req=async path=>path.includes('per_page')?[release(current.version)]:null
  assert.equal(await discover(current,'0.3.23','manual',req),'skip')
  assert.equal(await discover(current,'0.3.23','Linux Server 0.3.23: update sing-box to 1.14.9',req),'retry')
  await assert.rejects(discover(current,'0.3.23','manual',async path=>path.includes('per_page')?[release(fresh.version)]:null),/pending/)
  assert.equal(await discover(fresh,'0.3.24','manual',async path=>path.includes('per_page')?[release(fresh.version)]:release('0.3.24')),'skip')
})
test('Scan past preview-only pages and recheck stable status before downloading',async()=>{
  const query=async path=>{
    if(path.endsWith('&page=1'))return Array(100).fill(release('1.15.0'))
    if(path.endsWith('&page=2'))return [release(fresh.version),release(current.version)]
    if(path.includes('server-v'))return release('0.3.23')
    if(path.endsWith('tags/v1.14.12'))return {...release(fresh.version),prerelease:true}
    assert.fail(path)
  }
  await assert.rejects(discover(current,'0.3.23','manual',query),/release changed/)
})
test('Update the independent server version, pins and guide together while retaining historical instructions',()=>{
  const files=[JSON.stringify(current),'const serverVersion = "0.3.23"\n',
    '# infin Server · Linux 0.3.23\nsing-box 1.14.9\ninfin-server-0.3.23\nsing-box-1.14.9-source.tar.gz\n从 0.3.23 起']
  files.push('[Server v0.3.23](https://github.com/allexxex/infin/releases/tag/server-v0.3.23)\n'+
    ['amd64','arm64'].map(a=>'/releases/download/server-v0.3.23/infin-server-linux-'+a+'.tar.gz').join('\n')+
    '\n/releases/download/v0.3.23/infin.zip')
  const [json,code,guide,home]=updateFiles(files,fresh)
  assert(home.includes('[Server v0.3.24]')&&home.includes('/releases/download/v0.3.23/infin.zip'))
  assert.equal(home.split('/releases/download/server-v0.3.24/').length,3)
  assert.throws(()=>updateFiles([...files.slice(0,3),'missing links'],fresh))
  assert.deepEqual(JSON.parse(json),fresh)
  assert.equal(code,'const serverVersion = "0.3.24"\n')
  assert.equal(guide,'# infin Server · Linux 0.3.24\nsing-box 1.14.12\ninfin-server-0.3.24\nsing-box-1.14.12-source.tar.gz\n从 0.3.23 起')
  assert.throws(()=>updateFiles(files,current))
  assert.throws(()=>updateFiles(files,{...fresh,version:'1.14.8'}))
  assert.throws(()=>updateFiles([...files.slice(0,2),'drift'],fresh))
})

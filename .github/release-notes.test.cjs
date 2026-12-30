'use strict'
const {test}=require('node:test')
const assert=require('node:assert/strict')
const {notes}=require('./release-notes.cjs')
const original='> [!WARNING]\n> 先备份\n\n## 详细记录\n\n保留正文和链接。'
const sums='SHA256SUMS.txt'
const android=['universal','arm64-v8a','armeabi-v7a','x86_64'].map(a=>'infin-android-'+a+'-preview.apk')
const linux=prefix=>['amd64','arm64','armv7'].map(a=>'infin-'+prefix+'-linux-'+a+'.tar.gz')
const server=linux('server').slice(0,2).concat('sing-box-1.14.12-source.tar.gz',sums)
const apple=['infin-ios-0.3.18-r1-unsigned.ipa','infin-tvos-0.3.18-r1-unsigned.ipa',sums]
const desktop=['infin-0.3.18-windows-x64-portable.zip','infin-0.3.18-windows-x64.msi','infin-0.3.18-macos-universal.zip',
  'infin-router_0.3.18-1_all.ipk',...android,...linux('desktop'),...linux('console'),...linux('router-core'),...linux('core-1.14.9'),sums]
for(const [tag,files,title] of [['server-v0.3.24',server,'infin Server v0.3.24 · Linux · sing-box 1.14.12'],
  ['ios-v0.3.18-r1',apple,'infin Apple v0.3.18 R1'],['android-v0.3.17',[sums,...android],'infin Android v0.3.17'],
  ['v0.3.18',desktop,'infin 客户端 v0.3.18']]){
  test(tag+' preserves warnings, folds full notes, and links only to assets in this release',()=>{
    const r=notes(tag,original,files)
    assert(r.name.startsWith(title))
    assert(r.body.startsWith('> [!WARNING]\n> 先备份\n\n'))
    assert.equal(r.body.split('先备份').length,2)
    assert(r.body.includes('#按平台下载')&&r.body.includes('## 详细记录')&&r.body.endsWith('</details>'))
    const links=[...r.body.matchAll(/\/releases\/download\/([^/]+)\/([^)]*)\)/g)]
    assert(links.length>=3)
    for(const [,target,file] of links)assert(target===tag&&files.includes(file))
    assert.throws(()=>notes(tag,original,files.filter(n=>n!==sums)))
    assert.throws(()=>notes(tag,original,files.filter(n=>n!==links[0][2])))
  })
}
test('Unknown tags cannot create downloads',()=>{
  for(const tag of ['v0.3.18-rc1','ios-v0.3.18-r1/..','server-v0.3.24\nbad','linux-v0.3.18']){
    assert.throws(()=>notes(tag,original,desktop))
  }
})

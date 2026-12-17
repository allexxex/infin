// SPDX-License-Identifier: GPL-3.0-or-later
const test = require('node:test')
const assert = require('node:assert/strict')
const { spawnSync } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const os = require('node:os')
const { createHash } = require('node:crypto')

function packages(t) {
 const root = fs.mkdtempSync(path.join(os.tmpdir(),'infin-download-'))
 t.after(()=>fs.rmSync(root, {recursive:true,force:true}))
 const file = path.join(root,'src','download.cjs')
 fs.mkdirSync(path.dirname(file))
 fs.copyFileSync(path.join(__dirname,'download.cjs'),file)
 const dir=path.join(root,'packages')
 const names={
  Windows:'infin-0.2.1-windows-x64-portable.zip',
  macOS:'infin-0.2.1-macos-local.tar.gz',
  Linux:'infin-core-linux-arm64.tar.gz',
  Apple:'infin-apple-0.2.1-source.zip',
  Android:'infin-android-universal-preview.apk',
  OpenWrt:'infin-router_0.2.1-1_all.ipk'
 }
 for(const [platform,name] of Object.entries(names)){
  const dest=path.join(dir,platform)
  fs.mkdirSync(dest,{recursive:true})
  const rows=[name,'README.md'].map(f=>{
   fs.writeFileSync(path.join(dest,f),f)
   return createHash('sha256').update(f).digest('hex')+'  '+f
  })
  fs.writeFileSync(path.join(dest,'SHA256SUMS.txt'),rows.join('\n')+'\n')
 }
 return {root,dir,names,run:()=>spawnSync(process.execPath,[file],{cwd:dir,encoding:'utf8'})}
}
test('download catalog distinguishes local build kits, APK, enhanced core, router and portable package',t=>{
 const {root,names,run}=packages(t)
 const out=run()
 assert.equal(out.status,0,out.stderr)
 assert.match(out.stdout,/Verified 6 package files/)
 const html=fs.readFileSync(path.join(root,'下载与验收.html'),'utf8')
 for (const [p,n] of Object.entries(names)) assert.ok(html.includes('href="packages/'+p+'/'+n+'" download'))
 for(const label of ['通用 · 本机构建套件','通用 · 预览 APK','ARM64 · 增强内核','x64 · 免安装版','LuCI 与服务','Xcode 工程源码']) assert.ok(html.includes(label))
 assert.equal((html.match(/ download>/g)||[]).length,6)
 const checks=fs.readFileSync(path.join(root,'SHA256SUMS.txt'),'utf8').trim().split('\n')
 assert.equal(checks.length,12)
})
test('download catalog rejects a changed file or traversal before it writes the page',t=>{
 const {root,dir,names,run}=packages(t)
 fs.appendFileSync(path.join(dir,'macOS',names.macOS),'changed')
 assert.match(run().stderr,/Hash mismatch/)
 fs.writeFileSync(path.join(dir,'macOS','SHA256SUMS.txt'),'f'.repeat(64)+'  ../README.md\n')
 assert.match(run().stderr,/Invalid checksum/)
 assert.equal(fs.existsSync(path.join(root,'下载与验收.html')),false)
 assert.equal(fs.existsSync(path.join(root,'SHA256SUMS.txt')),false)
})

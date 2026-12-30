// SPDX-License-Identifier: GPL-3.0-or-later
'use strict'
const test=require('node:test')
const assert=require('node:assert/strict')
const {parseServerPins}=require('./quic.cjs')
const versions=[
 ['github.com/sagernet/sing-quic','v0.7.2-0.20261225235405-bde8d2c8158b'],
 ['github.com/sagernet/quic-go','v0.61.0-sing-box-mod.16'],
 ['github.com/sagernet/sing','v0.9.7-0.20261215065025-7151e5119da6']
]
const mod={Module:{Path:'github.com/sagernet/sing-box'},Require:versions.map(([Path,Version])=>({Path,Version}))}
const hash=i=>'h1:'+Buffer.alloc(32,i).toString('base64')
const rows=versions.map(([name,v],i)=>name+' '+v+' '+hash(i))
const sums=rows.join('\r\n')
test('Server overlay resolves exact upstream module pins, ignoring older sums and go.mod-only entries',()=>{
 const pins=parseServerPins(mod,sums+'\n'+rows[0].replace(versions[0][1],'v0.1.0')+'\n'+rows[2].replace(' h1:','/go.mod h1:'))
 for(const [i,[name,version]] of versions.entries())assert.deepEqual(pins.get(name),{version,sum:hash(i)})
})
test('Server overlay refuses ambiguous, redirected, excluded or unpinned modules',()=>{
 assert.throws(()=>parseServerPins({...mod,Module:{Path:'other'}},sums))
 for(const dependency of mod.Require){
  const wrong={Path:'./other'}
  for(const replacement of [{Old:dependency,New:wrong},{Old:wrong,New:dependency}]){
   assert.throws(()=>parseServerPins({...mod,Replace:[replacement]},sums))
  }
  assert.throws(()=>parseServerPins({...mod,Exclude:[dependency]},sums))
  assert.throws(()=>parseServerPins({...mod,Require:[...mod.Require,dependency]},sums))
  assert.throws(()=>parseServerPins({...mod,Require:mod.Require.filter(m=>m!==dependency)},sums))
  assert.throws(()=>parseServerPins(mod,sums.replace(dependency.Version,dependency.Version+'/go.mod')))
 }
 for(const bad of [sums+'\n'+rows[0],sums.replace('h1:','h2:'),sums.replace('h1:','h1:!'),sums+' extra']){
  assert.throws(()=>parseServerPins(mod,bad))
 }
})

// SPDX-License-Identifier: GPL-3.0-or-later
// A virtual, verified copy of both pinned QUIC modules lets us add a
// locked read-only accessors and independent ACK/loss statistics. Do not modify the module
// cache, replace the dialer, unwrap network sockets or hook any payloads.
'use strict'
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto')
const {execFileSync}=require('node:child_process')
const inputs=[
 ['github.com/sagernet/sing-quic','v0.7.2-0.20261207120018-a512d1004402','h1:u9bJHqVGlHXZSeMaluRpqzUzmuY5h+T3CUM/BXixEi0=','infinquic'],
 ['github.com/sagernet/quic-go','v0.61.0-sing-box-mod.16','h1:lbYSW7JcDaNnBKIc6x4c8FHGrQXQ9i5DuYXQrzbe5QA=','infinquicgo'],
]
const read=f=>fs.readFileSync(f,'utf8')
const sum=bytes=>crypto.createHash('sha256').update(bytes).digest('hex')
// Only the Linux Server builder opts into the pins from a verified upstream
// archive. Other platforms still use their own reviewed module snapshots.
const serverModules=[...inputs.map(([repo])=>repo),'github.com/sagernet/sing']
function parseServerPins(mod,sums){
 if(mod.Module?.Path!=='github.com/sagernet/sing-box')throw Error('Unexpected upstream module')
 const result=new Map(),lines=sums.trim().split(/\r?\n/).map(s=>s.trim().split(/\s+/))
 for(const repo of serverModules){
  const required=mod.Require?.filter(m=>m.Path===repo)
  if(required?.length!==1||mod.Replace?.some(r=>r.Old.Path===repo||r.New.Path===repo)||mod.Exclude?.some(e=>e.Path===repo))
   throw Error('Expected one unmodified requirement for '+repo)
  const version=required[0].Version
  if(!/^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(version))throw Error('Unexpected module version for '+repo)
  const rows=lines.filter(([p,v])=>p===repo&&v===version)
  if(rows.length!==1||rows[0].length!==3||!/^h1:[A-Za-z0-9+/]{43}=$/.test(rows[0][2]))throw Error('Missing or ambiguous module checksum for '+repo)
  result.set(repo,{version,sum:rows[0][2]})
 }
 return result
}
function serverPins(root){
 const go=args=>execFileSync('go',args,{cwd:root,encoding:'utf8',env:{...process.env,GOWORK:'off',GOTOOLCHAIN:'local'}})
 const pins=parseServerPins(JSON.parse(go(['mod','edit','-json'])),read(path.join(root,'go.sum')))
 // A transitive requirement must not select a different version.
 const selected=go(['list','-mod=readonly','-m','-f','{{.Path}} {{.Version}}{{if .Replace}} replaced{{end}}',...serverModules]).trim().split(/\r?\n/).sort()
 const expected=serverModules.map(repo=>repo+' '+pins.get(repo).version).sort()
 if(selected.join('\n')!==expected.join('\n'))throw Error('Selected modules differ from the verified upstream pins')
 return pins
}
function files(root,dir=''){
 const all=[]
 for(const ent of fs.readdirSync(path.join(root,dir),{withFileTypes:true})){
  const f=path.posix.join(dir,ent.name)
  if(ent.isDirectory())all.push(...files(root,f))
  else if(ent.isFile()&&!f.includes('\n'))all.push(f)
  else throw Error('Unexpected sing-quic cache entry')
 }
 return all
}
function collect(root,source,[repo,version,pinned,folder]){
 const desc=repo+'@'+version
 const download=JSON.parse(execFileSync('go',['mod','download','-json',desc],{cwd:root,encoding:'utf8',env:{...process.env,GOWORK:'off',GOTOOLCHAIN:'local'}}))
 if(download.Path!==repo||download.Version!==version||download.Sum!==pinned||!download.Dir)throw Error('Unexpected module download for '+repo)
 const cache=download.Dir,list=files(cache).sort()
 const h=crypto.createHash('sha256')
 for(const name of list){
  const file=path.join(cache,name)
  h.update(sum(fs.readFileSync(file))+'  '+desc+'/'+name+'\n')
  if(/\.go$/.test(name)||['go.mod','go.sum','LICENSE'].includes(name))source.set(folder+'/'+name,file)
 }
 if('h1:'+h.digest('base64')!==pinned)throw Error('Unexpected sing-quic module contents')
}
// Observe acknowledgable application packets consistently for all congestion
// controllers. Count no handshake, pure ACK, path validation or MTU probes.
// Spurious losses are retracted only if the tracked loss was actually counted.
// The observer uses the same lifetime as the existing bounded loss tracker.
function moduleMap(root,pins){
 let mod=read(path.join(root,'go.mod')).replace(/\r/g,'').trimEnd()+'\n'
 const source=new Map(),patched=new Map()
 for(const [repo,defaultVersion,defaultSum,folder] of inputs){
  const {version,sum}=pins?pins.get(repo):{version:defaultVersion,sum:defaultSum}
  if((!pins&&!mod.includes(repo+' '+version))||mod.includes('=> ./'+folder+'\n'))throw Error('Expected fresh sing-box module: '+repo)
  collect(root,source,[repo,version,sum,folder])
  mod+='\nreplace '+repo+' => ./'+folder+'\n'
 }
 function patch(name,...replacements){
  const f='infinquicgo/'+name
  let s=read(source.get(f)).replace(/\r/g,'')
  for(const [before,after] of replacements){
   if(s.split(before).length!==2)throw Error('Unexpected quic-go source: '+name+' '+before)
   s=s.replace(before,()=>after)
  }
  patched.set(f,'// Modified by infin for local transport statistics, 2026-12-17.\n'+s)
  source.delete(f)
 }
 patch('internal/utils/connstats.go',['type ConnectionStats struct {','type ConnectionStats struct {\n\tInfinSent atomic.Uint64\n\tInfinLost atomic.Uint64'])
 patch('internal/ackhandler/lost_packet_tracker.go',['type lostPacket struct {','type lostPacket struct {\n\tinfinCounted bool'])
 patch('internal/ackhandler/sent_packet_handler.go',
  ['isAckEliciting := p.IsAckEliciting()',[
   'isAckEliciting := p.IsAckEliciting()',
   '\tif (encLevel == protocol.Encryption0RTT || encLevel == protocol.Encryption1RTT) && isAckEliciting && !isPathProbePacket && !isPathMTUProbePacket {',
   '\t\th.connStats.InfinSent.Add(1)',
   '\t}'].join('\n')],
  ['h.lostPackets.Add(pn, p.SendTime)',[
   'h.lostPackets.Add(pn, p.SendTime)',
   '\t\t\t\tif !p.isPathProbePacket && !p.IsPathMTUProbePacket && p.IsAckEliciting() {',
   '\t\t\t\t\th.lostPackets.lostPackets[len(h.lostPackets.lostPackets)-1].infinCounted = true',
   '\t\t\t\t\th.connStats.InfinLost.Add(1)',
   '\t\t\t\t}'].join('\n')],
  ['h.lostPackets.Delete(pn)',[
   'for _, lost := range h.lostPackets.lostPackets {',
   '\t\t\tif lost.PacketNumber == pn && lost.infinCounted {',
   '\t\t\t\th.connStats.InfinLost.Add(^uint64(0))',
   '\t\t\t\tbreak',
   '\t\t\t}',
   '\t\t}',
   '\t\th.lostPackets.Delete(pn)'].join('\n')])
 return {source,mod,patched}
}
function additions(save){
 save('infinquicgo/infin_counters.go',[
  '// SPDX-License-Identifier: MIT',
  'package quic',
  'func(c *Conn) InfinStats() (sent,lost uint64) {',
  ' lost=c.connStats.InfinLost.Load()',
  ' sent=c.connStats.InfinSent.Load()',
  ' return',
  '}',''].join('\n'))
 for(const name of ['hysteria2','tuic']){
  save('infinquic/'+name+'/infin_counters.go',`// SPDX-License-Identifier: GPL-3.0-or-later
package ${name}

import "github.com/sagernet/quic-go"

// The session pointer is immutable once it is published under connAccess.
func (c *Client) InfinQUIC() *quic.Conn {
 if !c.connAccess.TryLock(){return nil}
 defer c.connAccess.Unlock()
 if c.conn==nil{return nil}
 return c.conn.quicConn
}
`)
  save('protocol/'+name+'/infin_counters.go',`//go:build with_quic

package ${name}
import "github.com/sagernet/quic-go"

func (h *Outbound) InfinQUIC() *quic.Conn {return h.client.InfinQUIC()}
`)
 }
 for(const name of ['vmess','vless','trojan']){
  save('protocol/'+name+'/infin_counters.go',`//go:build with_quic

package ${name}
import "github.com/sagernet/quic-go"

func(h *Outbound) InfinQUIC() *quic.Conn {
 if q,ok:=h.transport.(interface{InfinQUIC() *quic.Conn});ok{return q.InfinQUIC()}
 return nil
}
`)
 }
 save('transport/v2rayquic/infin_counters.go',`//go:build with_quic

package v2rayquic
import "github.com/sagernet/quic-go"

func(c *Client) InfinQUIC() *quic.Conn {
 if conn:=c.conn.Load();conn!=nil{return conn.Conn}
 return nil
}
`)
 save('experimental/infinquality/counters.go',read(path.join(__dirname,'quic.go.in')))
}
function overlay(root,out,replace,pins){
 const {source,mod,patched}=moduleMap(root,pins)
 for(const [name,body] of patched){
  const dest=path.join(out,name)
  fs.mkdirSync(path.dirname(dest),{recursive:true})
  fs.writeFileSync(dest,body)
  replace[path.join(root,name)]=dest
 }
 const file=path.join(out,'go.mod')
 fs.writeFileSync(file,mod)
 replace[path.join(root,'go.mod')]=file
 for(const [name,src] of source)replace[path.join(root,name)]=src
}
module.exports={moduleMap,additions,overlay,serverPins,parseServerPins}
// Apple gomobile assembles a throw-away, already verified source tree.
if(require.main===module){
 const root=path.resolve(process.argv[2])
 if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'experimental','tunnel')))throw Error('Expected temporary Apple source')
 const {source,mod,patched}=moduleMap(root)
 const write=(name,body)=>{
  const dest=path.join(root,name)
  fs.mkdirSync(path.dirname(dest),{recursive:true})
  fs.writeFileSync(dest,body,{flag:'wx'})
 }
 for(const [name,src] of source)write(name,fs.readFileSync(src))
 for(const [name,body] of patched)write(name,body)
 additions(write)
 fs.writeFileSync(path.join(root,'go.mod'),mod)
}

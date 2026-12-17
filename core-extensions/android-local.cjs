// SPDX-License-Identifier: GPL-3.0-or-later
// Keep established device-local and verified on-link Linux TCP when an interface event
// triggers a reset. Explicit resets, packet sockets and shutdown still use
// the normal close path. No sockets are recreated or application bytes sent.
'use strict'
const fs=require('node:fs'),path=require('node:path')
module.exports=function androidLocal(patch,save){
 patch('route/network.go',[
  'func (r *NetworkManager) ResetNetwork(ctx context.Context) {\n\tif r.connectionManager != nil {\n\t\tr.connectionManager.CloseAll()\n\t}',
  `func (r *NetworkManager) ResetNetwork(ctx context.Context) {
 r.infinResetNetwork(ctx, false)
}
func (r *NetworkManager) infinResetNetwork(ctx context.Context, linkChange bool) {
 if r.connectionManager != nil {
  if tracked, ok := r.connectionManager.(*ConnectionManager); ok && linkChange {
   tracked.infinCloseTracked(true)
  } else {
   r.connectionManager.CloseAll()
  }
 }`
 ],['if resetNetwork {\n\t\tr.ResetNetwork(ctx)\n\t}','if resetNetwork {\n\t\tr.infinResetNetwork(ctx, true)\n\t}'])
 patch('route/conn.go',['type ConnectionManager struct {','type ConnectionManager struct {\n infinLinks infinLAN'],['return &ConnectionManager{','return &ConnectionManager{\n infinLinks:infinReadLAN(),'],[
  'func (m *ConnectionManager) CloseAll() {',
  `func (m *ConnectionManager) CloseAll() { m.infinCloseTracked(false) }
func (m *ConnectionManager) infinCloseTracked(keepLocal bool) {
 var lan map[*net.TCPConn]bool
 if keepLocal{lan=m.infinKeepLAN()}`
 ],['closers = append(closers, element.Value)',`tcp,_:=element.Value.(*net.TCPConn)
if keepLocal && (infinLocalTCP(element.Value)||lan[tcp]&&infinTCPReady(tcp)){
 // Keep the entry tracked for a later explicit reset or stop.
 element = nextElement
 continue
}
closers = append(closers, element.Value)`])
 save('route/infin_lan_linux.go',fs.readFileSync(path.join(__dirname,'local-lan.go.in'),'utf8'))
 save('route/infin_lan_other.go',`//go:build !linux || android

package route
import "net"
type infinLAN struct{}
func infinReadLAN() infinLAN{return infinLAN{}}
func (m *ConnectionManager) infinKeepLAN() map[*net.TCPConn]bool{return nil}
`)
 save('route/infin_local.go',fs.readFileSync(path.join(__dirname,'android-local.go.in'),'utf8'))
 save('route/infin_established_linux.go',`package route
import "golang.org/x/sys/unix"

func infinEstablished(fd uintptr) bool {
 state,err:=unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
 return err==nil && state!=nil && state.State==unix.BPF_TCP_ESTABLISHED
}
`)
 save('route/infin_established_darwin.go',`package route
import "golang.org/x/sys/unix"

func infinEstablished(fd uintptr) bool {
 state,err:=unix.GetsockoptTCPConnectionInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_CONNECTION_INFO)
 const established = 4 // XNU netinet/tcp_fsm.h TCPS_ESTABLISHED
 return err==nil && state!=nil && state.State==established
}
`)
 save('route/infin_established_windows.go',`package route
import (
 "encoding/binary"
 "golang.org/x/sys/windows"
)

func infinEstablished(fd uintptr) bool {
 var version [4]byte
 var info [128]byte
 var n uint32
 // mstcpip.h, SIO_TCP_INFO, version 0. State uses TCPSTATE, not MIB_TCP_STATE.
 const established = 4
 err:=windows.WSAIoctl(windows.Handle(fd),0xd8000027,&version[0],4,&info[0],uint32(len(info)),&n,nil,0)
 return err==nil && n>=4 && binary.LittleEndian.Uint32(info[:4])==established
}
`)
 save('route/infin_established_other.go',`//go:build !linux && !windows && !darwin

package route
func infinEstablished(uintptr) bool {return false}
`)
}
if(require.main===module){
 const root=path.resolve(process.argv[2])
 if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'go.mod')))throw Error('temporary source not found')
 const save=(f,value)=>{fs.mkdirSync(path.dirname(path.join(root,f)),{recursive:true});fs.writeFileSync(path.join(root,f),value)}
 module.exports((f,...pairs)=>{
  let value=fs.readFileSync(path.join(root,f),'utf8').replace(/\r/g,'')
  for(const [from,to,n=1] of pairs){
   if(value.split(from).length!==n+1)throw Error('Unexpected source in '+f+' '+from)
   value=value.replaceAll(from,()=>to)
  }
  save(f,value)
 },save)
}

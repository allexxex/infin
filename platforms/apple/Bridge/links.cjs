// SPDX-License-Identifier: GPL-3.0-or-later
// Extend the standard SOCKS/HTTP dialers without changing stock node behavior.
'use strict'
const fs=require('node:fs'),path=require('node:path')
function install(root,patch,save){
 patch('option/simple.go',['type HTTPOutboundOptions struct {',"type HTTPOutboundOptions struct {\n InfinConnect string `json:\"infin_connect,omitempty\"`\n InfinUDP bool `json:\"infin_udp,omitempty\"`\n InfinStreams int `json:\"infin_streams,omitempty\"`"])
 patch('protocol/http/outbound.go',['detour, err := tls.NewDialerFromOptions(outboundDialer, tls.ClientOptions{',
 'if options.InfinConnect!=""||options.InfinStreams!=0||options.InfinUDP{return newInfinConnect(ctx,tag,logger,options,outboundDialer)}\n detour, err := tls.NewDialerFromOptions(outboundDialer, tls.ClientOptions{'])
 for(const name of ['http_pool','http_stream','http_udp']){
  save('protocol/http/infin_'+name+'.go',fs.readFileSync(path.join(__dirname,name+'.go.in'),'utf8'))
 }
 patch('option/simple.go',['type SOCKSOutboundOptions struct {','type SOCKSOutboundOptions struct {\n OutboundTLSOptionsContainer'])
 patch('protocol/socks/outbound.go',['"github.com/sagernet/sing-box/common/dialer"','"github.com/sagernet/sing-box/common/dialer"\n "github.com/sagernet/sing-box/common/tls"'],
 ['outbound := &Outbound{',`if options.TLS!=nil {
    if options.Network==""{options.Network=N.NetworkTCP}
    if !options.TLS.Enabled||version!=socks.Version5{return nil,E.New("TLS requires SOCKS5")}
    secure,err:=tls.NewDialerFromOptions(outboundDialer,tls.ClientOptions{
      Context:ctx,Logger:logger,ServerAddress:options.Server,Options:*options.TLS,DomainResolver:options.DomainResolver,
    })
    if err!=nil{return nil,err}
    outboundDialer=&infinSocksTransport{Dialer:outboundDialer,secure:secure}
   }
   outbound := &Outbound{`])
 save('protocol/socks/infin_transport.go',`// SPDX-License-Identifier: GPL-3.0-or-later
package socks
import (
 "context"
 "net"
 M "github.com/sagernet/sing/common/metadata"
 N "github.com/sagernet/sing/common/network"
)
// TLS protects the authenticated TCP control channel and TCP streams.
// Standard SOCKS5 UDP ASSOCIATE uses a separate unencrypted datagram path.
// Only profiles explicitly enabling UDP are issued with that capability.
type infinSocksTransport struct {
 N.Dialer
 secure N.Dialer
}
func (d *infinSocksTransport) DialContext(ctx context.Context,network string,dst M.Socksaddr)(net.Conn,error){
 if N.NetworkName(network)==N.NetworkUDP{return d.Dialer.DialContext(ctx,network,dst)}
 return d.secure.DialContext(ctx,network,dst)
}
`)
}
module.exports=install
if(require.main===module){
 const root=path.resolve(process.argv[2])
 if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'go.mod')))throw Error('temporary source not found')
 const save=(f,value)=>{fs.mkdirSync(path.dirname(path.join(root,f)),{recursive:true});fs.writeFileSync(path.join(root,f),value)}
 install(root,(f,...pairs)=>{
  let value=fs.readFileSync(path.join(root,f),'utf8').replace(/\r/g,'')
  for(const [from,to] of pairs){
   if(value.split(from).length!==2)throw Error('Unexpected source in '+f+' '+from)
   value=value.replace(from,()=>to)
  }
  save(f,value)
 },save)
}

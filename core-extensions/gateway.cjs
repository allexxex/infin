// SPDX-License-Identifier: GPL-3.0-or-later
// Only a separately started userspace gateway opts into this bounded,
// process-local control. No new listener, admin token or external WG IPC.
'use strict'
const fs=require('node:fs'),path=require('node:path')
module.exports=function gateway(patch,save){
 const add=(destination,template)=>save(destination,fs.readFileSync(path.join(__dirname,'gateway_'+template+'.go.in'),'utf8'))
 add('adapter/infin_gateway.go','interface')
 add('experimental/clashapi/infin_gateway.go','control')
 add('transport/wireguard/infin_gateway.go','leases')
 const leases='InfinLeases []struct{Paused bool; Until int64}'
 patch('option/wireguard.go',['type WireGuardEndpointOptions struct {','type WireGuardEndpointOptions struct {\n '+leases+' `json:"infin_leases,omitempty"`\n'])
 patch('transport/wireguard/endpoint_options.go',['type EndpointOptions struct {','type EndpointOptions struct {\n'+leases+'\n'])
 patch('protocol/wireguard/endpoint.go',
  ['InfinBind: options.InfinBind,','InfinBind: options.InfinBind, InfinLeases: options.InfinLeases,'],
  ['func (w *Endpoint) PortMTU()', 'func (w *Endpoint) InfinGateway() adapter.InfinGateway {return w.endpoint}\nfunc (w *Endpoint) PortMTU()'])
 patch('transport/wireguard/endpoint.go',
  ['type Endpoint struct {','type Endpoint struct {\ninfinAccess *infinGateway\n'],
  ['var allowedPrefixBuilder netipx.IPSetBuilder','access,err:=newInfinGateway(options,peers); if err!=nil{return nil,err}\nvar allowedPrefixBuilder netipx.IPSetBuilder'],
  ['options:        options,','options:        options, infinAccess:access,'],
  ['ipcConf.WriteString(peer.GenerateIpcLines())','if e.infinAccess==nil {ipcConf.WriteString(peer.GenerateIpcLines())}'],
  ['return E.Cause(err, "setup wireguard: \\n", ipcConf.String())','if e.infinAccess!=nil{return errInfinGateway}; return E.Cause(err, "setup wireguard: \\n", ipcConf.String())'],
  ['e.device = wgDevice','if e.infinAccess!=nil {if err=e.startInfinGateway(wgDevice);err!=nil{wgDevice.Close();return err}} else {e.device=wgDevice}'],
  ['e.device.Close()','e.infinStopTimers(); e.device.Close()'])
 patch('experimental/clashapi/infin_control.go',['var quality infinquality.Collector','infinGatewayRoutes(r,outbounds,manager)\n var quality infinquality.Collector'])
}

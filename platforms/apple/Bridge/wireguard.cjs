// SPDX-License-Identifier: GPL-3.0-or-later
// Use a WireGuard profile's own literal DNS address only for destinations
// dialled inside that endpoint. Do not enable gateway or interface controls.
'use strict'
const fs=require('node:fs'),path=require('node:path')
const root=path.resolve(process.argv[2])
if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'experimental','tunnel')))throw Error('Expected temporary Apple source')
function patch(name,edits){
 const file=path.join(root,name)
 let body=fs.readFileSync(file,'utf8').replace(/\r/g,'')
 if(body.includes('infinDNS')||body.includes('InfinDNS'))throw Error('Already applied WireGuard DNS')
 for(const [from,to,num=1] of edits){
  if(body.split(from).length!==num+1)throw Error('Unexpected WireGuard revision: '+name)
  body=body.replaceAll(from,()=>to)
 }
 fs.writeFileSync(file,body)
}
patch('option/wireguard.go',[
 ['type WireGuardEndpointOptions struct {','type WireGuardEndpointOptions struct {\n InfinDNS string `json:"infin_dns,omitempty"`']
])
patch('protocol/wireguard/endpoint.go',[
 ['type Endpoint struct {','type Endpoint struct {\n infinDNS string\n infinManager adapter.DNSTransportManager'],
 ['ep := &Endpoint{','ep := &Endpoint{\n infinDNS:options.InfinDNS,infinManager:service.FromContext[adapter.DNSTransportManager](ctx),'],
 ['w.dnsRouter.Lookup(ctx, destination.Fqdn, adapter.DNSQueryOptions{})','w.infinLookup(ctx, destination.Fqdn)',2],
 ['func (w *Endpoint) DialContext(',`func (w *Endpoint) infinLookup(ctx context.Context, domain string) ([]netip.Addr, error) {
    if w.infinDNS == "" {
        return w.dnsRouter.Lookup(ctx, domain, adapter.DNSQueryOptions{})
    }
    resolver, ok := w.infinManager.Transport("infin-wg-dns-" + w.Tag())
    if !ok {
        return nil, E.New("missing WireGuard DNS transport")
    }
    return w.dnsRouter.Lookup(ctx, domain, adapter.DNSQueryOptions{Transport:resolver,DisableCache:true})
 }
 func (w *Endpoint) DialContext(`]
])

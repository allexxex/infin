// SPDX-License-Identifier: GPL-3.0-or-later
// Add resolver provenance to the existing per-connection trace. This observes
// completed lookups only. Rendering connection history never triggers DNS.
'use strict'
module.exports=function flowDNS(patch,overlay){
 overlay('adapter/infin_flow_dns.go','flow-dns')
 patch('dns/router.go',
  ['return filterAddressesByQueryType(MessageToAddresses(exchangeResult.response), qType), nil',
   `answers:=filterAddressesByQueryType(MessageToAddresses(exchangeResult.response), qType)
   infinRecordLookup(ctx,domain,answers,exchangeResult.transport,nil)
   return answers,nil`],
  ...['ctx, transport, domain, options, nil','dnsCtx, transport, domain, dnsOptions, responseCheck'].map(args=>{
   const lookup='responseAddrs, err = r.client.Lookup('+args+')'
   return [lookup,lookup+'\ninfinRecordLookup(ctx,domain,responseAddrs,transport,err)']
  }),
  // Retain just a provider class alongside the domain in the existing
  // lifetime-bounded reverse map. No second cache and no independent expiry.
  ['type Router struct {',`type infinMapping struct{domain,provider string}
   func infinRecordLookup(ctx context.Context,domain string,answers []netip.Addr,tr adapter.DNSTransport,err error){
    if err!=nil||len(answers)==0{return}
    if m:=adapter.ContextFrom(ctx);m!=nil && m.InfinTrace!=nil{
      m.InfinTrace.InfinResolved(domain,adapter.InfinDNSProvider(tr))
    }
   }
   type Router struct {`],
  ['dnsReverseMapping     *freelru.Cache[netip.Addr, string]','dnsReverseMapping *freelru.Cache[netip.Addr, infinMapping]'],
  ['router.dnsReverseMapping = common.Must1(freelru.New[netip.Addr, string]', 'router.dnsReverseMapping = common.Must1(freelru.New[netip.Addr, infinMapping]'],
  ['mappedDomain == domain','mappedDomain.domain == domain'],
  ['r.dnsReverseMapping.AddWithLifetime(address, domain, lifetime)','r.dnsReverseMapping.AddWithLifetime(address, infinMapping{domain,adapter.InfinDNSProvider(transport)}, lifetime)'],
  ['domain, loaded := r.dnsReverseMapping.Get(ip)\n\treturn domain, loaded',
   `entry, loaded := r.dnsReverseMapping.Get(ip)
    return entry.domain, loaded
   }
   func (r *Router) InfinMappedProvider(ip netip.Addr,host string) string{
    if r.dnsReverseMapping==nil||host==""{return ""}
    entry,ok:=r.dnsReverseMapping.Get(ip)
    if !ok||!strings.EqualFold(entry.domain,strings.TrimSuffix(host,".")){return ""}
    return entry.provider`])
 const dispatch='if r.infinSmartDNS { infinSmartDestination(&metadata, outbound.Type()) }'
 patch('route/route.go',
  ['metadata.FakeIP = true','metadata.FakeIP = true\nmetadata.InfinTrace.InfinRestored(domain)'],
  [dispatch,dispatch+'\nr.infinFlowDNS(&metadata, outbound.Type())',2])
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Checked source transformations for sing-box. Never modify the
// source archive or its extracted tree. The output is a Go build overlay.
'use strict'
const fs = require('node:fs'), path = require('node:path'), {execFileSync}=require('node:child_process')
const dir=path.resolve(process.argv[2]), output=path.resolve(process.argv[3])
if(process.argv.length>5||(process.argv.length===5&&process.argv[4]!=='--server-pins'))throw Error('Expected source output [--server-pins]')
if(output===dir || output.startsWith(dir+path.sep)) throw Error('Use a separate output directory')
const read=f=>fs.readFileSync(f,'utf8').replace(/\r/g,'')
const Replace={}
function save(name,src) {
 const dest=path.join(output,name)
 fs.mkdirSync(path.dirname(dest),{recursive:true})
 fs.writeFileSync(dest,'// Modified by infin for the private preview, 2026-12-16. See core-extensions.\n'+src)
 Replace[path.join(dir,name)]=dest
}
function patch(name,...replacements) {
 let s=read(Replace[path.join(dir,name)]||path.join(dir,name))
 for(const [before,after,n=1] of replacements){
  if(s.split(before).length!==1+n) throw Error('Unexpected source revision: '+name+' '+before)
  s=s.replaceAll(before,()=>after)
 }
 save(name,s)
}
const overlay=(name,src)=>save(name,read(path.join(__dirname,src+'.go.in')))
const address=require('./address.cjs')
const quic=require('./quic.cjs')
const pins=process.argv[4]==='--server-pins'?quic.serverPins(dir):undefined
quic.additions(save)
require('./identity.cjs')(patch,save)
const addressSource=path.resolve(__dirname,'../host')
save('route/rule/infin_tables.go',read(path.join(addressSource,'asn.go')).replace('package main','package rule'))
overlay('route/rule/infin_address.go','address')
overlay('adapter/infin_trace.go','trace')
overlay('experimental/clashapi/infin_control.go','control')
overlay('route/infin_rules.go','hotswap')
patch('adapter/inbound.go',['type InboundContext struct {','type InboundContext struct {\nInfinTrace *InfinTrace `json:"-"`'])
patch('route/router.go',
 ['type Router struct {',`type Router struct {
  infinGuard sync.Mutex
  infinGeneration uint64
  infinClosed bool
  infinTable *infinTable`],
 ['func (r *Router) ValidateRuleActions() error {\n\tfor i, rule := range r.rules {',`func (r *Router) ValidateRuleActions() error {return r.infinValidate(r.rules)}
 func (r *Router) infinValidate(rules []adapter.Rule) error { for i, rule := range rules {`],
 ['case adapter.StartStatePostStart:', 'case adapter.StartStatePostStart:\nscope.Add(r.infinDrop)'],
 ['return r.rules\n}', 'rules,_,release:=r.infinAcquire();defer release();return rules\n}'])
address.resolvePatches(patch)
patch('route/route.go',...address.routePairs,
 ['metadata.Network = N.NetworkTCP','metadata.Network = N.NetworkTCP\nmetadata.InfinTrace=adapter.NewInfinTrace(metadata.Destination.Fqdn)'],
 ['metadata.Network = N.NetworkUDP','metadata.Network = N.NetworkUDP\nmetadata.InfinTrace=adapter.NewInfinTrace(metadata.Destination.Fqdn)'],
 ['\n\tfor currentRuleIndex, currentRule := range r.rules {','\n\tfor currentRuleIndex, currentRule := range table {',2],
 ['metadata.PreMatch = true','table,_,releaseTable:=r.infinAcquire(); defer releaseTable()\nmetadata.PreMatch = true'],
 ['fatalErr = r.prepareMatchMetadata(ctx, metadata)',`table,generation,releaseTable:=r.infinAcquire(); defer releaseTable()
 if m:=metadata.InfinTrace;m!=nil{m.Generation=generation;defer func(){m.Matched(selectedRuleIndex,selectedRule!=nil)}()}
 fatalErr = r.prepareMatchMetadata(ctx, metadata)`])
patch('route/conn.go',
 ...['remoteConn, err = this.DialContext(ctx, N.NetworkTCP, metadata.Destination)\n\t}',
 'remoteConn, err = this.DialContext(ctx, N.NetworkUDP, metadata.Destination)\n\t\t}',
 'remotePacketConn, err = this.ListenPacket(ctx, metadata.Destination)\n\t\t}'].map(s=>[s,s+'\nmetadata.InfinTrace.Connected(err)']))
overlay('experimental/clashapi/infin_dns.go','dns')
overlay('include/infin_resolver.go','resolver')
patch('include/registry.go',['hosts.RegisterTransport(registry)','hosts.RegisterTransport(registry)\n dns.RegisterTransport[infinResolverOptions](registry, infinResolverType, newInfinResolver)'])
patch('adapter/dns.go',['type DNSQueryOptions struct {','type DNSQueryOptions struct {\nInfinResolver *string'])
patch('option/rule_dns.go',['type RawDefaultDNSRule struct {','type RawDefaultDNSRule struct {\nInfinNetwork string `json:"infin_network,omitempty"`'])
patch('route/rule/rule_dns.go',['networkManager := service.FromContext[adapter.NetworkManager](ctx)',`networkManager := service.FromContext[adapter.NetworkManager](ctx)
 if options.InfinNetwork!=""{
  item,err:=newInfinNetworkItem(networkManager,options.InfinNetwork)
  if err!=nil{return nil,err}
  rule.items=append(rule.items,item)
  rule.allItems=append(rule.allItems,item)
 }`])
patch('dns/router.go',
 ['response, transport, err = r.exchangeLegacy(ctx, exchangeCtx, message, options)\n\t}', 'response, transport, err = r.exchangeLegacy(ctx, exchangeCtx, message, options)\n\t}\nif options.InfinResolver!=nil&&transport!=nil{*options.InfinResolver=transport.Tag()}'], 
 ['func (r *Router) Lookup(ctx context.Context, domain string, options adapter.DNSQueryOptions) ([]netip.Addr, error) {',`func (r *Router) Lookup(ctx context.Context, domain string, options adapter.DNSQueryOptions) ([]netip.Addr, error) {
 if m:=adapter.ContextFrom(ctx);m!=nil && m.InfinTrace!=nil {defer m.InfinTrace.DNS(domain)()}`])
for (const suffix of ['','_windows','_linux','_compat'])overlay('route/infin_network'+suffix+'.go','network'+suffix)
overlay('route/rule/infin_network_item.go','network_item')
// Route, DNS and headless rules share these items. An associated radio may
// be different from the default link. Missing metadata never matches.
for(const field of ['ssid','bssid']){
 const key=field.toUpperCase()
 patch('route/rule/rule_item_wifi_'+field+'.go',
  ['return r.'+field+'Map[r.networkManager.WIFIState().'+key+']',
   'value:=infinActiveWIFI(r.networkManager).'+key+'\nreturn value!="" && r.'+field+'Map[value]'])
}
// Use the active link snapshot (also available without an OS interface
// monitor on Android). Check the assigned IP itself, preserving sing-box's
// all-of semantics for lists of prefixes.
patch('route/rule/rule_default_interface_address.go',
 ['"github.com/sagernet/sing-tun"',''],
 ['interfaceMonitor   tun.DefaultInterfaceMonitor','networkManager adapter.NetworkManager'],
 ['interfaceMonitor:   networkManager.InterfaceMonitor(),','networkManager: networkManager,'],
 ['if r.interfaceMonitor == nil {','if r.networkManager == nil || len(r.interfaceAddresses)==0 {'],
 ['r.interfaceMonitor.DefaultInterface()','r.networkManager.DefaultNetworkInterface()'],
 ['if defaultInterface == nil {','if defaultInterface == nil || len(defaultInterface.Addresses)==0 {'],
 ['return !address.Overlaps(it)','return !it.IsValid() || !address.Contains(it.Addr())'])
patch('option/rule.go',['type RawDefaultRule struct {','type RawDefaultRule struct {\n'+address.fields+'\nInfinNetwork string `json:"infin_network,omitempty"`'])
patch('route/rule/rule_default.go',address.namesPair,['networkManager := service.FromContext[adapter.NetworkManager](ctx)',`networkManager := service.FromContext[adapter.NetworkManager](ctx)
 ${address.items}
 if options.InfinNetwork!=""{
  item,err:=newInfinNetworkItem(networkManager,options.InfinNetwork)
  if err!=nil{return nil,err}
  rule.items=append(rule.items,item)
  rule.allItems=append(rule.allItems,item)
 }`])
patch('route/rule_conds.go',['func isWIFIDNSRule(rule option.DefaultDNSRule) bool {\n\treturn len(rule.WIFISSID)', 'func isWIFIDNSRule(rule option.DefaultDNSRule) bool {\n\treturn rule.InfinNetwork!=""&& (len(rule.InfinNetwork)>5&&rule.InfinNetwork[:5]=="ssid:"||len(rule.InfinNetwork)>6&&rule.InfinNetwork[:6]=="bssid:")||len(rule.WIFISSID)'], ['func isWIFIRule(rule option.DefaultRule) bool {\n\treturn len(rule.WIFISSID)', 'func isWIFIRule(rule option.DefaultRule) bool {\n\treturn rule.InfinNetwork!=""&& (len(rule.InfinNetwork)>5&&rule.InfinNetwork[:5]=="ssid:"||len(rule.InfinNetwork)>6&&rule.InfinNetwork[:6]=="bssid:")||len(rule.WIFISSID)'])
// DNS rules for hostnames of proxy servers are opt-in. A DNS transport
// explicitly supplied by the caller (including DoH bootstrap) still wins.
patch('option/route.go',['type RouteOptions struct {','type RouteOptions struct {\nInfinDNSRules bool `json:"infin_dns_rules,omitempty"`'])
patch('adapter/network.go',['type NetworkOptions struct {','type NetworkOptions struct {\nInfinDNSRules bool'])
patch('common/dialer/dialer.go',['if defaultOptions.DomainResolver != "" {',`if defaultOptions.InfinDNSRules {
 options:=defaultOptions.DomainResolveOptions
 options.DisableReverseMapping=true
 return options,nil
}
if defaultOptions.DomainResolver != "" {`])
patch('route/network.go',
 ['scope.Add(r.networkMonitor.Close)','scope.Add(r.networkMonitor.Close)\nr.infinWatchNetwork(scope)'],
 ['DomainResolver: defaultDomainResolver.Server,','DomainResolver: defaultDomainResolver.Server,\nInfinDNSRules: options.InfinDNSRules,'],['type NetworkManager struct {','type NetworkManager struct {\ninfinLock sync.Mutex\ninfinNetwork infinNetworkInfo'],['return &adapter.NetworkInterface{Interface: *iif}','return r.infinFallback(iif)'])
overlay('transport/wireguard/infin_local_bind.go','gateway_bind')
patch('transport/wireguard/endpoint_options.go',['type EndpointOptions struct {','type EndpointOptions struct {\nInfinBind string'])
patch('transport/wireguard/endpoint.go',['if isUDPListener {',`if e.options.InfinBind!=""{
 var localErr error
 bind,localErr=newInfinLocalBind(e.options.InfinBind,e.options.ListenPort)
 if localErr!=nil{return localErr}
}else if isUDPListener {`])
patch('option/wireguard.go', ['type WireGuardEndpointOptions struct {','type WireGuardEndpointOptions struct {\n InfinBind string `json:"infin_bind,omitempty"`\n InfinDNS string `json:"infin_dns,omitempty"`'])
patch('protocol/wireguard/endpoint.go',
 ['ListenPort: options.ListenPort,','ListenPort: options.ListenPort,\nInfinBind: options.InfinBind,'],
 ['type Endpoint struct {','type Endpoint struct {\n infinDNS string\ninfinManager adapter.DNSTransportManager'],
 ['ep := &Endpoint{','ep := &Endpoint{\ninfinDNS:options.InfinDNS,infinManager:service.FromContext[adapter.DNSTransportManager](ctx),'],
 ['w.dnsRouter.Lookup(ctx, destination.Fqdn, adapter.DNSQueryOptions{})','w.infinLookup(ctx, destination.Fqdn)',2],
 ['func (w *Endpoint) DialContext(',`func (w *Endpoint) infinLookup(ctx context.Context,domain string)([]netip.Addr,error){
  if w.infinDNS==""{return w.dnsRouter.Lookup(ctx,domain,adapter.DNSQueryOptions{})}
  resolver,ok:=w.infinManager.Transport("infin-wg-dns-"+w.Tag())
  if !ok{return nil,E.New("missing WireGuard DNS transport")}
  return w.dnsRouter.Lookup(ctx,domain,adapter.DNSQueryOptions{Transport:resolver,DisableCache:true})
 }
 func (w *Endpoint) DialContext(`])
patch('protocol/socks/outbound.go',
 ['import (','import (\n"strings"'],
 ['type Outbound struct {','type Outbound struct {\nflowClient func(string)*socks.Client'],
 ['return outbound, nil',`if options.Server=="127.0.0.1" && version==socks.Version5 && len(options.Username)==75 && len(options.Password)==64 && strings.HasPrefix(options.Username,"infin-flow-") {
 outbound.flowClient=func(id string)*socks.Client{
  return socks.NewClient(outboundDialer, options.ServerOptions.Build(),version,options.Username+":"+id,options.Password)
 }
 }
 return outbound, nil`],
 ['h.client,','client,',2],['return h.client.','return client.',2],
 ['metadata.Outbound = h.Tag()',`client:=h.client
 if h.flowClient!=nil && metadata.InfinTrace!=nil{client=h.flowClient(metadata.InfinTrace.ID.String())}
 metadata.Outbound = h.Tag()`,2])
patch('common/trafficcontrol/tracker.go',
 ['id, _ := uuid.NewV4()', 'var id uuid.UUID; if t:=metadata.InfinTrace;t!=nil {id=t.ID} else {id,_=uuid.NewV4()}'],
 ['upload := new(atomic.Int64)', 'if metadata.InfinInternal(){return conn}; upload := new(atomic.Int64)',2],
 ['bufio.NewInt64CounterConn(conn, []*atomic.Int64{upload}, []*atomic.Int64{download})','bufio.NewCounterConn(conn, []N.CountFunc{metadata.InfinTrace.Count(upload,true)}, []N.CountFunc{metadata.InfinTrace.Count(download,false)})'],
 ['bufio.NewInt64CounterPacketConn(conn, []*atomic.Int64{upload}, nil, []*atomic.Int64{download}, nil)','bufio.NewCounterPacketConn(conn, []N.CountFunc{metadata.InfinTrace.Count(upload,true)}, []N.CountFunc{metadata.InfinTrace.Count(download,false)})'])
patch('common/trafficcontrol/manager.go',
 ['"github.com/sagernet/sing/common/cleanup"',''],
 ['cleaner := cleanup.Add(m.Clear)','// Keep the last 1000 closed entries across GC; explicit clear and shutdown still release them.'],
 ['cleaner.Close()','m.Clear()'],
['connections = append(connections, tracker.Metadata())','copyMetadata:=*tracker.Metadata(); connections = append(connections, &copyMetadata)'],['var connections []*TrackerMetadata','m.closedConnectionsAccess.Lock();defer m.closedConnectionsAccess.Unlock()\nvar connections []*TrackerMetadata'])
patch('experimental/clashapi/connections.go',['"id": c.ID,','"id": c.ID, "timeline": c.Metadata.InfinTrace.Snapshot(), "protocol":c.Metadata.Protocol, "closedAt":c.ClosedAt,'])
patch('experimental/clashapi/server.go',['r.Use(authentication(options.Secret))',`r.Use(authentication(options.Secret))
 if strings.HasPrefix(options.ExternalController,"127.0.0.1:") && strings.HasPrefix(options.Secret,"infin-v1-") && len(options.Secret)==73{infinControl(r,s.router,trafficManager,s.outbound);infinDNS(r,s.ctx,s.dnsRouter)}`])
patch('cmd/sing-box/cmd_version.go',['version += "Environment: "','version += "infin telemetry v1\\\\n"\\nversion += "Environment: "'.replace('\\\\n','\\n').replace('"\\nversion','"\nversion')])
require('./notices.cjs')(patch,save,true)
require('./http-rules.cjs')(dir,patch,save,pins)
require('./links.cjs')(dir,patch,save)
require('./subnet.cjs')(dir,patch,save)
require('./gateway.cjs')(patch,save,dir)
require('./android-local.cjs')(patch,save,dir)
require('./tun-bridge.cjs')(patch,save,overlay)
require('./flow-dns.cjs')(patch,overlay)
execFileSync('gofmt',['-w',...Object.values(Replace)],{stdio:'inherit'})
quic.overlay(dir,output,Replace,pins)
for(const filename of ['country.bin','asn.bin'])Replace[path.join(dir,'route/rule',filename)]=path.join(addressSource,filename)
fs.writeFileSync(path.join(output,'overlay.json'),JSON.stringify({Replace},null,2))

// SPDX-License-Identifier: GPL-3.0-or-later
// Apply only to the temporary, pinned Apple source after address and subnet.
'use strict'
const fs=require('node:fs'),path=require('node:path')
const root=path.resolve(process.argv[2])
if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'experimental','tunnel')))throw Error('Expected temporary Apple source')
function patch(name,...pairs){
 const filename=path.join(root,name)
 let body=fs.readFileSync(filename,'utf8').replace(/\r/g,'')
 for(const [from,to] of pairs){
  if(body.split(from).length!==2)throw Error('Unexpected Apple network source in '+name)
  body=body.replace(from,()=>to)
 }
 fs.writeFileSync(filename,body)
}

// Access the running DNS router without a loopback API.
patch('box.go',['func (s *Box) Router() adapter.Router {',
 'func (s *Box) InfinDNSRouter() adapter.DNSRouter { return s.dnsRouter }\n\nfunc (s *Box) Router() adapter.Router {'])

// NWPath and OS interface enumeration can disagree during a handoff. Clear
// the previous policy snapshot first, then publish only an exact match from
// both lists. Do not pause transport on transient enumeration failures.
patch('experimental/libbox/monitor.go',
 ['import (','import (\n "sync/atomic"\n "strings"\n "github.com/sagernet/sing-box/adapter"'],
 ['type platformDefaultInterfaceMonitor struct {',`type platformDefaultInterfaceMonitor struct {
 infinPhysical atomic.Pointer[adapter.NetworkInterface]`],
 ['return m.iif.CloseDefaultInterfaceMonitor(m)','m.infinPhysical.Store(nil)\nreturn m.iif.CloseDefaultInterfaceMonitor(m)'],
 ['func (m *platformDefaultInterfaceMonitor) DefaultInterface()',`func (m *platformDefaultInterfaceMonitor) InfinDefaultNetworkInterface() *adapter.NetworkInterface {
    current := m.infinPhysical.Load()
    if current != nil {
        source, ok := m.iif.(interface{ InfinPathAllowed(string, int32) bool })
        if ok && source.InfinPathAllowed(current.Name, int32(current.Index)) { return current }
    }
    return nil
 }
 func (m *platformDefaultInterfaceMonitor) DefaultInterface()`],
 ['m.isExpensive = isExpensive','m.infinPhysical.Store(nil)\nm.isExpensive = isExpensive'],
 ['m.logger.Error(E.Cause(err, "update interfaces"))',`m.logger.Error(E.Cause(err, "update interfaces"))
  if interfaceIndex32 != -1 { return }`],
 ['m.defaultInterface = newInterface',`if newInterface == nil || newInterface.Name != interfaceName ||
       newInterface.Index != int(interfaceIndex32) || strings.HasPrefix(interfaceName, "utun") {
      m.defaultInterfaceAccess.Unlock()
      return
  }
  for _, row := range m.networkManager.NetworkInterfaces() {
      if row.Name == interfaceName && row.Index == int(interfaceIndex32) {
          m.infinPhysical.Store(&row)
          break
      }
  }
  m.defaultInterface = newInterface`])

// Do not transfer a physical interface's gateways onto an unrelated utun
// that has reused its numeric index. Apple supplies a full link snapshot.
patch('route/network.go',
 ['if iif != nil {\n\t\t\t\t\tit.Interface = *iif\n\t\t\t\t}',`if iif == nil || iif.Name != it.Name || iif.Index != it.Index {
     it.Flags = 0
    } else {
     it.Interface = *iif
    }`],
 ['func (r *NetworkManager) DefaultNetworkInterface() *adapter.NetworkInterface {',`func (r *NetworkManager) DefaultNetworkInterface() *adapter.NetworkInterface {
  if monitor,ok:=r.interfaceMonitor.(interface{InfinDefaultNetworkInterface() *adapter.NetworkInterface});ok{
   return monitor.InfinDefaultNetworkInterface()
  }`])

// Standalone SUBNET conditions and policy groups must see the same link.
// Match the assigned address itself, not the entire connected network.
fs.copyFileSync(path.join(__dirname,'network_item.go.in'),path.join(root,'route/rule/infin_network_item.go'))
patch('option/rule.go',['type RawDefaultRule struct {','type RawDefaultRule struct {\nInfinNetwork string `json:"infin_network,omitempty"`'])
patch('route/rule/rule_default.go',
 ['networkManager := service.FromContext[adapter.NetworkManager](ctx)',`networkManager := service.FromContext[adapter.NetworkManager](ctx)
 if options.InfinNetwork!=""{
  item,err:=newInfinNetworkItem(networkManager,options.InfinNetwork)
  if err!=nil{return nil,err}
  rule.items=append(rule.items,item)
  rule.allItems=append(rule.allItems,item)
 }`])
for(const field of ['ssid','bssid']){
 const key=field.toUpperCase()
 patch('route/rule/rule_item_wifi_'+field+'.go',
  ['return r.'+field+'Map[r.networkManager.WIFIState().'+key+']',
   'value:=infinActiveWIFI(r.networkManager).'+key+'\nreturn value!="" && r.'+field+'Map[value]'])
}
patch('route/rule/rule_default_interface_address.go',
 ['"github.com/sagernet/sing-tun"',''],
 ['interfaceMonitor   tun.DefaultInterfaceMonitor','networkManager adapter.NetworkManager'],
 ['interfaceMonitor:   networkManager.InterfaceMonitor(),','networkManager: networkManager,'],
 ['if r.interfaceMonitor == nil {','if r.networkManager == nil || len(r.interfaceAddresses)==0 {'],
 ['r.interfaceMonitor.DefaultInterface()','r.networkManager.DefaultNetworkInterface()'],
 ['if defaultInterface == nil {','if defaultInterface == nil || len(defaultInterface.Addresses)==0 {'],
 ['return !address.Overlaps(it)','return !it.IsValid() || !address.Contains(it.Addr())'])

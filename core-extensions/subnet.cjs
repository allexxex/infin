// SPDX-License-Identifier: GPL-3.0-or-later
'use strict'
const fs=require('node:fs'),path=require('node:path')
function install(root,patch,save){
 save('protocol/group/infin_subnet.go',fs.readFileSync(path.join(__dirname,'subnet.go.in'),'utf8'))
 patch('option/group.go',['type SelectorOutboundOptions struct {',
  'type InfinSubnetRule struct {\n Test string `json:"test"`\n Target string `json:"target"`\n}\ntype SelectorOutboundOptions struct {\n InfinSubnet []InfinSubnetRule `json:"infin_subnet,omitempty"`'])
 patch('protocol/group/selector.go',
  ['type Selector struct {','type Selector struct {\n infinSubnet *infinSubnet'],
  ['return outbound, nil',`if options.InfinSubnet!=nil{
   var err error
   outbound.infinSubnet,err=newInfinSubnet(outbound,options.InfinSubnet,tagSet)
   if err!=nil{return nil,err}
  }
  return outbound,nil`],
  ['s.selected.Load()','s.infinSelection()',5],
  ['if s.Tag() != "" {','if s.Tag() != "" && s.infinSubnet==nil {',2],
  ['func (s *Selector) References() ([]string, []string) {','func (s *Selector) References() ([]string, []string) {\n if s.infinSubnet!=nil{return s.tags,nil}'],
  ['func (s *Selector) SelectOutbound(tag string) bool {','func (s *Selector) SelectOutbound(tag string) bool {\n if s.infinSubnet!=nil{return s.InfinSubnetChoose(tag,3600)}'])
 patch('route/network.go',
  ['"sync"','"sync"\n infinAtomic "sync/atomic"'],
  ['type NetworkManager struct {','type NetworkManager struct {\n infinWifiPolicy infinAtomic.Bool'],
  ['if r.needWIFIState &&','if r.NeedWIFIState() &&'],
  ['func (r *NetworkManager) NeedWIFIState() bool {\n\treturn r.needWIFIState',
  'func (r *NetworkManager) InfinRequireWIFI() {r.infinWifiPolicy.Store(true)}\n func (r *NetworkManager) NeedWIFIState() bool {\n return r.needWIFIState||r.infinWifiPolicy.Load()'],
  ['r.logger.Info("WIFI state changed: SSID=", state.SSID, ", BSSID=", state.BSSID)','r.logger.Info("WIFI state changed")'])
 patch('experimental/clashapi/proxies.go',
  ['info.Put("now", now)',`if selector,ok:=detour.(interface{ InfinSubnetState() map[string]any });ok{
    if state:=selector.InfinSubnetState();state!=nil{
     info.Put("infin_subnet",state)
     now=state["name"].(string)
    }
   }
   info.Put("now",now)`],
  ['type UpdateProxyRequest struct {','type UpdateProxyRequest struct {\n InfinSeconds *int `json:"infin_seconds,omitempty"`'],
  ['if !selector.SelectOutbound(req.Name) {',`var accepted bool
  if req.InfinSeconds!=nil{
   accepted=selector.InfinSubnetChoose(req.Name,*req.InfinSeconds)
  }else{
   accepted=selector.SelectOutbound(req.Name)
  }
  if !accepted {`])
}
module.exports=install
if(require.main===module){
 const root=path.resolve(process.argv[2])
 if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'go.mod')))throw Error('temporary source not found')
 const save=(f,value)=>{fs.mkdirSync(path.dirname(path.join(root,f)),{recursive:true});fs.writeFileSync(path.join(root,f),value)}
 install(root,(f,...pairs)=>{
  let value=fs.readFileSync(path.join(root,f),'utf8').replace(/\r/g,'')
  for(const [from,to,n=1] of pairs){
   if(value.split(from).length!==n+1)throw Error('Unexpected source in '+f+' '+from)
   value=value.replaceAll(from,()=>to)
  }
  save(f,value)
 },save)
}

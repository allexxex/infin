// Same guarded source changes are used in the desktop overlay and in the
// temporary extracted Apple engine. Inputs are pinned separately by builders.
'use strict'
const fs=require('node:fs'),path=require('node:path')
const fields='InfinDomain string `json:"infin_domain,omitempty"`\nInfinRegions []string `json:"infin_geoip,omitempty"`\nInfinASNs []string `json:"infin_asn,omitempty"`'
const items=`
 for i,values:=range [][]string{options.InfinRegions, options.InfinASNs}{
  if len(values)>0{
   item,err:=newInfinAddressItem(i==0,values)
   if err!=nil{return nil,err}
   rule.destinationIPCIDRItems=append(rule.destinationIPCIDRItems,item)
   rule.allItems=append(rule.allItems,item)
  }
 }`
const namesPair=['if len(options.Geosite) > 0 {',[
 'if options.InfinDomain!="" {',
 ' if (options.InfinDomain!="either" && options.InfinDomain!="request") || len(rule.destinationAddressItems)==0 {',
 '  return nil, E.New("invalid infin_domain option")',
 ' }',
 ' for i,item:=range rule.destinationAddressItems {',
 '  rule.destinationAddressItems[i]=infinDomainItem{item, options.InfinDomain=="either"}',
 ' }',
 '}',
 'if len(options.Geosite) > 0 {'].join('\n')]
function resolvePatches(patch){
 const marker='`json:"infin_dns_failed,omitempty"`'
 patch('option/rule_action.go',['type RouteActionResolve struct {','type RouteActionResolve struct {\n InfinDNSFailed bool '+marker])
 patch('route/rule/rule_action.go',
   ['type RuleActionResolve struct {','type RuleActionResolve struct {\n InfinDNSFailed bool'],
   ['return &RuleActionResolve{','return &RuleActionResolve{\n InfinDNSFailed: action.ResolveOptions.InfinDNSFailed,'])
}
const routePairs=[
 ['if resolveErr != nil {',[
   'if resolveErr != nil {',
   ' if action.InfinDNSFailed && ctx.Err()==nil && !errors.Is(resolveErr, R.ErrDrop) {',
   '  return r.preMatchFlow(ctx, &metadata, packetDestination, nil, "")',
   ' }'].join('\n')],
 ['fatalErr = r.actionResolve(ctx, metadata, action)',[
   'fatalErr = r.actionResolve(ctx, metadata, action)',
   'if fatalErr!=nil && action.InfinDNSFailed && ctx.Err()==nil && !errors.Is(fatalErr, R.ErrDrop) {',
   ' fatalErr=nil',
   ' return // The original domain is handed to the configured final policy.',
   '}'].join('\n')]
]
module.exports={fields,items,namesPair,routePairs,resolvePatches}
if(require.main===module){
 const root=path.resolve(process.argv[2])
 if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'go.mod')))throw Error('temporary source not found')
 const install=(f,pattern,data)=>{
  const filename=path.join(root,f),value=fs.readFileSync(filename,'utf8')
  if(value.split(pattern).length!==2||value.includes('InfinRegions'))throw Error('Unexpected revision: '+f)
  fs.writeFileSync(filename,value.replace(pattern,()=>pattern+'\n'+data))
 }
 install('option/rule.go','type RawDefaultRule struct {',fields)
 install('route/rule/rule_default.go','networkManager := service.FromContext[adapter.NetworkManager](ctx)',items)
 const patch=(f,...pairs)=>{
  const filename=path.join(root,f)
  let value=fs.readFileSync(filename,'utf8').replace(/\r/g,'')
  for(const [pattern,data] of pairs){
   if(value.split(pattern).length!==2)throw Error('Unexpected source: '+f+' '+pattern)
   value=value.replace(pattern,()=>data)
  }
  fs.writeFileSync(filename,value)
 }
 patch('route/rule/rule_default.go',namesPair)
 resolvePatches(patch)
 patch('route/route.go',...routePairs)
 const to=f=>path.join(root,'route','rule',f)
 fs.writeFileSync(to('infin_address.go'),fs.readFileSync(path.join(__dirname,'address.go.in')))
 fs.writeFileSync(to('infin_tables.go'),fs.readFileSync(path.join(__dirname,'asn.go'),'utf8').replace('package tunnel','package rule'))
 for(const f of ['asn.bin','country.bin'])fs.copyFileSync(path.join(__dirname,f),to(f))
}

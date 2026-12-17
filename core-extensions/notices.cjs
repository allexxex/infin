// SPDX-License-Identifier: GPL-3.0-or-later
// Apply to the already-verified virtual tree (or a private Apple source copy).
'use strict'
const fs=require('node:fs'),path=require('node:path')
function install(patch,save,desktop=false){
 const field='InfinNotice *InfinNotice `json:"infin_notice,omitempty"`'
 for(const suffix of ['','DNS']){
  const fields=['Default','Logical'].map(kind=>{
   const head='type Raw'+kind+suffix+'Rule struct {'
   return [head,head+'\n'+field]
  })
  patch('option/rule'+(suffix?'_dns':'')+'.go',...fields)
 }
 patch('option/route.go',['type RouteOptions struct {',
 'type InfinNotice struct {\nRule int `json:"rule"`\nText string `json:"text"`\nSeconds int `json:"seconds"`\n}\ntype RouteOptions struct {\nInfinFinalNotice *InfinNotice `json:"infin_final_notice,omitempty"`'])
 patch('route/router.go',['type Router struct {','type Router struct {\n infinNotice *infinNoticePort'],
 ['return &Router{','return &Router{\n infinNotice: newInfinNoticePort(options,dnsOptions),'])
 const gate=desktop?'!metadata.InfinInternal()':'true'
 const gen=desktop?'generation':'0'
 const after='defer func(){ if fatalErr==nil && '+gate+' { index:=-1;if selectedRule!=nil{index=selectedRuleIndex};r.infinNotice.hit(index,'+gen+') } }()\n'
 const pre='rejectErr := action.Error(r.ctx)\n\t\t\tif rejectErr == nil && metadata.Network == N.NetworkICMP {'
 const hook='fatalErr = r.prepareMatchMetadata(ctx, metadata)'
 const pairs=[[hook,after+hook],[pre,'if '+gate+'{r.infinNotice.hit(currentRuleIndex,'+gen+')}\n'+pre]]
 if(desktop)pairs.push(['table,_,releaseTable:=r.infinAcquire()','table,generation,releaseTable:=r.infinAcquire()'])
 patch('route/route.go',...pairs)
 const legacy='case *R.RuleActionReject:\n\t\t\t\treturn nil, currentRule, currentRuleIndex'
 const method='func (r *Router) logRuleMatch(ctx context.Context, ruleIndex int, currentRule adapter.DNSRule) {'
 patch('dns/router.go',[legacy,'case *R.RuleActionReject:\n r.infinDNSHit(currentRuleIndex)\n return nil, currentRule,currentRuleIndex'],
 [method,'func(r *Router)infinDNSHit(i int){if n,ok:=service.FromContext[adapter.Router](r.ctx).(interface{InfinDNSNotice(int)});ok{n.InfinDNSNotice(i)}}\n'+method+'\n if _,ok:=currentRule.Action().(*R.RuleActionReject);ok{r.infinDNSHit(ruleIndex)}'])
 save('route/infin_notices.go',fs.readFileSync(path.join(__dirname,'notices.go.in'),'utf8'))
}
module.exports=install
if(require.main===module){
 const root=path.resolve(process.argv[2])
 if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'go.mod')))throw Error('temporary source not found')
 const save=(f,value)=>fs.writeFileSync(path.join(root,f),value)
 install((f,...pairs)=>{
  let value=fs.readFileSync(path.join(root,f),'utf8').replace(/\r/g,'')
  for(const [from,to] of pairs){
   if(value.split(from).length!==2)throw Error('Unexpected source in '+f+' '+from)
   value=value.replace(from,()=>to)
  }
  save(f,value)
 },save)
}

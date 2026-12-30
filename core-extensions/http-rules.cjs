// SPDX-License-Identifier: GPL-3.0-or-later
// Produce a private copy of the two ingress sources using pinned github.com/
// sagernet/sing files. Keep module cache and public HTTP helpers unchanged.
'use strict'
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto'),{execFileSync}=require('node:child_process')
const repo='github.com/sagernet/sing'
const defaultPin={version:'v0.9.7-0.20261206004712-46da6330808e',sum:'h1:pfN7zq3Xx+DZQwUMV3IPkk6MbENuHmlBpFofr32L3T8='}
const sources={'handshake.go':'b1bff52dfdd75bb2215bac94efb9dc9ef47296d929070a9d8d030282459f97d9',
 'reader.go':'be743b1a68735248f84c25e5717fa60ed1d50167e8ab4f62f6fbe266ba5c0341'}
const fields=[
 'InfinHTTPAgent string `json:"infin_http_agent,omitempty"`',
 'InfinHTTPURL string `json:"infin_http_url,omitempty"`',
 'InfinHTTPAlternate bool `json:"infin_http_alternate,omitempty"`'
].join('\n')
const read=name=>fs.readFileSync(path.join(__dirname,name+'.go.in'),'utf8')
function install(root,patch,save,pins){
 const pin=pins?pins.get(repo):defaultPin
 const version=repo+'@'+pin.version
 patch('option/rule.go',['type RawDefaultRule struct {','type RawDefaultRule struct {\n'+fields])
 patch('route/router.go',['type Router struct {','type Router struct {\n infinHTTP *infinHTTPState'],
 ['return &Router{','return &Router{\n infinHTTP:newInfinHTTPState(options.Rules),'])
 patch('adapter/inbound.go',['type InboundContext struct {','type InboundContext struct {\nInfinHTTP *InfinHTTPFields `json:"-"`\n InfinHTTPWanted bool `json:"-"`'])
 patch('route/route.go',['fatalErr = r.prepareMatchMetadata(ctx, metadata)',
 'if inputConn!=nil{defer adapter.InfinHTTPMatchContext(ctx,metadata,r.InfinHTTPEnabled())()}\n fatalErr = r.prepareMatchMetadata(ctx, metadata)'])
 const head='if len(options.Protocol) > 0 {'
 patch('route/rule/rule_default.go',[head,[
  'if options.InfinHTTPURL!="" || options.InfinHTTPAgent!="" || options.InfinHTTPAlternate {',
  ' item,err:=newInfinHTTPItem(options);if err!=nil{return nil,err}',
  ' rule.items=append(rule.items,item)',
  ' rule.allItems=append(rule.allItems,item)',
  '}',head].join('\n')])
 patch('common/sniff/http.go',['metadata.Protocol = C.ProtocolHTTP','metadata.InfinObserveHTTP(request)\n metadata.Protocol = C.ProtocolHTTP'])
 for(const name of ['http','mixed']){
  patch('protocol/'+name+'/inbound.go',
   ['"github.com/sagernet/sing/protocol/http"','"github.com/sagernet/sing-box/experimental/infinhttp"'],
   ['type Inbound struct {','type Inbound struct {\n infinRouter adapter.Router'],
   ['router:        uot.NewRouter(router, logger),','infinRouter: router, router: uot.NewRouter(router, logger),'],
   ['http.HandleConnectionEx(ctx, conn,','http.HandleConnectionEx(h.infinRouter, ctx, conn,'])
 }
 const dep=JSON.parse(execFileSync('go',['mod','download','-json',version],{cwd:root,encoding:'utf8',env:{...process.env,GOWORK:'off',GOTOOLCHAIN:'local'}}))
 if(dep.Path!==repo||dep.Version!==pin.version||dep.Sum!==pin.sum||!dep.Dir)throw Error('sing revision mismatch')
 for(const [name,sum] of Object.entries(sources)){
  const bytes=fs.readFileSync(path.join(dep.Dir,'protocol/http',name))
  if(crypto.createHash('sha256').update(bytes).digest('hex')!==sum)throw Error('Unexpected HTTP source: '+name)
  let text=bytes.toString('utf8').replace(/\r/g,'')
  if(name==='handshake.go'){
   text=text.replace('import (','import (\n "github.com/sagernet/sing-box/adapter"')
    .replace('func HandleConnectionEx(','func HandleConnectionEx(\n router adapter.Router,')
    .replace('if request.Method == "CONNECT" {','routeCtx:=adapter.InfinHTTPContext(ctx,router,request)\n if request.Method == "CONNECT" {')
    .replace('handler.NewConnectionEx(ctx, requestConn,','handler.NewConnectionEx(routeCtx, requestConn,')
    .replace('handler.NewConnectionEx(ctx, clientConn,','handler.NewConnectionEx(routeCtx, clientConn,')
    .replace('err = handleHTTPConnection(ctx, handler,','err = handleHTTPConnection(routeCtx, handler,')
   if(text.split('routeCtx').length!==5)throw Error('Unexpected HTTP ingress')
  }
  save('experimental/infinhttp/'+name,'// Adapted from '+version+' (GPL-3.0-or-later) for infin HTTP routing.\n'+text)
 }
 save('experimental/infinhttp/helpers.go',[
  'package http','import upstream "github.com/sagernet/sing/protocol/http"',
  'var ParseBasicAuth=upstream.ParseBasicAuth','var ReadRequest=upstream.ReadRequest','var SourceAddress=upstream.SourceAddress'].join('\n'))
 save('adapter/infin_http_fields.go',read('http_fields'))
 save('route/rule/infin_http_item.go',read('http_item'))
 save('route/infin_http_state.go',read('http_state'))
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

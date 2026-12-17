// SPDX-License-Identifier: GPL-3.0-or-later
'use strict'
const fs=require('node:fs'),path=require('node:path')
function add(patch,save){
 patch('option/tls.go',['type OutboundTLSOptions struct {',[
  'type OutboundTLSOptions struct {',
  'InfinCertSHA256 string `json:"infin_cert_sha256,omitempty"`',
  'InfinVerifyName string `json:"infin_verify_name,omitempty"`',
 ].join('\n')])
 patch('common/tls/client.go',['func NewClientWithOptions(options ClientOptions) (Config, error) {',[
  'func NewClientWithOptions(options ClientOptions) (Config, error) {',
  'if err:=infinIdentityOptions(options.Options);err!=nil{return nil,err}',
 ].join('\n')])
 save('common/tls/infin_identity.go',fs.readFileSync(path.join(__dirname,'identity.go.in'),'utf8'))
 for(const file of ['std','utls']){
  patch('common/tls/'+file+'_client.go',['var clientCertificate []byte',[
   'if options.InfinCertSHA256!="" || options.InfinVerifyName!="" {',
   ' verify,err:=infinIdentity(options,tlsConfig.RootCAs,tlsConfig.Time)',
   ' if err!=nil{return nil,err}',
   ' if verify==nil||tlsConfig.VerifyConnection!=nil||tlsConfig.VerifyPeerCertificate!=nil{return nil,errInfinTLS}',
   ' tlsConfig.VerifyPeerCertificate=infinPeerVerifier(verify)',
   ' tlsConfig.InsecureSkipVerify=true // exclusively delegated to the explicit, non-resumable verifier above',
   '}',
   'if options.InfinCertSHA256!="" || options.InfinVerifyName!="" || len(options.CertificatePublicKeySHA256)>0 {',
   ' tlsConfig.SessionTicketsDisabled=true',
   ' tlsConfig.ClientSessionCache=nil',
   '}',
   'var clientCertificate []byte',
  ].join('\n')])
 }
}
module.exports=add

if(require.main===module){
 const root=path.resolve(process.argv[2])
 if(path.basename(root)!=='sing-box-1.14.9'||!fs.existsSync(path.join(root,'experimental','tunnel')))throw Error('Expected temporary Apple source')
 add((name,...pairs)=>{
  const file=path.join(root,name)
  let body=fs.readFileSync(file,'utf8').replace(/\r/g,'')
  for(const [before,after] of pairs){
   if(body.split(before).length!==2||body.includes('infinIdentity'))throw Error('Unexpected TLS revision: '+name)
   body=body.replace(before,()=>after)
  }
  fs.writeFileSync(file,body)
 },(name,body)=>fs.writeFileSync(path.join(root,name),body,{flag:'wx'}))
}

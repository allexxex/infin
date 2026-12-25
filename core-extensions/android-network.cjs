// SPDX-License-Identifier: GPL-3.0-or-later
// Add the application network API only to the Android overlay. The desktop
// overlay is immutable and continues to use its native interface monitor.
'use strict'
const fs=require('node:fs'), path=require('node:path'), cp=require('node:child_process')
const src=path.resolve(process.argv[2]), dir=path.resolve(process.argv[3])
const {Replace}=JSON.parse(fs.readFileSync(path.join(dir,'overlay.json'),'utf8'))
const route=path.join(src,'route','network.go')
if(!Replace[route])throw Error('Prepare the common route overlay first')
let text=fs.readFileSync(Replace[route],'utf8').replaceAll('\r','')
function replace(a,b){
 if(text.split(a).length!==2)throw Error('Review Android network manager: '+a)
 text=text.replace(a,()=>b)
}
replace('type NetworkManager struct {','type NetworkManager struct {\n infinApp *infinAppLink')
replace('if !usePlatformDefaultInterfaceMonitor {',`if !usePlatformDefaultInterfaceMonitor && !enforceInterfaceMonitor && options.DefaultInterface=="" {
 nm.infinApp=infinAndroidNetwork(os.Getenv("INFIN_ANDROID_LINK"),os.Stdin)
 if nm.infinApp!=nil{return nm,nil}
}
if !usePlatformDefaultInterfaceMonitor {`)
replace('if C.IsAndroid && r.platformInterface == nil {\n\t\t\tmonitor.Start("initialize package manager")',
 'if C.IsAndroid && r.platformInterface == nil && r.infinApp==nil {\n monitor.Start("initialize package manager")')
replace('func (r *NetworkManager) DefaultNetworkInterface() *adapter.NetworkInterface {',
 'func (r *NetworkManager) DefaultNetworkInterface() *adapter.NetworkInterface {\n if r.infinApp!=nil{return r.infinApp.active.Load()}')
replace('r.interfaceUpdateAccess.Unlock()\n\t\tif runtime.GOOS == "windows" {',`r.interfaceUpdateAccess.Unlock()
 if r.infinApp!=nil{
  ctx:=scope.Context()
  go r.infinApp.listen(func(){
    r.resetRunAccess.Lock()
    defer r.resetRunAccess.Unlock()
    if ctx.Err()==nil{r.infinRetireIdleDNS()}
  })
 }
 if runtime.GOOS=="windows"{`)
const out=path.join(dir,'mobile-network')
fs.mkdirSync(out,{recursive:true})
// Resolve through the same dialer's initialized DNS transport. Leave chained
// dials (non-parallel) on their original path, including remote resolution.
const resolveFile=path.join(src,'common','dialer','resolve.go')
const resolve=fs.readFileSync(Replace[resolveFile]||resolveFile,'utf8')
if(!resolve.includes('func (d *resolveDialer) DialContext('))throw Error('Review Android address selection')
const resolveOverlay=path.join(out,'resolve.go')
fs.writeFileSync(resolveOverlay,resolve+`
func (d *resolveDialer) InfinHY2Addresses(ctx context.Context, host string) ([]netip.Addr,error) {
 if !d.parallel{return nil,nil}
 if err:=d.initialize(); err!=nil{return nil,err}
 return d.router.Lookup(log.ContextWithOverrideLevel(ctx, log.LevelDebug), host, d.queryOptions)
}
`)
Replace[resolveFile]=resolveOverlay
const hyDir=path.join(src,'infinquic','hysteria2')
const hyFile=path.join(hyDir,'client.go')
const client=path.join(out,'hy2-client.go'),attempt=path.join(out,'hy2-attempt.go')
let hy=fs.readFileSync(Replace[hyFile],'utf8').replaceAll('\r','')
function patchHY2(a,b){
 if(hy.split(a).length!==2)throw Error('Review Android Hysteria2 integration: '+a)
 hy=hy.replace(a,()=>b)
}
patchHY2('dialCtx := ctx',`return c.infinOffer(ctx)
}
func (c *Client) infinDial(ctx context.Context, selected M.Socksaddr, counters *infinHandshake) (*clientQUICConnection,error) {
 dialCtx := ctx`)
patchHY2('if c.geckoPassword == "" && c.salamanderPassword == "" {','udpConn = counters.count(udpConn)\n if c.geckoPassword == "" && c.salamanderPassword == "" {')
patchHY2('rawConn, err = dialFunc(c.serverAddr)','rawConn, err = dialFunc(selected)')
fs.writeFileSync(client,hy)
fs.copyFileSync(path.join(__dirname,'android-hy2.go.in'),attempt)
Replace[hyFile]=client
Replace[path.join(hyDir,'infin_android_offer.go')]=attempt
cp.execFileSync('gofmt',['-w',client,attempt,resolveOverlay],{stdio:'inherit'})
const manager=path.join(out,'network.go'),link=path.join(out,'infin_app_link.go')
fs.writeFileSync(manager,text)
fs.copyFileSync(path.join(__dirname,'android-network.go.in'),link)
// Only the APK's local DNS transport uses Android's network-aware resolver.
// Keep explicit DNS servers, hosts, mDNS and fake-IP handling unchanged.
const dnsDir=path.join(src,'dns','transport','local')
const dnsFile=path.join(dnsDir,'local.go')
const dnsSource=fs.readFileSync(Replace[dnsFile]||dnsFile,'utf8').replaceAll('\r','')
const lookup='systemConfig := t.configSource.Configuration()'
const exchange=dnsSource.indexOf('func (t *Transport) ExchangeAsync(')
const hook=dnsSource.indexOf(lookup,exchange)
if(exchange<0||hook<0||hook<dnsSource.indexOf('t.mdnsTransport.ExchangeAsync(',exchange))throw Error('Review Android DNS integration')
const local=path.join(out,'local.go'), resolver=path.join(out,'infin_resolver_android.go')
fs.writeFileSync(local,dnsSource.slice(0,hook)+'if C.IsAndroid && !t.preferGo {infinAndroidDNS(ctx,message,callback);return}\n'+dnsSource.slice(hook))
fs.copyFileSync(path.join(__dirname,'android-resolver.go.in'),resolver)
Replace[dnsFile]=local
Replace[path.join(dnsDir,'infin_resolver_android.go')]=resolver
cp.execFileSync('gofmt',['-w',local,resolver],{stdio:'inherit'})
Replace[route]=manager
Replace[path.join(src,'route','infin_app_link.go')]=link
cp.execFileSync('gofmt',['-w',manager,link],{stdio:'inherit'})
fs.writeFileSync(path.join(dir,'overlay-android.json'),JSON.stringify({Replace},null,2))

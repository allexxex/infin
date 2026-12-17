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
const manager=path.join(out,'network.go'),link=path.join(out,'infin_app_link.go')
fs.writeFileSync(manager,text)
fs.copyFileSync(path.join(__dirname,'android-network.go.in'),link)
Replace[route]=manager
Replace[path.join(src,'route','infin_app_link.go')]=link
cp.execFileSync('gofmt',['-w',manager,link],{stdio:'inherit'})
fs.writeFileSync(path.join(dir,'overlay-android.json'),JSON.stringify({Replace},null,2))

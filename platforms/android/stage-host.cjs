// Build in a private staging tree. Shared desktop sources are never overwritten.
const fs = require('node:fs'), path = require('node:path'), cp = require('node:child_process')
const project = path.resolve(__dirname,'../..'), qa = path.resolve(process.env.INFIN_ANDROID_QA || path.join(project,'../../.acceptance-infin/androidqa'))
const src=path.join(project,'host'), work=path.join(qa,'go-stage'), bin=path.join(qa,'native')
const ndk=process.env.ANDROID_NDK_HOME||path.join(qa,'android-ndk-r28c')
const clang=path.join(ndk,'toolchains/llvm/prebuilt/windows-x86_64/bin')
const arches={
  'x86_64':['amd64','x86_64-linux-android'],
  'arm64-v8a':['arm64','aarch64-linux-android'],
  'armeabi-v7a':['arm','armv7a-linux-androideabi']
}
fs.mkdirSync(work,{recursive:true})
// Stage only the portable, redacting log writer. No desktop TUN code.
const diagnostics=path.join(work,'internal','mactun')
fs.mkdirSync(diagnostics,{recursive:true})
fs.copyFileSync(path.join(src,'internal','mactun','diagnostics.go'),path.join(diagnostics,'diagnostics.go'))
const wire = path.join(work,'internal','meshwire')
fs.mkdirSync(wire,{recursive:true})
for(const name of fs.readdirSync(path.join(src,'internal','meshwire'))){
 if(name.endsWith('.go')&&!name.endsWith('_test.go'))fs.copyFileSync(path.join(src,'internal','meshwire',name),path.join(wire,name))
}
for(const name of fs.readdirSync(src)){
  if (!/^(go\.(mod|sum)|.*(?<!_test)\.go)$/.test(name)) continue
  let txt=fs.readFileSync(path.join(src,name),'utf8')
  if(name==='versions.go') {
    // Android can ship independently of the desktop updater.
    const manifest=fs.readFileSync(path.join(__dirname,'AndroidManifest.xml'),'utf8')
    const version=manifest.match(/android:versionName="(\d+\.\d+\.\d+)"/)?.[1]
    const current=/^const appVersion = "\d+\.\d+\.\d+"$/m
    if(!version || !current.test(txt))throw Error('Review Android host version')
    txt=txt.replace(current,'const appVersion = "'+version+'"')
  }
  if(name==='server.go') {
    if(!txt.includes('func main()')) throw Error('Recheck console entry point')
    txt=txt.replace('func main()','func unusedDesktopMain()')
  }
  if(name==='core.go') {
    const old='if p.cmd.Start() != nil {'
    if(txt.split(old).length!==2)throw Error('Review Android core startup')
    txt=txt.replace(old,'attachAndroidDiagnostics(c,p)\n\tif androidLinks.start(p.cmd,p.done) != nil {')
    const ready='t.hot.private = len(arr(asMap(m["route"])["rules"])) - t.hot.public'
    if(txt.split(ready).length!==2)throw Error('Review Android outbound protection')
    // Add only our trusted local endpoint after validating the entire input.
    txt=txt.replace(ready,ready+'\n\tprotectAndroidOutbounds(m, os.Getenv("INFIN_ANDROID_GUARD"))')
  }
  if(name==='core.go' || name==='isolated_probe.go') {
    const before='setupChild(cmd)'
    if(txt.split(before).length!==2)throw Error('Review Android check and measurement subprocesses')
    const flag='cmd.Env = append(cmd.Environ(), "INFIN_ANDROID_LINK=helper")'
    // These short-lived commands have no network group to update. In
    // particular an isolated probe owns its stdin for a single config.
    const extra=name==='core.go' ? 'if action=="check" { '+flag+' }' : flag
    txt=txt.replace(before,before+'\n\t'+extra)
  }
  if(name==='network_sample.go') {
    const old='entries, _ := net.Interfaces()'
    if(txt.split(old).length!==2)throw Error('Review Android network observer')
    // Android applications get a generation via ConnectivityManager. Do not
    // repeatedly attempt restricted netlink operations from the console.
    txt=txt.replace(old,'var entries []net.Interface')
  }
  if(name==='child_unix.go') {
    if(!/func setupChild\(cmd \*exec.Cmd\)\s*\{\}/.test(txt)) throw Error('Review child process lifecycle')
    txt=txt.replace(/func setupChild\(cmd \*exec.Cmd\)\s*\{\}/,'func setupChild(cmd *exec.Cmd) {cmd.SysProcAttr=&syscall.SysProcAttr{Pdeathsig:syscall.SIGKILL}}')
  }
  fs.writeFileSync(path.join(work,name),txt)
}
for(const f of ['asn.bin','country.bin'])fs.copyFileSync(path.join(src,f),path.join(work,f))
fs.writeFileSync(path.join(work,'infin.html'),'')
fs.copyFileSync(path.join(__dirname,'bridge.go'),path.join(work,'android_pipe.go'))
fs.copyFileSync(path.join(__dirname,'transport.go'),path.join(work,'android_transport.go'))
fs.copyFileSync(path.join(__dirname,'mobile_link.go'),path.join(work,'infin_link.go'))
const env={...process.env,PATH:clang+path.delimiter+process.env.PATH,GOWORK:'off',GOFLAGS:'-mod=readonly',GOOS:'android',CGO_ENABLED:'1'}
const run=(exe,args)=>cp.execFileSync(exe,args,{cwd:work,env,stdio:'inherit'})
run('gofmt',['-w','android_pipe.go'])
for(const [abi,[arch,target]] of Object.entries(arches)){
  if(process.argv[2] && process.argv[2]!==abi)continue
  const lib=path.join(bin,abi)
  fs.mkdirSync(lib,{recursive:true})
  Object.assign(env,{GOARCH:arch,CC:'clang.exe --target='+target+'26',CXX:'clang++.exe --target='+target+'26'})
  if(arch==='arm') env.GOARM='7'
  console.log('infin / Android '+abi)
  run('go',['build','-p','4','-trimpath','-buildmode=pie','-ldflags=-s -w -extldflags=-Wl,-z,max-page-size=16384','-o',path.join(lib,'libinfin.so'),'.'])
  const folder='sing-box-1.14.9-android-'+arch
  const core=path.join(qa,folder,folder,'sing-box')
  const sha=require('node:crypto').createHash('sha256').update(fs.readFileSync(path.join(qa,folder+'.tar.gz'))).digest('hex')
  if(!require('./downloads.json').some(entry=>entry[1]===folder+'.tar.gz'&&entry[3]===sha)) throw Error('Core archive checksum mismatch')
  run('tar.exe',['-xf',path.join(qa,folder+'.tar.gz'),'-C',path.join(qa,folder),folder+'/sing-box',folder+'/LICENSE'])
  fs.copyFileSync(core,path.join(lib,'libsingbox.so'))
}

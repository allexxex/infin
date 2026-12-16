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
for(const name of fs.readdirSync(src)){
  if (!/^(go\.(mod|sum)|.*(?<!_test)\.go)$/.test(name)) continue
  let txt=fs.readFileSync(path.join(src,name),'utf8')
  if(name==='server.go') {
    if(!txt.includes('func main()')) throw Error('Recheck console entry point')
    txt=txt.replace('func main()','func unusedDesktopMain()')
  }
  if(name==='child_unix.go') {
    if(!/func setupChild\(cmd \*exec.Cmd\)\s*\{\}/.test(txt)) throw Error('Review child process lifecycle')
    txt=txt.replace(/func setupChild\(cmd \*exec.Cmd\)\s*\{\}/,'func setupChild(cmd *exec.Cmd) {cmd.SysProcAttr=&syscall.SysProcAttr{Pdeathsig:syscall.SIGKILL}}')
  }
  if(name==='fetch.go')txt=txt.replace(/本机 DNS 返回模拟地址。[^"]+/,'系统 DNS 返回模拟地址，请改用文件导入。')
  fs.writeFileSync(path.join(work,name),txt)
}
fs.copyFileSync(path.join(src,'asn.bin'),path.join(work,'asn.bin'))
fs.writeFileSync(path.join(work,'infin.html'),'')
fs.copyFileSync(path.join(__dirname,'bridge.go'),path.join(work,'android_pipe.go'))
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

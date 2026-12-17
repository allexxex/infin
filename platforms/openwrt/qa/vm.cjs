'use strict'
const {spawn}=require('node:child_process')
const fs=require('node:fs')
const path=require('node:path')
const net=require('node:net')
const [,,qemuDir]=process.argv
const args=['-machine','pc,accel=tcg','-cpu','max','-m','1512','-smp','2','-nodefaults','-display','none','-monitor','none','-nic','none','-snapshot','-drive','file=factory.img,format=raw,if=ide,index=0','-drive','file=fixture.tar,format=raw,if=ide,index=1','-bios','bios-256k.bin','-L','.','-no-reboot','-smbios','type=1,manufacturer=infin-test,product=OpenWrtQA,serial=QA-iso-v1']
// 0 + 6 + 7: test LAN. 1: unconnected WAN. 2-3 and 4-5: private
// point-to-point paths. No SLIRP, TAP, host interface or forward.
for(const [i,hub] of [0,1,2,2,3,3,0,0].entries()){
 args.push('-netdev','hubport,id=n'+i+',hubid='+hub,
  '-device','e1000,netdev=n'+i+',mac=52:54:00:ab:96:0'+i+',romfile=')
}
let vm,stage=0,finished=false,clean=false,failed=false
const report=t=>{
 process.stdout.write(t+'\n')
 fs.appendFileSync('serial.log',t+'\n')
}
const deadline=setTimeout(()=>{report('QA TIMEOUT');vm?.kill()},480000)
function verifyExit(ok) {
 if(!ok||failed||!finished||!clean)process.exitCode=1
}
const server=net.createServer(socket=>{
 server.close()
 let buffer=''
 const send=t=>socket.write(t+'\r')
 socket.on('error',()=>{})
 socket.on('data',d=>{
  buffer+=String(d).replace(/\r/g,'')
  if(stage===0&&buffer.includes('Please press Enter')){
   stage=1
   setTimeout(function hello(){if(stage===1){send('');setTimeout(hello,2000)}},1700)
  }
  if(stage===1&&buffer.includes(':~# ')){
   stage=2
   buffer=''
   send('umask 077; mkdir -p /tmp/infin-qa && cd /tmp/infin-qa && tar xf /dev/sdb && sh /tmp/infin-qa/check.sh; echo QAEXIT-$?')
  }
  let i
  while((i=buffer.indexOf('\n'))>=0){
   const line=buffer.slice(0,i).trim()
   buffer=buffer.slice(i+1)
   if(/^(QA (PASS|FAIL|INFO|BEGIN|CHECK) |--- (PASS|FAIL): Test)[a-zA-Z0-9_ .:+%/-]{1,170}$/.test(line)){
     if(line.startsWith('QA FAIL')||line.startsWith('--- FAIL')) failed=true
     if(line==='QA PASS OpenWrt')finished=true
     report(line)
   }
   if(stage===2&&/^QAEXIT-\d+$/.test(line)){
     clean=line==='QAEXIT-0'
     report(line)
     stage=3
     send('poweroff')
   }
   if(/(?:segfault at|Kernel panic|BUG: unable to handle)/i.test(line)){
      failed=true
      const proc=line.match(/([A-Za-z0-9_-]+)\[\d+\]:? segfault at/)
      report('QA FAIL guest fault '+(proc?.[1]||'kernel')+' stage '+stage)
      // Keep only the error code and the process module, never raw addresses.
      const bin=line.match(/error ([\d]+) in ([a-zA-Z0-9._-]{1,64})/)
      if(bin)report('QA INFO error '+bin[1]+' module '+bin[2])
   }
  }
  if(buffer.length>8192) buffer=buffer.slice(-4096)
 })
})
server.listen(0,'127.0.0.1',()=>{
 args.push('-serial','tcp:127.0.0.1:'+server.address().port+',server=off')
 vm=spawn(path.join(qemuDir,'qemu-system-x86_64.exe'),args,{windowsHide:true,stdio:['ignore','ignore','pipe']})
 vm.stderr.on('data',d=>{
   const text=String(d)
   if(/could not|cannot|invalid|error:|failed/i.test(text))report('QA INFO QEMU diagnostic')
 })
 vm.on('error',()=>{failed=true;report('QA FAIL QEMU startup')})
 vm.on('close',code=>{
   clearTimeout(deadline)
   if(server.listening)server.close()
   report('QA INFO QEMU exit '+code+' stage '+stage)
   verifyExit(stage===3&&code===0)
 })
})
for(const signal of ['SIGTERM','SIGINT'])process.on(signal,()=>{failed=true;vm?.kill()})

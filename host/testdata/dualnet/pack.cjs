// Build a minimal newc archive from the explicitly listed guest artifacts
// in the output directory. Never include a host profile or token.
'use strict'
const fs=require('node:fs')
const blobs=[]
let ino=1
function entry(name,mode,bytes='',major=0,minor=0) {
  const b=Buffer.from(bytes)
  const header=[ino++,mode,0,0,1,0,b.length,0,0,major,minor,Buffer.byteLength(name)+1,0]
  const h=Buffer.from('070701'+header.map(x=>x.toString(16).padStart(8,'0')).join('')+name+'\0')
  blobs.push(h, Buffer.alloc((-h.length)&3), b, Buffer.alloc((-b.length)&3))
}
for(const name of ['bin','dev','proc','etc','tmp','sys','run'])entry(name,0o040755)
entry('dev/console',0o020600,'',5,1)
entry('dev/null',0o020666,'',1,3)
entry('infin-handoff-fixture',0o100400,'infin.handoff=isolated-v1')
entry('init',0o100755,fs.readFileSync('init-next'))
for(const name of ['sing-box','integration'])entry('bin/'+name,0o100755,fs.readFileSync(name))
for(const name of ['veth.ko','sch_netem.ko'])entry(name,0o100400,fs.readFileSync(name))
entry('TRAILER!!!',0)
fs.writeFileSync('initramfs-next.cpio',Buffer.concat(blobs))

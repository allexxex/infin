// Restrict SDK discovery in the isolated device build of gomobile v0.1.13.
// Leave target parsing, tool dependencies and the shared module cache alone.
'use strict'
const fs=require('node:fs'), path=require('node:path')
const [source,destination]=process.argv.slice(2)
if(!source||!destination||fs.existsSync(destination)||
   !fs.readFileSync(path.join(source,'go.mod'),'utf8').startsWith('module github.com/sagernet/gomobile\n')){
 throw Error('Expected pinned gomobile sources and a new temporary directory')
}
const name=path.join('cmd','gomobile','env.go')
const text=fs.readFileSync(path.join(source,name),'utf8')
const loop='for _, platform := range applePlatforms {'
if(text.split(loop).length!==2)throw Error('Review upstream gomobile SDK discovery')
fs.cpSync(source,destination,{recursive:true})
// The Go cache can make directories read-only. The temporary copy must
// remain removable by the build script's cleanup trap.
function writableDirectory(dir){
 fs.chmodSync(dir,0o755)
 for(const entry of fs.readdirSync(dir,{withFileTypes:true})){
  if(entry.isDirectory())writableDirectory(path.join(dir,entry.name))
 }
}
writableDirectory(destination)
const target=path.join(destination,name)
fs.chmodSync(target,0o644)
const platforms=process.argv[4]==='devices'?'{"ios","tvos"}':'{"ios"}'
fs.writeFileSync(target,text.replace(loop,'for _, platform := range []string'+platforms+' {'))

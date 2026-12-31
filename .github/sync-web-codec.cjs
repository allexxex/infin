'use strict'
// Build a new Pages tree from committed blobs. Never check out or run site
// code with a write token, and never touch the caller's index or worktree.
const {execFileSync}=require('node:child_process')
const {mkdtempSync,rmSync}=require('node:fs')
const {tmpdir}=require('node:os')
const {basename,join}=require('node:path')

const sources=['assets/js-yaml.min.js','src/codec.js','src/proxy-profile.js']
function decoderTree(cwd,source,site){
  const temp=mkdtempSync(join(tmpdir(),'infin-decoder-'))
  const env={...process.env,GIT_INDEX_FILE:join(temp,'index')}
  const git=(...args)=>execFileSync('git',args,{cwd,env,encoding:'utf8'}).trim()
  try{
    git('read-tree',site)
    for(const file of sources){
      const target='generator/decoder/'+basename(file)
      const entry=git('ls-tree',source,'--',file)
      const id=/^100644 blob ([a-f0-9]+)\t/.exec(entry)?.[1]
      if(!id)throw Error('Missing or invalid decoder source: '+file)
      if(!git('ls-tree',site,'--',target).startsWith('100644 blob '))
        throw Error('Missing or invalid decoder target: '+target)
      git('update-index','--cacheinfo','100644,'+id+','+target)
    }
    return git('write-tree')
  }finally{
    rmSync(temp,{recursive:true,force:true})
  }
}
module.exports={decoderTree}
if(require.main===module)console.log(decoderTree(process.cwd(),'HEAD','origin/gh-pages'))

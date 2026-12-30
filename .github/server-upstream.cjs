'use strict'
// Only the read-only planning job talks to upstream. The publisher replays
// the same version and download link edits without executing any core code.
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const {createHash}=require('node:crypto')
const {gunzipSync}=require('node:zlib')
const repo='allexxex/infin', upstream='SagerNet/sing-box'
const paths=['platforms/server/core.json','host/server_version.go','platforms/server/README.md','README.md']
const git=(...args)=>execFileSync('git',args,{encoding:'utf8'}).trim()
const patch=v=>{
  assert.match(v,/^1\.14\.(0|[1-9]\d{0,7})$/)
  return Number(v.split('.')[2])
}
function validatePin(pin){
  assert.deepEqual(Object.keys(pin).sort(),['commit','sha256','version'])
  for(const value of Object.values(pin))assert.equal(typeof value,'string')
  patch(pin.version)
  assert.match(pin.commit,/^[a-f0-9]{40}$/)
  assert.match(pin.sha256,/^[a-f0-9]{64}$/)
  return pin
}
function nextServer(version){
  const m=/^((?:0|[1-9]\d{0,6})\.(?:0|[1-9]\d{0,6})\.)(0|[1-9]\d{0,6})$/.exec(version)
  assert(m&&Number(m[2])<9999999,'Invalid server version or patch overflow')
  return m[1]+(Number(m[2])+1)
}
function versionFrom(text){
  return require('./server-release.cjs').checkedVersion(text)
}
function select(releases,current){
  let latest=patch(current),version=null
  for(const r of releases){
    if(r.draft!==false||r.prerelease!==false||!r.published_at||
       typeof r.tag_name!=='string'||!/^v1\.14\.(0|[1-9]\d{0,7})$/.test(r.tag_name))continue
    const v=r.tag_name.slice(1)
    if(patch(v)>latest){latest=patch(v);version=v}
  }
  return version
}
async function get(endpoint,optional=false){
  const headers={'User-Agent':'infin-server-core-sync',Accept:'application/vnd.github+json'}
  if(process.env.GH_TOKEN)headers.Authorization='Bearer '+process.env.GH_TOKEN
  const res=await fetch('https://api.github.com/repos/'+endpoint,{headers,redirect:'error',signal:AbortSignal.timeout(30000)})
  if(optional&&res.status===404)return null
  if(!res.ok)throw Error(endpoint+' HTTP '+res.status)
  return res.json()
}
function archivePin(version,commit,bytes){
  patch(version)
  const tar=gunzipSync(bytes,{maxOutputLength:128<<20})
  const actual=execFileSync('git',['get-tar-commit-id'],{input:tar.subarray(0,1024),encoding:'utf8'}).trim()
  assert.equal(actual,commit,'Official archive and upstream tag point at different commits')
  return validatePin({version,commit,sha256:createHash('sha256').update(bytes).digest('hex')})
}
function download(version){
  patch(version)
  return execFileSync('curl',['-fsSL','--retry','3','--max-time','100','--proto','=https','--proto-redir','=https',
    'https://codeload.github.com/'+upstream+'/tar.gz/refs/tags/v'+version],{maxBuffer:32<<20})
}
const subject=(version,pin)=>'Linux Server '+version+': update sing-box to '+pin.version
async function discover(current,server,lastSubject,request=get,read=download){
  validatePin(current)
  let version=null
  // GitHub orders releases by date, including previews and other minor lines.
  for(let page=1;page<=10;page++){
    const releases=await request(upstream+'/releases?per_page=100&page='+page)
    assert(Array.isArray(releases),'Invalid GitHub releases response')
    const candidate=select(releases,version||current.version)
    if(candidate)version=candidate
    if(releases.length<100||releases.some(r=>r.tag_name==='v'+current.version))break
  }
  const existing=await request(repo+'/releases/tags/server-v'+server,true)
  if(!existing||existing.draft||existing.prerelease){
    // A push followed by a transient publishing failure can be retried, but
    // never turn a manually staged server version into a scheduled release.
    if(lastSubject===subject(server,current)&&!existing)return 'retry'
    if(version)throw Error('Publish or resolve the pending server version before automatic updates')
    return 'skip'
  }
  if(!version)return 'skip'
  const tag='v'+version
  const release=await request(upstream+'/releases/tags/'+tag)
  assert.equal(select([release],current.version),version,'Upstream release changed')
  const {sha}=await request(upstream+'/commits/'+tag)
  const pin=archivePin(version,sha,read(version))
  return {pin,date:new Date().toISOString()}
}
function updateFiles(files,pin){
  validatePin(pin)
  const [raw,go,guide,home]=files
  const current=validatePin(JSON.parse(raw))
  assert(patch(pin.version)>patch(current.version),'Core must advance within the supported series')
  assert.notEqual(pin.commit,current.commit)
  assert.notEqual(pin.sha256,current.sha256)
  const from=versionFrom(go),to=nextServer(from)
  const code=go.replace('const serverVersion = "'+from+'"','const serverVersion = "'+to+'"')
  const doc=guide.replace('# infin Server · Linux '+from,'# infin Server · Linux '+to)
    .replaceAll('infin-server-'+from,'infin-server-'+to)
    .replaceAll('sing-box '+current.version,'sing-box '+pin.version)
    .replaceAll('sing-box-'+current.version+'-source','sing-box-'+pin.version+'-source')
  assert(doc.startsWith('# infin Server · Linux '+to+'\n')&&doc.includes('sing-box '+pin.version)&&
    doc.includes('sing-box-'+pin.version+'-source')&&doc.includes('infin-server-'+to),'Unexpected server guide')
  const index=home.replaceAll('/releases/download/server-v'+from+'/', '/releases/download/server-v'+to+'/')
    .replaceAll('[Server v'+from+'](https://github.com/'+repo+'/releases/tag/server-v'+from+')',
      '[Server v'+to+'](https://github.com/'+repo+'/releases/tag/server-v'+to+')')
  for(const arch of ['amd64','arm64']){
    assert(index.includes('/releases/download/server-v'+to+'/infin-server-linux-'+arch+'.tar.gz'),'Missing Server download on the project home page')
  }
  assert(index.includes('/releases/tag/server-v'+to+')'),'Missing Server release link')
  return [JSON.stringify(pin,null,2)+'\n',code,doc,index]
}
function apply(plan){
  if(plan==='manual'||plan==='retry')return
  const {pin,date}=JSON.parse(plan)
  assert.equal(new Date(date).toISOString(),date)
  const out=updateFiles(paths.map(p=>fs.readFileSync(p,'utf8')),pin)
  out.forEach((text,i)=>fs.writeFileSync(paths[i],text))
  const name='github-actions[bot]',email='41898282+github-actions[bot]@users.noreply.github.com'
  const env={...process.env,GIT_AUTHOR_DATE:date,GIT_COMMITTER_DATE:date,GIT_AUTHOR_NAME:name,GIT_COMMITTER_NAME:name,
    GIT_AUTHOR_EMAIL:email,GIT_COMMITTER_EMAIL:email}
  execFileSync('git',['commit','--only','-m',subject(versionFrom(out[1]),pin),'--',...paths],{env,stdio:'inherit'})
}
async function main(){
  const op=process.argv[2]
  if(op==='apply'){apply(process.env.CORE_PLAN);return}
  const pin=validatePin(JSON.parse(fs.readFileSync(paths[0],'utf8')))
  if(op==='info'){
    console.log([pin.version,pin.commit,pin.sha256].join(' '))
    return
  }
  assert.equal(op,'plan')
  let plan='manual'
  if(process.env.GITHUB_EVENT_NAME==='schedule'||process.env.SYNC_CORE==='true'){
    assert.equal(process.env.GITHUB_REPOSITORY,repo)
    assert.equal(process.env.GITHUB_REF,'refs/heads/main')
    const server=versionFrom(fs.readFileSync(paths[1],'utf8'))
    plan=await discover(pin,server,git('log','-1','--format=%s'))
  }
  const data=typeof plan==='string'?plan:JSON.stringify(plan)
  const message=plan==='skip'?'No newer compatible stable sing-box release. Current version '+pin.version:
    plan==='manual'?'Use the checked-in server version.':plan==='retry'?'Retry the unpublished automatic commit.':
    'Build enhanced sing-box '+pin.version+' → '+plan.pin.version+' ('+plan.pin.commit+').'
  console.log(message)
  if(process.env.GITHUB_STEP_SUMMARY)fs.appendFileSync(process.env.GITHUB_STEP_SUMMARY,message+'\n')
  if(process.env.GITHUB_OUTPUT)fs.appendFileSync(process.env.GITHUB_OUTPUT,'plan='+data+'\n')
}
module.exports={validatePin,nextServer,select,discover,archivePin,updateFiles}
if(require.main===module)main().catch(e=>{console.error(e.message);process.exitCode=1})

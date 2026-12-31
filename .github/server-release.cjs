'use strict'
// Publishing runs in its own job, with exactly the named artifacts from the
// read-only build. No archive is extracted or executed in the publishing job.
const {createHash}=require('node:crypto')
const fs=require('node:fs')
const path=require('node:path')
const assert=require('node:assert/strict')
const {notes}=require('./release-notes.cjs')
const repo='allexxex/infin'
const core=require('./server-upstream.cjs').validatePin(require('../platforms/server/core.json'))
const upstream='sing-box-'+core.version+'-source.tar.gz'
const upstreamDigest=core.sha256
const sums='SHA256SUMS.txt'
const files=['infin-server-linux-amd64.tar.gz','infin-server-linux-arm64.tar.gz',
  'infin-server-source.tar.gz',upstream,'LICENSE','README.md',sums]
const sha=b=>createHash('sha256').update(b).digest('hex')

function checkedVersion(source,ref){
  const matches=[...source.matchAll(/^const serverVersion = "([^"]+)"\s*$/gm)]
  assert.equal(matches.length,1,'Expected one serverVersion declaration')
  const version=matches[0][1]
  assert.match(version,/^(?:0|[1-9]\d{0,6})(?:\.(?:0|[1-9]\d{0,6})){2}$/)
  if(ref?.startsWith('refs/tags/'))assert.equal(ref,'refs/tags/server-v'+version,'Mismatched server tag')
  return version
}

function inspect(dir){
  assert.deepEqual(fs.readdirSync(dir).sort(),[...files].sort(),'Missing or unexpected server files')
  const assets=files.map(name=>{
    const file=path.join(dir,name)
    const st=fs.lstatSync(file)
    assert(st.isFile()&&st.size>0&&st.size<=(name===sums?256<<10:256<<20),'Invalid asset '+name)
    return {name,file,size:st.size,digest:'sha256:'+sha(fs.readFileSync(file))}
  })
  const index=new Map(assets.map(a=>[a.name,a.digest]))
  assert.equal(index.get(upstream),'sha256:'+upstreamDigest)
  index.delete(sums)
  for(const line of fs.readFileSync(path.join(dir,sums),'utf8').trimEnd().split(/\r?\n/)){
    const m=/^([a-f0-9]{64})  ([a-zA-Z0-9.\-]+)$/.exec(line)
    assert(m&&index.get(m[2])==='sha256:'+m[1],'Invalid, duplicate or mismatched checksum')
    index.delete(m[2])
  }
  assert.equal(index.size,0,'Missing checksums')
  return assets
}

async function api(endpoint,method='GET',data,optional=false){
  const upload=Buffer.isBuffer(data)
  const host=upload?'uploads.github.com':'api.github.com'
  const headers={Authorization:'Bearer '+process.env.GH_TOKEN,'User-Agent':'infin-server-release',
    Accept:'application/vnd.github+json','Content-Type':upload?'application/octet-stream':'application/json'}
  const res=await fetch('https://'+host+'/repos/'+repo+endpoint,{
    headers,method,body:upload?data:JSON.stringify(data),redirect:'error',signal:AbortSignal.timeout(180000)
  })
  if(optional&&res.status===404)return null
  if(!res.ok)throw Error(method+' '+endpoint+' failed, HTTP '+res.status)
  return res.json()
}

function checkDraft(draft,tag,assets){
  assert.equal(draft.tag_name,tag)
  assert.equal(draft.draft,true)
  assert.equal(draft.prerelease,false)
  assert.equal(draft.assets.length,assets.length)
  for(const a of assets){
    const uploaded=draft.assets.find(b=>b.name===a.name)
    assert(uploaded&&uploaded.state==='uploaded'&&uploaded.size===a.size&&uploaded.digest===a.digest,
      'GitHub digest, size or upload status mismatch for '+a.name)
  }
}

async function publish(version,assets,env,request=api,read=fs.readFileSync){
  const tag='server-v'+version,main=env.GITHUB_REF==='refs/heads/main'
  assert.equal(env.GITHUB_REPOSITORY,repo)
  assert.match(env.GITHUB_SHA,/^[0-9a-f]{40}$/)
  assert.match(env.GITHUB_RUN_ID,/^\d+$/)
  assert((main&&['workflow_dispatch','schedule'].includes(env.GITHUB_EVENT_NAME))||env.GITHUB_REF==='refs/tags/'+tag)
  const checkRef=async()=>{
    if(main)assert.equal((await request('/git/ref/heads/main')).object.sha,env.GITHUB_SHA,'main moved')
    const ref=await request('/git/ref/tags/'+tag,'GET',undefined,main)
    if(ref){
      const commit=ref.object.type==='commit'?ref.object.sha:(await request('/commits/'+tag)).sha
      assert.equal(commit,env.GITHUB_SHA,'Server tag points to a different source revision')
    }else assert(main,'Tag disappeared')
  }
  await checkRef()
  for(let page=1;;page++){
    const list=await request('/releases?per_page=100&page='+page)
    assert(Array.isArray(list)&&!list.some(r=>r.tag_name===tag),'This release or a draft already exists')
    if(list.length<100)break
  }
  const url='https://github.com/'+repo
  const description='内核基于 [sing-box '+core.version+'](https://github.com/SagerNet/sing-box/releases/tag/v'+core.version+')。\n\n'+
      (tag==='server-v0.3.30'?'控制台导入 Clash VMess 时根据服务器架构处理自动加密，覆盖 TCP、gRPC、WS 等传输。原生 sing-box 的 auto 和显式加密设置保持不变。旧 Clash 订阅在登录后离线迁移，应用配置后生效。新增常见 3X-UI / Xray 出站导入，修复旧版 WebSocket 参数丢失。\n\n':'')+
      '从 0.3.22 升级需手动更换一次安装包。0.3.23 起默认自动检查 GitHub 正式发布，校验通过后成对切换服务器程序和增强内核。更新会短暂断开连接，可在「版本与更新」关闭或回退。\n\n'+
      '[源码]('+url+'/tree/'+env.GITHUB_SHA+') · [构建记录]('+url+'/actions/runs/'+env.GITHUB_RUN_ID+')'
  const draft=await request('/releases','POST',{
    tag_name:tag,target_commitish:env.GITHUB_SHA,...notes(tag,description,files),
    draft:true,prerelease:false,make_latest:'false'
  })
  assert(Number.isSafeInteger(draft.id)&&draft.id>0)
  checkDraft(draft,tag,[])
  const endpoint='/releases/'+draft.id
  // A failure leaves the new draft unpublished for inspection. Never edit an
  // existing release or reuse a draft from a previous run.
  for(const a of assets){
    const data=read(a.file)
    assert.equal('sha256:'+sha(data),a.digest)
    await request(endpoint+'/assets?name='+encodeURIComponent(a.name),'POST',data)
  }
  await checkRef()
  const verified=await request(endpoint)
  assert.equal(verified.id,draft.id)
  checkDraft(verified,tag,assets)
  const release=await request(endpoint,'PATCH',{draft:false,prerelease:false,make_latest:'false'})
  assert.equal(release.tag_name,tag)
  assert.equal(release.draft,false)
  assert.equal(release.prerelease,false)
  console.log(url+'/releases/tag/'+tag)
}

async function main(){
  const [command,dir]=process.argv.slice(2)
  const source=fs.readFileSync(path.join(__dirname,'../host/server_version.go'),'utf8')
  const version=checkedVersion(source,process.env.GITHUB_REF)
  if(command==='check'){console.log(version);return}
  const assets=inspect(dir)
  if(command==='verify')return
  assert(command==='publish'&&process.env.GH_TOKEN,'Expected verify, check or authorized publish')
  await publish(version,assets,process.env)
}
module.exports={checkedVersion,inspect,publish}
if(require.main===module)main().catch(e=>{console.error(e.message);process.exitCode=1})

'use strict';
import { readfile } from 'fs';
function need(ok) { if (!ok) { warn('发布信息不完整或校验失败。\n'); exit(1); } }
let list = json(readfile(ARGV[0]));
need(type(list)=='array' && length(list)>0);
function newer(a,b) {
    let x=split(a,'.'), y=split(b,'.');
    for(let i=0;i<3;i++) if (int(x[i])!=int(y[i])) return int(x[i])>int(y[i]);
    return false;
}
function asset(release,name,limit) {
    let result=null;
    for (let a in release.assets) {
        if(a.name!=name) continue;
        need(!result && a.state=='uploaded' && a.size>0 && a.size<=limit &&
            a.browser_download_url=='https://github.com/allexxex/infin/releases/download/'+release.tag_name+'/'+name &&
            match(a.digest || '',/^sha256:[0-9a-f]{64}$/));
        result=substr(a.digest,7);
    }
    return result;
}
let version=ARGV[1], best=null, file=null, digest=null;
need(match(version,/^[0-9]+\.[0-9]+\.[0-9]+$/));
for(let release in list){
    if(release.draft || release.prerelease)continue;
    let parts=match(release.tag_name,/^(openwrt-)?v([0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6})$/);
    if(!parts || !newer(parts[2],version))continue;
    let name='infin-router_'+parts[2]+'-1_all.ipk', hash=asset(release,name,8388608);
    if(!hash)continue;
    version=parts[2]; best=release; file=name; digest=hash;
}
if(!best) exit(0);
let sums=asset(best,'SHA256SUMS.txt',262144);
need(sums);
let core='-', hash='-';
if(ARGV[2]!='none'){
    need(match(ARGV[2],/^(amd64|arm64|armv7)$/));
    core='infin-router-core-linux-'+ARGV[2]+'.tar.gz';
    hash=asset(best,core,67108864);
    need(hash);
}
printf('%s %s %s %s %s %s %s\n',version,best.tag_name,file,digest,sums,core,hash);

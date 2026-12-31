const fs=require('node:fs'),path=require('node:path'),zlib=require('node:zlib'),crypto=require('node:crypto')
const sha=b=>crypto.createHash('sha256').update(b).digest('hex')
function tar(files){
  const data=[]
  for(const [p,b,mode=420] of files){
    const h=Buffer.alloc(512),d=Buffer.from(b)
    if(Buffer.byteLength(p)>99)throw Error('path too long: '+p)
    const field=(i,v,n=8)=>h.write(v.toString(8).padStart(n-1,'0')+'\0',i,n)
    h.write(p);field(100,mode);field(108,0);field(116,0);field(124,d.length,12);field(136,0,12)
    h.fill(32,148,156);h.write(p.endsWith('/')?'5':'0',156);h.write('ustar\0'+'00',257)
    h.write('root',265);h.write('root',297)
    field(148,h.reduce((a,v)=>a+v,0),7)
    data.push(h,d,Buffer.alloc((512-d.length%512)%512))
  }
  return Buffer.concat([...data,Buffer.alloc(1024)])
}
if(require.main===module){
  process.chdir(__dirname)
  const version='0.3.30-1'
  const files=[]
  function visit(dir){
    for(const f of fs.readdirSync('files/'+dir).sort()){
      const name=dir+f,p='files/'+name
      if(fs.statSync(p).isDirectory()){
        if(name==='etc/infin-router')files.push(['./'+name+'/', '',448])
        visit(name+'/')
      }else if(f!=='.keep'){
        const mode=name.startsWith('etc/config/')?384:/^(etc\/init.d|usr\/bin)\//.test(name)?493:420
        files.push(['./'+name,fs.readFileSync(p,'utf8').replace(/\r\n/g,'\n'),mode])
      }
    }
  }
  visit('')
  const native=`Package: infin-router
Version: ${version}
Architecture: all
Depends: ucode, ucode-mod-fs, ucode-mod-uci, jsonfilter
Section: net
Maintainer: infin
Description: Explicit LAN proxy policy and LuCI controller for external sing-box.
Installed-Size: ${files.reduce((a,f)=>a+Buffer.byteLength(f[1]),0)}
`
  const control=[['./control',native],['./conffiles','/etc/config/infin\n'],['./postinst',`#!/bin/sh
[ -n "$IPKG_INSTROOT" ] && exit 0
chmod 700 /etc/infin-router
chmod 600 /etc/config/infin
rm -f /tmp/luci-indexcache*
exit 0
`,493],['./prerm',`#!/bin/sh
[ -n "$IPKG_INSTROOT" ] && exit 0
if [ "$1" = remove ] && [ -f /etc/infin-router/dhcp.before ]; then
  echo 'Run infin-router dhcp-restore before removing the reservation manager' >&2; exit 1
fi
/etc/init.d/infin-router stop
/etc/init.d/infin-router disable
exit 0
`,493]]
  const pack=rows=>zlib.gzipSync(tar(rows),{level:9})
  const ipk=pack([['./debian-binary','2.0\n'],['./control.tar.gz',pack(control)],['./data.tar.gz',pack(files)]])
  const target='../../packages/openwrt/',file=`infin-router_${version}_all.ipk`
  fs.mkdirSync(target,{recursive:true})
  fs.writeFileSync(target+file,ipk)
  const sums=[sha(ipk)+'  '+file]
  for(const arch of ['amd64','arm64','armv7']){
    const app='infin-router-core'
    const source='../../bin/host-linux-'+arch+'/'+app
    if(!fs.existsSync(source)){
      if(process.argv.includes('--ipk-only'))continue
      throw new Error('Missing '+source+' · compile the router engine or use --ipk-only')
    }
    const executable=fs.readFileSync(source)
    const expected={amd64:62,arm64:183,armv7:40}
    if(executable.readUInt32BE()!==0x7f454c46||executable.readUInt16LE(18)!==expected[arch])throw Error('Invalid ELF for '+arch)
    const guide=fs.readFileSync('README.md','utf8').replace(/\r\n/g,'\n')
      .replace('[packages/openwrt](../../packages/openwrt/)','发布包目录')
      .replace('../../docs/OpenWrt设备接入.md','OpenWrt-gateway.md')
    const gatewayGuide=fs.readFileSync('../../docs/OpenWrt设备接入.md','utf8').replace(/\r\n/g,'\n')
    const archive=pack([[app,executable,493],['README.md',guide],['OpenWrt-gateway.md',gatewayGuide],['luci.png',fs.readFileSync('luci.png')]])
    const name=app+'-linux-'+arch+'.tar.gz'
    fs.writeFileSync(target+name,archive)
    sums.push(sha(archive)+'  '+name)
  }
  fs.writeFileSync(target+'SHA256SUMS.txt',sums.join('\n')+'\n')
  console.log(file,ipk.length,sha(ipk))
}
module.exports={tar}


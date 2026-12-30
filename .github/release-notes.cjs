'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const repo='https://github.com/allexxex/infin'
const index='[按平台下载]('+repo+'#按平台下载)'
const details=(label,body)=>'<details>\n<summary>'+label+'</summary>\n\n'+body.trim()+'\n\n</details>'
function notes(tag,original,assets){
  assert.match(tag,/^(?:(?:android|server)-v\d+\.\d+\.\d+|ios-v\d+\.\d+\.\d+-r\d+|v\d+\.\d+\.\d+)$/)
  const v=tag.replace(/^(?:[a-z]+-)?v/,'')
  const link=(name,label)=>{
    assert(assets.includes(name),'Missing release asset '+name)
    return '['+label+']('+repo+'/releases/download/'+tag+'/'+name+')'
  }
  const sums=link('SHA256SUMS.txt','SHA-256')
  const android=()=>link('infin-android-universal-preview.apk','通用 APK')+' · '+link('infin-android-arm64-v8a-preview.apk','ARM64')
  const group=prefix=>['amd64','arm64','armv7'].map(a=>link(prefix+a+'.tar.gz',a)).join(' · ')
  const warning=original.match(/^> \[!WARNING\]\r?\n(?:>.*(?:\r?\n|$))+/m)?.[0].trim()
  const body=original.replace(warning||'','').trim()
  assert(body,'Missing release notes')
  let name,summary,more=body
  if(tag.startsWith('server-')){
    const version=assets.map(n=>/^sing-box-(\d+\.\d+\.\d+)-source\.tar\.gz$/.exec(n)).find(Boolean)?.[1]
    assert(version,'Missing sing-box source')
    name='infin Server v'+v+' · Linux · sing-box '+version
    summary='无桌面 Linux 服务器使用此包，内含 Web 控制台和增强内核。0.3.22 需手动升级一次，0.3.23 起默认自动更新。\n\n'+
      link('infin-server-linux-amd64.tar.gz','x86_64 / amd64')+'　·　'+link('infin-server-linux-arm64.tar.gz','aarch64 / arm64')+
      '　·　[安装与 SSH 访问]('+repo+'/blob/'+tag+'/platforms/server/README.md)'
  }else if(tag.startsWith('ios-')){
    const [version,revision]=v.split('-r')
    name='infin Apple v'+version+' R'+revision+' · iOS / iPadOS / tvOS 预览'
    summary=link('infin-ios-'+v+'-unsigned.ipa','iPhone / iPad')+'　·　'+link('infin-tvos-'+v+'-unsigned.ipa','Apple TV')+
      '　·　[自行签名指南]('+repo+'/blob/'+tag+'/platforms/apple/README.md)'
    if(!warning)summary='**未签名预览版，需要自行签名应用和 VPN 扩展。**\n\n'+summary
  }else if(tag.startsWith('android-')){
    name='infin Android v'+v+' · 手机 / 平板 / 电视'
    summary=android()+' · '+link('infin-android-armeabi-v7a-preview.apk','ARMv7')+' · '+link('infin-android-x86_64-preview.apk','x86_64')
  }else{
    name='infin 客户端 v'+v+' · 多平台'
    const ipk=assets.find(n=>n.startsWith('infin-router_'+v+'-')&&/^\d+_all\.ipk$/.test(n.slice(('infin-router_'+v+'-').length)))
    const core=assets.map(n=>/^(infin-core-\d+\.\d+\.\d+-linux-)amd64\.tar\.gz$/.exec(n)).find(Boolean)?.[1]
    assert(ipk&&core,'Missing router or core package')
    summary=['| 平台 | 下载 |','| --- | --- |',
      '| Windows x64 | '+link('infin-'+v+'-windows-x64-portable.zip','免安装 ZIP')+' · '+link('infin-'+v+'-windows-x64.msi','安装版 MSI')+' |',
      '| macOS | '+link('infin-'+v+'-macos-universal.zip','通用 ZIP')+'（Apple 芯片与 Intel） |',
      '| Android | '+android()+' |',
      '| Linux 桌面 | '+group('infin-desktop-linux-')+' |',
      '| Linux 服务器 | [Server 版与 Web 控制台]('+repo+'#按平台下载) |',
      '| OpenWrt | '+link(ipk,'IPK')+' · [安装及配套程序]('+repo+'/blob/'+tag+'/platforms/openwrt/README.md) |'].join('\n')
    const apple=original.match(/https:\/\/github\.com\/allexxex\/infin\/releases\/tag\/ios-v\d+\.\d+\.\d+-r\d+(?=\))/)?.[0]
    if(apple)summary+='\n| iPhone / iPad / Apple TV | [未签名预览版]('+apple+')，需自行签名 |'
    if(original.includes('Windows 安装包未签名')&&original.includes('未经 Apple 公证')){
      summary+='\n\nWindows 安装包未签名，macOS 应用采用临时签名，未经 Apple 公证。'
    }
    more=details('其他架构、Linux 命令行和路由器组件',[
      '| 组件 | 下载 |','| --- | --- |',
      '| Android | '+link('infin-android-armeabi-v7a-preview.apk','ARMv7')+' · '+link('infin-android-x86_64-preview.apk','x86_64')+' |',
      '| Linux 命令行控制台 | '+group('infin-console-linux-')+' |',
      '| OpenWrt 策略程序 | '+group('infin-router-core-linux-')+' |',
      '| 配套增强内核 | '+group(core)+' |',
      '','命令行控制台需要同架构的增强内核。OpenWrt 需要 IPK、策略程序和增强内核。'].join('\n'))+'\n\n'+details('升级步骤、更新内容与构建记录',body)
  }
  if(more===body)more=details('安装、更新与构建记录',body)
  return {name,body:[warning,summary,sums+'　·　'+index,more].filter(Boolean).join('\n\n')}
}
module.exports={notes,index,details}
if(require.main===module){
  const [tag,file,dist]=process.argv.slice(2)
  const result=notes(tag,fs.readFileSync(file,'utf8'),fs.readdirSync(dist))
  fs.writeFileSync(file,result.body+'\n')
  console.log(result.name)
}

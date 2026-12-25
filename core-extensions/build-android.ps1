#requires -Version 7.0
param([Parameter(Mandatory)][string]$Source,[Parameter(Mandatory)][string]$Overlay,[Parameter(Mandatory)][string]$Out,[string]$NDK=$env:ANDROID_NDK_HOME,[ValidateSet('all','x86_64','armeabi-v7a','arm64-v8a')][string]$ABI='all')
$ErrorActionPreference='Stop'
$clang=(Resolve-Path "$NDK/toolchains/llvm/prebuilt/windows-x86_64/bin").Path
$env:PATH=$clang+';'+$env:PATH
$env:GOWORK='off'
$env:GOTOOLCHAIN='local'
$env:GOOS='android'
$env:CGO_ENABLED='1'
$env:GOMAXPROCS='3'
$tags='with_infin,with_gvisor,with_quic,with_wireguard,with_utls,with_clash_api,with_purego,badlinkname,tfogo_checklinkname0,with_low_memory'
$ld='-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=1.14.9 -checklinkname=0 -extldflags=-Wl,-z,max-page-size=16384'
node "$PSScriptRoot/android-network.cjs" $Source $Overlay
if($LASTEXITCODE){throw 'Android link overlay failed'}
$overlayFile=Join-Path ([IO.Path]::GetFullPath($Overlay)) 'overlay-android.json'
$targets=@(
    @('x86_64','amd64','x86_64-linux-android'),
    @('arm64-v8a','arm64','aarch64-linux-android'),
    @('armeabi-v7a','arm','armv7a-linux-androideabi')
)
Push-Location $Source
try{
 foreach($t in $targets) {
  if($ABI -ne 'all' -and $t[0] -ne $ABI){continue}
  $env:GOARCH=$t[1]
  if($env:GOARCH -eq 'arm'){$env:GOARM='7'}
  $env:CC='clang.exe --target='+$t[2]+'29'
  $env:CXX='clang++.exe --target='+$t[2]+'29'
  $dir=Join-Path $Out $t[0]
  [void](New-Item -ItemType Directory $dir -Force)
  $dest=Join-Path $dir 'libsingbox.so'
  go build -overlay $overlayFile -p 3 -trimpath -mod=readonly -buildvcs=false -buildmode=pie -tags $tags -ldflags $ld -o $dest ./cmd/sing-box
  if($LASTEXITCODE){throw ('Android core build failed '+$t[0])}
  Write-Output ($t[0]+' '+(Get-FileHash $dest).Hash)
 }
}finally{Pop-Location}

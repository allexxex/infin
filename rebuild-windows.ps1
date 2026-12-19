#requires -Version 7
# SPDX-License-Identifier: GPL-3.0-or-later
[CmdletBinding()]
param(
 [string]$Archive=(Join-Path $(if (Test-Path "$PSScriptRoot/build.cjs") {$PSScriptRoot}else{Split-Path $PSScriptRoot}) '../sing-box-1.14.9-source.tar.gz'),
 [string]$Output=(Join-Path $PSScriptRoot 'bin'),
 [string]$DependencyDir=(Join-Path $PSScriptRoot 'windows-sdk'),
 [switch]$TestTun
)
$ErrorActionPreference='Stop'
$env:GOWORK='off'
$env:GOOS='windows'
$env:GOARCH='amd64'
$env:CGO_ENABLED='0'
$env:GOMAXPROCS='4'
$archivePath=(Resolve-Path -LiteralPath $Archive).Path
if((Get-FileHash -LiteralPath $archivePath).Hash -ne '0AB5B568826632EE4E38354B269BF30D6737AC20639C48DA03D4BC8C191BEEF3'){throw 'Archive checksum mismatch'}
if((go env GOVERSION) -ne 'go1.26.12'){throw 'Use go1.26.12 to reproduce the bundled core'}
[void](New-Item -ItemType Directory -Force -Path $Output)
$Output=(Resolve-Path -LiteralPath $Output).Path
$src="$Output/sing-box-1.14.9"
if(!(Test-Path $src)){
 & tar.exe -xzf $archivePath -C $Output
 if($LASTEXITCODE){throw 'Unpack failed'}
}
if(!(Test-Path "$src/go.mod")){throw 'Unexpected upstream directory name'}
$root=if (Test-Path "$PSScriptRoot/build.cjs") {$PSScriptRoot}else{Split-Path $PSScriptRoot}
Push-Location $root
try {
 & node build.cjs
 if($LASTEXITCODE){throw 'UI failed'}
 Copy-Item -LiteralPath infin.html -Destination host/infin.html -Force
 & node core-extensions/prepare.cjs $src "$Output/overlay"
 if($LASTEXITCODE){throw 'Overlay failed'}
 Set-Location $src
 $tags='with_infin,with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_tailscale,with_ccm,with_ocm,with_cloudflared,with_naive_outbound,with_purego,with_usbip,with_openvpn,with_openconnect,badlinkname,tfogo_checklinkname0'
 & go build -overlay "$Output/overlay/overlay.json" -trimpath -mod=readonly -buildvcs=false -tags $tags -ldflags '-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=1.14.9 -checklinkname=0' -o "$Output/infin-box.exe" ./cmd/sing-box
 if($LASTEXITCODE){throw 'Core failed'}
 if($TestTun){
  & node "$root/core-extensions/tun-bridge.cjs" $src "$Output/overlay"
  if($LASTEXITCODE){throw 'TUN test overlay failed'}
  # Go vet needs physical working directories for the two overlay-only modules.
  $testOverlay = "$Output/overlay/infin-tun-tests.json"
  $files = (Get-Content -LiteralPath $testOverlay -Raw | ConvertFrom-Json -AsHashtable).Replace
  foreach($file in $files.Keys){
   $relative = [IO.Path]::GetRelativePath($src,$file)
   if($relative -match '^infinquic(go)?[\\/]'){
    [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($file))
   }
  }
  & go test -overlay $testOverlay -mod=readonly -tags $tags -ldflags '-checklinkname=0' -count=1 -run '^TestInfinTun' ./protocol/tun ./route
  if($LASTEXITCODE){throw 'TUN forwarding or routing tests failed'}
 }
 Set-Location "$root/host"
 & go build -mod=readonly -buildvcs=false -trimpath -ldflags '-s -w -buildid=' -o "$Output/infin-console.exe" .
 if($LASTEXITCODE){throw 'Console failed'}
 Set-Location $root
 & ./platforms/desktop/windows/build.ps1 -EnhancedCore -CorePath "$Output/infin-box.exe" -ConsolePath "$Output/infin-console.exe" -DependencyDir $DependencyDir -OutputDir "$Output/portable"
 if($LASTEXITCODE){throw 'Windows build failed'}
} finally { Pop-Location }

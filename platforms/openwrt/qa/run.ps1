#requires -Version 7.0
# Offline guest only. Neither a physical router nor a pre-existing VM is used.
[CmdletBinding()]
param(
  [Parameter(Mandatory)][string]$QemuDirectory,
  [Parameter(Mandatory)][string]$FactoryImage,
  [Parameter(Mandatory)][string]$SingBoxSource,
  [Parameter(Mandatory)][string]$Output,
  [string]$IPKPath,
  [string]$RouterPath,
  [string]$CorePath,
  [string]$PreviousIPKPath
)
$ErrorActionPreference = 'Stop'
$original = Get-Location
$envNames = 'GOOS','GOARCH','GOAMD64','CGO_ENABLED','GOFLAGS','GOWORK','GOPROXY','GOTOOLCHAIN','GOMAXPROCS','GOMEMLIMIT'
$previous = @{}
foreach ($key in $envNames) { $previous[$key] = [Environment]::GetEnvironmentVariable($key,'Process') }
function Assert-OpenWrtExit([string]$Step) {
  if ($LASTEXITCODE -ne 0) { throw "$Step failed with exit code $LASTEXITCODE" }
}
function Assert-OpenWrtFile([string]$File,[string]$SHA256) {
  if ((Get-FileHash -Algorithm SHA256 -LiteralPath $File).Hash -ne $SHA256) { throw "Wrong input version in $File" }
}
try {
  $repo = (Resolve-Path -LiteralPath "$PSScriptRoot/../../..").Path
  $qemu = (Resolve-Path -LiteralPath $QemuDirectory).Path
  $board = (Resolve-Path -LiteralPath $FactoryImage).Path
  $source = (Resolve-Path -LiteralPath $SingBoxSource).Path
  $wr = "$repo/platforms/openwrt"
  if ($CorePath) { $CorePath = (Resolve-Path -LiteralPath $CorePath).Path }
  if ($PreviousIPKPath) {
    $PreviousIPKPath = (Resolve-Path -LiteralPath $PreviousIPKPath).Path
    Assert-OpenWrtFile $PreviousIPKPath 'ecdcdb36d9d70ee588a380de6990b9ef1efe5261baf44623975e30613360fce8'
  }
  if ($IPKPath) { $IPKPath = (Resolve-Path -LiteralPath $IPKPath).Path }
  if ($RouterPath) { $RouterPath = (Resolve-Path -LiteralPath $RouterPath).Path }
  Assert-OpenWrtFile "$source/go.mod" 'a8183e1cd4bdb3e141750f1c0ea51984301e53b2c260310a5ffe1c74a20c16f9'
  Assert-OpenWrtFile "$source/go.sum" '71c6c586c6de5bafcaf025b1b4e3d2088b379a8828355ff03f7501b6645b28f0'
  Assert-OpenWrtFile $board '5b854a7a2909a0b21887ba9be773b0964eb28fef81d6b8399d32a0f270a5d8ff'
  if (Test-Path -LiteralPath $Output) { throw 'Use a new output directory for each run.' }
  $out = (New-Item -ItemType Directory -Path $Output).FullName
  $env:GOOS='linux'
  $env:GOARCH='amd64'
  $env:GOAMD64='v1'
  $env:CGO_ENABLED='0'
  $env:GOFLAGS=''
  $env:GOWORK='off'
  $env:GOPROXY='off'
  $env:GOTOOLCHAIN='local'
  $env:GOMAXPROCS='3'
  $env:GOMEMLIMIT='480MiB'
  if (!$IPKPath) {
    $stage = (New-Item -ItemType Directory -Path "$out/stage/platforms/openwrt").FullName
    Copy-Item -LiteralPath "$wr/build.cjs","$wr/files" -Recurse -Destination $stage
    & node "$stage/build.cjs" --ipk-only
    Assert-OpenWrtExit 'OpenWrt package'
    $IPKPath = "$out/stage/packages/openwrt/infin-router_0.3.16-1_all.ipk"
  }
  Copy-Item -LiteralPath $IPKPath -Destination "$out/router.ipk"
  if ($PreviousIPKPath) { Copy-Item -LiteralPath $PreviousIPKPath -Destination "$out/previous.ipk" }
  Set-Location -LiteralPath $source
  if ($CorePath) {
    Copy-Item -LiteralPath $CorePath -Destination "$out/sing-box"
  } else {
    & node "$repo/core-extensions/prepare.cjs" $source "$out/overlay"
    Assert-OpenWrtExit 'Source overlay'
    $tags = 'with_infin,with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_tailscale,with_ccm,with_ocm,with_purego,badlinkname,tfogo_checklinkname0'
    & go build -mod=readonly -overlay "$out/overlay/overlay.json" -trimpath -buildvcs=false -tags $tags -ldflags '-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=1.14.9 -checklinkname=0' -o "$out/sing-box" ./cmd/sing-box
    Assert-OpenWrtExit 'Enhanced Linux core'
  }
  # Reuse the Linux test peer and isolated route operations. The OpenWrt
  # guest has a normal PID 1, its own LAN and explicitly paired emulated NICs.
  $guest = [IO.File]::ReadAllText("$repo/host/testdata/dualnet/init.go").Replace('func main() {','func disklessMain() {')
  [IO.File]::WriteAllText("$out/dualnet.go",$guest)
  Copy-Item -LiteralPath "$PSScriptRoot/fixture.go" -Destination "$out/fixture.go"
  & go build -mod=readonly -trimpath -buildvcs=false -ldflags '-s -w -buildid=' -o "$out/fixture" "$out/dualnet.go" "$out/fixture.go"
  Assert-OpenWrtExit 'Private client and network fixtures'
  Set-Location -LiteralPath "$repo/host"
  if ($RouterPath) {
    if ($RouterPath.EndsWith('.tar.gz',[StringComparison]::OrdinalIgnoreCase)) {
      Copy-Item -LiteralPath $RouterPath -Destination "$out/router.tar.gz"
    } else {
      Copy-Item -LiteralPath $RouterPath -Destination "$out/router"
    }
  } else {
    & go build -mod=readonly -tags infin_router -buildvcs=false -trimpath -ldflags '-s -w -buildid=' -o "$out/router" .
    Assert-OpenWrtExit 'Router CLI and runtime'
  }
  & go test -mod=readonly -c -tags 'infin_guest_handoff' -buildvcs=false -trimpath -ldflags '-s -w -buildid=' -o "$out/integration" .
  Assert-OpenWrtExit 'Integration tests'
  Set-Location -LiteralPath $out
  & node "$PSScriptRoot/pack.cjs" $board $qemu
  Assert-OpenWrtExit 'Guest disk preparation'
  & node "$PSScriptRoot/vm.cjs" $qemu
  Assert-OpenWrtExit 'Guest acceptance'
  $result = Get-Content -LiteralPath "$out/serial.log"
  $required = @(
    'QA CHECK reservation-pending-once','QA CHECK reservation-persistent-outage','QA CHECK reservation-concurrent-edit',
    'QA CHECK isolated-clients','QA CHECK isolated-suite','QA CHECK prevent-premature-removal',
    'QA CHECK exit-region-import','QA CHECK smart-probe-import','QA CHECK smart-probe-settings','QA CHECK smart-probe-target',
    'QA CHECK smart-chain-A','QA CHECK smart-chain-B',
    'QA CHECK rollback','QA CHECK clean-removal','QA PASS OpenWrt','QAEXIT-0','QA INFO QEMU exit 0 stage 3'
  )
  if ($PreviousIPKPath) {
    $required += 'QA CHECK previous-install','QA CHECK upgrade-install','QA CHECK upgrade-rollback','QA CHECK upgrade-reinstall'
  }
  foreach ($line in $required) {
    if ($line -notin $result) { throw "Incomplete guest validation. Missing $line" }
  }
  $checks = foreach ($name in 'factory.img','fixture.tar','router.ipk','router','sing-box','fixture','integration','serial.log') {
    (Get-FileHash -LiteralPath "$out/$name" -Algorithm SHA256).Hash.ToLowerInvariant() + '  ' + $name
  }
  if (Test-Path -LiteralPath "$out/router.tar.gz") {
    $checks += (Get-FileHash -LiteralPath "$out/router.tar.gz" -Algorithm SHA256).Hash.ToLowerInvariant() + '  router.tar.gz'
  }
  if ($PreviousIPKPath) {
    $checks += (Get-FileHash -LiteralPath "$out/previous.ipk" -Algorithm SHA256).Hash.ToLowerInvariant() + '  previous.ipk'
  }
  Set-Content -LiteralPath "$out/SHA256SUMS.txt" -Value $checks -Encoding utf8
} finally {
  Set-Location -LiteralPath $original.Path
  foreach ($key in $envNames) { [Environment]::SetEnvironmentVariable($key,$previous[$key],'Process') }
}

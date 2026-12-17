#requires -Version 7.0
<#
  Local, offline x86-64 Linux acceptance. Requires trusted QEMU, a matching
  kernel and modules, and the normal pinned source and Go module cache.
  Every binary runs inside a diskless guest. Host networking is untouched.
#>
[CmdletBinding()]
param(
  [Parameter(Mandatory)][string]$QemuDirectory,
  [Parameter(Mandatory)][string]$KernelDirectory,
  [Parameter(Mandatory)][string]$SingBoxSource,
  [Parameter(Mandatory)][string]$Output,
  [string]$CorePath,
  [string]$SevenZip
)
$ErrorActionPreference = 'Stop'
$original = Get-Location
$envNames = 'GOOS','GOARCH','GOAMD64','CGO_ENABLED','GOFLAGS','GOWORK','GOPROXY','GOTOOLCHAIN','GOMAXPROCS','GOMEMLIMIT'
$previous = @{}
foreach ($key in $envNames) { $previous[$key] = [Environment]::GetEnvironmentVariable($key,'Process') }

function Assert-HandoffFile([string]$File, [string]$SHA256) {
  if ((Get-FileHash -Algorithm SHA256 -LiteralPath $File).Hash -ne $SHA256) {
    throw "Unexpected file revision in $File"
  }
}
function Assert-HandoffExit([string]$Step) {
  if ($LASTEXITCODE -ne 0) { throw "$Step failed with exit code $LASTEXITCODE" }
}
try {
  $repo = (Resolve-Path -LiteralPath "$PSScriptRoot/../../..").Path
  $qemu = (Resolve-Path -LiteralPath $QemuDirectory).Path
  $kernel = (Resolve-Path -LiteralPath $KernelDirectory).Path
  $source = (Resolve-Path -LiteralPath $SingBoxSource).Path
  $exe = (Resolve-Path -LiteralPath "$qemu/qemu-system-x86_64.exe").Path
  if ($CorePath) { $CorePath = (Resolve-Path -LiteralPath $CorePath).Path }
  if ($SevenZip) { $SevenZip = (Resolve-Path -LiteralPath $SevenZip).Path }
  if (Test-Path -LiteralPath $Output) { throw 'Choose a new output directory. Existing results are never overwritten.' }
  $out = (New-Item -ItemType Directory -Path $Output).FullName
  Assert-HandoffFile "$kernel/vmlinuz-virt" '8ce908a8cb28d55adcacacf8a16609fa400e07a8826f0084ae5b13b8cb91b9ab'
  Assert-HandoffFile "$source/go.mod" 'a8183e1cd4bdb3e141750f1c0ea51984301e53b2c260310a5ffe1c74a20c16f9'
  Assert-HandoffFile "$source/go.sum" '71c6c586c6de5bafcaf025b1b4e3d2088b379a8828355ff03f7501b6645b28f0'
  Copy-Item -LiteralPath "$kernel/vmlinuz-virt" -Destination $out
  if ($SevenZip) {
    $modloop = "$kernel/boot/modloop-virt"
    Assert-HandoffFile $modloop '34e9118b3932de15962a35d3b9adc59982a577d74d25418575e1ec596f4ef969'
    $tree = 'modules\6.12.115-0-virt\kernel'
    & $SevenZip e "-o$out" $modloop "$tree\drivers\net\veth.ko" "$tree\net\sched\sch_netem.ko" | Out-Null
    Assert-HandoffExit 'Guest module extraction'
  } else {
    Copy-Item -LiteralPath "$kernel/veth.ko","$kernel/sch_netem.ko" -Destination $out
  }
  Assert-HandoffFile "$out/veth.ko" '7ea6301b959b8400cae0248c32083cddda42799cc57dad04f58798c1cf6b755a'
  Assert-HandoffFile "$out/sch_netem.ko" '7a3c60736683fb6392d73957605f26249a80d00857d22f0428db5e46b02eece3'
  # Keep firmware and arguments ASCII even on non-ASCII Windows paths.
  foreach ($rom in 'bios-256k.bin','kvmvapic.bin','linuxboot_dma.bin') {
    Copy-Item -LiteralPath "$qemu/share/$rom" -Destination $out
  }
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
  Set-Location -LiteralPath $source
  if ($CorePath) {
    Copy-Item -LiteralPath $CorePath -Destination "$out/sing-box"
  } else {
    & node "$repo/core-extensions/prepare.cjs" $source "$out/overlay"
    Assert-HandoffExit 'Source overlay'
    $tags = 'with_infin,with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_tailscale,with_ccm,with_ocm,with_purego,badlinkname,tfogo_checklinkname0'
    & go build -mod=readonly -overlay "$out/overlay/overlay.json" -trimpath -buildvcs=false -tags $tags -ldflags '-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=1.14.9 -checklinkname=0' -o "$out/sing-box" ./cmd/sing-box
    Assert-HandoffExit 'Enhanced Linux core'
  }
  & go build -mod=readonly -trimpath -buildvcs=false -ldflags '-s -w -buildid=' -o "$out/init-next" "$PSScriptRoot/init.go"
  Assert-HandoffExit 'Guest bootstrap'
  Set-Location -LiteralPath "$repo/host"
  & go test -mod=readonly -c -tags 'infin_guest_loss,infin_guest_handoff' -buildvcs=false -trimpath -ldflags '-s -w -buildid=' -o "$out/integration" .
  Assert-HandoffExit 'Guest integration tests'
  Set-Location -LiteralPath $out
  & node "$PSScriptRoot/pack.cjs"
  Assert-HandoffExit 'Guest archive'
  $arguments = '-machine pc,accel=tcg -m 1512 -smp 2 -nodefaults -snapshot -display none -monitor none -serial file:serial.log -nic none -no-reboot -kernel vmlinuz-virt -initrd initramfs-next.cpio -append "console=ttyS0 rdinit=/init quiet noapic panic=1 nokaslr random.trust_cpu=on infin.handoff=isolated-v1" -cpu max -bios bios-256k.bin -L .'
  $vm = Start-Process -FilePath $exe -ArgumentList $arguments -WorkingDirectory $out -WindowStyle Hidden -PassThru -RedirectStandardError "$out/qemu-error.log"
  try {
    if (!$vm.WaitForExit(420000)) { throw 'Guest timed out' }
    if ($vm.ExitCode -ne 0) { throw "QEMU exited with code $($vm.ExitCode)" }
  } finally {
    if (!$vm.HasExited) { $vm.Kill(); $vm.WaitForExit() }
    $vm.Dispose()
  }
  $lines = Get-Content -LiteralPath "$out/serial.log"
  $lines | Select-String -Pattern '^(--- PASS:|--- FAIL:|QA )'
  if (!($lines -match '^QA PASS [1-9][0-9]*$') -or $lines -match '^(--- (FAIL|SKIP):|QA (FAIL|MISSING|SKIP)|panic:)') {
    throw "Guest acceptance failed. See $out/serial.log"
  }
  $checks = foreach ($name in 'vmlinuz-virt','veth.ko','sch_netem.ko','sing-box','integration','init-next','initramfs-next.cpio','serial.log') {
    (Get-FileHash -LiteralPath "$out/$name" -Algorithm SHA256).Hash.ToLowerInvariant() + '  ' + $name
  }
  Set-Content -LiteralPath "$out/SHA256SUMS.txt" -Value $checks -Encoding utf8
} finally {
  Set-Location -LiteralPath $original.Path
  foreach ($key in $envNames) { [Environment]::SetEnvironmentVariable($key,$previous[$key],'Process') }
}

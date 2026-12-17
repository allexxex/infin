#requires -Version 7.0
# SPDX-License-Identifier: GPL-3.0-or-later
# Build offline test binaries for an isolated Android x86_64 QEMU guest.
# No APK, installer, signing material or device connection is involved.
param(
    [Parameter(Mandatory)][string]$Archive,
    [Parameter(Mandatory)][string]$Output,
    [string]$NDK = $env:ANDROID_NDK_HOME
)
$ErrorActionPreference = 'Stop'
$archivePath = (Resolve-Path -LiteralPath $Archive).Path
$target = [IO.Path]::GetFullPath($Output, (Get-Location).Path)
$llvm = (Resolve-Path -LiteralPath "$NDK/toolchains/llvm/prebuilt/windows-x86_64/bin").Path
$prepare = (Resolve-Path -LiteralPath "$PSScriptRoot/../../../core-extensions/prepare.cjs").Path
if ((Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash -ne '0ab5b568826632ee4e38354b269bf30d6737ac20639c48da03d4bc8c191beef3') {
    throw 'Expected the pinned sing-box 1.14.9 source archive.'
}
if (Test-Path -LiteralPath $target) { throw 'Use a new output directory.' }
New-Item -ItemType Directory -Path $target | Out-Null

# Materialize a private source tree so vet can inspect virtual dependency
# packages too. Neither the archived source nor the Go module cache is edited.
$environment = @{}
foreach ($name in 'Path','GOARCH','GOOS','GOWORK','GOTOOLCHAIN','CGO_ENABLED','CC','CXX') {
    $environment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}
Push-Location -LiteralPath $target
try {
    & tar.exe -xzf $archivePath
    if ($LASTEXITCODE) { throw 'Could not unpack the pinned source.' }
    $tree = (Resolve-Path -LiteralPath './sing-box-1.14.9').Path
    $env:GOWORK = 'off'
    $env:GOTOOLCHAIN = 'local'
    & node $prepare $tree "$target/overlay"
    if ($LASTEXITCODE) { throw 'Could not prepare the enhanced core.' }
    $overlay = Get-Content -LiteralPath "$target/overlay/overlay.json" -Raw | ConvertFrom-Json -AsHashtable
    foreach ($entry in $overlay.Replace.GetEnumerator()) {
        $path = [IO.Path]::GetFullPath($entry.Key)
        if (!$path.StartsWith("$tree\", [StringComparison]::OrdinalIgnoreCase)) {
            throw 'Unexpected path in the core overlay.'
        }
        [IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($path)) | Out-Null
        [IO.File]::Copy($entry.Value, $path, $true)
    }
    Copy-Item -LiteralPath "$PSScriptRoot/infin_local_android_test.go.in" -Destination "$tree/route/infin_local_android_test.go"

    $env:GOARCH = 'amd64'
    $env:GOOS = 'linux'
    $env:CGO_ENABLED = '0'
    & go vet "$PSScriptRoot/network-paths.go"
    if ($LASTEXITCODE) { throw 'Network policy checker validation failed.' }
    & go build -trimpath -buildvcs=false -ldflags '-s -w' -o "$target/network-paths" "$PSScriptRoot/network-paths.go"
    if ($LASTEXITCODE) { throw 'Network policy checker build failed.' }
    Copy-Item -LiteralPath "$PSScriptRoot/handoff.conf" -Destination "$target/handoff.conf"
    & go vet "$PSScriptRoot/handoff.go"
    if ($LASTEXITCODE) { throw 'Guest harness validation failed.' }
    & go build -trimpath -buildvcs=false -ldflags '-s -w' -o "$target/handoff" "$PSScriptRoot/handoff.go"
    if ($LASTEXITCODE) { throw 'Guest harness build failed.' }

    Set-Location -LiteralPath $tree
    $env:Path = "$llvm;$env:Path"
    $env:GOOS = 'android'
    $env:CGO_ENABLED = '1'
    $env:CC = 'clang.exe --target=x86_64-linux-android26'
    $env:CXX = 'clang++.exe --target=x86_64-linux-android26'
    $tags = 'with_infin,with_gvisor,with_quic,with_wireguard,with_utls,with_clash_api,with_purego,badlinkname,tfogo_checklinkname0,with_low_memory'
    & go test -c -p 2 -trimpath -mod=readonly -buildvcs=false -tags $tags -ldflags '-s -w -checklinkname=0 -extldflags=-Wl,-z,max-page-size=16384' -o "$target/localtest" ./route
    if ($LASTEXITCODE) { throw 'Android route test build failed.' }
    Get-FileHash -LiteralPath "$target/handoff","$target/localtest","$target/network-paths","$target/handoff.conf" -Algorithm SHA256
}
finally {
    Pop-Location
    foreach ($name in $environment.Keys) {
        [Environment]::SetEnvironmentVariable($name, $environment[$name], 'Process')
    }
}

#requires -Version 7
# SPDX-License-Identifier: GPL-3.0-or-later
# Run from the infin source root, with Go 1.26.12, Node.js and tar in PATH.
# ./platforms/server/build-core.ps1 -Archive <sing-box source archive from this release>
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Archive,
    [string]$Output = (Join-Path $PSScriptRoot '../../bin/server-core'),
    [ValidateSet('amd64', 'arm64')][string[]]$Architecture = @('amd64', 'arm64')
)
$ErrorActionPreference = 'Stop'
$archivePath = (Resolve-Path -LiteralPath $Archive).Path
$pin = Get-Content -Raw -LiteralPath "$PSScriptRoot/core.json" | ConvertFrom-Json
if ($pin.version -cnotmatch '^1\.14\.(0|[1-9][0-9]{0,7})$' -or $pin.sha256 -cnotmatch '^[a-f0-9]{64}$' -or
    (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash -ne $pin.sha256) {
    throw 'Unexpected upstream archive. Use the unmodified SagerNet/sing-box tag tarball pinned in core.json.'
}
$root = (Resolve-Path -LiteralPath "$PSScriptRoot/../..").Path
$out = (New-Item -ItemType Directory -Path $Output -Force).FullName
# Never reuse an extracted upstream tree that could contain local modifications.
$work = (New-Item -ItemType Directory -Path "$out/work-$([guid]::NewGuid().ToString('N'))").FullName
$source = "$work/sing-box-$($pin.version)"
& tar -xzf $archivePath -C $work
if ($LASTEXITCODE -or !(Test-Path -LiteralPath "$source/go.mod")) { throw 'Could not unpack upstream source.' }

$settings = @{
    GOENV = 'off'; GOWORK = 'off'; GOTOOLCHAIN = 'local'; GOFLAGS = ''
    CGO_ENABLED = '0'; GOOS = 'linux'; GOARCH = 'amd64'; GOAMD64 = 'v1'; GOARM64 = 'v8.0'
}
$previous = @{}
Push-Location -LiteralPath $source
try {
    foreach ($key in $settings.Keys) {
        $previous[$key] = [Environment]::GetEnvironmentVariable($key)
        [Environment]::SetEnvironmentVariable($key, $settings[$key])
    }
    if ((go env GOVERSION) -ne 'go1.26.12') { throw 'Expected Go 1.26.12.' }
    & node "$root/core-extensions/prepare.cjs" $source "$work/overlay" --server-pins
    if ($LASTEXITCODE) { throw 'Could not prepare the infin overlay.' }
    $tags = 'with_infin,with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_acme,with_clash_api,with_tailscale,with_ccm,with_ocm,with_purego,badlinkname,tfogo_checklinkname0'
    $ldflags = "-s -w -buildid= -X github.com/sagernet/sing-box/constant.Version=$($pin.version) -checklinkname=0"
    foreach ($arch in $Architecture) {
        $env:GOARCH = $arch
        $binary = "$out/$arch/sing-box"
        & go build -overlay "$work/overlay/overlay.json" -trimpath -mod=readonly -buildvcs=false -tags $tags -ldflags $ldflags -o $binary ./cmd/sing-box
        if ($LASTEXITCODE) { throw "Build failed for linux/$arch." }
        Get-FileHash -LiteralPath $binary -Algorithm SHA256
    }
} finally {
    foreach ($key in $previous.Keys) { [Environment]::SetEnvironmentVariable($key, $previous[$key]) }
    Pop-Location
}

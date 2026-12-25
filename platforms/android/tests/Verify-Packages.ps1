#requires -Version 7
<#
Verify release inputs against all four APKs without installing on a device.
Run after build.ps1 -Target all, before replacing the Android build directory.
#>
[CmdletBinding()]
param(
 [Parameter(Mandatory)][string]$Packages,
 [Parameter(Mandatory)][string]$EnhancedCoreDir,
 [string]$Work = $env:INFIN_ANDROID_QA,
 [string]$ToolRoot,
 [string]$UpgradeFrom,
 [switch]$Unsigned
)
$ErrorActionPreference = 'Stop'
if (!$Work) { $Work = Join-Path $PSScriptRoot '../../../.acceptance-infin/androidqa' }
$Work = (Resolve-Path -LiteralPath $Work).Path
$ToolRoot = if ($ToolRoot) { (Resolve-Path -LiteralPath $ToolRoot).Path } else { $Work }
$bt = Join-Path $ToolRoot 'tools/android-16'
$java = Join-Path $ToolRoot 'jdk/jdk-17.0.21.1+2/bin/java.exe'
$reader = Join-Path $ToolRoot 'android-ndk-r28c/toolchains/llvm/prebuilt/windows-x86_64/bin/llvm-readelf.exe'
$archs = @('arm64-v8a','armeabi-v7a','x86_64')
$machines = @{ 'arm64-v8a'=183; 'armeabi-v7a'=40; 'x86_64'=62 }
$pins = Get-Content -LiteralPath "$PSScriptRoot/../enhanced-core-sha256.json" -Raw | ConvertFrom-Json
$manifest = [xml](Get-Content -LiteralPath "$PSScriptRoot/../AndroidManifest.xml" -Raw)
function Get-InfinSigner([string]$File) {
    $sig = & $java -jar "$bt/lib/apksigner.jar" verify --verbose --print-certs-pem $File
    if ($LASTEXITCODE -or !($sig -match '^Verified using v3 scheme .+ true$')) { throw "Missing valid v3 signature in $File" }
    $blocks = [regex]::Matches(($sig -join " "), '-----BEGIN CERTIFICATE-----(.*?)-----END CERTIFICATE-----')
    if ($blocks.Count -ne 1) { throw "Expected one signer in $File" }
    $der = [Convert]::FromBase64String($blocks[0].Groups[1].Value)
    return [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($der))
}
function Get-InfinELF([string]$File, [string]$ABI) {
    $stream = [IO.File]::OpenRead($File)
    try {
        $header = [byte[]]::new(20)
        $stream.ReadExactly($header,0,$header.Length)
        if ([BitConverter]::ToUInt32($header,0) -ne 0x464c457f -or $header[5] -ne 1 -or
            [BitConverter]::ToUInt16($header,18) -ne $machines[$ABI] -or
            $header[4] -ne $(if ($ABI -eq 'armeabi-v7a') { 1 } else { 2 })) { throw "Wrong ELF for $ABI in $File" }
    } finally { $stream.Dispose() }
    $segments = @(& $reader -W -l $File | Where-Object { $_ -match '^\s*LOAD\s' })
    if ($LASTEXITCODE -or !$segments.Count) { throw "Invalid program headers in $File" }
    foreach ($line in $segments) {
        if ($line -notmatch '0x([0-9a-f]+)\s*$' -or [Convert]::ToInt64($Matches[1],16) -lt 16384) { throw "LOAD alignment in $File" }
    }
    return (Get-FileHash -LiteralPath $File).Hash
}
$native = @{}
foreach ($abi in $archs) {
    $native["lib/$abi/libhev-socks5-tunnel.so"] = Get-InfinELF "$Work/hev/jni/$abi/libhev-socks5-tunnel.so" $abi
    $native["lib/$abi/libinfin.so"] = Get-InfinELF "$Work/native/$abi/libinfin.so" $abi
    $native["lib/$abi/libsingbox.so"] = Get-InfinELF "$EnhancedCoreDir/$abi/libsingbox.so" $abi
    if ($native["lib/$abi/libsingbox.so"] -ne $pins.$abi) { throw "Core pin mismatch $abi" }
}
$shared = @{}
foreach ($name in 'assets/workspace.html','assets/hev-LICENSE.txt','assets/sing-box-LICENSE.txt') {
    $shared[$name] = (Get-FileHash -LiteralPath "$Work/$name").Hash
}
$shared['classes.dex'] = (Get-FileHash -LiteralPath "$Work/dex/classes.dex").Hash
$hashes = @(Get-Content -LiteralPath "$Packages/SHA256SUMS.txt" | Where-Object { $_ -match '\.apk$' })
if (@(Get-ChildItem -LiteralPath $Packages -Filter '*.apk' -File -Force).Count -ne 4) { throw 'Expected exactly four APK files' }
if ($Unsigned -and $UpgradeFrom) { throw 'An unsigned APK cannot prove upgrade compatibility' }
$cert = if ($UpgradeFrom) { Get-InfinSigner $UpgradeFrom }
foreach ($target in $archs+@('universal')) {
    $name = "infin-android-$target-preview.apk"
    $apk = Join-Path $Packages $name
    $sha = (Get-FileHash -LiteralPath $apk).Hash
    if ($hashes.Count -ne 4 -or $hashes -notcontains "$sha  $name") { throw "Digest mismatch in $name" }
    if (!$Unsigned) {
        $signer = Get-InfinSigner $apk
        if (!$cert) { $cert = $signer }
        if ($cert -ne $signer) { throw "Upgrade certificate mismatch in $name" }
    }
    & "$bt/zipalign.exe" -P 16 -c 4 $apk
    if ($LASTEXITCODE) { throw "APK alignment in $name" }
    $badge = & "$bt/aapt2.exe" dump badging $apk
    if ($LASTEXITCODE -or !$badge[0].StartsWith("package: name='$($manifest.manifest.package)' versionCode='$($manifest.manifest.versionCode)' versionName='$($manifest.manifest.versionName)' ")) { throw "Manifest mismatch in $name" }
    $zip = [IO.Compression.ZipFile]::OpenRead($apk)
    try {
        $expected = $shared.Clone()
        foreach ($path in $native.Keys) {
            if ($target -eq 'universal' -or $path.StartsWith("lib/$target/")) { $expected[$path] = $native[$path] }
        }
        $seen = [Collections.Generic.HashSet[string]]::new([StringComparer]::OrdinalIgnoreCase)
        foreach ($entry in $zip.Entries) {
            $path = $entry.FullName
            if (!$seen.Add($path)) { throw "Duplicate $path" }
            if (!$expected.ContainsKey($path)) {
                if ($path -cnotmatch '^(AndroidManifest\.xml|resources\.arsc|res/drawable-nodpi-v4/(banner|icon)\.png|META-INF/(MANIFEST\.MF|INFIN-PR\.(RSA|SF)))$') { throw "Unexpected $path" }
                continue
            }
            $file = $entry.Open()
            try { $digest = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($file)) }
            finally { $file.Dispose() }
            if ($digest -ne $expected[$path]) { throw "Digest mismatch in $name $path" }
            $expected.Remove($path)
        }
        if ($expected.Count) { throw "Missing inputs in $name" }
        $kind = if ($Unsigned) { "unsigned input" } else { "APK v3" }
        Write-Output "$target PASS ($($seen.Count) entries, $kind, 16 KiB alignment, manifest, SHA256 and exact assets, DEX and native libraries)"
    } finally { $zip.Dispose() }
}
if ($UpgradeFrom) { Write-Output 'Upgrade signer matches the previous APK' }

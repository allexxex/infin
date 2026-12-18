[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][string]$SourceDir,
    [Parameter(Mandatory=$true)][string]$OutputFile,
    [Parameter(Mandatory=$true)][string]$WixDir
)
$ErrorActionPreference = 'Stop'
$source = (Resolve-Path -LiteralPath $SourceDir).ProviderPath.TrimEnd('\')
$tools = (Resolve-Path -LiteralPath $WixDir).ProviderPath
$target = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputFile)
if ([IO.Path]::GetExtension($target) -ne '.msi') { throw 'OutputFile must be an .msi file.' }
if ($target.StartsWith(($source + '\'), [StringComparison]::OrdinalIgnoreCase)) {
    throw 'OutputFile must be outside the portable source directory.'
}
$required = @('infin.exe', 'app\infin-console.exe', 'app\infin-tun-service.exe', 'app\sing-box.exe',
    'app\WebView2Loader.dll')
foreach ($name in $required) {
    if (-not (Test-Path -LiteralPath (Join-Path $source $name) -PathType Leaf)) { throw "Missing file $name" }
}
foreach ($name in 'candle.exe','light.exe','WixUIExtension.dll','WixUtilExtension.dll') {
    if (-not (Test-Path -LiteralPath (Join-Path $tools $name) -PathType Leaf)) { throw "Missing WiX file $name" }
}

# Allow only the portable application's binaries and its documentation.
$files = @{ INSTALLFOLDER = @(); APPDIR = @(); NOTICESDIR = @() }
foreach ($entry in Get-ChildItem -LiteralPath $source -Recurse -Force | Sort-Object FullName) {
    $name = $entry.FullName.Substring($source.Length+1)
    if ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Unexpected link $name" }
    if ($entry.PSIsContainer) {
        if ($name -notin 'app','notices') { throw "Unexpected directory $name" }
        continue
    }
    if ($name -eq 'infin.exe') { continue }
    if ($name -notin $required -and $name -notmatch '\.(txt|md)$') { throw "Unexpected file $name" }
    if ($name -match '\$\(|!\(') { throw "Unsupported filename $name" }
    $id = if ($name -like 'app\*') { 'APPDIR' } elseif ($name -like 'notices\*') { 'NOTICESDIR' } else { 'INSTALLFOLDER' }
    $files[$id] += $name
}

$pin = [regex]::Match((Get-Content -Raw -LiteralPath "$PSScriptRoot/../../../host/tunservice_windows.go"),'(?m)^\s*tunServiceHash\s*=\s*"([a-fA-F0-9]{64})"')
if (!$pin.Success -or (Get-FileHash -LiteralPath "$source\app\infin-tun-service.exe" -Algorithm SHA256).Hash -ne $pin.Groups[1].Value) {
    throw 'TUN service checksum mismatch'
}

$dest = Split-Path -Parent $target
[void][IO.Directory]::CreateDirectory($dest)
$temp = Join-Path $dest ('infin-msi-' + [Guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($temp)
try {
    $xml = [Text.StringBuilder]::new()
    [void]$xml.AppendLine('<Include xmlns="http://schemas.microsoft.com/wix/2006/wi"><Fragment><ComponentGroup Id="Payload">')
    foreach ($dir in 'INSTALLFOLDER','APPDIR','NOTICESDIR') {
        if ($files[$dir].Count -eq 0) { continue }
        foreach ($name in $files[$dir]) {
            # Stable per-path component identity across builds, independent of file order.
            $sha = [Security.Cryptography.SHA256]::Create()
            try { $hash = $sha.ComputeHash([Text.Encoding]::UTF8.GetBytes('infin-desktop-per-user:' + $name.ToLowerInvariant())) }
            finally { $sha.Dispose() }
            $key = [BitConverter]::ToString($hash,0,16).Replace('-','')
            $guid = [Guid]::ParseExact($key,'N').ToString('B')
            $safe = [Security.SecurityElement]::Escape($name)
            [void]$xml.AppendLine(('<Component Id="C{0}" Directory="{1}" Guid="{2}" Win64="yes">' -f $key,$dir,$guid))
            [void]$xml.AppendLine(('<File Id="F{0}" Source="$(var.SourceDir)\{1}" />' -f $key,$safe))
            [void]$xml.AppendLine(('<RegistryValue Root="HKCU" Key="Software\infin\Installer" Name="F{0}" Type="string" Value="[ProductCode]" KeyPath="yes"/>' -f $key))
            if ($dir -ne 'INSTALLFOLDER' -and $name -eq $files[$dir][0]) {
                [void]$xml.AppendLine(('<RemoveFolder Id="Remove{0}" Directory="{0}" On="uninstall"/>' -f $dir))
            }
            [void]$xml.AppendLine('</Component>')
        }
    }
    [void]$xml.AppendLine('</ComponentGroup></Fragment></Include>')
    [IO.File]::WriteAllText("$temp\payload.wxi", $xml.ToString())
    $extensions = @('-ext', "$tools\WixUIExtension.dll", '-ext', "$tools\WixUtilExtension.dll")
    & "$tools\candle.exe" -nologo -arch x64 @extensions "-dSourceDir=$source" "-dPayload=$temp\payload.wxi" -out "$temp\installer.wixobj" "$PSScriptRoot\installer.wxs"
    if ($LASTEXITCODE) { throw "WiX candle failed ($LASTEXITCODE)" }
    & "$tools\light.exe" -nologo -sval -spdb -cultures:zh-CN @extensions -out "$temp\infin.msi" "$temp\installer.wixobj"
    if ($LASTEXITCODE) { throw "WiX light failed ($LASTEXITCODE)" }
    Copy-Item -LiteralPath "$temp\infin.msi" -Destination $target -Force
    Get-FileHash -LiteralPath $target -Algorithm SHA256
} finally {
    foreach ($name in 'installer.wixobj','payload.wxi','infin.msi') {
        $file = Join-Path $temp $name
        if (Test-Path -LiteralPath $file -PathType Leaf) { Remove-Item -LiteralPath $file -Force }
    }
    if (-not (Get-ChildItem -LiteralPath $temp -Force)) { Remove-Item -LiteralPath $temp }
}

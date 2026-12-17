#requires -Version 7.0
# Check the complete portable build before changing a user-owned shortcut.
[CmdletBinding(DefaultParameterSetName='Install')]
param(
    [Parameter(Mandatory,ParameterSetName='Install')][ValidatePattern('^\d+\.\d+\.\d+$')][string]$Version,
    [Parameter(Mandatory,ParameterSetName='Restore')][switch]$Rollback,
    [Parameter(ParameterSetName='Restore')][ValidatePattern('^\d+\.\d+\.\d+$')][string]$From,
    [Parameter(ParameterSetName='Restore')][switch]$NextLaunch,
    [switch]$CheckOnly
)
$ErrorActionPreference = 'Stop'
$delivery = Split-Path -Parent $PSScriptRoot
$record = Join-Path $PSScriptRoot 'active.json'
$shortcut = Join-Path ([Environment]::GetFolderPath('Desktop')) 'infin 试用版.lnk'
function Get-InfinArchivePin([string]$Number) {
    if ($Number -notmatch '^\d+\.\d+\.\d+$') { throw '试用版本号无效。' }
    $archive = "infin-$Number-windows-x64-portable.zip"
    $release = Join-Path $delivery "infin-Windows-$Number"
    $lines = @(Get-Content -LiteralPath (Join-Path $release 'SHA256SUMS.txt') | Where-Object {
        $_ -match ('^[0-9a-f]{64}\s+' + [regex]::Escape($archive) + '$')
    })
    if ($lines.Count -ne 1) { throw '交付清单损坏。' }
    return $lines[0].Substring(0,64).ToLowerInvariant()
}
function Test-InfinPackage([string]$Number, [string]$Pin) {
    $expected = Get-InfinArchivePin $Number
    if ($Pin -and $Pin -ne $expected) { throw '交付清单与上次成功切换时的记录不一致。' }
    $release = Join-Path $delivery "infin-Windows-$Number"
    $folder = Join-Path $release 'infin'
    $exe = Join-Path $folder 'infin.exe'
    $zipPath = Join-Path $release "infin-$Number-windows-x64-portable.zip"
    if ((Get-FileHash -LiteralPath $zipPath).Hash -ne $expected) { throw '免安装包与交付清单不一致，保留原快捷方式。' }
    if ((Get-Item -LiteralPath $exe).VersionInfo.FileVersion -ne "$Number.0") { throw '主程序版本与交付版本不一致。' }
    $entries = [Collections.Generic.HashSet[string]]::new([StringComparer]::OrdinalIgnoreCase)
    $zip = [IO.Compression.ZipFile]::OpenRead($zipPath)
    try {
        foreach ($entry in $zip.Entries) {
            if (!$entry.Name) { continue }
            if ([IO.Path]::IsPathRooted($entry.FullName) -or $entry.FullName.Contains(':')) { throw '免安装包路径无效。' }
            $file = [IO.Path]::GetFullPath($entry.FullName, $folder)
            if (!$file.StartsWith($folder + '\',[StringComparison]::OrdinalIgnoreCase) -or !$entries.Add($file)) {
                throw '免安装包文件名不正确。'
            }
            $inputStream = $entry.Open()
            try { $sha = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($inputStream)) }
            finally { $inputStream.Dispose() }
            if ((Get-FileHash -LiteralPath $file).Hash -ne $sha) { throw "交付文件校验失败 $file" }
        }
    } finally { $zip.Dispose() }
    foreach ($item in 'infin.exe','app\infin-console.exe','app\sing-box.exe','app\WebView2Loader.dll') {
        if (!$entries.Contains((Join-Path $folder $item))) { throw "缺少 $item" }
    }
    foreach ($file in Get-ChildItem -LiteralPath $folder -Recurse -Force) {
        if ($file.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw '交付目录不应包含重定向文件。' }
        if ($file.Extension -in '.exe','.dll' -and !$entries.Contains($file.FullName)) { throw "发现额外的程序 $($file.Name)" }
    }
    return [ordered]@{version=$Number; sha256=$expected}
}
$last = if (Test-Path -LiteralPath $record) {
    if ((Get-Item -LiteralPath $record).Length -gt 4096) { throw '试用历史文件过大。' }
    Get-Content -LiteralPath $record -Raw | ConvertFrom-Json
}
$pin = ''
if ($Rollback) {
    if (!$last.previous.version -or $last.previous.sha256 -notmatch '^[\da-f]{64}$' -or ($From -and $From -ne $last.current.version)) { throw '找不到可恢复的上一版，或当前版本已发生变化。' }
    $Version = $last.previous.version
    $pin = $last.previous.sha256
}
$verified = Test-InfinPackage $Version $pin
$folder = Join-Path $delivery "infin-Windows-$Version/infin"
$exe = Join-Path $folder 'infin.exe'
Write-Output "infin $Version  已校验全部交付文件"
if ($CheckOnly) { return }

$shell = New-Object -ComObject WScript.Shell
$previous = $null
if (Test-Path -LiteralPath $shortcut) {
    $prior = $shell.CreateShortcut($shortcut)
    if ($prior.Description -notmatch '^infin 本地免安装试用版 (\d+\.\d+\.\d+)$') { throw '发现同名的其他快捷方式，保留不变。' }
    $old = $Matches[1]
    if ($prior.TargetPath -ne (Join-Path $delivery "infin-Windows-$old/infin/infin.exe")) { throw '现有快捷方式已被重新指定，保留不变。' }
    if ($Rollback -and $last.current.version -ne $old) { throw '桌面快捷方式与试用历史不一致，已取消回退。' }
    if ($old -eq $Version) { $previous = $last.previous }
    elseif ($old -eq $last.current.version) { $previous = $last.current }
    else {
        # A missing old package must not prevent installing a verified replacement.
        try { $previous = Test-InfinPackage $old '' }
        catch { Write-Warning '上一版的文件不完整，本次不提供一键恢复。' }
    }
} elseif ($Rollback) { throw '找不到本地试用快捷方式。' }
$session = [Diagnostics.Process]::GetCurrentProcess().SessionId
$current = @(Get-Process -Name infin -ErrorAction SilentlyContinue | Where-Object { $_.SessionId -eq $session })
$running = $current | Where-Object { $_.Path -eq $exe -and $_.MainWindowHandle -ne 0 -and $_.Responding }
$id = [Guid]::NewGuid().ToString('N')
$stage = "$shortcut.$id.lnk"
$newRecord = "$record.$id.tmp"
$backup = "$shortcut.$id.bak"
$oldRecord = "$record.$id.bak"
$swapped = $logged = $false
try {
    $link = $shell.CreateShortcut($stage)
    $link.TargetPath = $exe
    $link.WorkingDirectory = $folder
    $link.IconLocation = "$exe,0"
    $link.Arguments = ''
    $link.WindowStyle = 1
    $link.Description = "infin 本地免安装试用版 $Version"
    $link.Save()
    if ($shell.CreateShortcut($stage).TargetPath -ne $exe) { throw '桌面快捷方式校验失败。' }
    $state = [ordered]@{current=$verified; previous=$previous; verifiedAt=[DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()}
    [IO.File]::WriteAllText($newRecord, ($state | ConvertTo-Json -Depth 3 -Compress))
    if ([IO.File]::Exists($shortcut)) { [IO.File]::Replace($stage,$shortcut,$backup) }
    else { [IO.File]::Move($stage,$shortcut) }
    $swapped = $true
    if ([IO.File]::Exists($record)) { [IO.File]::Replace($newRecord,$record,$oldRecord) }
    else { [IO.File]::Move($newRecord,$record) }
    $logged = $true
    if (!$running -and !$NextLaunch) {
        # Use the application's single-instance dialog. Do not interrupt active connections.
        Start-Process -FilePath $exe -WorkingDirectory $folder -WindowStyle Normal
    }
} catch {
    if ($logged) {
        if ([IO.File]::Exists($oldRecord)) { [IO.File]::Move($oldRecord,$record,$true) }
        else { [IO.File]::Delete($record) }
    }
    if ($swapped) {
        if ([IO.File]::Exists($backup)) { [IO.File]::Move($backup,$shortcut,$true) }
        else { [IO.File]::Delete($shortcut) }
    }
    throw
} finally {
    foreach ($tmp in $stage,$newRecord) { if ([IO.File]::Exists($tmp)) { [IO.File]::Delete($tmp) } }
}
foreach ($tmp in $backup,$oldRecord) { if ([IO.File]::Exists($tmp)) { [IO.File]::Delete($tmp) } }
Write-Output "$shortcut → $exe"

# Windows desktop: build the native single-window application.
# Run node build.cjs and (cd host; go run ./cmd/build) first.
[CmdletBinding()]
param(
    [string]$CorePath = $env:INFIN_WINDOWS_CORE,
    [string]$DependencyDir = $env:INFIN_DESKTOP_BUILD,
    [string]$OutputDir,
    [string]$ConsolePath,
    [switch]$EnhancedCore
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$root = (Resolve-Path "$PSScriptRoot/../../..").Path
if (!$CorePath) { $CorePath = "$env:APPDATA/infin/cores/1.14.9/sing-box.exe" }
if (!$DependencyDir) { $DependencyDir = "$root/bin/windows-sdk" }
if (!$OutputDir) { $OutputDir = "$root/bin/native-windows-amd64" }
if (!$ConsolePath) { $ConsolePath = "$root/bin/host-windows-amd64/infin-console.exe" }
$cc = (Get-Command x86_64-w64-mingw32-clang++.exe).Source
$rc = (Get-Command x86_64-w64-mingw32-windres.exe).Source

$application = "$OutputDir/app"
$notice = "$OutputDir/notices"
# Only remove superseded artifacts from a previous build in this output directory.
foreach ($obsolete in 'InfinEditor.exe','Microsoft.Web.WebView2.Core.dll','Microsoft.Web.WebView2.WinForms.dll') {
    $artifact = Join-Path $application $obsolete
    if (Test-Path -LiteralPath $artifact -PathType Leaf) { Remove-Item -LiteralPath $artifact }
}
[void](New-Item -ItemType Directory -Path $DependencyDir,$application,$notice -Force)
function Get-CheckedBuildInput([string]$path,[string]$digest,[string]$uri) {
    if (!(Test-Path -LiteralPath $path) -and $uri) {
        Invoke-WebRequest -Uri $uri -OutFile $path -TimeoutSec 120
    }
    if (!(Test-Path -LiteralPath $path) -or (Get-FileHash -LiteralPath $path).Hash -ne $digest) {
        throw "Missing or incorrect build input: $path"
    }
}
$pinnedCore = if ($EnhancedCore) { 'A30AFE33C1ABD3754DC8E7226BC80058F4EEE5800EC30F8A58B2EDC230486FEF' }
              else { '3B05BED4DCBFCAF2CEA3DE786486D8BCC0354582B104A31DB67C3A7C27FF9B2C' }
Get-CheckedBuildInput $CorePath $pinnedCore ''
# Build only. The user's explicit action inside infin starts the UAC flow.
$service = "$application/infin-tun-service.exe"
$pin = [regex]::Match((Get-Content -Raw -LiteralPath "$root/host/tunservice_windows.go"),'tunServiceHash\s*=\s*"([a-fA-F0-9]{64})"')
if (!$pin.Success) { throw 'Missing TUN service image digest' }
& go -C "$PSScriptRoot/tunservice" build -mod=readonly -trimpath -buildvcs=false -ldflags '-s -w -H=windowsgui -buildid=' -o $service .
if ($LASTEXITCODE) { throw 'TUN service build failed' }
Get-CheckedBuildInput $service $pin.Groups[1].Value ''
Get-CheckedBuildInput "$DependencyDir/json.hpp" 'AAF127C04CB31C406E5B04A63F1AE89369FCCDE6D8FA7CDDA1ED4F32DFC5DE63' 'https://raw.githubusercontent.com/nlohmann/json/v3.12.0/single_include/nlohmann/json.hpp'
Get-CheckedBuildInput "$DependencyDir/LICENSE.MIT" '46A65CFFD1EA955132D95A8DD921640714A8D6B537D2E4E482D31145AE95B603' 'https://raw.githubusercontent.com/nlohmann/json/v3.12.0/LICENSE.MIT'
$wv = '1.0.4370.26'
$pkg = "$DependencyDir/WebView2-$wv.nupkg"
Get-CheckedBuildInput $pkg '1C0DACAC84B70109B3FD42F90C53A0BA942ABC3A87590D7A4E0CCD86E4A06CF4' "https://api.nuget.org/v3-flatcontainer/microsoft.web.webview2/$wv/microsoft.web.webview2.$wv.nupkg"
Add-Type -AssemblyName System.IO.Compression.FileSystem
$sdk = "$DependencyDir/ms-$wv"
[void](New-Item -ItemType Directory -Path $sdk -Force)
$archive = [IO.Compression.ZipFile]::OpenRead($pkg)
try {
    foreach ($name in 'build/native/include/WebView2.h','runtimes/win-x64/native/WebView2Loader.dll','LICENSE.txt','NOTICE.txt') {
        $entry = $archive.GetEntry($name)
        if (!$entry) { throw "Missing file in SDK: $name" }
        [IO.Compression.ZipFileExtensions]::ExtractToFile($entry,(Join-Path $sdk $entry.Name),$true)
    }
} finally { $archive.Dispose() }
Copy-Item -LiteralPath "$root/assets/icons/infin.ico" -Destination "$DependencyDir/infin.ico" -Force
$exe = "$OutputDir/infin.exe"
Push-Location $PSScriptRoot
try {
    & $rc -I "$DependencyDir" -i app.rc -o "$DependencyDir/brand.o"
    if ($LASTEXITCODE) { throw 'resource build failed' }
    & $cc -std=c++20 -fms-extensions "-I$sdk" "-I$DependencyDir" -O2 -static -s -municode -mwindows Infin.cpp InlineView.cpp "$DependencyDir/brand.o" -o $exe -lgdiplus -lwinhttp -lshell32 -ladvapi32 -lgdi32 -luser32 -lole32 -lcomdlg32 -luuid -lversion -liphlpapi -ldwmapi
    if ($LASTEXITCODE) { throw 'native build failed' }
} finally { Pop-Location }
Copy-Item -LiteralPath $CorePath -Destination "$application/sing-box.exe" -Force
Copy-Item -LiteralPath $ConsolePath -Destination "$application/infin-console.exe" -Force
Copy-Item -LiteralPath "$sdk/WebView2Loader.dll" -Destination $application -Force
Copy-Item -LiteralPath "$PSScriptRoot/README.txt" -Destination $OutputDir -Force
Copy-Item -LiteralPath "$DependencyDir/LICENSE.MIT" -Destination "$notice/json-LICENSE.txt" -Force
foreach ($n in 'LICENSE','NOTICE') {Copy-Item -LiteralPath "$sdk/$n.txt" -Destination "$notice/WebView2-$n.txt" -Force}
foreach ($n in 'sing-box-LICENSE.txt','GPLv3.txt','Go-LICENSE.txt','Go-additional-LICENSES.txt','x-net-LICENSE.txt','x-sys-LICENSE.txt','THIRD-PARTY.md','js-yaml-LICENSE.txt','jsQR-LICENSE.txt','Lucide-LICENSE.txt','Manrope-LICENSE.txt','qrcode-LICENSE.txt') {
    Copy-Item -LiteralPath "$root/third-party/$n" -Destination $notice -Force
}
Write-Output $exe

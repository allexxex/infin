#requires -Version 7
[CmdletBinding()]
param([Parameter(Mandatory)][string]$WorkDir)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$env:GOWORK = 'off'
$env:GOTOOLCHAIN = 'local'
$env:GOAMD64 = 'v1'
$env:CGO_ENABLED = '0'
$env:GOFLAGS = ''
$env:GOMAXPROCS = '4'
Set-Location -LiteralPath "$PSScriptRoot/.."
$work = [IO.Path]::GetFullPath($WorkDir)
$dist = Join-Path $work 'dist'
$build = Join-Path $work 'build'
if ((Test-Path $dist) -or (Test-Path $build)) { throw 'Use a new build directory' }
[void](New-Item -ItemType Directory -Path $dist -Force)
# The hosted runner's default TEMP can use a DOS short name. Path checks
# compare the executable with its full path from GetFinalPathNameByHandle.
$testDir = [IO.Directory]::CreateDirectory((Join-Path $work 'test-tmp')).FullName
$env:TMP = $testDir
$env:TEMP = $testDir
$env:GOTMPDIR = $testDir
go -C platforms/desktop/windows/tunservice test -count=1 ./...
if ($LASTEXITCODE) { throw 'TUN service tests failed' }
$version = [regex]::Match((Get-Content -Raw host/versions.go), '(?m)^const appVersion = "(\d+\.\d+\.\d+)"').Groups[1].Value
if (!$version -or !(Test-Path "docs/$version.md")) { throw 'Missing version or release notes' }
$archive = "sing-box-1.14.9-source.tar.gz"
$zip = "infin-$version-windows-x64-portable.zip"
$msi = "infin-$version-windows-x64.msi"
$source = "infin-$version-source.zip"
function Get-InfinBuildInput([string]$Name, [string]$Url, [string]$Digest) {
    $file = Join-Path $work $Name
    if (!(Test-Path -LiteralPath $file)) {
        Invoke-WebRequest -Uri $Url -OutFile $file -MaximumRetryCount 2 -RetryIntervalSec 4
    }
    if ((Get-FileHash -LiteralPath $file).Hash -ne $Digest) { throw "Unexpected SHA-256 for $Name" }
    Write-Output "Verified $Name $Digest"
}
Get-InfinBuildInput $archive 'https://codeload.github.com/SagerNet/sing-box/tar.gz/refs/tags/v1.14.9' '0AB5B568826632EE4E38354B269BF30D6737AC20639C48DA03D4BC8C191BEEF3'
Get-InfinBuildInput 'llvm.zip' 'https://github.com/mstorsjo/llvm-mingw/releases/download/20261202/llvm-mingw-20261202-ucrt-x86_64.zip' '89853CEEAE5863C9E69B13576D0DA910B586AFF5B250A3A4C2951CD71B497158'
Get-InfinBuildInput 'wix.zip' 'https://github.com/wixtoolset/wix3/releases/download/wix3141rtm/wix314-binaries.zip' '6AC824E1642D6F7277D0ED7EA09411A508F6116BA6FAE0AA5F2C7DAA2FF43D31'
& tar.exe -xf "$work/llvm.zip" -C $work
if ($LASTEXITCODE) { throw 'LLVM extraction failed' }
[IO.Compression.ZipFile]::ExtractToDirectory("$work/wix.zip", "$work/wix")
$env:PATH = "$work\llvm-mingw-20261202-ucrt-x86_64\bin;$env:PATH"
& ./rebuild-windows.ps1 -Archive "$work/$archive" -Output $build -DependencyDir "$work/sdk" -TestTun
if ($LASTEXITCODE) { throw 'Windows build failed' }
$portable = "$build/portable"
if ((Get-Item "$portable/infin.exe").VersionInfo.FileVersion -ne "$version.0") { throw 'Launcher version mismatch' }
if (!(Get-Content -Raw "$portable/README.txt").Contains((Get-Content -Raw LICENSE).Trim())) { throw 'Missing MIT notice' }
& ./platforms/desktop/windows/package-msi.ps1 -SourceDir $portable -OutputFile "$dist/$msi" -WixDir "$work/wix"
[IO.Compression.ZipFile]::CreateFromDirectory($portable, "$dist/$zip", [IO.Compression.CompressionLevel]::Optimal, $false)
Copy-Item -LiteralPath "$work/$archive" -Destination $dist
git archive --format=zip --output="$dist/$source" HEAD
if ($LASTEXITCODE) { throw 'Source archive failed' }

node check.cjs
if ($LASTEXITCODE) { throw 'Workspace validation failed' }
node --test src/*.test.cjs
if ($LASTEXITCODE) { throw 'Frontend tests failed' }
$env:INFIN_TEST_EXTENDED = "$portable/app/sing-box.exe"
go -C host test -count=1 -run '^TestExit' .
if ($LASTEXITCODE) { throw 'Exit family and loopback forwarding tests failed' }
$env:INFIN_TEST_EXTENDED = $null
$env:INFIN_TEST_APP_MSI = [IO.Path]::GetFullPath("$dist/$msi")
$env:INFIN_TEST_PORTABLE_ZIP = [IO.Path]::GetFullPath("$dist/$zip")
$env:INFIN_TEST_MSI_VERSION = $version
$env:INFIN_TEST_ZIP_VERSION = $version
go -C host test -count=1 ./...
if ($LASTEXITCODE) { throw 'Host or package validation failed' }
go -C host vet ./...
if ($LASTEXITCODE) { throw 'Go vet failed' }
git diff --exit-code --stat
if ($LASTEXITCODE) { throw 'Rebuild changed tracked files' }
$manifest = foreach ($name in $zip, $msi, $source, $archive) {
    (Get-FileHash -LiteralPath "$dist/$name").Hash.ToLowerInvariant() + '  ' + $name
}
$manifest | Set-Content -LiteralPath "$dist/SHA256SUMS.txt" -Encoding utf8NoBOM
$manifest
if ($env:GITHUB_OUTPUT) { Add-Content -LiteralPath $env:GITHUB_OUTPUT -Value "version=$version" }
if ($env:GITHUB_STEP_SUMMARY) {
    "## infin v$version for Windows x64" | Add-Content -LiteralPath $env:GITHUB_STEP_SUMMARY
    $manifest | ForEach-Object { "    $_" } | Add-Content -LiteralPath $env:GITHUB_STEP_SUMMARY
}

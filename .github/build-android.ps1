#requires -Version 7
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$env:GOWORK = 'off'
$env:GOTOOLCHAIN = 'local'
$work = "$env:RUNNER_TEMP/infin-android"
$dest = "$env:RUNNER_TEMP/infin-android-dist"
$packages = "$work/packages"
$src = "$work/sing-box-1.14.9"
New-Item -ItemType Directory -Path $work,$dest | Out-Null
Invoke-WebRequest -Uri 'https://codeload.github.com/SagerNet/sing-box/tar.gz/refs/tags/v1.14.9' -OutFile "$work/src.tar.gz" -MaximumRetryCount 3
if ((Get-FileHash "$work/src.tar.gz").Hash -ne '0AB5B568826632EE4E38354B269BF30D6737AC20639C48DA03D4BC8C191BEEF3') { throw 'Unexpected sing-box archive' }
tar.exe -xf "$work/src.tar.gz" -C $work
if ($LASTEXITCODE) { throw 'Failed to unpack sources' }
& ./platforms/android/prepare.ps1 -Work $work
node ./core-extensions/prepare.cjs $src "$work/overlay"
if ($LASTEXITCODE) { throw 'Overlay failed' }
& "$work/jdk/jdk-17.0.21.1+2/bin/javac.exe" -encoding UTF-8 -d "$work/test" platforms/android/PhysicalLinks.java platforms/android/tests/PhysicalLinksTest.java
if ($LASTEXITCODE) { throw 'Failed to compile physical link tests' }
& "$work/jdk/jdk-17.0.21.1+2/bin/java.exe" -cp "$work/test" app.infin.workspace.PhysicalLinksTest
if ($LASTEXITCODE) { throw 'Physical link tests failed' }
& ./core-extensions/build-android.ps1 -Source $src -Overlay "$work/overlay" -Out "$work/enhanced" -NDK "$work/android-ndk-r28c"
# Use a fresh runner-only preview key. Keep all signing material outside the artifact directory.
& ./platforms/android/build.ps1 -Work $work -EnhancedCoreDir "$work/enhanced" -Destination $packages
& ./platforms/android/tests/Verify-Packages.ps1 -Work $work -Packages $packages -EnhancedCoreDir "$work/enhanced"
Copy-Item "$packages/*.apk" $dest
Copy-Item "$packages/SHA256SUMS.txt" "$dest/android-sha256.txt"
'Android 预览版使用本次构建的临时签名，跨构建无法直接覆盖安装。请先导出加密备份。' | Add-Content -LiteralPath $env:GITHUB_STEP_SUMMARY

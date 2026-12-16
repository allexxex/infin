$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot '../../..')).Path
$dir = Join-Path $root 'bin/desktop-windows-amd64'
[void](New-Item -ItemType Directory -Path $dir -Force)
$exe = Join-Path $dir 'infin.exe'
Copy-Item -LiteralPath (Join-Path $root 'bin/host-windows-amd64/infin-console.exe') -Destination $dir -Force
& "$env:SystemRoot\Microsoft.NET\Framework64\v4.0.30319\csc.exe" /nologo /codepage:65001 /target:winexe /platform:x64 /optimize+ /reference:System.Windows.Forms.dll /reference:System.Drawing.dll "/win32icon:$root\assets\icons\infin.ico" "/out:$exe" (Join-Path $PSScriptRoot 'Infin.cs')
if ($LASTEXITCODE) { throw "C# build failed" }
Copy-Item -LiteralPath (Join-Path $root 'host/README.md') -Destination $dir -Force
Copy-Item -LiteralPath (Join-Path $root 'platforms/desktop/README.md') -Destination (Join-Path $dir 'Desktop.md') -Force
[void](New-Item -ItemType Directory -Path (Join-Path $root 'packages/desktop') -Force)
Compress-Archive -Path "$dir/*" -DestinationPath (Join-Path $root 'packages/desktop/infin-windows-x64.zip') -Force
Write-Output $exe

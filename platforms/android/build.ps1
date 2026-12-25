param(
 [string]$Work=$env:INFIN_ANDROID_QA,
 [ValidateSet('all','x86_64','arm64-v8a','armeabi-v7a','universal')] [string]$Target='all',
 [string]$Destination,
 [string]$EnhancedCoreDir,
 [string]$ToolRoot,
 [string]$SigningDirectory,
 [switch]$SkipNative,
 [switch]$Unsigned
)
$ErrorActionPreference='Stop'
$project=([IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..')))
if(!$Work){$Work=Join-Path $project '../../.acceptance-infin/androidqa'}
$Work=[IO.Path]::GetFullPath($Work)
$env:INFIN_ANDROID_QA=$Work
$ToolRoot=if($ToolRoot){(Resolve-Path -LiteralPath $ToolRoot).Path}else{$Work}
if($Unsigned -and $SigningDirectory){throw 'Unsigned builds cannot use a signing directory'}
if($SigningDirectory){
 $SigningDirectory=(Resolve-Path -LiteralPath $SigningDirectory).Path
 foreach($file in 'preview.p12','preview.local'){
  if(!(Test-Path -LiteralPath (Join-Path $SigningDirectory $file) -PathType Leaf)){throw 'Missing existing preview signing files'}
 }
}else{$SigningDirectory=$Work}
$dest=if($Destination){[IO.Path]::GetFullPath($Destination)}else{Join-Path $project 'packages/android'}
if($EnhancedCoreDir){
 $EnhancedCoreDir=(Resolve-Path -LiteralPath $EnhancedCoreDir).Path
 $pins=Get-Content -LiteralPath (Join-Path $PSScriptRoot enhanced-core-sha256.json) -Raw|ConvertFrom-Json
}
New-Item -ItemType Directory -Path $Work,$dest -Force|Out-Null
function Invoke-BuildTool([string]$Program,[string[]]$Arguments) {
 & $Program @Arguments
 if($LASTEXITCODE -ne 0){throw "$Program failed ($LASTEXITCODE)"}
}
Push-Location -LiteralPath $Work
try{
 $java=Join-Path $ToolRoot 'jdk/jdk-17.0.21.1+2/bin'
 $bt=Join-Path $ToolRoot 'tools/android-16'
 $platform=Join-Path $ToolRoot 'platform/android-36/android.jar'
 $env:JAVA_HOME=Join-Path $ToolRoot 'jdk/jdk-17.0.21.1+2'
 $env:ANDROID_NDK_HOME=Join-Path $ToolRoot 'android-ndk-r28c'
 if(!$SkipNative){Invoke-BuildTool node @((Join-Path $PSScriptRoot stage-host.cjs))}
 Invoke-BuildTool node @((Join-Path $PSScriptRoot stage-web.cjs))
 New-Item -ItemType Directory -Path 'res/drawable-nodpi','dex','classes' -Force |Out-Null
 Copy-Item -LiteralPath (Join-Path $PSScriptRoot AndroidManifest.xml) -Destination AndroidManifest.xml -Force
 Copy-Item -LiteralPath (Join-Path $PSScriptRoot PhysicalLinks.java) -Destination PhysicalLinks.java -Force
 Copy-Item -LiteralPath (Join-Path $PSScriptRoot UpdateProvider.java) -Destination UpdateProvider.java -Force
 Copy-Item -LiteralPath (Join-Path $PSScriptRoot MainActivity.java) -Destination MainActivity.java -Force
 Copy-Item -LiteralPath (Join-Path $PSScriptRoot WorkspaceUnlock.java) -Destination WorkspaceUnlock.java -Force
 Copy-Item -LiteralPath (Join-Path $PSScriptRoot TunnelService.java) -Destination TunnelService.java -Force
 if((Get-FileHash -LiteralPath 'hev.aar' -Algorithm SHA256).Hash -ne '1bbdf035cf1185bcff63a3c8396b4949cff8cf385023d3f4d16dff786902ad34'){throw "Unexpected tunnel AAR digest"}
 New-Item -Type Directory -Path 'hev' -Force|Out-Null
 Invoke-BuildTool tar.exe @('-xf','hev.aar','-C','hev')
 Copy-Item -LiteralPath (Join-Path $project 'assets/icons/infin-192.png') -Destination 'res/drawable-nodpi/icon.png' -Force
 Add-Type -AssemblyName System.Drawing
 $bmp=[Drawing.Bitmap]::new(320,180)
 $graphics=[Drawing.Graphics]::FromImage($bmp)
 $icon=[Drawing.Image]::FromFile((Join-Path $Work 'res/drawable-nodpi/icon.png'))
 $font=[Drawing.Font]::new('Segoe UI',52,[Drawing.FontStyle]::Bold,[Drawing.GraphicsUnit]::Pixel)
 try {
  $graphics.Clear([Drawing.Color]::FromArgb(243,246,255))
  $graphics.TextRenderingHint=[Drawing.Text.TextRenderingHint]::AntiAliasGridFit
  $graphics.DrawImage($icon,38,44,92,92)
  $graphics.DrawString('infin',$font,[Drawing.Brushes]::MidnightBlue,138,52)
  $bmp.Save((Join-Path $Work 'res/drawable-nodpi/banner.png'),[Drawing.Imaging.ImageFormat]::Png)
 } finally {$font.Dispose();$icon.Dispose();$graphics.Dispose();$bmp.Dispose()}
 Invoke-BuildTool "$bt/aapt2.exe" @('compile','--dir','res','-o','resources.zip')
 Invoke-BuildTool "$bt/aapt2.exe" @('link','-I',$platform,'--manifest','AndroidManifest.xml','-A','assets','-o','base.apk','resources.zip')
 Invoke-BuildTool "$java/javac.exe" @('-encoding','UTF-8','-source','8','-target','8','-bootclasspath',$platform,'-classpath',"$bt/core-lambda-stubs.jar;hev/classes.jar",'-d','classes','MainActivity.java','UpdateProvider.java','TunnelService.java','PhysicalLinks.java','WorkspaceUnlock.java')
 Invoke-BuildTool "$java/jar.exe" @('--create','--file','classes.jar','-C','classes','.')
 Invoke-BuildTool "$java/java.exe" @('-cp',"$bt/lib/d8.jar",'com.android.tools.r8.D8','--min-api','29','--lib',$platform,'--output','dex','classes.jar','hev/classes.jar')
 if(!$Unsigned){
  $signer="$bt/lib/apksigner.jar"
  $key=Join-Path $SigningDirectory 'preview.p12'
  $passfile=Join-Path $SigningDirectory 'preview.local'
  if(!(Test-Path -LiteralPath $key)){
     $env:INFIN_PREVIEW_SECRET=[Guid]::NewGuid().ToString('N')
     $env:INFIN_PREVIEW_SECRET | Set-Content -Encoding ascii -LiteralPath $passfile
     Invoke-BuildTool "$java/keytool.exe" @('-genkeypair','-keystore',$key,'-alias','infin-preview','-storepass:env','INFIN_PREVIEW_SECRET','-dname','CN=infin local testing','-keyalg','RSA','-keysize','3072','-validity','3650')
  }else{$env:INFIN_PREVIEW_SECRET=(Get-Content -LiteralPath $passfile -Raw).Trim()}
 }
 $archs=@('x86_64','arm64-v8a','armeabi-v7a')
 $targets=if($Target -eq 'all'){$archs+@('universal')}else{@($Target)}
 $hashes=@()
 foreach($name in $targets){
    $libs=if ($name -eq 'universal'){$archs}else{@($name)}
    Copy-Item -LiteralPath base.apk -Destination raw.apk -Force
    $jar=@('--update','--file','raw.apk','-C','dex','classes.dex')
    foreach($abi in $libs) {
       $dir="libs/lib/$abi"
       New-Item -Type Directory -Path $dir -Force|Out-Null
       Copy-Item -LiteralPath "hev/jni/$abi/libhev-socks5-tunnel.so" -Destination "$dir/libhev-socks5-tunnel.so" -Force
       $jar+=@('-C','libs',"lib/$abi/libhev-socks5-tunnel.so")
       foreach($lib in 'libinfin.so','libsingbox.so'){
          $inputFile="native/$abi/$lib"
          if($EnhancedCoreDir -and $lib -eq 'libsingbox.so'){
             $inputFile=Join-Path $EnhancedCoreDir "$abi/$lib"
             if(!(Test-Path -LiteralPath $inputFile) -or (Get-FileHash -Algorithm SHA256 -LiteralPath $inputFile).Hash -ne $pins.$abi){throw "Unverified enhanced core $abi"}
          }
          Copy-Item -LiteralPath $inputFile -Destination "$dir/$lib" -Force
          $jar+=@('-C','libs',"lib/$abi/$lib")
       }
    }
    Invoke-BuildTool "$java/jar.exe" $jar
    Invoke-BuildTool "$bt/zipalign.exe" @('-P','16','-f','4','raw.apk','aligned.apk')
    $file="infin-android-$name-preview.apk"
    if($Unsigned){
       Copy-Item -LiteralPath aligned.apk -Destination $file -Force
    }else{
       Invoke-BuildTool "$java/java.exe" @('-jar',$signer,'sign','--ks',$key,'--ks-pass','env:INFIN_PREVIEW_SECRET','--v4-signing-enabled','false','--out',$file,'aligned.apk')
       Invoke-BuildTool "$java/java.exe" @('-jar',$signer,'verify','--verbose','--print-certs',$file)
    }
    Invoke-BuildTool "$bt/zipalign.exe" @('-P','16','-c','4',$file)
    Copy-Item -LiteralPath $file -Destination (Join-Path $dest $file) -Force
    $hashes+=(Get-FileHash -Algorithm SHA256 -LiteralPath $file).Hash.ToLower()+'  '+$file
    Write-Output "Verified $file"
 }
 if($Target -eq 'all'){$hashes |Set-Content -Encoding ascii -LiteralPath (Join-Path $dest 'SHA256SUMS.txt')}
 if(Test-Path (Join-Path $PSScriptRoot 'README.md')){Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'README.md') -Destination $dest -Force}
 Copy-Item -LiteralPath 'assets/sing-box-LICENSE.txt' -Destination $dest -Force
 Copy-Item -LiteralPath 'assets/hev-LICENSE.txt' -Destination $dest -Force
 Copy-Item -LiteralPath (Join-Path $project 'LICENSE') -Destination $dest -Force
} finally {
 $env:INFIN_PREVIEW_SECRET=$null
 Pop-Location
}

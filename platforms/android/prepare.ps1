param([string]$Work=$env:INFIN_ANDROID_QA)
$ErrorActionPreference='Stop'
$project=([IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..')))
if(!$Work){$Work=Join-Path $project '../../.acceptance-infin/androidqa'}
$Work=[IO.Path]::GetFullPath($Work)
New-Item -ItemType Directory -Path $Work -Force|Out-Null
Push-Location -LiteralPath $Work
try{
 foreach($entry in (Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot 'downloads.json') |ConvertFrom-Json)) {
   $url,$file,$algorithm,$digest=$entry
   if(!(Test-Path -LiteralPath $file)){
     Write-Host "Fetching $file"
     & curl.exe -fsSL --proto '=https' --proto-redir '=https' --retry 2 --connect-timeout 15 -o $file $url
     if($LASTEXITCODE -ne 0){throw "Could not fetch $file"}
   }
   if((Get-FileHash -LiteralPath $file -Algorithm $algorithm).Hash -ne $digest){throw "Digest mismatch for $file"}
   if($file -eq 'ndk.zip'){
     & tar.exe -xf $file 'android-ndk-r28c/toolchains/llvm/prebuilt/windows-x86_64/*' 'android-ndk-r28c/source.properties'
   } else {
     $folder=$file -replace '(\.tar\.gz|\.zip|\.aar)$',''
     New-Item -ItemType Directory -Path $folder -Force|Out-Null
     & tar.exe -xf $file -C $folder
   }
   if($LASTEXITCODE -ne 0){throw "Could not unpack $file"}
   Write-Host "Verified $file"
 }
}finally{Pop-Location}

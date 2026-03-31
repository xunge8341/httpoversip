$ErrorActionPreference='Stop'
$Root=Split-Path -Parent $PSScriptRoot
$LogDir=Join-Path $Root 'logs'
New-Item -ItemType Directory -Force -Path $LogDir | Out-Null
$Origin=Join-Path $PSScriptRoot 'synthetic_origin.exe'
$GatewayUp=Join-Path $Root 'upstream/httpoversip.exe'
$GatewayDown=Join-Path $Root 'downstream/httpoversip.exe'
if(-not (Test-Path $Origin)){throw 'synthetic_origin.exe not found in field_runtime/local_same_host'}
if(-not (Test-Path $GatewayUp)){throw 'upstream/httpoversip.exe not found'}
if(-not (Test-Path $GatewayDown)){throw 'downstream/httpoversip.exe not found'}
Start-Process -FilePath $Origin -ArgumentList @('--listen',':18081','--log-file',(Join-Path $LogDir 'synthetic_origin.log')) -WorkingDirectory $PSScriptRoot
Start-Sleep -Seconds 1
Start-Process -FilePath $GatewayUp -WorkingDirectory (Join-Path $Root 'upstream')
Start-Sleep -Seconds 1
Start-Process -FilePath $GatewayDown -WorkingDirectory (Join-Path $Root 'downstream')
Write-Host 'started local same-host stack'

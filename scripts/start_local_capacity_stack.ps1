param(
    [string]$GatewayBinary='',
    [string]$LoadGeneratorBinary=''
)
$ErrorActionPreference='Stop'
$ScriptDir=Split-Path -Parent $MyInvocation.MyCommand.Path
$Root=Split-Path -Parent $ScriptDir
Set-Location $Root
if(-not $GatewayBinary){$GatewayBinary=Join-Path $Root 'dist/windows/amd64/httpoversip.exe'}
if(-not $LoadGeneratorBinary){$LoadGeneratorBinary=Join-Path $Root 'dist/windows/amd64/synthetic_origin.exe'}
if(-not (Test-Path $GatewayBinary)){throw "gateway exe not found: $GatewayBinary"}
if(-not (Test-Path $LoadGeneratorBinary)){throw "synthetic origin exe not found: $LoadGeneratorBinary"}
$logDir=Join-Path $Root 'logs'
New-Item -ItemType Directory -Force -Path $logDir | Out-Null
Start-Process -FilePath $LoadGeneratorBinary -ArgumentList @('--listen',':18081','--log-file',(Join-Path $logDir 'synthetic_origin.log')) -WorkingDirectory $Root
Start-Sleep -Seconds 1
Start-Process -FilePath $GatewayBinary -ArgumentList @('-config',(Join-Path $Root 'release_configs/upstream/bootstrap.json'),'-log-file',(Join-Path $logDir 'httpoversip-upstream.log')) -WorkingDirectory $Root
Start-Sleep -Seconds 1
Start-Process -FilePath $GatewayBinary -ArgumentList @('-config',(Join-Path $Root 'release_configs/downstream/bootstrap.json'),'-log-file',(Join-Path $logDir 'httpoversip-downstream.log')) -WorkingDirectory $Root
Write-Host 'started synthetic_origin + upstream + downstream'
Write-Host ('logs: ' + $logDir)
Write-Host 'upstream biz=http://127.0.0.1:18080  downstream biz=http://127.0.0.1:28080'

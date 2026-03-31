param(
    [string]$BinaryPath='',
    [string]$ConfigPath='',
    [string]$LogFile=''
)
$ErrorActionPreference='Stop'
$ScriptDir=Split-Path -Parent $MyInvocation.MyCommand.Path
$Root=Split-Path -Parent $ScriptDir
Set-Location $Root
if(-not $BinaryPath){$BinaryPath=Join-Path $Root 'dist/windows/amd64/httpoversip.exe'}
if(-not $ConfigPath){$ConfigPath=Join-Path $Root 'release_configs/downstream/bootstrap.json'}
if(-not $LogFile){$LogFile=Join-Path $Root 'logs/httpoversip-downstream.log'}
if(-not (Test-Path $BinaryPath)){throw "gateway exe not found: $BinaryPath"}
if(-not (Test-Path $ConfigPath)){throw "config not found: $ConfigPath"}
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $LogFile) | Out-Null
& $BinaryPath -config $ConfigPath -log-file $LogFile

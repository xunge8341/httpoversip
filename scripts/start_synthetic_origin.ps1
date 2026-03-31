param(
    [string]$Listen=':18081',
    [int64]$DefaultBytes=268435456,
    [int64]$DefaultRateBps=0,
    [int]$DefaultChunkBytes=65536,
    [string]$LogFile='',
    [string]$BinaryPath=''
)
$ErrorActionPreference='Stop'
$ScriptDir=Split-Path -Parent $MyInvocation.MyCommand.Path
$Root=Split-Path -Parent $ScriptDir
Set-Location $Root
if(-not $BinaryPath){
    $candidate=Join-Path $Root 'dist/windows/amd64/synthetic_origin.exe'
    if(Test-Path $candidate){$BinaryPath=$candidate}
}
if(-not $LogFile){$LogFile=Join-Path $Root 'logs/synthetic_origin.log'}
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $LogFile)|Out-Null
if($BinaryPath -and (Test-Path $BinaryPath)){
    & $BinaryPath --listen $Listen --default-bytes $DefaultBytes --default-rate-bps $DefaultRateBps --default-chunk-bytes $DefaultChunkBytes --log-file $LogFile
}else{
    & go run ./cmd/synthetic_origin --listen $Listen --default-bytes $DefaultBytes --default-rate-bps $DefaultRateBps --default-chunk-bytes $DefaultChunkBytes --log-file $LogFile
}

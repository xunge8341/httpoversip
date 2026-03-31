param(
    [string]$BinaryPath=''
)
$ErrorActionPreference='Stop'
$ScriptDir=Split-Path -Parent $MyInvocation.MyCommand.Path
$Root=Split-Path -Parent $ScriptDir
Set-Location $Root
if(-not $BinaryPath){$BinaryPath=Join-Path $Root 'dist/windows/amd64/loadtest.exe'}
if(-not (Test-Path $BinaryPath)){throw "loadtest exe not found: $BinaryPath"}
$outputDir=Join-Path $Root ('logs/loadtest-4mb-' + (Get-Date -Format 'yyyyMMdd_HHmmss'))
New-Item -ItemType Directory -Force -Path $outputDir | Out-Null
& $BinaryPath --mode ladder --target 'http://127.0.0.1:18080/proxy/mapping-capacity-download-001/download/random' --duration 5m --rungs '50,100,150,200' --timeout 120s --token 'dev-boundary-token-change-me' --rate-bps 33554432 --stream-bytes 1400000000 --output-dir $outputDir --log-file (Join-Path $outputDir 'loadtest.log')

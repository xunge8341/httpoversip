$ErrorActionPreference='Stop'
$Exe=Join-Path $PSScriptRoot 'loadtest.exe'
if(-not (Test-Path $Exe)){throw 'loadtest.exe not found in field_runtime/local_same_host'}
$Out=Join-Path $PSScriptRoot ('logs/loadtest-4mb-' + (Get-Date -Format 'yyyyMMdd_HHmmss'))
New-Item -ItemType Directory -Force -Path $Out | Out-Null
& $Exe --mode ladder --target 'http://127.0.0.1:18080/proxy/mapping-capacity-download-001/download/random' --duration 5m --rungs '50,100,150,200' --timeout 120s --token 'dev-boundary-token-change-me' --rate-bps 33554432 --stream-bytes 1400000000 --output-dir $Out --log-file (Join-Path $Out 'loadtest.log')

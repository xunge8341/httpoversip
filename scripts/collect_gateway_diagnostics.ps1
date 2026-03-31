param([string]$BaseUrl='http://127.0.0.1:9090',[string]$Token='dev-boundary-token-change-me',[string]$OutputDir='.\artifacts\diagnostics')
$ErrorActionPreference='Stop'
$headers=@{ Authorization = "Bearer $Token" }
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
$endpoints=@(@{ Name='status'; Path='/api/v1/ops/status' },@{ Name='runtime'; Path='/api/v1/ops/runtime' },@{ Name='rtp'; Path='/api/v1/ops/rtp' },@{ Name='rtp_sessions'; Path='/api/v1/ops/rtp/sessions' },@{ Name='budgets'; Path='/api/v1/ops/budgets' },@{ Name='metrics'; Path='/metrics' },@{ Name='healthz'; Path='/healthz' })
foreach($item in $endpoints){$uri="$BaseUrl$($item.Path)";$target=Join-Path $OutputDir ($item.Name + '.txt');Invoke-WebRequest -Uri $uri -Headers $headers -UseBasicParsing | Select-Object -ExpandProperty Content | Set-Content -Path $target -Encoding UTF8}

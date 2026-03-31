param([string]$ScenarioPath = "")
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root
if(-not $ScenarioPath){$ScenarioPath = Join-Path $Root 'configs/validation/download_100_1080p.json'}
go run ./cmd/loadtest --scenario-file $ScenarioPath

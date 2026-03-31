param([string]$ScenarioPath = "", [string]$BinaryPath='')
$ErrorActionPreference='Stop'
$ScriptDir=Split-Path -Parent $MyInvocation.MyCommand.Path
$Root=Split-Path -Parent $ScriptDir
Set-Location $Root
if(-not $ScenarioPath){$ScenarioPath=Join-Path $Root 'configs/validation/playback_100_1080p.json'}
if(-not $BinaryPath){ $candidate=Join-Path $Root 'dist/windows/amd64/loadtest.exe'; if(Test-Path $candidate){$BinaryPath=$candidate} }
if($BinaryPath -and (Test-Path $BinaryPath)){ & $BinaryPath --scenario-file $ScenarioPath } else { & go run ./cmd/loadtest --scenario-file $ScenarioPath }

$ErrorActionPreference='Stop'
$Exe=Join-Path $PSScriptRoot 'httpoversip.exe'
if(-not (Test-Path $Exe)){throw 'httpoversip.exe not found in current directory'}
& $Exe

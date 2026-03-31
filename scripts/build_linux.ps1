$ErrorActionPreference = 'Stop'
& (Join-Path $PSScriptRoot 'build.ps1') -TargetOS linux -TargetArch amd64

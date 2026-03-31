$ErrorActionPreference = 'Stop'
& (Join-Path $PSScriptRoot 'build.ps1') -TargetOS windows -TargetArch amd64

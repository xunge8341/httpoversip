Param(
  [string]$ValidationRoot = "F:\windows_validation_bundle"
)

$ErrorActionPreference = "Stop"
$repoRoot = (Resolve-Path "$PSScriptRoot\..").Path
Push-Location $repoRoot
try {
  Get-ChildItem .\scripts\*.ps1, .\scripts\*\*.ps1 -ErrorAction SilentlyContinue | Unblock-File
  .\scripts\build_windows.ps1

  $distRoot = Join-Path $repoRoot "dist\windows\amd64"
  Copy-Item (Join-Path $distRoot "httpoversip.exe") (Join-Path $ValidationRoot "loopback_direct_verify\upstream\httpoversip.exe") -Force
  Copy-Item (Join-Path $distRoot "httpoversip.exe") (Join-Path $ValidationRoot "loopback_direct_verify\downstream\httpoversip.exe") -Force
  Copy-Item (Join-Path $distRoot "synthetic_origin.exe") (Join-Path $ValidationRoot "loopback_direct_verify\origin\synthetic_origin.exe") -Force
  Write-Host "round30 binaries staged into same-PC validation bundle"
}
finally {
  Pop-Location
}

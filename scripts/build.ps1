param(
    [Parameter(Mandatory = $true)]
    [ValidateSet('linux', 'windows')]
    [string]$TargetOS,

    [string]$TargetArch = 'amd64'
)

$ErrorActionPreference = 'Stop'

function Resolve-RepoRoot {
    param([string]$ScriptPath)
    $scriptRoot = Split-Path -Parent $ScriptPath
    $baseRoot = Split-Path -Parent $scriptRoot
    $candidates = @(
        $baseRoot,
        (Join-Path $baseRoot 'repo'),
        (Join-Path $baseRoot 'httpoversip')
    )
    foreach ($candidate in $candidates) {
        if ($candidate -and (Test-Path (Join-Path $candidate 'go.mod'))) {
            return (Resolve-Path $candidate).Path
        }
    }
    $nestedGoMod = Get-ChildItem -Path $baseRoot -Recurse -Filter go.mod -ErrorAction SilentlyContinue | Select-Object -First 1 -ExpandProperty FullName
    if ($nestedGoMod) {
        return (Split-Path -Parent $nestedGoMod)
    }
    throw "go.mod not found near script root: $baseRoot"
}

$Root = Resolve-RepoRoot -ScriptPath $MyInvocation.MyCommand.Path
$Out = Join-Path $Root (Join-Path 'dist' (Join-Path $TargetOS $TargetArch))
$BinaryName = 'httpoversip'

if ($TargetOS -eq 'windows') {
    $BinaryName = 'httpoversip.exe'
}

New-Item -ItemType Directory -Force -Path $Out | Out-Null
Set-Location $Root

Write-Host "[build] repo root: $Root"
Write-Host "[build] target=$TargetOS/$TargetArch"
$env:GOOS = $TargetOS
$env:GOARCH = $TargetArch
$env:CGO_ENABLED = '0'

$targets = @(
    @{ Output = $BinaryName; Package = './hostbuilder/gateway' },
    @{ Output = ($(if ($TargetOS -eq 'windows') { 'loadtest.exe' } else { 'loadtest' })); Package = './cmd/loadtest' },
    @{ Output = ($(if ($TargetOS -eq 'windows') { 'synthetic_origin.exe' } else { 'synthetic_origin' })); Package = './cmd/synthetic_origin' }
)

foreach ($target in $targets) {
    $outputPath = Join-Path $Out $target.Output
    go build -trimpath -o $outputPath $target.Package
    if ($LASTEXITCODE -ne 0) {
        throw "go build failed for $($target.Package)"
    }
    Write-Host "[done] $outputPath"
}

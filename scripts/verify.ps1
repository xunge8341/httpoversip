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
Set-Location $Root
Write-Host "[verify] repo root: $Root"
Write-Host '[verify] gofmt'
$goFiles = Get-ChildItem -Recurse -Filter *.go | Sort-Object FullName | Select-Object -ExpandProperty FullName
if (-not $goFiles) { throw 'no go files found' }
$unformatted = gofmt -l $goFiles
if ($LASTEXITCODE -ne 0) { throw 'gofmt execution failed' }
if ($unformatted) { $unformatted | Write-Host; throw 'gofmt failed: files above are not formatted' }
Write-Host '[verify] focused chain tests'
go test ./transport/filter -count=1
if ($LASTEXITCODE -ne 0) { throw 'transport/filter tests failed' }
go test ./transport -run 'TestIsSoftSendError|TestEngineEnforceEgressWireBudgetRejectsOversizeUDPFrame|TestEngineEnforceEgressWireBudgetAllowsWithinBudget' -count=1
if ($LASTEXITCODE -ne 0) { throw 'transport focused tests failed' }
go test ./transport/channel -count=1
if ($LASTEXITCODE -ne 0) { throw 'transport/channel tests failed' }
go test ./transport/gb28181 -run 'TestBuildTunnelPacketCarriesConfiguredAuthToken|TestBuildTunnelPacketOmitsAuthTokenWhenUnconfigured|TestPacketProcessorRegisterChallengeBuildsAuthorizationWhenPeerCredentialsConfigured' -count=1
if ($LASTEXITCODE -ne 0) { throw 'transport/gb28181 focused tests failed' }
go test ./transport/proxy -run 'TestInboundTunnelRequestHandlerTransferSessionLifecycle|TestServiceExecuteUploadObjectTransferHonorsResumeOffsetAndWindow|TestServiceExecuteUploadObjectTransferRewindsOnPartialAck' -count=1
if ($LASTEXITCODE -ne 0) { throw 'transport/proxy focused tests failed' }
go test ./hostbuilder -run 'TestBuildProductionReadinessReport|TestBuildMappingIngressServersBuildsDedicatedServers|TestBuildTransportEngine_InstallsAuthFilterWhenConfigured' -count=1
if ($LASTEXITCODE -ne 0) { throw 'hostbuilder focused tests failed' }
Write-Host '[verify] repository regression suite'
go test ./... -count=1
if ($LASTEXITCODE -ne 0) { throw 'full regression suite failed' }
Write-Host '[verify] OK'

$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..\..')

$pass = 0
$fail = 0

function Run-Check {
    param(
        [string]$Name,
        [scriptblock]$Action
    )
    Write-Host "[CHECK] $Name"
    try {
        & $Action
        Write-Host "[PASS]  $Name"
        $script:pass++
    }
    catch {
        Write-Host "[FAIL]  $Name"
        Write-Host $_
        $script:fail++
    }
    Write-Host ''
}

function Assert-Contains {
    param(
        [string]$Path,
        [string]$Needle
    )
    $text = Get-Content -Path $Path -Raw -Encoding UTF8
    if (-not $text.Contains($Needle)) {
        throw "Expected to find [$Needle] in $Path"
    }
}

Run-Check 'compact transfer management ack forces inline response mode' {
    Assert-Contains 'transport/proxy/tunnel_request_handler.go' 'ResponseMode: proxyResponseModeInline'
}

Run-Check 'packet processor can inline transfer management ack into SIP 200 OK' {
    Assert-Contains 'transport/gb28181/packet_processor.go' 'extractInlineSIPAckControl'
}

Run-Check 'mapping identifier normalization removes duplicated resource prefix' {
    Assert-Contains 'transport/proxy/tunnel_rules.go' 'for strings.HasPrefix(trimmed, "resource.resource.")'
}

Run-Check 'proxy package regression tests' {
    go test ./transport/proxy -run 'Test(HandleTransferOpenForcesInlineCompactResponse|CompactTransferManagementResponseFitsSecureBoundaryBudget|UploadTransferCloseKeepsFinalOriginResponseOnNormalPlannerPath|UploadTransferChunkStillReturnsCompactManagementAck)' -count=1 | Write-Host
}

Run-Check 'gb28181 ack bridge regression tests' {
    go test ./transport/gb28181 -run 'Test(PacketProcessorInlinesTransferManagementAckIntoSIPResponse|PacketProcessorTreatsCompactTransferRequestAsDeviceControl)' -count=1 | Write-Host
}

Run-Check 'runtime mapping normalize regression test' {
    go test ./gateway/repository -run 'TestResourceToMappingNormalizesPrefixedResourceCode' -count=1 | Write-Host
}

Write-Host "summary: pass=$pass fail=$fail"
if ($fail -ne 0) {
    exit 1
}

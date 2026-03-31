$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root
$env:GOMAXPROCS = '1'

Write-Host "[1/4] gb28181 compact management response gate"
go test ./transport/gb28181 -run 'Test(BuildTunnelPacketCompactsTransferManagementResponseOnWire|PacketProcessorConsumesCompactTransferManagementResponseMessage|PacketProcessorInlinesTransferManagementAckIntoSIPResponse|UploadChunkInlineAckStillCompletesWaiter|SIPAckChainCompletesWaiterWithoutExtraMessagePacket)' -count=1 -p 1

Write-Host "[2/4] proxy mapping transfer-chain gate"
go test ./transport/proxy -run 'Test(PacketProcessorUsesOnlySIPResponseForTransferManagementAck|InboundTunnelRequestHandlerStrictBoundaryTransferOpenResponseHasNoBody|CompactTransferManagementResponseFitsSecureBoundaryBudget|UploadTransferCloseKeepsFinalOriginResponseOnNormalPlannerPath|UploadTransferChunkStillReturnsCompactManagementAck)' -count=1 -p 1

Write-Host "[3/4] transport request-scoped soft failure gate"
go test ./transport -run 'Test(SendBatchTreatsMTUBudgetDropAsRequestScopedFailure|IsSoftSendError)' -count=1 -p 1

Write-Host "[4/4] repository normalization gate"
go test ./gateway/repository -run 'TestResourceToMappingNormalizesPrefixedResourceCode' -count=1 -p 1

Write-Host "[OK] proxy mapping chain gate v21 passed"

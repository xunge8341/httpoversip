$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..\..')
Set-Location $root

Write-Host '[1/3] control-only transfer ACK must stay on SIP 200 only'
go test ./transport/gb28181 -run 'TestPacketProcessor(InlinesTransferManagementAckIntoSIPResponse|ControlOnlyTransferAckSuppressesExtraResponsePackets|DoesNotWakeWaiterFromGenericSIPSuccessResponse)$' -count=1 -v

Write-Host '[2/3] inline SIP ACK must fit secure-boundary budget'
go test ./transport/proxy -run 'TestPacketProcessor(UsesOnlySIPResponseForTransferManagementAck|InlineTransferAckSIPResponseFitsSecureBoundaryBudget)$' -count=1 -v

Write-Host '[3/3] compact management response wire-budget gates'
go test ./transport/gb28181 -run 'Test(BuildTunnelPacketCompactsTransferManagementResponseOnWire|PacketProcessorConsumesCompactTransferManagementResponseMessage)$' -count=1 -v
go test ./transport/proxy -run 'Test(CompactTransferManagementResponseFitsSecureBoundaryBudget|TransferOpenRequestFitsSecureBoundaryBudget|TransferOpenRequestUsesHeaderOnlyWirePayload)$' -count=1 -v

Write-Host '[PASS] proxy mapping response-leg gates passed'

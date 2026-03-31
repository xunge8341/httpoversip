$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root
$env:GOMAXPROCS = '1'

Write-Host "[1/3] gb28181 upload chunk wire + inline ack"
go test ./transport/gb28181 -run 'Test(BuildTunnelPacketUploadChunkKeepsPayloadOnWire|UploadChunkInlineAckStillCompletesWaiter|SIPAckChainCompletesWaiterWithoutExtraMessagePacket|SIPAckChainHundredConcurrentWaiters)' -count=1 -p 1

Write-Host "[2/3] proxy compact control and planner path regression"
go test ./transport/proxy -run 'Test(UploadTransferChunkStillReturnsCompactManagementAck|UploadTransferCloseKeepsFinalOriginResponseOnNormalPlannerPath|InboundTunnelRequestHandlerStrictBoundaryTransferOpenResponseHasNoBody|PacketProcessorUsesOnlySIPResponseForTransferManagementAck)' -count=1 -p 1

Write-Host "[3/3] transport request-scoped soft drop"
go test ./transport -run 'Test(SendBatchTreatsMTUBudgetDropAsRequestScopedFailure|IsSoftSendError)' -count=1 -p 1

Write-Host "[OK] plane separation + request-scope acceptance passed"

$ErrorActionPreference = "Stop"
$env:GOMAXPROCS = "1"
$env:GOGC = "20"
$env:GOMEMLIMIT = "512MiB"

Write-Host "[RUN] gb28181 false-success gate + explicit business-ack gate"
go test ./transport/gb28181 -run 'TestPacketProcessor(SynthesizesControlFromSIPAckResponse|DoesNotWakeWaiterFromGenericSIPSuccessResponse|InlinesTransferManagementAckIntoSIPResponse)|TestSynthesizeControlAckFromSIPResponseRequiresExplicitAckMarker|TestSIPAckChainCompletesWaiterWithoutExtraMessagePacket' -count=1 -vet=off -p 1
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "[RUN] proxy inline-ack integration + wire-budget gates"
go test ./transport/proxy -run 'TestPacketProcessorUsesOnlySIPResponseForTransferManagementAck|TestCompactTransferManagementResponseFitsSecureBoundaryBudget|TestTransferOpenRequestFitsSecureBoundaryBudget|TestTransferOpenRequestUsesHeaderOnlyWirePayload' -count=1 -vet=off -p 1
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "[PASS] v22 proxy mapping gates passed"

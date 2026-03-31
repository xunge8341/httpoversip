#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"
export GOMAXPROCS=1

echo "[1/4] gb28181 compact management response gate"
go test ./transport/gb28181 -run 'Test(BuildTunnelPacketCompactsTransferManagementResponseOnWire|PacketProcessorConsumesCompactTransferManagementResponseMessage|PacketProcessorInlinesTransferManagementAckIntoSIPResponse|UploadChunkInlineAckStillCompletesWaiter|SIPAckChainCompletesWaiterWithoutExtraMessagePacket)' -count=1 -p 1

echo "[2/4] proxy mapping transfer-chain gate"
go test ./transport/proxy -run 'Test(PacketProcessorUsesOnlySIPResponseForTransferManagementAck|InboundTunnelRequestHandlerStrictBoundaryTransferOpenResponseHasNoBody|CompactTransferManagementResponseFitsSecureBoundaryBudget|UploadTransferCloseKeepsFinalOriginResponseOnNormalPlannerPath|UploadTransferChunkStillReturnsCompactManagementAck)' -count=1 -p 1

echo "[3/4] transport request-scoped soft failure gate"
go test ./transport -run 'Test(SendBatchTreatsMTUBudgetDropAsRequestScopedFailure|IsSoftSendError)' -count=1 -p 1

echo "[4/4] repository normalization gate"
go test ./gateway/repository -run 'TestResourceToMappingNormalizesPrefixedResourceCode' -count=1 -p 1

echo "[OK] proxy mapping chain gate v21 passed"

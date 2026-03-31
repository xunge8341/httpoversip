#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

echo "[1/3] control-only transfer ACK must stay on SIP 200 only"
go test ./transport/gb28181 -run 'TestPacketProcessor(InlinesTransferManagementAckIntoSIPResponse|ControlOnlyTransferAckSuppressesExtraResponsePackets|DoesNotWakeWaiterFromGenericSIPSuccessResponse)$' -count=1 -v

echo "[2/3] inline SIP ACK must fit secure-boundary budget"
go test ./transport/proxy -run 'TestPacketProcessor(UsesOnlySIPResponseForTransferManagementAck|InlineTransferAckSIPResponseFitsSecureBoundaryBudget)$' -count=1 -v

echo "[3/3] compact management response wire-budget gates"
go test ./transport/gb28181 -run 'Test(BuildTunnelPacketCompactsTransferManagementResponseOnWire|PacketProcessorConsumesCompactTransferManagementResponseMessage)$' -count=1 -v
go test ./transport/proxy -run 'Test(CompactTransferManagementResponseFitsSecureBoundaryBudget|TransferOpenRequestFitsSecureBoundaryBudget|TransferOpenRequestUsesHeaderOnlyWirePayload)$' -count=1 -v

echo "[PASS] proxy mapping response-leg gates passed"

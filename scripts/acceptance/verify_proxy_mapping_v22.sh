#!/usr/bin/env bash
set -euo pipefail
export GOMAXPROCS=1
export GOGC=20
export GOMEMLIMIT=512MiB

run() {
  echo "[RUN] $1"
  shift
  "$@"
}

run "gb28181 false-success gate + explicit business-ack gate" \
  go test ./transport/gb28181 -run 'TestPacketProcessor(SynthesizesControlFromSIPAckResponse|DoesNotWakeWaiterFromGenericSIPSuccessResponse|InlinesTransferManagementAckIntoSIPResponse)|TestSynthesizeControlAckFromSIPResponseRequiresExplicitAckMarker|TestSIPAckChainCompletesWaiterWithoutExtraMessagePacket' -count=1 -vet=off -p 1

run "proxy inline-ack integration + wire-budget gates" \
  go test ./transport/proxy -run 'TestPacketProcessorUsesOnlySIPResponseForTransferManagementAck|TestCompactTransferManagementResponseFitsSecureBoundaryBudget|TestTransferOpenRequestFitsSecureBoundaryBudget|TestTransferOpenRequestUsesHeaderOnlyWirePayload' -count=1 -vet=off -p 1

echo "[PASS] v22 proxy mapping gates passed"

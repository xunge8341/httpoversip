#!/usr/bin/env bash
set -euo pipefail
go test ./transport/gb28181 -run TestPacketProcessorBuildTunnelPacketsUsesInboundRouteWhenPeerUnavailable -count=1
go test ./transport/gb28181 -run TestPacketProcessorControlOnlyRequestDoesNotTerminateOnPeerUnavailable -count=1
go test ./transport/gb28181 -run TestPacketProcessorControlOnlyHandlerErrorReturnsInlineErrorAck -count=1
go test ./transport/gb28181 -run TestPacketProcessorDoesNotWakeWaiterFromGenericSIPSuccessResponse -count=1
go test ./transport/gb28181 -run TestPacketProcessorControlOnlyTransferAckSuppressesExtraResponsePackets -count=1

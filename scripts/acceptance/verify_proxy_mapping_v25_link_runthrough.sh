#!/usr/bin/env bash
set -euo pipefail
go test ./transport/gb28181 -run TestServiceIsPeerResponseRouteReadyRequiresCatalogForResourceBoundRequests -count=1
go test ./transport/proxy -run TestWaitPeerReadyWaitsForCatalogPublication -count=1
go test ./transport/proxy -run TestTunnelCatalogReadyWaitTimeoutKeepsWarmupBounded -count=1
go test ./transport/proxy -run TestShouldWaitCatalogReadinessRequiresResourceCodeAndGet -count=1
go test ./transport/gb28181 -run TestPacketProcessorDoesNotWakeWaiterFromGenericSIPSuccessResponse -count=1
go test ./transport/gb28181 -run TestPacketProcessorControlOnlyTransferAckSuppressesExtraResponsePackets -count=1

#!/usr/bin/env bash
set -euo pipefail

echo "[round28] targeted checks"
go test ./transport/proxy -run 'Test(BuildSessionOpenRequestIncludesStableSessionID|SessionOpenDedupStoreAndFind|ExecuteLargeObjectRTPStreamDoesNotBlockOnDelayedOpenAck)' -count=1
go test ./transport/gb28181 -run 'TestNormalizeTunnelPlanResponseBackfillsTransferTotalLengthFromRequestQuery|TestControlOnlyOpenAckWaiterRegression' -count=1
echo "[round28] done"

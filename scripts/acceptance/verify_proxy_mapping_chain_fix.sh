#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT_DIR"

pass_count=0
fail_count=0

run_check() {
  local name="$1"
  shift
  echo "[CHECK] $name"
  if "$@"; then
    echo "[PASS]  $name"
    pass_count=$((pass_count+1))
  else
    echo "[FAIL]  $name"
    fail_count=$((fail_count+1))
  fi
  echo
}

contains() {
  local file="$1"
  local needle="$2"
  grep -Fq "$needle" "$file"
}

run_check "compact transfer management ack forces inline response mode" \
  contains transport/proxy/tunnel_request_handler.go 'ResponseMode: proxyResponseModeInline'

run_check "packet processor can inline transfer management ack into SIP 200 OK" \
  contains transport/gb28181/packet_processor.go 'extractInlineSIPAckControl'

run_check "mapping identifier normalization removes duplicated resource prefix" \
  contains transport/proxy/tunnel_rules.go 'for strings.HasPrefix(trimmed, "resource.resource.")'

run_check "proxy package regression tests" \
  bash -lc 'GOMAXPROCS=1 go test ./transport/proxy -run "Test(HandleTransferOpenForcesInlineCompactResponse|CompactTransferManagementResponseFitsSecureBoundaryBudget|UploadTransferCloseKeepsFinalOriginResponseOnNormalPlannerPath|UploadTransferChunkStillReturnsCompactManagementAck)" -count=1'

run_check "gb28181 ack bridge regression tests" \
  bash -lc 'GOMAXPROCS=1 go test ./transport/gb28181 -run "Test(PacketProcessorInlinesTransferManagementAckIntoSIPResponse|PacketProcessorTreatsCompactTransferRequestAsDeviceControl)" -count=1'

run_check "runtime mapping normalize regression test" \
  bash -lc 'GOMAXPROCS=1 go test ./gateway/repository -run "TestResourceToMappingNormalizesPrefixedResourceCode" -count=1'

echo "summary: pass=$pass_count fail=$fail_count"
if [[ "$fail_count" -ne 0 ]]; then
  exit 1
fi

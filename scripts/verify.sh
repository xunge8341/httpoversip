#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"
printf '[verify] repo root: %s\n' "${ROOT_DIR}"
printf '[verify] gofmt\n'
mapfile -t GO_FILES < <(find . -type f -name '*.go' | sort)
if [[ ${#GO_FILES[@]} -eq 0 ]]; then echo '[verify] no go files found' >&2; exit 1; fi
UNFORMATTED="$(gofmt -l "${GO_FILES[@]}")"
if [[ -n "${UNFORMATTED}" ]]; then printf '%s\n' "${UNFORMATTED}"; echo '[verify] gofmt failed: files above are not formatted' >&2; exit 1; fi
printf '[verify] focused chain tests\n'
go test ./transport/filter -count=1
go test ./transport -run 'TestIsSoftSendError|TestEngineEnforceEgressWireBudgetRejectsOversizeUDPFrame|TestEngineEnforceEgressWireBudgetAllowsWithinBudget' -count=1
go test ./transport/channel -count=1
go test ./transport/gb28181 -run 'TestBuildTunnelPacketCarriesConfiguredAuthToken|TestBuildTunnelPacketOmitsAuthTokenWhenUnconfigured|TestPacketProcessorRegisterChallengeBuildsAuthorizationWhenPeerCredentialsConfigured' -count=1
go test ./transport/proxy -run 'TestInboundTunnelRequestHandlerTransferSessionLifecycle|TestServiceExecuteUploadObjectTransferHonorsResumeOffsetAndWindow|TestServiceExecuteUploadObjectTransferRewindsOnPartialAck' -count=1
go test ./hostbuilder -run 'TestBuildProductionReadinessReport|TestBuildMappingIngressServersBuildsDedicatedServers|TestBuildTransportEngine_InstallsAuthFilterWhenConfigured' -count=1
printf '[verify] repository regression suite\n'
go test ./... -count=1
printf '[verify] go build hostbuilder/gateway\n'
go build -o /tmp/httpoversip ./hostbuilder/gateway
echo '[verify] success'

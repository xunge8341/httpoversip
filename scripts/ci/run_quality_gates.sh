#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$ROOT_DIR/scripts/ci/common.sh"

run_gate "baseline_constraints" bash -lc "./scripts/ci/check_baseline_constraints.sh"

run_gate "verify" bash -lc './scripts/verify.sh'
run_gate "build_linux" bash -lc './scripts/build_linux.sh'
run_gate "build_windows_cross" bash -lc 'GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o /tmp/httpoversip.exe ./hostbuilder/gateway && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o /tmp/loadtest.exe ./cmd/loadtest'
run_gate "transport_focus_tests" bash -lc 'go test ./transport/... ./gateway/... ./hostbuilder/... -count=1'
run_gate "loadtest_smoke" bash -lc 'set -euo pipefail; tmpdir="$(mktemp -d)"; printf "ok\n" > "$tmpdir/healthz"; python3 -m http.server 18080 --bind 127.0.0.1 --directory "$tmpdir" >/tmp/httpoversip_ci_http.log 2>&1 & server_pid=$!; trap "kill $server_pid >/dev/null 2>&1 || true; rm -rf \"$tmpdir\"" EXIT; sleep 1; REQUESTS=16 CONCURRENCY=4 TIMEOUT=2s ./scripts/validate_capacity.sh http://127.0.0.1:18080/healthz'

extract_json_log_metric "$LOG_DIR/loadtest_smoke.log" "$METRICS_DIR/loadtest-smoke-summary.json"
write_log_summary "CI 日志摘要"
write_report "ci-quality-gates"

if [[ "$FAILURES" -gt 0 ]]; then
  exit 1
fi

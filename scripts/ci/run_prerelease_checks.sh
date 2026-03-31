#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$ROOT_DIR/scripts/ci/common.sh"

run_gate "baseline_constraints" bash -lc "./scripts/ci/check_baseline_constraints.sh"

run_gate "full_test_suite" bash -lc 'go test ./... -count=1'
run_gate "race_suite" bash -lc 'go test -race ./transport/... ./gateway/... ./hostbuilder/... -count=1'
run_gate "cross_build_matrix" bash -lc './scripts/build_linux.sh && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o /tmp/httpoversip.exe ./hostbuilder/gateway && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o /tmp/loadtest ./cmd/loadtest'
run_gate "focused_reliability_tests" bash -lc 'go test ./transport/channel ./transport/handler ./transport/rtp ./transport/proxy -count=10'
run_gate "capacity_ladder_smoke" bash -lc 'set -euo pipefail; tmpdir="$(mktemp -d)"; printf "ok\n" > "$tmpdir/healthz"; python3 -m http.server 18080 --bind 127.0.0.1 --directory "$tmpdir" >/tmp/httpoversip_prerelease_http.log 2>&1 & server_pid=$!; trap "kill $server_pid >/dev/null 2>&1 || true; rm -rf \"$tmpdir\"" EXIT; sleep 1; ./scripts/production_validation_plan.sh http://127.0.0.1:18080/healthz'
run_gate "gate_report_plumbing" bash -lc 'python3 ./scripts/generate_100_route_gate_report_test.py && ./scripts/validate_100_route_gate.sh ./configs/validation/gate_100_1080p_thresholds.json ./configs/validation/examples ./configs/validation/examples ./artifacts/gate_reports/prerelease-sample'

extract_json_log_metric "$LOG_DIR/capacity_ladder_smoke.log" "$METRICS_DIR/capacity-ladder-summary.json"
write_log_summary "预发布日志摘要"
write_report "prerelease-gates"

if [[ "$FAILURES" -gt 0 ]]; then
  exit 1
fi

run_gate "release_signoff_sample" bash -lc 'python3 ./scripts/collect_go_test_evidence_test.py && python3 ./scripts/validate_release_signoff_test.py && ./scripts/validate_release_signoff.sh ./configs/validation/release_signoff_requirements.json ./configs/validation/examples/gate_report.sample.json ./configs/validation/examples/go_test_evidence.sample.json'

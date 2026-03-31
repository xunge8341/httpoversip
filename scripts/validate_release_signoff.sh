#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REQ="${1:-$ROOT_DIR/configs/validation/release_signoff_requirements.json}"
GATE_REPORT="${2:-$ROOT_DIR/artifacts/gate_reports/manual/report.json}"
GO_EVIDENCE="${3:-$ROOT_DIR/artifacts/go_test_evidence/go_test_evidence.json}"
python3 "$ROOT_DIR/scripts/validate_release_signoff.py"   --requirements "$REQ"   --gate-report "$GATE_REPORT"   --go-evidence "$GO_EVIDENCE"

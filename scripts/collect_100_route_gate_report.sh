#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
THRESHOLDS="${1:-$ROOT_DIR/configs/validation/gate_100_1080p_thresholds.json}"
DOWNLOAD_INPUT="${2:-$ROOT_DIR/artifacts/download_100_1080p}"
PLAYBACK_INPUT="${3:-$ROOT_DIR/artifacts/playback_100_1080p}"
REPORT_DIR="${4:-$ROOT_DIR/artifacts/gate_reports/manual}"
mkdir -p "$REPORT_DIR"
bash "$ROOT_DIR/scripts/validate_100_route_gate.sh" "$THRESHOLDS" "$DOWNLOAD_INPUT" "$PLAYBACK_INPUT" "$REPORT_DIR" >/dev/null
printf "gate_report_json=%s\n" "$REPORT_DIR/report.json"
printf "gate_report_md=%s\n" "$REPORT_DIR/report.md"
printf "gate_report_dir=%s\n" "$REPORT_DIR"

#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
THRESHOLDS="${1:-$ROOT_DIR/configs/validation/gate_100_1080p_thresholds.json}"
DOWNLOAD_INPUT="${2:-$ROOT_DIR/artifacts/download_100_1080p}"
PLAYBACK_INPUT="${3:-$ROOT_DIR/artifacts/playback_100_1080p}"
REPORT_DIR="${4:-$ROOT_DIR/artifacts/gate_reports/100_1080p}"
mkdir -p "$REPORT_DIR"
readarray -t summary_files < <(python3 - "$THRESHOLDS" <<'PY2'
import json, sys
thr = json.load(open(sys.argv[1], 'r', encoding='utf-8'))
print(thr.get('download', {}).get('summary_file', 'ladder_summary.json'))
print(thr.get('playback', {}).get('summary_file', 'playback_summary.json'))
PY2
)
DOWNLOAD_SUMMARY_NAME="${summary_files[0]}"
PLAYBACK_SUMMARY_NAME="${summary_files[1]}"
if [[ -d "$DOWNLOAD_INPUT" ]]; then
  DOWNLOAD_SUMMARY="$DOWNLOAD_INPUT/$DOWNLOAD_SUMMARY_NAME"
else
  DOWNLOAD_SUMMARY="$DOWNLOAD_INPUT"
fi
if [[ -d "$PLAYBACK_INPUT" ]]; then
  PLAYBACK_SUMMARY="$PLAYBACK_INPUT/$PLAYBACK_SUMMARY_NAME"
else
  PLAYBACK_SUMMARY="$PLAYBACK_INPUT"
fi
python3 "$ROOT_DIR/scripts/generate_100_route_gate_report.py"   --thresholds "$THRESHOLDS"   --download-summary "$DOWNLOAD_SUMMARY"   --playback-summary "$PLAYBACK_SUMMARY"   --report-json "$REPORT_DIR/report.json"   --report-md "$REPORT_DIR/report.md"
echo "100-route gate report written to $REPORT_DIR"

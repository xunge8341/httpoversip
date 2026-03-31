#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
SCENARIO_PATH="${1:-$ROOT_DIR/configs/validation/playback_100_1080p.json}"
cd "$ROOT_DIR"
if [[ -x ./dist/linux/amd64/loadtest ]]; then
  ./dist/linux/amd64/loadtest --scenario-file "$SCENARIO_PATH"
else
  go run ./cmd/loadtest --scenario-file "$SCENARIO_PATH"
fi

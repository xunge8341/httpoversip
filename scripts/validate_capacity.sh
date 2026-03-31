#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
SCENARIO_PATH="${1:-$ROOT_DIR/configs/validation/download_100_1080p.json}"
cd "$ROOT_DIR"
go run ./cmd/loadtest --scenario-file "$SCENARIO_PATH"

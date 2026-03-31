#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
TARGET_URL="${1:-http://127.0.0.1:8080/proxy/mapping-capacity-download-001/download/random}"
cd "$ROOT_DIR"
for profile in 2MB 4MB 8MB; do
  PROFILE="$profile" TARGET="$TARGET_URL" ./scripts/validate_gateway_ladder.sh
done

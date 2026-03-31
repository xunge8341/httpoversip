#!/usr/bin/env bash
set -euo pipefail
BASE_URL="${BASE_URL:-http://127.0.0.1:9090}"
TOKEN="${TOKEN:-dev-boundary-token-change-me}"
OUTPUT_DIR="${OUTPUT_DIR:-./artifacts/diagnostics}"
mkdir -p "$OUTPUT_DIR"
for item in status:/api/v1/ops/status runtime:/api/v1/ops/runtime rtp:/api/v1/ops/rtp rtp_sessions:/api/v1/ops/rtp/sessions budgets:/api/v1/ops/budgets metrics:/metrics healthz:/healthz; do
  name="${item%%:*}"
  path="${item#*:}"
  curl -fsSL -H "Authorization: Bearer $TOKEN" "$BASE_URL$path" > "$OUTPUT_DIR/$name.txt"
done

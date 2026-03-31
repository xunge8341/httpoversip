#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
LISTEN="${LISTEN:-:18081}"
DEFAULT_BYTES="${DEFAULT_BYTES:-268435456}"
DEFAULT_RATE_BPS="${DEFAULT_RATE_BPS:-0}"
DEFAULT_CHUNK_BYTES="${DEFAULT_CHUNK_BYTES:-65536}"
cd "$ROOT_DIR"
go run ./cmd/synthetic_origin --listen "$LISTEN" --default-bytes "$DEFAULT_BYTES" --default-rate-bps "$DEFAULT_RATE_BPS" --default-chunk-bytes "$DEFAULT_CHUNK_BYTES"

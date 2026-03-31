#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo 'usage: ./scripts/build.sh <linux|windows> [amd64]' >&2
  exit 1
fi

TARGET_OS="$1"
TARGET_ARCH="${2:-amd64}"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${ROOT_DIR}/dist/${TARGET_OS}/${TARGET_ARCH}"
BIN_NAME='httpoversip'
LOADTEST_NAME='loadtest'
ORIGIN_NAME='synthetic_origin'

case "${TARGET_OS}" in
  windows)
    BIN_NAME='httpoversip.exe'
    LOADTEST_NAME='loadtest.exe'
    ORIGIN_NAME='synthetic_origin.exe'
    ;;
  linux)
    ;;
  *)
    echo "unsupported target os: ${TARGET_OS}" >&2
    exit 1
    ;;
esac

mkdir -p "${OUT_DIR}"
cd "${ROOT_DIR}"

if [[ ! -f "${ROOT_DIR}/go.mod" ]]; then
  NESTED_GOMOD="$(find "${ROOT_DIR}" -mindepth 2 -maxdepth 4 -name go.mod | head -n 1 || true)"
  if [[ -n "${NESTED_GOMOD}" ]]; then
    echo "go.mod not found at repo root: ${ROOT_DIR}. The package may have been extracted into a nested directory. Found go.mod at: ${NESTED_GOMOD}" >&2
  else
    echo "go.mod not found at repo root: ${ROOT_DIR}. Re-extract the baseline package so that go.mod is placed beside the scripts/ directory." >&2
  fi
  exit 1
fi

echo "[build] target=${TARGET_OS}/${TARGET_ARCH}"
GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" CGO_ENABLED=0 go build -trimpath -o "${OUT_DIR}/${BIN_NAME}" ./hostbuilder/gateway
echo "[done] ${OUT_DIR}/${BIN_NAME}"
GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" CGO_ENABLED=0 go build -trimpath -o "${OUT_DIR}/${LOADTEST_NAME}" ./cmd/loadtest
echo "[done] ${OUT_DIR}/${LOADTEST_NAME}"
GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" CGO_ENABLED=0 go build -trimpath -o "${OUT_DIR}/${ORIGIN_NAME}" ./cmd/synthetic_origin
echo "[done] ${OUT_DIR}/${ORIGIN_NAME}"

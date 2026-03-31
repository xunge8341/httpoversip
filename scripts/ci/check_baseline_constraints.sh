#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT_DIR"

require_contains() {
  local file="$1"
  local pattern="$2"
  if ! grep -Fq "$pattern" "$file"; then
    echo "missing pattern in ${file}: ${pattern}" >&2
    exit 1
  fi
}

require_contains "docs/secure_boundary_baseline.md" "sip -->|<-- sip"
require_contains "docs/secure_boundary_baseline.md" "sip -->|<-- sip,rtp"
require_contains "docs/secure_boundary_baseline.md" "sip,rtp -->|<-- sip,rtp"
require_contains "docs/secure_boundary_baseline.md" "MTU / RTP 包大小要求"
require_contains "docs/secure_boundary_baseline.md" "生产发布承载基线条件"
require_contains "README.md" "安全边界网络模式与包长约束"
require_contains "docs/ci.md" "baseline_constraints"
require_contains "configs/profiles/secure_boundary/transport.json" '"secure_boundary": true'
require_contains "configs/bootstrap.json" '"mtu": 1500'

require_contains "configs/profiles/secure_boundary/guardrails.json" '"startup_reachability_policy": "enforce"'
echo "baseline constraints documented and configured"

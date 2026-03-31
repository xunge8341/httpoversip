#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ARTIFACT_DIR="${ARTIFACT_DIR:-$ROOT_DIR/artifacts/ci}"
LOG_DIR="$ARTIFACT_DIR/logs"
REPORT_DIR="$ARTIFACT_DIR/reports"
METRICS_DIR="$ARTIFACT_DIR/metrics"

mkdir -p "$LOG_DIR" "$REPORT_DIR" "$METRICS_DIR"

SEP=$'\x1f'
RESULTS=()
FAILURES=0

run_gate() {
  local name="$1"
  shift
  local logfile="$LOG_DIR/${name}.log"
  local start end elapsed status summary

  start="$(date +%s)"
  if (
    cd "$ROOT_DIR"
    "$@"
  ) >"$logfile" 2>&1; then
    status="PASS"
    summary=""
  else
    status="FAIL"
    summary="$(tail -n 40 "$logfile" || true)"
    FAILURES=$((FAILURES + 1))
  fi
  end="$(date +%s)"
  elapsed=$((end - start))

  echo "[$status] $name (${elapsed}s)"
  if [[ "$status" == "FAIL" ]]; then
    printf '%s\n' "$summary"
  fi

  local summary_b64
  summary_b64="$(printf '%s' "$summary" | base64 | tr -d '\n')"
  RESULTS+=("${name}${SEP}${status}${SEP}${elapsed}${SEP}${*}${SEP}${summary_b64}")
}

write_report() {
  local suite="$1"
  local report_json="$REPORT_DIR/${suite}-report.json"
  local report_md="$REPORT_DIR/${suite}-report.md"

  RESULTS_PAYLOAD="$(printf '%s\n' "${RESULTS[@]}")"
  export RESULTS_PAYLOAD report_json report_md suite FAILURES

  python3 - <<'PY'
import base64, json, os
from datetime import datetime, timezone
sep = "\x1f"
rows = [r for r in os.environ["RESULTS_PAYLOAD"].splitlines() if r.strip()]
items = []
for row in rows:
    name, status, elapsed, command, summary_b64 = row.split(sep)
    items.append({
        "name": name,
        "status": status,
        "duration_sec": int(elapsed),
        "command": command,
        "failure_summary": base64.b64decode(summary_b64.encode()).decode("utf-8", errors="replace") if summary_b64 else "",
    })
overall = "PASS" if int(os.environ["FAILURES"]) == 0 else "FAIL"
report = {
    "suite": os.environ["suite"],
    "generated_at": datetime.now(timezone.utc).isoformat(),
    "overall": overall,
    "summary": {"total": len(items), "pass": sum(1 for i in items if i["status"] == "PASS"), "fail": sum(1 for i in items if i["status"] == "FAIL")},
    "items": items,
}
with open(os.environ["report_json"], "w", encoding="utf-8") as f:
    json.dump(report, f, ensure_ascii=False, indent=2)
lines = [f"# {os.environ['suite']} 报告", "", f"- GeneratedAt(UTC): `{report['generated_at']}`", f"- Overall: **{overall}**", "", "| Gate | Status | Duration(s) | Command | Fail Summary |", "|---|---|---:|---|---|"]
for item in items:
    fail = item["failure_summary"].replace("\n", "<br>") if item["failure_summary"] else "-"
    lines.append(f"| `{item['name']}` | {item['status']} | {item['duration_sec']} | `{item['command']}` | {fail} |")
with open(os.environ["report_md"], "w", encoding="utf-8") as f:
    f.write("\n".join(lines) + "\n")
PY
}

write_log_summary() {
  local title="$1"
  LOG_DIR_PATH="$LOG_DIR" TITLE="$title" python3 - <<'PY' > "$REPORT_DIR/log-summary.md"
from pathlib import Path
import os
log_dir = Path(os.environ['LOG_DIR_PATH'])
title = os.environ['TITLE']
lines = [f"# {title}", ""]
for f in sorted(log_dir.glob("*.log")):
    txt = f.read_text(encoding="utf-8", errors="replace").splitlines()
    lines.append(f"## {f.name}")
    lines.append("```text")
    lines.extend(txt[-30:] if txt else ["<empty>"])
    lines.append("```")
    lines.append("")
print("\n".join(lines))
PY
}

extract_json_log_metric() {
  local source_log="$1"
  local target_json="$2"
  SOURCE_LOG="$source_log" TARGET_JSON="$target_json" python3 - <<'PY'
from pathlib import Path
import json, os
source = Path(os.environ['SOURCE_LOG'])
target = Path(os.environ['TARGET_JSON'])
text = source.read_text(encoding='utf-8', errors='replace') if source.exists() else ''
payload = None
for idx, ch in enumerate(text):
    if ch != '{':
        continue
    try:
        payload = json.loads(text[idx:].strip())
        break
    except Exception:
        pass
if payload is None:
    payload = {'source': str(source), 'warning': 'no json payload found'}
target.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding='utf-8')
PY
}

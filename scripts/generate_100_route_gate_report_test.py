import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
TMP = ROOT / "artifacts" / "gate_reports" / "test_round6"
TMP.mkdir(parents=True, exist_ok=True)
cmd = [
    sys.executable,
    str(ROOT / "scripts" / "generate_100_route_gate_report.py"),
    "--thresholds", str(ROOT / "configs" / "validation" / "gate_100_1080p_thresholds.json"),
    "--download-summary", str(ROOT / "configs" / "validation" / "examples" / "download_ladder_summary.sample.json"),
    "--playback-summary", str(ROOT / "configs" / "validation" / "examples" / "playback_summary.sample.json"),
    "--report-json", str(TMP / "report.json"),
    "--report-md", str(TMP / "report.md"),
]
res = subprocess.run(cmd, cwd=ROOT, check=False)
if res.returncode != 0:
    raise SystemExit(res.returncode)
report = json.loads((TMP / "report.json").read_text(encoding="utf-8"))
assert report["passed"] is True
assert (TMP / "report.md").exists()
print("gate report test passed")

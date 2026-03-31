import json
import shutil
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "artifacts" / "gate_reports" / "test_round7"
if OUT.exists():
    shutil.rmtree(OUT)
OUT.mkdir(parents=True, exist_ok=True)
cmd = [
    "bash",
    str(ROOT / "scripts" / "validate_100_route_gate.sh"),
    str(ROOT / "configs" / "validation" / "gate_100_1080p_thresholds.json"),
    str(ROOT / "configs" / "validation" / "examples"),
    str(ROOT / "configs" / "validation" / "examples"),
    str(OUT),
]
res = subprocess.run(cmd, cwd=ROOT, check=False)
if res.returncode != 0:
    raise SystemExit(res.returncode)
report = json.loads((OUT / "report.json").read_text(encoding="utf-8"))
assert report["passed"] is True
assert (OUT / "report.md").exists()
print("gate script e2e test passed")

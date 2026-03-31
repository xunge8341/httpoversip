import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
cmd = [
    sys.executable,
    str(ROOT / "scripts" / "validate_release_signoff.py"),
    "--requirements", str(ROOT / "configs" / "validation" / "release_signoff_requirements.json"),
    "--gate-report", str(ROOT / "configs" / "validation" / "examples" / "gate_report.sample.json"),
    "--go-evidence", str(ROOT / "configs" / "validation" / "examples" / "go_test_evidence.sample.json"),
]
res = subprocess.run(cmd, cwd=ROOT, check=False, capture_output=True, text=True)
if res.returncode != 0:
    print(res.stdout)
    print(res.stderr)
    raise SystemExit(res.returncode)
data = json.loads(res.stdout)
assert data["passed"] is True
print("validate_release_signoff test passed")

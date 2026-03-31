import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
TMP = ROOT / "artifacts" / "go_test_evidence"
TMP.mkdir(parents=True, exist_ok=True)
log = TMP / "sample_go_test.jsonl"
log.write_text(
    '{"Time":"2026-03-28T10:00:00Z","Action":"run","Package":"./transport/proxy"}\n'
    '{"Time":"2026-03-28T10:00:01Z","Action":"pass","Package":"./transport/proxy"}\n'
    '{"Time":"2026-03-28T10:00:00Z","Action":"run","Package":"./hostbuilder"}\n'
    '{"Time":"2026-03-28T10:00:01Z","Action":"pass","Package":"./hostbuilder"}\n',
    encoding="utf-8",
)
out = TMP / "sample_manifest.json"
cmd = [sys.executable, str(ROOT / "scripts" / "collect_go_test_evidence.py"), "--input", str(log), "--output", str(out)]
res = subprocess.run(cmd, cwd=ROOT, check=False)
if res.returncode != 0:
    raise SystemExit(res.returncode)
manifest = json.loads(out.read_text(encoding="utf-8"))
assert manifest["passed"] is True
assert [item["name"] for item in manifest["suites"]] == ["hostbuilder", "transport/proxy"]
print("collect_go_test_evidence test passed")

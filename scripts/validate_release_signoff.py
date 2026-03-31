#!/usr/bin/env python3
import argparse
import json
from pathlib import Path

def load_json(path: str):
    return json.loads(Path(path).read_text(encoding="utf-8"))

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--requirements", required=True)
    ap.add_argument("--gate-report", required=True)
    ap.add_argument("--go-evidence", required=True)
    args = ap.parse_args()

    req = load_json(args.requirements)
    gate = load_json(args.gate_report)
    goev = load_json(args.go_evidence)

    problems = []

    if not gate.get("passed", False):
        problems.append("gate report is not passed")

    lanes = {str(item.get("name")): item for item in gate.get("lanes", [])}
    for lane in req.get("required_gate_lanes", []):
        item = lanes.get(str(lane))
        if item is None:
            problems.append(f"missing gate lane {lane}")
            continue
        if not item.get("passed", False):
            problems.append(f"gate lane {lane} is not passed")
        rung_set = {int(r.get("rung", 0)) for r in item.get("rungs", [])}
        for rung in req.get("required_rungs", []):
            if int(rung) not in rung_set:
                problems.append(f"lane {lane} missing rung {rung}")

    suites = {str(item.get("name")): bool(item.get("passed", False)) for item in goev.get("suites", [])}
    if not goev.get("passed", False):
        problems.append("go evidence manifest is not passed")
    for suite in req.get("required_go_suites", []):
        if suite not in suites:
            problems.append(f"missing go suite {suite}")
            continue
        if not suites[suite]:
            problems.append(f"go suite {suite} is not passed")

    result = {
        "passed": not problems,
        "problems": problems,
        "required_gate_lanes": req.get("required_gate_lanes", []),
        "required_rungs": req.get("required_rungs", []),
        "required_go_suites": req.get("required_go_suites", []),
    }
    print(json.dumps(result, ensure_ascii=False, indent=2))
    raise SystemExit(0 if result["passed"] else 1)

if __name__ == "__main__":
    main()

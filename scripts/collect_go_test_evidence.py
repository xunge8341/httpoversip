#!/usr/bin/env python3
import argparse
import json
from pathlib import Path

def suite_name(pkg: str) -> str:
    return pkg.replace("./", "")

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--input", required=True, help="go test -json output log")
    ap.add_argument("--output", required=True)
    args = ap.parse_args()

    suites = {}
    for line in Path(args.input).read_text(encoding="utf-8").splitlines():
        if not line.strip():
            continue
        item = json.loads(line)
        pkg = item.get("Package")
        if not pkg:
            continue
        name = suite_name(pkg)
        entry = suites.setdefault(name, {"name": name, "passed": False, "actions": []})
        action = item.get("Action")
        if action:
            entry["actions"].append(action)
        if action == "pass":
            entry["passed"] = True
        elif action == "fail":
            entry["passed"] = False

    items = [suites[k] for k in sorted(suites)]
    manifest = {"passed": all(item["passed"] for item in items) if items else False, "suites": items}
    Path(args.output).write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(manifest, ensure_ascii=False, indent=2))

if __name__ == "__main__":
    main()

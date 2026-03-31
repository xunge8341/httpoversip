#!/usr/bin/env python3
import argparse
import json
from pathlib import Path
from datetime import datetime, timezone


def load_json(path: Path):
    return json.loads(path.read_text(encoding="utf-8"))


def evaluate_lane(name: str, cfg: dict, summary: dict):
    results = summary.get("results", [])
    by_rung = {int(item.get("rung_concurrency", 0)): item.get("summary", {}) for item in results}
    lane = {"name": name, "passed": True, "required_rungs": cfg.get("required_rungs", []), "rungs": [], "problems": []}
    for rung in cfg.get("required_rungs", []):
        item = {"rung": rung, "passed": True, "checks": []}
        lane["rungs"].append(item)
        s = by_rung.get(rung)
        if s is None:
            lane["passed"] = False
            item["passed"] = False
            item["checks"].append({"name": "summary_present", "passed": False, "actual": None, "expected": "present"})
            lane["problems"].append(f"missing rung {rung}")
            continue
        req = int(s.get("requests", 0)); succ = int(s.get("success", 0)); fail = int(s.get("failures", 0))
        success_rate = (succ / req) if req else 0.0
        failure_rate = (fail / req) if req else 1.0
        avg_tp = float(s.get("average_throughput_bps", 0.0))
        first_byte_p95_ms = int(s.get("first_byte_p95", 0)) / 1_000_000
        partial_ok = int(s.get("partial_content_ok", 0))
        status_codes = sorted(int(k) for k in (s.get("status_codes") or {}).keys())
        checks = [
            ("success_rate", success_rate >= float(cfg.get("min_success_rate", 1.0)), success_rate, cfg.get("min_success_rate")),
            ("failure_rate", failure_rate <= float(cfg.get("max_failure_rate", 0.0)), failure_rate, cfg.get("max_failure_rate")),
            ("average_throughput_bps", avg_tp >= float(cfg.get("min_average_throughput_bps", 0.0)), avg_tp, cfg.get("min_average_throughput_bps")),
            ("first_byte_p95_ms", first_byte_p95_ms <= int(cfg.get("max_first_byte_p95_ms", 10**9)), first_byte_p95_ms, cfg.get("max_first_byte_p95_ms")),
        ]
        required_codes = sorted(int(v) for v in cfg.get("required_status_codes", []))
        missing_codes = [code for code in required_codes if code not in status_codes]
        checks.append(("required_status_codes", not missing_codes, status_codes, required_codes))
        if "min_partial_content_ok" in cfg:
            checks.append(("partial_content_ok", partial_ok >= int(cfg["min_partial_content_ok"]), partial_ok, cfg["min_partial_content_ok"]))
        for check_name, passed, actual, expected in checks:
            item["checks"].append({"name": check_name, "passed": bool(passed), "actual": actual, "expected": expected})
            if not passed:
                item["passed"] = False
                lane["passed"] = False
                lane["problems"].append(f"rung {rung}: {check_name} actual={actual} expected={expected}")
    return lane


def render_markdown(report: dict) -> str:
    lines = [
        "# 100 路 1080p 门禁报告",
        "",
        f"- 生成时间：{report['generated_at']}",
        f"- 总结果：{'PASS' if report['passed'] else 'FAIL'}",
        "",
    ]
    for lane in report["lanes"]:
        lines.append(f"## {lane['name']}")
        lines.append("")
        lines.append(f"- 结果：{'PASS' if lane['passed'] else 'FAIL'}")
        if lane["problems"]:
            lines.append("- 问题：")
            for problem in lane["problems"]:
                lines.append(f"  - {problem}")
        else:
            lines.append("- 问题：无")
        lines.append("")
        for rung in lane["rungs"]:
            lines.append(f"### rung={rung['rung']} {'PASS' if rung['passed'] else 'FAIL'}")
            for check in rung["checks"]:
                lines.append(f"- {check['name']}: {'PASS' if check['passed'] else 'FAIL'} (actual={check['actual']}, expected={check['expected']})")
            lines.append("")
    return "\n".join(lines)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--thresholds", required=True)
    ap.add_argument("--download-summary", required=True)
    ap.add_argument("--playback-summary", required=True)
    ap.add_argument("--report-json", required=True)
    ap.add_argument("--report-md", required=True)
    args = ap.parse_args()

    thr = load_json(Path(args.thresholds))
    download = load_json(Path(args.download_summary))
    playback = load_json(Path(args.playback_summary))
    report = {
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "passed": True,
        "lanes": [
            evaluate_lane("download", thr["download"], download),
            evaluate_lane("playback", thr["playback"], playback),
        ],
    }
    report["passed"] = all(lane["passed"] for lane in report["lanes"])
    Path(args.report_json).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    Path(args.report_md).write_text(render_markdown(report) + "\n", encoding="utf-8")
    if not report["passed"]:
        raise SystemExit(1)


if __name__ == "__main__":
    main()

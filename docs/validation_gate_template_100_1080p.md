# 100 路 1080p 验证报告模板


## Sample gate artifacts

- `configs/validation/examples/gate_report.sample.json`
- `configs/validation/examples/gate_report.sample.md`

These sample artifacts are generated from the sample download/playback summaries and are used by verify / prerelease plumbing checks.


## Final release signoff evidence

The independent test group must attach:
- final `report.json`
- final `report.md`
- `go_test_evidence.json`

Then run:

```bash
./scripts/validate_release_signoff.sh   ./configs/validation/release_signoff_requirements.json   ./artifacts/gate_reports/100_1080p_actual/report.json   ./artifacts/go_test_evidence/go_test_evidence.json
```

This is the final signoff check before claiming P0 is closed.

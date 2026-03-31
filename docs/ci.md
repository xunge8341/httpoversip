# CI/CD 质量门禁说明

本文档说明 `httpoversip` 当前仓库的 CI / 预发布门禁拆分策略、产物与维护方式。

## 目标与原则

- **PR/PUSH 快速反馈**：覆盖格式化、静态检查、单元测试、构建 smoke、工具链 smoke。
- **发布前强化校验**：补充 race、重复运行的可靠性测试、阶梯式容量脚本 smoke。
- **失败可追踪**：统一输出测试报告、日志摘要、JSON 指标快照。
- **控制时长**：将高负载或长稳验证放到 `pre-release` 手动/定时工作流中。

## 工作流总览

### 1) `.github/workflows/ci.yml`

主线 CI（push / pull_request）执行：

- `quality-gates-linux`
  - 调用 `scripts/ci/run_quality_gates.sh`
  - 包含：
    - `verify`：gofmt / go vet / go test / gateway build
    - `build_linux`
    - `build_windows_cross`
    - `transport_focus_tests`
    - `loadtest_smoke`
  - 上传产物：`artifacts/ci`
- `verify-windows`
  - 调用 `scripts/verify.ps1` 与 `scripts/build_windows.ps1`
  - 覆盖 PowerShell 与 Windows 构建路径
  - 上传产物：`dist/windows/amd64`

### 2) `.github/workflows/pre-release.yml`

发布前 / 夜间门禁：

- 触发：`workflow_dispatch` + `schedule`
- `prerelease-gates`
  - 调用 `scripts/ci/run_prerelease_checks.sh`
  - 包含：
    - `full_test_suite`
    - `race_suite`
    - `cross_build_matrix`
    - `focused_reliability_tests`
    - `capacity_ladder_smoke`
  - 上传产物：`artifacts/ci`

## 产物规范

统一目录：`artifacts/ci`

- `logs/*.log`：每个 gate 的完整日志。
- `reports/*-report.md|json`：结构化结果报告。
- `reports/log-summary.md`：日志尾部摘要。
- `metrics/*.json`：loadtest / 容量脚本 JSON 摘要。

## 本地使用

快速门禁：

```bash
./scripts/ci/run_quality_gates.sh
```

预发布门禁：

```bash
./scripts/ci/run_prerelease_checks.sh
```

Windows 本地开发建议先跑：

```powershell
.\scripts\verify.ps1
.\scripts\build_windows.ps1
```

## 维护建议

新增门禁项时，优先只做两件事：

1. 在 `scripts/ci/run_quality_gates.sh` 或 `run_prerelease_checks.sh` 中新增一个 `run_gate`
2. 确保输出能落到 `artifacts/ci/logs`

真正的 64 / 128 / 256 路媒体压测、长稳 soak、fault injection、CPU/内存/GC 曲线采集，仍建议放在独立压测环境执行，不阻塞普通 PR。


## 基线约束门禁

质量门禁和预发布门禁都必须执行 `baseline_constraints`，校验以下事实已被明确记录：

- 本基线仅适用于安全边界网络模式：`sip<->sip`、`sip<->sip,rtp`、`sip,rtp<->sip,rtp`
- 设计与验证必须显式检查 MTU 与 RTP 包长
- 生产发布承载基线条件已收口到 `docs/secure_boundary_baseline.md`

这项门禁的目标不是替代压测，而是防止文档、脚本、配置再次各说各话。

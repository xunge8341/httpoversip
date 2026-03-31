# httpoversip

当前主干采用**单链真源**：

- 启动入口：`configs/bootstrap.json`
- 领域真源：`gateway/domain/*`
- 运行时真源：`domain.RuntimeConfig`
- hostbuilder：`LoadOptions -> Build -> Runtime.Start/Shutdown`
- gateway：`RuntimeConfigRepository -> ProxyMapping 真源/投影 -> Biz API / Proxy`
- ops：`Telemetry -> livez/readyz/healthz/metrics/status/runtime/rtp/budgets/validation`

## 当前阶段已闭环的链路

- hostbuilder 启动/关闭链
- gateway 查询与代理链
- ops / observability 链
- channel / dataplane / packet pipeline 主链
- RuntimeConfig 热更新链

## 配置布局

- `configs/bootstrap.json`：启动与装配入口，同时声明 RuntimeConfig 热更新参数
- `configs/base/*.json`：基础领域配置
- `configs/profiles/secure_boundary/*.json`：按场景叠加的 profile 配置

## 常用脚本

- Linux/macOS 构建：`./scripts/build.sh`
- PowerShell 构建：`./scripts/build.ps1`
- Linux/macOS 校验：`./scripts/verify.sh`
- PowerShell 校验：`./scripts/verify.ps1`


## 本轮新增

- `transport/budget`：把下载/点流预算真正接到执行层。
- `transport/proxy/tunnel_executor.go`：把 proxy 的 tunnel plan 真正接到 dataplane 执行面。
- `cmd/loadtest` 与 `scripts/validate_capacity.*`：承载验证入口。


## Stage18 执行面健壮化补充

- 控制面假设：安全边界场景下，SIP 双向承载控制面，重复 SIP MESSAGE 视为常态，执行面按 `request_id` 做幂等回放。
- 数据面假设：RTP 继续走 UDP best-effort，可靠性增强优先放在控制面与流整形，而不是依赖 RTCP。
- channel 新增 ACK 批量确认，减少可靠控制帧在高并发边界场景下的确认风暴。
- proxy 新增入站 tunnel 请求执行器，远端 plan 不再停在规划阶段，而是可以落到本地 HTTP 目标并回写响应。

## Stage19 重点收口

- Biz API 与 Ops API 默认走 Bearer Token 边界认证，`/healthz`、`/livez`、`/readyz` 保留最小豁免。
- RTP 现已新增 SIP 会话跟踪服务，可通过 `/api/v1/ops/rtp/sessions` 查看 `INVITE/ACK/BYE/CANCEL` 与 RTP 媒体关联快照。
- 启动期与热更新期会执行 RuntimeConfig guardrails 校验；`secure_boundary` 默认拒绝占位 token。
- 示例配置已把下载/播放预算提升到更贴近承载验证的口径，但这仍不是 256 路承载已验收的证明。

## Baseline version (stage20-merged)

This baseline keeps the stage19 runtime/config/guardrails convergence, and folds back the verified CI gate scripts, FEC encode/repair implementation, SIP reliability header propagation, and API audit middleware from the fix line.

### Recommended checks

```bash
./scripts/verify.sh
./scripts/ci/run_quality_gates.sh
```

On Windows PowerShell:

```powershell
.\scripts\verify.ps1
.\scripts\build_windows.ps1
```

## 安全边界网络模式与包长约束

本仓库的设计与验证基线只针对安全边界网络环境，默认支持：

- `sip -->|<-- sip`
- `sip -->|<-- sip,rtp`
- `sip,rtp -->|<-- sip,rtp`

设计与联调时必须同时检查：

- `configs/bootstrap.json` 中的 `channel.mtu`
- RTP 单包负载是否会触发 IP 分片
- 聚合、压缩、重传是否放大突发字节数
- 设备侧在边界网络中的包长兼容性

生产发布承载基线条件见：`docs/secure_boundary_baseline.md`

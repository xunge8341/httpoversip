# 架构说明

## 真源与装配

系统当前使用以下单链：

`bootstrap.json -> base/profile configs -> domain.RuntimeConfig -> repository -> hostbuilder -> runtime`

## hostbuilder 闭环

`LoadOptions -> Builder.Build -> Runtime.Start -> Biz/Ops API + Dataplane + PacketPipeline -> Runtime.Shutdown`

## gateway 闭环

`RuntimeConfigRepository -> ProxyMapping 真源/投影 -> /proxy/{mapping_id}`

## 运维与可观测闭环

`Telemetry -> component state -> /livez /readyz /healthz /metrics /api/v1/ops/status /api/v1/ops/runtime /api/v1/ops/rtp /api/v1/ops/budgets /api/v1/ops/validation/capacity`

## RuntimeConfig 热更新闭环

`bootstrap polling -> 重新构建 RuntimeConfig -> 校验 -> revision replace -> RTP options apply -> ops/telemetry snapshot`

说明：

- 热更新只替换 `domain.RuntimeConfig`，不偷偷重建整个 Runtime。
- 替换失败时保留旧 revision，失败原因通过 `/api/v1/ops/runtime` 与 Telemetry 暴露。
- RTP 服务会在配置替换成功后更新运行参数。

## 尚未完全闭环的链路

- FEC 已具备基础 encode/repair handler，但仍未形成完整的网络级纠删码策略闭环
- TCP 与 UDP 的可靠性增强未完全对等
- 数据库迁移与持久化链未接入真实执行面


## 本轮承载整改

- channel 可靠性链补入 ACK 控制帧，确认与重传不再是半闭环。
- RTP 在无 RTCP 条件下推进为：解码 -> 乱序/抖动 -> access unit 装配 -> 发布/快照 -> 预算准入。
- proxy 的 tunnel plan 不再停留在规划阶段，而是通过 `GB28181TunnelExecutor` 真正下发到 dataplane。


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


## 安全边界网络设计边界

当前架构基线只面向安全边界网络环境，默认网络模式为：

- `sip -->|<-- sip`
- `sip -->|<-- sip,rtp`
- `sip,rtp -->|<-- sip,rtp`

这意味着：

- 设计评审必须把 SIP 控制面幂等、乱序、重复到达作为常态。
- RTP 路径必须优先控制 MTU、单包负载和突发字节数，避免在边界链路上触发分片放大。
- 所有“承载基线”结论都必须以该网络模式下的实测为准。
- 生产发布承载基线条件统一见 `docs/secure_boundary_baseline.md`。

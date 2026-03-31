# 开发说明

## 启动配置

默认从 `configs/bootstrap.json` 读取配置。

当前启动链已清理环境变量覆写逻辑，统一只走配置文件：

- 默认路径：`configs/bootstrap.json`
- 显式指定：`httpoversip -config <bootstrap.json>`
- 发布/现场脚本应通过 `-config` 或与可执行文件同目录的 `bootstrap.json` 驱动，不再依赖环境变量注入。

### RuntimeConfig 热更新

`configs/bootstrap.json` 中的 `bootstrap.hot_reload` 控制热更新行为：

- `enabled`
- `poll_interval_ms`
- `failure_backoff_ms`

热更新只重建 `domain.RuntimeConfig` 及其派生投影；Biz/Ops API、Dataplane 与 Proxy/Session 对象图不会被偷偷重建。

## 运维接口

- `GET /livez`
- `GET /readyz`
- `GET /healthz`
- `GET /metrics`
- `GET /api/v1/ops/status`
- `GET /api/v1/ops/runtime`
- `GET /api/v1/ops/sessions`
- `GET /api/v1/ops/rtp`
- `GET /api/v1/ops/budgets`
- `GET /api/v1/ops/validation/capacity`

其中 `/api/v1/ops/runtime` 返回当前 `revision`、最近一次热更新状态、来源文件、指纹以及当前生效的 RuntimeConfig。

## 业务接口

- `GET /api/v1/runtime`
- `GET /api/v1/topology`
- `GET /api/v1/resources`
- `GET /api/v1/resources/{resource_code}`
- `GET /api/v1/exposures` 已废弃并返回 410，请改用 `GET /api/v1/proxy/configs` 或 `GET /api/v1/proxy/mappings`
- `GET /api/v1/sessions`
- `GET /api/v1/sessions/device/{device_id}`
- `GET /api/v1/sessions/channel/{transport_id}`
- `GET /api/v1/proxy/mappings`
- `GET /api/v1/proxy/mappings/{mapping_id}`
- `/proxy/{mapping_id}/...`

## 传输整形说明

- channel egress 采用按流公平调度，优先级影响权重，但不再允许单个流长期独占发送面。
- RTP 运行态通过 `/api/v1/ops/rtp` 暴露流快照、乱序/抖动/访问单元等信息。


## 承载验证入口

- Linux/macOS：`./scripts/validate_capacity.sh http://127.0.0.1:18080/healthz`
- PowerShell：`./scripts/validate_capacity.ps1 -Target http://127.0.0.1:18080/healthz`
- 也可以直接：`go run ./cmd/loadtest --target http://127.0.0.1:18080/healthz --requests 512 --concurrency 32`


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

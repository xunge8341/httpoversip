# httpoversip 跨安全边界传输韧性增强（阶段源码落地）

## 本轮约束
- 不改 `mapping_id` 驱动业务骨架。
- 只在 `transport/proxy` 与 `transport/gb28181` 周边补强。
- 允许借鉴 `siptunnel` 的预算/长事务/保活思路，但不把 `httpoversip` 改造成另一套架构。
- 本次交付为**阶段性源码保留包**，重点是把传输韧性主线先落到代码。

## 本轮已落地能力
1. **控制面预算感知**
   - 新增 inline 预算、封装预留、headroom、分段目标等参数。
   - 在 `transport/proxy/resilience.go` 内实现 `recommendedInlineBudgetBytes()` 与 `estimatePreparedEnvelopeBytes()`。
   - 在 `PrepareForward()` 阶段预判本次事务更适合 `inline` 还是 `fragmented`。

2. **长事务判定与 PendingWindow**
   - 对长请求/大响应预测为长事务时，自动写入 `PendingWindowMS`。
   - 入站请求在 `prepareInbound()` 中回收 `PendingWindowMS`，出站响应继续透传。

3. **等待期 Keepalive**
   - 在 `transport/gb28181/tunnel_runtime.go` 中增强 `ExecuteTunnelPlan()`：
     - 建立等待期事务跟踪；
     - 长等待期间定时发送 `TunnelStageKeepalive`；
     - 响应返回后收敛事务状态。

4. **事务级运行态可观测**
   - 新增 `TunnelTransaction` 运行态结构；
   - 记录 request_id、device_id、stage、keepalive_count、status_code、last_error 等；
   - 提供 `SnapshotTunnelTransactions()` 供后续 ops API 接入。

5. **轻量韧性快照**
   - 新增 `ResilienceSnapshot` 与 `SnapshotResilience()`；
   - 统计预判 inline / fragmented / long transaction / wait keepalive。

## 关键修改文件
- `transport/proxy/types.go`
- `transport/proxy/config.go`
- `transport/proxy/service.go`
- `transport/proxy/resilience.go`
- `transport/proxy/tunnel_request_handler.go`
- `transport/gb28181/service.go`
- `transport/gb28181/tunnel_runtime.go`
- `transport/gb28181/transaction_runtime.go`
- `hostbuilder/config.go`
- `hostbuilder/builder.go`
- `configs/bootstrap.json`

## 明确未完成项
- 尚未做编译闭环与联调闭环。
- `SnapshotResilience()` / `SnapshotTunnelTransactions()` 还未接到 ops API。
- 当前 keepalive 为轻量 MESSAGE 控制保活，后续可再按边界类型细化。
- 还未引入真正的补偿重传/FEC 编排，只先把预算、自适应、等待期保活、事务运行态打通。

## 建议下一阶段
1. 接入 ops 观测接口，能在运行中看到 transaction 与 resilience snapshot。
2. 在 `packet_processor` / `rtp` 路径补充丢包缺口感知与收敛日志。
3. 把 `fragment_target_bytes` 真正下沉到 planner 的切片目标，而不是只停留在参数层。
4. 细化边界类型策略：双向受限 / 双端代理 / 单向导入 三套 profile。

# PATCH 20260329 - 代理映射执行即崩专项 Review

## 结论

本次问题至少包含两类独立缺陷：

1. **P0 致命并发缺陷**
   - 发送侧 `transport/channel/ARQWindow` 内部 `items map[uint64]*ARQEntry` 在多 worker 并发 egress 下无锁读写。
   - 代理映射打开后会显著提升可靠控制帧并发度，触发 `fatal error: concurrent map writes`。

2. **P1 长事务控制面硬化不足**
   - `RequestTransferOpen` / `RequestUploadTransferOpen` 属于传输会话元数据协商，不应继承大对象事务的 `fragmented` 响应倾向。
   - 继续携带 `fragmented` 倾向会增加 open 阶段被分片/放大的概率，叠加 UDP MTU 预算后更容易掉包或超时。

## 本次修改

### 1) ARQWindow 全量加锁
- `Remember`
- `MarkSent`
- `AckMany`
- `DueRetransmit`
- `EffectiveTimeout`

目标：消除 `concurrent map writes`，保证 ARQ inflight 状态与 RTT 统计的一致性。

### 2) transfer open 响应强制 inline
- `buildTransferOpenControl()` -> `ResponseMode = inline`
- `buildUploadTransferOpenControl()` -> `ResponseMode = inline`

目标：把 open 阶段固定为“轻量元数据应答”，避免长事务预测策略把 open 阶段也带入 fragmented 路径。

### 3) 补充回归测试
- `TestARQWindowConcurrentAccessDoesNotPanic`
- `TestHandleTransferOpenForcesInlineCompactResponse`

## 风险评估

- ARQWindow 加锁会降低极限并发下的无锁吞吐，但这是正确性优先的必要修复。
- transfer open 改为 inline 仅影响会话建立元数据，不影响后续 chunk/stream 传输语义。

## 后续建议

1. 把 SIP/GB28181 MESSAGE 编码后的**最终线速字节数**纳入 planner 预算，而不是只按控制体估算。
2. 为 egress path 增加并发压测与 `-race` 检查。
3. 对 `mtu_budget` drop 增加按 `request_id / tunnel_stage / mapping_id` 的聚合统计，便于快速定位是 open/chunk/repair 哪个阶段在放大。

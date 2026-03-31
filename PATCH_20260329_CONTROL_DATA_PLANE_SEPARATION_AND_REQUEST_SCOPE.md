# PATCH 2026-03-29 控制/数据面边界整改 + 请求级失败收敛

## 目标
1. 控制面只传控制信息。
2. 数据面只负责传数据。
3. 发送失败是请求级失败，不是 runtime 级死亡。

## 本次整改结论
- `RequestUploadTransferChunk` 不再被当作“纯控制管理阶段”。
  - 请求包在 wire 上保留有效 payload。
  - transfer 元信息仍通过提升头传输，ACK 仍走 SIP `200 OK` 内联返回。
- `RequestTransferOpen/Close`、`RequestUploadTransferOpen/Close` 继续走控制面 compact 路径。
  - 这些阶段只传 stage / request_id / 状态码 / transfer 会话元信息。
  - 不携带 body，不下发额外 MESSAGE 响应。
- `mtu_budget` 命中时继续按 soft send error 处理。
  - 仅当前请求被 drop。
  - send batch 中剩余请求继续发送，runtime 不升级为致命错误。

## 代码面整改点
- 新增阶段分类：
  - `isControlOnlyTransferStage()`：只允许纯控制阶段进入 compact wire 路径。
  - `isTransferManagementRequestStage()`：保留“inline ACK eligible”语义，用于 SIP 响应内联 ACK 收敛。
- `BuildTunnelPacket()`：
  - 仅 pure-control stage 抑制 payload。
  - upload chunk 重新保留实体数据。
- `compactControlForWire()` / `decorateCompactControlRequestHeaders()`：
  - 仅 pure-control stage 执行紧凑化。
- `tunnelCallID()`：
  - 仅 pure-control stage 使用短生命周期 call-id 前缀。

## 新增验证
- `transport/gb28181/upload_chunk_wire_test.go`
- `transport/io_runtime_request_scope_test.go`
- 复跑原有 transfer / inline ack / proxy 关键回归集。

## 风险说明
- 本次整改未引入新的全局锁。
- 未改变下载 open/close 的 inline ACK 收敛路径。
- 未改变 upload close 最终业务响应仍可走正常 planner 的现有设计。

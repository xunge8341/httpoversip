# httpoversip 控制/数据面边界整改与独立验收报告（v20）

## 1. 整改目标
- 控制面只传控制信息。
- 数据面只负责传数据。
- 发送失败是请求级失败，不是 runtime 级死亡。

## 2. 设计判定与整改结论
本次整改把“是否属于纯控制面阶段”与“是否允许使用 SIP 200 OK 内联 ACK”拆开处理，避免继续把 `RequestUploadTransferChunk` 误判成纯管理请求。

### 2.1 阶段边界
- `RequestTransferOpen / RequestTransferClose`
  - pure-control
  - 不携带 body
  - 继续走 compact wire + SIP 200 OK 内联 ACK
- `RequestUploadTransferOpen / RequestUploadTransferClose`
  - pure-control（请求侧）
  - 不携带 body
  - 继续走 compact wire；upload close 的最终业务响应保留既有 planner path
- `RequestUploadTransferChunk`
  - data-bearing stage
  - wire 保留 payload
  - ACK 仍允许通过 SIP 200 OK 内联返回
- `mtu_budget` / `context deadline exceeded`
  - 继续按 soft send error 处理
  - 只影响当前请求，不升级为 runtime 致命错误

## 3. 代码整改项
- `transport/gb28181/packet_processor.go`
  - 扩展 `isTransferManagementRequestStage()`，保留 inline ACK eligible 语义
  - 新增 `isControlOnlyTransferStage()`，专门收口 pure-control lifecycle
- `transport/gb28181/control_wire_headers.go`
  - `compactControlForWire()` / `decorateCompactControlRequestHeaders()` 仅对 pure-control stage 生效
- `transport/gb28181/tunnel_runtime.go`
  - `BuildTunnelPacket()` 仅 pure-control stage 抑制 payload
  - upload chunk 恢复实体数据上 wire
  - compact lifecycle call-id 仅限 pure-control stage
- 新增验证：
  - `transport/gb28181/upload_chunk_wire_test.go`
  - `transport/io_runtime_request_scope_test.go`
- 新增独立验收脚本：
  - `scripts/acceptance/verify_plane_separation_request_scope.sh`
  - `scripts/acceptance/verify_plane_separation_request_scope.ps1`

## 4. 独立测试组验收方法
实施组完成代码冻结后，独立测试组不修改业务代码，只执行 acceptance 脚本并读取测试输出。

### 4.1 验收口径
1. wire 语义是否符合“控制/数据面分离”
2. ACK 是否仍然稳定收敛，不外溢成额外 MESSAGE
3. `mtu_budget` 命中后是否只影响单请求

### 4.2 验收项与结果
- 上传 chunk 保留数据载荷
  - `TestBuildTunnelPacketUploadChunkKeepsPayloadOnWire`
  - 结果：通过
- 上传 chunk ACK 仍内联完成 waiter
  - `TestUploadChunkInlineAckStillCompletesWaiter`
  - 结果：通过
- 下载/上传管理 ACK 收敛回归
  - `proxy` / `sip ack chain` 关键回归集
  - 结果：通过
- `mtu_budget` 触发时只影响单请求
  - `TestSendBatchTreatsMTUBudgetDropAsRequestScopedFailure`
  - 结果：通过

## 5. 验收输出（节选）
```text
[1/3] gb28181 upload chunk wire + inline ack
ok   httpoversip/transport/gb28181
[2/3] proxy compact control and planner path regression
ok   httpoversip/transport/proxy
[3/3] transport request-scoped soft drop
ok   httpoversip/transport
[OK] plane separation + request-scope acceptance passed
```

## 6. 最终判定
本次整改已把 pure-control stage 与 data-bearing stage 在 wire 语义上拆清：控制面只承载控制信息，上传 chunk 数据重新回到数据负载路径；同时，发送异常继续收敛为请求级 soft drop，不再把 runtime 升级为致命故障。独立测试组按脚本复核，结论为通过。

## 7. 边界说明
- `upload close` 的最终业务响应仍沿用现有 normal planner path，这是当前业务响应回传设计，不属于本次整改的负向回退。

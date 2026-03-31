# HTTP over SIP 跨边界传输韧性增强（阶段二）

本轮继续在不改变 `mapping_id` 路由骨架的前提下推进，重点补了“可靠性补偿层骨架”，仍以**阶段性源码可交付**为目标，不以测试/编译全部通过作为阻塞条件。

## 本轮新增内容

### 1. 分片缺口识别
- `transport/gb28181/fragment_store.go`
- 为分片重组状态增加：
  - 缺失分片识别
  - 重复分片统计
  - 组装快照导出
  - `FragmentMissingError`

### 2. Repair Hint 反馈骨架
- `transport/gb28181/reliability.go`
- 新增阶段：
  - `RequestRepairHint`
  - `ResponseRepairHint`
- 使用 `DeviceControl.Headers` 传递缺失分片索引，不改原有主结构。

### 3. 请求侧有限补偿闭环
- `transport/gb28181/tunnel_runtime.go`
- 当发送端在等待响应期间收到 `RequestRepairHint`：
  - 从原始 `FragmentPlan.Chunks` 中选择缺失片重发
  - 重发后补发一次 commit
- 这是**有限补偿**，没有改动 `mapping_id` / 路由执行模型。

### 4. 事务级修复观测
- `transport/gb28181/transaction_runtime.go`
- 事务记录新增：
  - `repair_hint_count`
  - `repair_resend_count`
  - `last_missing_chunks`

### 5. OPS 观测接口增强
- `hostbuilder/ops_api.go`
- 新增接口：
  - `/api/v1/ops/proxy/resilience`
  - `/api/v1/ops/tunnel/transactions`
  - `/api/v1/ops/tunnel/reliability`
  - `/api/v1/ops/tunnel/fragments`
- `/metrics` 增加 tunnel reliability 相关指标输出。

## 当前边界

### 已形成的能力
- 控制面预算感知
- 长事务等待保活
- 分片重组与事务跟踪
- 缺口识别
- `RequestRepairHint` 驱动的请求片有限补发
- 可靠性与运维可观测快照

### 仍保留为后续阶段
- 自动化 `ResponseRepairHint` 响应侧补发闭环
- 双向受限边界下更强的重试窗口治理
- FEC 真正编码/解码实现（当前先保留观测与扩展位）
- 更完整的对端能力协商

## 说明

本轮仍然遵循你的要求：
- 不破坏现有 `httpoversip` 架构
- 可以借鉴 `siptunnel` 的韧性思路，但不直接改造成另一套系统
- 即使未全量编译联调，也优先输出阶段性源码保留

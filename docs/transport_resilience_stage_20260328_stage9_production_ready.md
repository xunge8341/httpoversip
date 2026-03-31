# HTTP over SIP 传输层韧性增强阶段九（生产就绪推进）

本轮围绕用户明确点名的三项短板，继续在 **不破坏 httpoversip 原有架构**、**保留 mapping_id 主骨架**、**持续输出阶段源码** 的约束下，把传输层韧性往更接近工业生产上线的状态推进。

## 一、本轮完成项

### 1. FEC 从“元数据预留”推进到“真实 parity 分片 + 恢复”

此前系统只有：
- `FEC-Enabled / FEC-Data-Shards / FEC-Parity-Shards / FEC-Protected-Chunks` 这些计划级元数据
- 但没有真正把 parity shard 编码、发送、恢复接入 GB28181 分片闭环

本轮已完成：
- `applyFECHeaders()` 在生成 fragmented plan 时，不仅标注 FEC 头，还会调用 `buildFECParityControls()` 追加 parity 控制片
- parity 分片通过 `FEC-Role=parity / FEC-Group / FEC-Replica` 标识进入既有 `RequestFragmentChunk / ResponseChunk` 发送链
- `FragmentStore.MergeParityChunk()` 开始接收 parity 分片
- `RequestFragmentState.recoverMissingWithFEC()` 在 finalize 前尝试使用 parity 自动恢复缺失数据分片
- 当前落地的是 **xor-stripe** 策略：
  - 一个 stripe 内允许在有 parity 的情况下恢复 **单个缺失 data chunk**
  - 多个 parity shard 以冗余副本方式发送，提升 parity 自身到达概率

### 2. RepairHint 从“有限重发”推进到“多轮窗口 + 自适应预算 + 失败分类”

此前只有：
- 缺口识别
- `RequestRepairHint / ResponseRepairHint`
- 有限重发 / replay 上限

本轮已完成：
- `ServiceConfig` 新增：
  - `RepairMaxRoundsPerTxn`
  - `RepairAdaptiveBudget`
  - `RepairRoundBackoff`
- `allowRepairHint()` 改为同时考虑：
  - 最大 round 数
  - 长事务额外 hint 预算
  - suppressed replay 场景额外 hint 预算
- `TunnelTransaction` 新增：
  - `repair_round_count`
  - `repair_failure_class`
- `classifyRepairFailure()` 对典型失败进行分类：
  - `missing_chunks`
  - `quota_exceeded`
  - `chunk_conflict`
  - `decode_failed`
- reliability metrics 新增：
  - `repair_round_limit_total`
  - `repair_failure_missing_total`
  - `repair_failure_quota_total`
  - `repair_failure_conflict_total`
  - `repair_failure_decode_total`

### 3. 运行态持久化：fragment / response plan / reverse runtime 可重启恢复

此前这些运行态都只在内存里：
- fragment 组装态
- response plan
- repair plan
- reverse intent / pending / result
- tunnel transactions

本轮已完成：
- 新增 `runtime_state.go`
- `ServiceConfig` 新增 `RuntimeStatePath`
- `NewService()` 启动时会自动 `loadRuntimeState()`
- 状态变更后触发 `persistRuntimeState()`，通过临时文件 + rename 原子落盘
- 持久化内容覆盖：
  - `Fragments`
  - `ResponsePlans`
  - `RepairPlans`
  - `RemoteCatalog`
  - `ReverseIntents`
  - `PendingReverse`
  - `ReverseResults`
  - `Transactions`
  - `Reliability`
- `hostbuilder` 已默认把状态文件落到：
  - `<bootstrap_dir>/runtime/gb28181_runtime_state.json`

这意味着：
- 分片组装过程中重启后，**可以继续接着组装**
- reverse pending / result / response plan 在重启后**不会完全丢失**

## 二、本轮新增测试

新增并通过：
- `TestHandleInboundControlRecoversMissingDataWithFEC`
- `TestRuntimeStateRestoresReverseAndFragmentState`
- `TestAllowRepairHintUsesAdaptiveBudgetAndRoundLimit`

同时保留并继续通过既有：
- reverse invite / reverse lifecycle / resilience limits / packet processor 等测试

## 三、编译与测试结果

已通过：
- `go test -run '^$' -p=1 ./gateway/api ./hostbuilder ./transport/gb28181 ./transport/proxy ./gateway/repository`
- `go test -p=1 ./transport/gb28181 ./transport/proxy ./hostbuilder ./gateway/repository`

## 四、与“工业生产上线就绪”相比，仍需明确说明的边界

本轮已经明显推进，但仍需诚实说明以下边界：

### 1. FEC 已可用，但当前是 xor-stripe 单缺失恢复，不是完整 Reed-Solomon
- 已经能覆盖受限边界下最常见的“单片丢失、反馈慢”的场景
- 但若要追求更高等级生产能力，后续建议继续升级为真正的多 parity shard 编码/恢复策略

### 2. 持久化目前是单节点本地原子文件
- 对单实例网关已经足够把“重启即丢态”这个问题解决掉
- 若后续要上多实例 / 主备切换 / 容灾，需要再演进到外部状态存储

### 3. Repair 调参已经进入自适应，但还不是基于链路质量闭环的全自动控制
- 目前是事务态自适应预算 + 轮次限制
- 还没有做到根据持续丢包率 / 时延抖动 / 边界类型动态切换参数模板

## 五、建议的下一轮（若继续）

1. 把 xor-stripe FEC 继续升级为更强的多 parity shard 恢复能力
2. 为 reverse result 增加显式查询/确认 API，形成更清晰的异步业务闭环
3. 将 runtime state 从本地文件演进到可切换的外部存储后端

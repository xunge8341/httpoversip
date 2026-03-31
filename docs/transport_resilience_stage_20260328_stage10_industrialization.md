# HTTP over SIP 传输韧性增强阶段10说明（工业生产就绪推进）

本轮围绕用户明确指出的 B / C 两大未完成域继续落代码，并以“能编译、能测试、能运维”为前提推进。

## 一、本轮已完成的工程化收口

### 1. reverse only-inbound 结果查询模型落地
- 为 `reverse_notify` 增加异步查询模型，不再只有裸 `202 accepted`
- 返回头新增：
  - `X-Async-Operation-ID`
  - `Location: /api/v1/reverse/operations/{request_id}`
  - `Retry-After`
- 新增业务查询接口：
  - `GET /api/v1/reverse/operations/{id}`
- 查询结果会联合：
  - `ReverseProxyIntent`
  - `PendingReverseRequest`
  - `ReverseProxyResult`

### 2. reverse 强幂等治理落地
- `request_id` 生成开始优先使用：
  - `X-Idempotency-Key`
  - `X-Request-ID`
  - `X-Correlation-ID`
- 新增 `PendingReverseRequest.RequestDigest`
- 新增 `StorePendingReverseRequestIdempotent()`：
  - 相同 `request_id + digest` -> 视为重复请求，复用既有运行态
  - 相同 `request_id` 但不同 digest -> 视为幂等冲突，返回 `409 conflict`
- `RecordReverseProxyResult()` 对重复结果做幂等合并

### 3. catalog 自动生成正式映射
- `RemoteCatalogResource` 不再仅投影为只读 disabled 视图
- 运行时仓现在会自动生成 enabled mapping：
  - `mapping_id = catalog.<resource_code>`
  - `tunnel_target_mapping_id = resource.<resource_code>`
- 若目录资源方法集为 `POST` only，则自动采用：
  - `request_strategy = reverse_notify`
- 这样上级收到目录后，已经可以直接形成“正式可执行”的 mapping 视图，而不只是只读观察项

### 4. Tunnel 目标映射解耦
- `Mapping` 新增 `TunnelTargetMappingID`
- 发送 tunnel request 时不再默认把 `mapping_id` 当远端执行标识
- 上级的 `catalog.<resource_code>` 可映射到下级真正可执行的：
  - `resource.<resource_code>`
- 保持 `mapping_id` 为业务入口主键不变，但允许 tunnel 执行目标与入口映射 ID 解耦

### 5. 自适应治理与运维联动
- 新增 `EffectiveResiliencePolicy`
- 新增 `ResilienceGovernanceSnapshot`
- 已把治理策略接入以下关键决策：
  - `allowRepairHint()`
  - `limitReplayControls()`
  - `limitRepairChunkIndexes()`
  - `PullPendingReverseRequest()`
  - `annotatePlanResilience()`
- 当前按累计弱网指标自适应调整：
  - Repair hint 上限
  - replay chunk 上限
  - repair round 上限
  - reverse pull 上限
  - FEC 启用策略

### 6. 治理接口与 trace 收口
- 新增 OPS 接口：
  - `GET /api/v1/ops/governance/resilience`
  - `GET /api/v1/ops/trace/{id}`
- `FindTraceBundle()` 已能聚合：
  - reverse operation
  - tunnel transaction
  - response plan 是否缓存
  - repair plan 是否待发
  - remote catalog 资源
  - 当前 effective policy / governance severity

### 7. 告警阈值与自动降级联动
- Runtime 已新增 `runResilienceGovernanceMonitor()`
- 周期性读取治理快照，并将 `gb28181-service` 组件状态自动同步到 telemetry：
  - 正常 -> `ready`
  - warning/critical -> `degraded`
- `/readyz` 与 `/healthz` 体系可感知治理结果

### 8. reverse 过期清理细化
- 修复了 `pendingReverse` 同时按 `request_id` / `intent_id` 双 key 存储时，TTL 清理只删一份的问题
- 现在过期时会同步清理 alias key，避免假残留

## 二、本轮关键代码文件

### reverse / 幂等 / 查询
- `transport/proxy/service.go`
- `transport/proxy/tunnel_executor.go`
- `gateway/api/server.go`
- `transport/gb28181/service.go`
- `transport/gb28181/types.go`

### catalog 正式映射 / tunnel target 解耦
- `transport/proxy/mapping.go`
- `gateway/repository/proxy_mapping_runtime.go`

### 自适应治理 / trace / ops
- `hostbuilder/ops_api.go`
- `hostbuilder/runtime.go`
- `hostbuilder/builder.go`

## 三、本轮新增测试
- `transport/gb28181/production_governance_test.go`
- `gateway/api/reverse_operation_test.go`
- `gateway/repository/proxy_mapping_catalog_autogen_test.go`

并同步修正既有测试：
- `transport/proxy/service_reverse_notify_test.go`
- `gateway/repository/proxy_mapping_runtime_test.go`

## 四、已通过的编译/测试

### 编译通过
```bash
go test -run '^$' -p=1 ./transport/gb28181 ./transport/proxy ./gateway/repository ./gateway/api ./hostbuilder
```

### 测试通过
```bash
go test -p=1 ./transport/gb28181 ./transport/proxy ./gateway/repository ./gateway/api ./hostbuilder
```

## 五、距“工业生产上线就绪”仍剩的关键边界项

### 1. 运行态持久化仍是单机本地文件
- 已解决“重启即丢态”
- 但还未抽象成：
  - 外部 KV / DB 后端
  - 多实例共享
  - 主备切换一致性

### 2. 自适应治理仍是规则驱动，不是实时链路反馈闭环
- 目前依据累计 reliability snapshot 和 backlog 做策略修正
- 还没有直接接入：
  - RTT
  - 丢包率滑窗
  - jitter
  - 实时链路质量评分

### 3. 告警输出已接 telemetry，但还未接外部告警通道
- 现在能在：
  - `/readyz`
  - `/healthz`
  - `/api/v1/ops/governance/resilience`
  - `/metrics`
  看到治理与降级状态
- 但还没有：
  - webhook / Prometheus Alertmanager / 短信等外部通知器

### 4. catalog 自动正式映射当前仍是“运行时自动投影”
- 已满足“收到目录后自动形成正式 mapping 视图”
- 但还不是：
  - 持久配置回写
  - 运维审批确认
  - 生命周期管理（人工冻结/封禁/准入）

## 六、结论
本轮之后，reverse only-inbound 链路已经从“技术可跑”推进到“工程可运维”：
- 有异步结果查询
- 有强幂等冲突治理
- 有 catalog 自动正式映射
- 有自适应治理快照
- 有 trace 聚合检索
- 有 telemetry 降级联动

已经明显更接近工业生产上线要求。

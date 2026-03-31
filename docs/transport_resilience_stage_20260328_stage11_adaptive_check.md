# HTTP over SIP 传输层韧性增强阶段 11（实时自适应 + 工业上线前检查）

## 本轮代码落地重点

### 1. 更强的实时链路自适应
本轮不再只看累计计数，而是增加了最近窗口（adaptive window）视角，对以下指标做实时观测：

- 最近窗口分片缺口增量
- 最近窗口缺失 chunk 增量
- 最近窗口 repair failure 增量
- 最近窗口 replay suppressed 增量
- 最近窗口 reverse pending 峰值
- 最近窗口 active transaction 峰值

在 `transport/gb28181/service.go` 中，`effectiveResiliencePolicy()` 已改为通过 `evaluateGovernance()` 统一产出，策略既考虑：

- **近期窗口增量**
- **累计可靠性计数**
- **当前 backlog / active transaction**

并开始动态调节：

- `MaxHintsPerTxn`
- `MaxReplayChunksPerTxn`
- `MaxRoundsPerTxn`
- `ReverseMaxPullsPerRequest`
- `FECEnabled`
- `TargetRawChunkBytes`
- `InlineMessageBudgetBytes`

也就是说，现在弱网下不仅会“多补偿”，还会**主动缩小分片尺寸、收缩 inline 预算、提升 FEC 保护概率**。

### 2. 动态分片计划
`PlanRequest()` / `PlanResponse()` 不再固定使用单一 planner，而是会基于当前 effective policy 动态选择 planner 配置：

- 弱网时更小的 `TargetRawChunkBytes`
- 更保守的 inline 消息预算

这一步直接作用于：

- 大文件传输
- 超大请求体
- 超大响应体
- 丢包/抖动场景下的跨边界稳定性

### 3. 工业上线前大检查代码化
新增：

- `hostbuilder/production_check.go`
- `GET /api/v1/ops/checkup/production`

检查维度覆盖：

- 装配态（assembly）
- 运行态（runtime）
- 生命周期管理（lifecycle）
- 会话管理（session_management）
- 大文件/超大体（large_transfer）
- 配置项（configuration）
- 映射链路（mapping_chain）
- 性能热点（performance）

返回的是结构化 `ProductionReadinessReport`，不是散乱字符串，方便后续接前端/运维流程。

---

## 本轮新增测试

### transport/gb28181
- `TestAdaptivePolicyShrinksChunkBudgetUnderWeakNetwork`
- `TestSnapshotResilienceGovernanceCarriesAdaptiveWindow`

### hostbuilder
- `TestBuildProductionReadinessReport`

---

## 本轮编译与测试

编译通过：

```bash
go test -run '^$' -p=1 ./transport/gb28181 ./transport/proxy ./gateway/repository ./gateway/api ./hostbuilder
```

测试通过：

```bash
go test -p=1 ./transport/gb28181 ./transport/proxy ./gateway/repository ./gateway/api ./hostbuilder
```

---

## 工业生产上线前大检查结论（基于当前源码状态）

### 一、闭环完整性检查

#### 1. 装配态
**结论：主链闭环已完整。**

已具备：

- bootstrap -> runtime config -> guardrails 校验 -> repository -> hostbuilder 装配 -> runtime 启停
- Biz API / Ops API / GB28181 / Proxy / RTP 组件装配衔接完整
- runtime state 已支持本地文件持久化恢复

#### 2. 运行态
**结论：主运行态链路基本顺畅。**

已具备：

- reverse notify -> intent -> auto invite pull -> pending request replay -> upstream execute -> response/result 收敛
- fragment / response plan / reverse runtime 都可落盘恢复
- ops / trace / governance 已可观测

#### 3. 生命周期管理
**结论：核心生命周期已闭环。**

已具备：

- maintenance loop
- TTL prune
- pending / result / intent 过期收敛
- response waiter / repair plan / fragment store 维护

#### 4. 会话管理
**结论：SIP/GB28181 主会话链存在，Catalog 订阅链存在。**

已具备：

- REGISTER / KEEPALIVE / SUBSCRIBE / INVITE / MESSAGE 主要链路
- peer state / session registry / catalog subscription snapshot

#### 5. 大文件 / 超大请求体 / 超大响应体
**结论：已具备过程化闭环，但默认 ceiling 仍需关注。**

已具备：

- inline -> fragmented -> keepalive -> repair -> FEC -> reverse lifecycle
- request/response plan 分片
- repair hint 多轮补偿
- FEC parity/recover（当前为 xor-stripe 单缺失恢复）

**注意：**
默认 `Fragmentation.MaxBodyBytes=2MB`、`MaxChunks=128`、`TargetRawChunkBytes=640`，工程上已经能跑，但对于更大体量的生产流量，需要按场景调大上限并做专项压测。

#### 6. 配置项
**结论：配置链已可读、可校验、可热更。**

已具备：

- resources / proxy_mappings / exposures 兼容读取
- runtime validation
- runtime config reload
- fingerprint / source_files 可追踪

#### 7. 映射链路
**结论：mapping 主骨架完整。**

已具备：

- `mapping_id` 驱动主链未破坏
- `resource.<code>` 与显式 proxy mapping 共存
- `catalog.<resource_code>` 可投影
- `TunnelTargetMappingID` 已解决“入口 mapping”和“远端执行目标”解耦

---

### 二、性能卡点检查

#### 已识别的主要热点

1. **本地文件持久化 I/O**
   - 当前 runtime state 为单机本地文件原子写
   - 工业上线可先用，但高频更新时要关注磁盘 IOPS 和 fsync 抖动

2. **大体量默认 ceiling 仍偏保守**
   - 默认 2MB body ceiling 适合先上线，但对真正的大日志/大图片/大文件仍偏紧
   - 上线前要结合业务场景调大：
     - `Fragmentation.MaxBodyBytes`
     - `MaxChunks`
     - 映射级 `MaxRequestBodyBytes / MaxResponseBodyBytes`

3. **Adaptive policy 仍是规则驱动**
   - 已经从固定阈值升级到“最近窗口 + 累计计数 + backlog”联动
   - 但还不是直接基于 RTT / jitter / loss rate 的模型化调参

4. **FEC 已进入闭环，但恢复能力还不是最高形态**
   - 当前是 xor-stripe 单缺失恢复
   - 若上线环境丢包更重，后续还要升级更强编码策略

---

## 当前判断

### 可以认为已达到的状态
- **不是实验性骨架**
- **不是只能讨论的设计稿**
- **已经具备工业上线前联调 / 压测 / 试运行的代码基础**

### 还不能夸口完全结束的点
- 超大体量场景的生产阈值仍需按现场业务量做定标
- 本地文件持久化适合单机先上线，但不是多实例共享状态方案
- 自适应策略还可继续向真实链路质量建模升级

## 建议的上线前最后动作
1. 用现场目标 payload 做一轮 **大请求/大响应/大文件容量压测**
2. 对 `Fragmentation.MaxBodyBytes / MaxChunks / mapping body limits` 做一次场景化定标
3. 用 `/api/v1/ops/checkup/production` 作为上线前 checklist 固化到验证流程

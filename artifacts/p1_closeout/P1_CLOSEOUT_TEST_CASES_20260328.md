# P1 测试用例（独立测试组）

## 设计原则

- 既覆盖 happy path，也覆盖阻塞、取消、断连、超时、关闭后访问等失败路径。
- 每个用例都要对应真实源码调用链，避免“测试桩覆盖率很高，但生产主链没接上”。
- 自动化用例用于回归，人工/现场用例用于最终容量 gate。

## 自动化用例

| 用例 ID | 卡片 | 类型 | 目标 | 关键断言 | 证据 |
|---|---|---|---|---|---|
| TC-P1-01-UT-001 | P1-01 | 单元 | per-transfer window 生效 | 同一 transfer 第二次 reserve 超时阻塞 | `transport/budget/manager_test.go:40-60` |
| TC-P1-01-UT-002 | P1-01 | 单元 | per-device total window 生效 | 同设备第三条 transfer reserve 超时阻塞 | `transport/budget/manager_test.go:62-93` |
| TC-P1-01-UT-003 | P1-01 | 单元 | category rate shaping 可取消 | 第二次 shape 在 deadline 内返回 `context deadline exceeded` | `transport/budget/manager_test.go:95-105` |
| TC-P1-01-IT-001 | P1-01 | 集成/回归 | transfer chunk 热路径已接入 window/ack/backlog | chunk 拉取前调用 shape/reserve，传输后推进 ack 与释放 backlog | `transport/proxy/range_stream.go:143-186` + `transport/proxy/transfer_session.go:174-199` |
| TC-P1-02-UT-001 | P1-02 | 单元 | abort reason 分类正确 | `broken pipe` -> `downstream_disconnect` | `transport/proxy/transfer_runtime_test.go:198-199` |
| TC-P1-02-UT-002 | P1-02 | 单元 | client cancel 能 cancel transfer context | `abort()` 后 transfer context 结束 | `transport/proxy/transfer_runtime_test.go:139-193` |
| TC-P1-02-IT-001 | P1-02 | 集成/回归 | transfer session 生命周期不回归 | open/chunk/close/after-close 全链路正确 | `transport/proxy/range_stream_test.go:140-176` |
| TC-P1-03-UT-001 | P1-03 | 单元 | revision 变化后 cache 刷新 | `resource.R1` 消失，`resource.R2` 可见 | `gateway/repository/proxy_mapping_runtime_test.go:65-107` |
| TC-P1-04-UT-001 | P1-04 | 单元 | video metrics 正确累计 | abort/seek/stall/first-byte/bytes 进入 snapshot | `transport/proxy/transfer_runtime_test.go:139-193` |
| TC-CFG-UT-001 | 默认配置 | 单元 | field/release/runthrough 三套模板真实可加载 | `LoadOptionsFromPath` 读出指定 listen/remote/peer/target | `hostbuilder/field_config_defaults_test.go:8-135` |

## 人工 / 现场验收用例

| 用例 ID | 卡片 | 场景 | 步骤 | 验收标准 |
|---|---|---|---|---|
| TC-P1-01-FT-001 | P1-01 | 100 路下载并发 + 1 路慢客户端 | 构造 99 路正常下载 + 1 路限速极低客户端，持续 5~10 分钟 | 全局吞吐不被单慢客户端拖垮；backlog 有上限；无无限增长 |
| TC-P1-01-FT-002 | P1-01 | 100 路播放 seek 抖动 | 并发播放器随机 seek | seek 后恢复时间可观测；`range_seek_total` 增长；无 backlog 失控 |
| TC-P1-02-FT-001 | P1-02 | 浏览器中断下载 | 启动大文件下载后立刻断开客户端 | transfer 在短时间内释放；日志含 cancel/abort reason |
| TC-P1-02-FT-002 | P1-02 | 上游 origin 超时 | 模拟 origin header/body 长时间不返回 | transfer 触发 timeout abort；不残留长时间 tunnel 搬运 |
| TC-P1-02-FT-003 | P1-02 | 下游写断开 | 播放中主动关闭播放器或断网 | 记录 `downstream_disconnect`；transfer 被快速回收 |
| TC-P1-03-FT-001 | P1-03 | config 热更新映射切换 | 在线替换 `R1 -> R2` | 热更新后查询命中最新 mapping；无整表重建导致的尖峰 |
| TC-P1-04-FT-001 | P1-04 | 视频播放观测 | 连续播放 + seek + 断流重连 | `/api/v1/ops/proxy/transfers` 能看出 first-byte、seek、abort、stall |
| TC-CFG-FT-001 | 默认配置 | 上下级实机场景启动 | 用 field/release/runthrough 三套模板分别启动 | SIP/RTP/映射端口、peer 与 target 地址均符合预期 |

## 反假专项检查点

1. **检查调用链**：确认 `streamRemoteTransferChunks(...)` 真调用 `shapeTransfer(...)` 和 `reserveTransferWindow(...)`。
2. **检查上下文**：确认 `bindPreparedContext(...)` 被 Forward 和 Tunnel handler 真实使用。
3. **检查数据来源**：确认 ops transfer 指标来自 `transferRuntime.snapshot()`，不是硬编码常量。
4. **检查缓存命中**：确认 `GetMapping(...)` 直接走 `cache.index`，而非每次重建。
5. **检查配置加载**：确认使用 `LoadOptionsFromPath(...)` 而不是仅仅比对 JSON 文本。
6. **检查回归**：任何新增协议头或控制字段都不得破坏现有 transfer 生命周期测试。

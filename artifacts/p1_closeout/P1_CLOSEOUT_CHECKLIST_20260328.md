# P1 收口 Checklist（独立测试组维护）

> 说明：本 Checklist 不是“测试用例勾选表”，而是**源码落地、调用链生效、回归不破坏、配置可加载、交付可复现**的联合门禁表。凡证据不足者，一律不得放行。

## A. 交付物完整性

| 项 | 状态 | 结论 | 证据 |
|---|---|---|---|
| 源码包已冻结 | PASS | 已生成最终源码包 | `p1_closeout_source_package.zip` |
| 差异包已生成 | PASS | 已生成 patch + changed files 差异包 | `p1_closeout_diff_package.zip` |
| 验收报告已输出 | PASS | 已输出源码级验收结论 | `P1_CLOSEOUT_ACCEPTANCE_REPORT_20260328.md` |
| Checklist 已维护 | PASS | 本文件即为独立测试组门禁表 | 本文件 |
| 测试用例已输出 | PASS | 已输出按卡片/反假导向的测试用例 | `P1_CLOSEOUT_TEST_CASES_20260328.md` |
| 证据日志已归档 | PASS | 全量与定向测试输出已归档 | `evidence/go_test_all.txt`, `evidence/targeted_tests.txt` |

## B. P1-01 窗口控制与速率整形

| 项 | 状态 | 结论 | 证据 |
|---|---|---|---|
| per-transfer window 存在 | PASS | `ReserveTransferWindow` 对 transfer 粒度限额阻塞 | `transport/budget/manager.go:184-230` |
| per-device total window 存在 | PASS | 同设备总窗口累计，超额阻塞 | `transport/budget/manager.go:198-220, 258-283` |
| per-category rate shaping 存在 | PASS | `ShapeTransfer` 按类别累计 next-allow 时间 | `transport/budget/manager.go:154-181` |
| receiver-driven ack 落地 | PASS | chunk 请求携带 ack offset，发送后推进 ack | `transport/proxy/range_stream.go:143-180`, `transport/proxy/transfer_protocol.go:135-151` |
| slow-consumer backlog 有上限与可见性 | PASS | backlog reserve/release 进入 transfer runtime | `transport/proxy/range_stream.go:154-186`, `transport/proxy/transfer_session.go:174-199, 333-349` |
| 只改测试未改热路径的风险已排除 | PASS | 热路径 `streamRemoteTransferChunks` 已调用 shape + reserve | `transport/proxy/range_stream.go:145-157` |
| 单元测试覆盖 | PASS | transfer/device window、shape cancel 均有自动化测试 | `transport/budget/manager_test.go:40-105` |

## C. P1-02 取消、超时、断连传播链

| 项 | 状态 | 结论 | 证据 |
|---|---|---|---|
| client cancel 能向下传播 | PASS | response body close 触发 abort/cancel | `transport/proxy/transfer_runtime_helpers.go:13-43`, `transport/proxy/range_stream.go:106-113` |
| request timeout 真正绑定执行 context | PASS | `bindPreparedContext` 将 `RequestTimeout` 绑定到执行上下文 | `transport/proxy/transfer_runtime_helpers.go:85-93`, `transport/proxy/service.go:152-174`, `transport/proxy/tunnel_request_handler.go:94-116,154-155,438-439` |
| upstream cancel / downstream disconnect 有分类 | PASS | abort reason 分类为 `client_cancel` / `timeout_abort` / `downstream_disconnect` | `transport/proxy/transfer_session.go:259-374` |
| tunnel/transfer 能 best-effort close | PASS | transfer 结束后执行 remote close | `transport/proxy/transfer_runtime_helpers.go:76-83`, `transport/proxy/range_stream.go:98-105` |
| biz-api 可记录取消原因 | PASS | 写响应失败时记录 `cancel_reason` | `gateway/api/server.go:303-309` |
| 只对黑盒用例做假实现风险已排除 | PASS | 取消逻辑挂在 runtime + context + response body close 主链，不是测试桩旁路 | 同上源码链路 |
| 自动化回归 | PASS | abort/video metrics 与生命周期回归测试通过 | `transport/proxy/transfer_runtime_test.go:139-199`, `transport/proxy/range_stream_test.go:140-176` |

## D. P1-03 mapping 索引缓存

| 项 | 状态 | 结论 | 证据 |
|---|---|---|---|
| revision-based cache 存在 | PASS | `ensureCache` 先比 revision，再按需 rebuild | `gateway/repository/proxy_mapping_runtime.go:65-90` |
| mapping_id -> mapping O(1) | PASS | `index map[string]Mapping` 直取 | `gateway/repository/proxy_mapping_runtime.go:24-28, 53-62, 129-136` |
| config 更新后增量/按 revision 刷新 | PASS | revision 变化后替换 cache | `gateway/repository/proxy_mapping_runtime.go:70-89` |
| 热路径不再整表重建 | PASS | `GetMapping` 不再每次走重投影 | `gateway/repository/proxy_mapping_runtime.go:53-62` |
| 自动化回归 | PASS | revision refresh 测试通过 | `gateway/repository/proxy_mapping_runtime_test.go:65-107` |

## E. P1-04 视频代理口径观测

| 项 | 状态 | 结论 | 证据 |
|---|---|---|---|
| transfer snapshot 增加视频指标 | PASS | active/backlog/abort/first-byte/seek/stall 指标均进入 snapshot | `transport/proxy/transfer_session.go:69-91, 214-352` |
| Ops API 可直接读 transfers | PASS | `/api/v1/ops/proxy/transfers` 暴露 transfer snapshot | `hostbuilder/ops_api.go:171-176` |
| 范围请求/seek/stall 可见 | PASS | range、seek、stall 分别累计 | `transport/proxy/transfer_session.go:142-160, 214-256, 311-349` |
| 自动化回归 | PASS | video metrics 测试通过 | `transport/proxy/transfer_runtime_test.go:139-199` |

## F. 默认配置落地

| 项 | 状态 | 结论 | 证据 |
|---|---|---|---|
| field/release/runthrough 三套模板已同步 | PASS | 上下级域、端口范围、资源地址都已更新 | `configs/field/*`, `release_configs/*` |
| 配置是真加载，不是样例摆设 | PASS | `LoadOptionsFromPath` 直接验 bootstrap 链路 | `hostbuilder/field_config_defaults_test.go:8-135` |
| 旧占位配置雷点已排除 | PASS | runthrough profile 缺失已补齐，release 说明已同步 | `release_configs/README.md`, `release_configs/field_runthrough_one_mapping_one_port/*/profiles/field_capacity/transport.json` |

## G. 基线结果

| 项 | 状态 | 结论 | 证据 |
|---|---|---|---|
| 全量编译/测试 | PASS | `GOMAXPROCS=2 go test ./...` 通过 | `evidence/go_test_all.txt` |
| 定向验收测试 | PASS | budget / proxy / mapping / field config 定向通过 | `evidence/targeted_tests.txt` |
| 100 路现场压测曲线 | DEFERRED | 本会话未跑真实 100 路压测，只完成代码与单测收口 | 后续现场容量 gate |

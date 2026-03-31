# P1 收口验收报告（联合开发组 / 独立测试组）

## 1. 结论

- **源码落地结论：PASS**
- **编译与自动化测试结论：PASS**
- **独立测试组源码级反假验收：PASS**
- **容量压测结论：DEFERRED**（本会话未执行真实 100 路压测，仅完成代码、配置、自动化测试和源码级收口）

本次收口允许开发组与测试组在同一会话中协作，但独立测试组保留阻断权，并已实际执行过一次阻断：在 transfer session 协议扩展过程中，测试组发现控制响应头过胖导致控制帧分片、老链路 chunk body 取空；开发组修复后才恢复放行。

## 2. 反假验收原则

独立测试组本次不是只看“测试变绿”，而是按以下门禁验收：

1. **热路径验收**：必须在真实运行主链出现调用，而不是只在测试桩里存在。
2. **负向验收**：必须验证阻塞、取消、超时、关闭后的失败路径，而不仅是 happy path。
3. **回归验收**：必须保证已有 transfer 生命周期测试不被新协议改坏。
4. **配置链路验收**：必须从 `LoadOptionsFromPath(...)` 进入启动链路读取，而不是只改示例 JSON。
5. **证据归档**：必须输出可追溯的测试日志、差异清单和源码包。

## 3. 分卡验收结论

### P1-01 为 transfer session 增加窗口控制与速率整形

**验收结论：PASS**

已在预算管理和实际拉流热路径完成落地：

- `transport/budget/manager.go:154-181` 增加 category 级别速率整形。
- `transport/budget/manager.go:184-230` 增加 per-transfer / per-device 窗口预留与阻塞释放。
- `transport/proxy/range_stream.go:145-157` 在每个 chunk 拉取前执行 `shapeTransfer(...)` 与 `reserveTransferWindow(...)`。
- `transport/proxy/range_stream.go:159-186` 对 backlog 做 reserve/release，并在传输完成后释放。
- `transport/proxy/transfer_session.go:311-349` 将 in-flight/backlog 进入 transfer snapshot，可被 ops 读取。

**反假结论**：不是“只加字段 + 测试模拟”，而是 `streamRemoteTransferChunks(...)` 真实调用 budget 管理器；这一点足以阻断“针对用例做假”。

### P1-02 补齐取消、超时、断连传播链

**验收结论：PASS**

- `transport/proxy/transfer_runtime_helpers.go:85-93` 将 `PreparedRequest.RequestTimeout` 绑定到执行 context。
- `transport/proxy/service.go:152-174` 和 `transport/proxy/tunnel_request_handler.go:94-116,154-155,438-439` 在正向代理和隧道侧统一使用绑定后的执行 context。
- `transport/proxy/range_stream.go:106-113` 通过 `abortableReadCloser` 在客户端关闭响应体时触发 transfer abort/cancel。
- `transport/proxy/transfer_session.go:259-374` 统一归类 `client_cancel / timeout_abort / downstream_disconnect / transfer_abort`。
- `gateway/api/server.go:303-309` 在写回浏览器失败时记录 `cancel_reason`，便于日志观测。

**反假结论**：取消和超时不是只在测试中手动调用 `abort()`；它们已进入 HTTP request context、response body close、transfer runtime 三条主链。

### P1-03 把映射查询从热路径重建改为索引缓存

**验收结论：PASS**

- `gateway/repository/proxy_mapping_runtime.go:24-28` 引入 `revision + items + index` 缓存结构。
- `gateway/repository/proxy_mapping_runtime.go:65-90` 以 runtime revision 作为缓存命中条件。
- `gateway/repository/proxy_mapping_runtime.go:53-62` 使 `GetMapping(mappingID)` 变为 `index` 直取。
- `gateway/repository/proxy_mapping_runtime_test.go:65-107` 已验证 revision 更新后旧映射消失、新映射可见。

**反假结论**：`GetMapping` 本身已经不走整表重投影；这不是“先 rebuild 再从结果里取一个”的伪 O(1)。

### P1-04 观测面切换到视频代理口径

**验收结论：PASS**

- `transport/proxy/transfer_session.go:69-91` 扩展 transfer snapshot 字段，覆盖 active download/playback、bytes in flight、backlog、first-byte、seek、abort、stall 等指标。
- `transport/proxy/transfer_session.go:214-352` 在 chunk/first-byte/finish/snapshot 过程中累计这些指标。
- `hostbuilder/ops_api.go:171-176` 通过 `/api/v1/ops/proxy/transfers` 直接暴露视频代理 transfer snapshot。

**反假结论**：指标不是静态常量或配置镜像，而是从 transfer runtime 动态汇总。

### 默认配置落地

**验收结论：PASS**

- 已同步 `configs/field/*`、`release_configs/*`、`release_configs/field_runthrough_one_mapping_one_port/*`。
- `hostbuilder/field_config_defaults_test.go:8-135` 直接从 `LoadOptionsFromPath(...)` 验证 listen/remote、节点编号、RTP 范围、HTTP 端口范围、peer_node_id、target_url。
- 缺失的 `profiles/field_capacity/transport.json` 已补齐，避免 runthrough 现场启动掉坑。

## 4. 自动化测试证据

### 4.1 全量基线

执行：

```bash
GOMAXPROCS=2 go test ./...
```

结果：**PASS**

归档：`evidence/go_test_all.txt`

### 4.2 定向验收

执行并通过：

- `go test ./transport/budget -run 'TestManagerReserveTransferWindowEnforcesTransferAndDeviceLimits|TestManagerShapeTransferHonorsContextCancellation' -v`
- `go test ./transport/proxy -run 'TestTransferRuntimeTracksAbortAndVideoMetrics|TestInboundTunnelRequestHandlerTransferSessionLifecycle' -v`
- `go test ./gateway/repository -run 'TestRuntimeProxyMappingRepositoryRefreshesCacheOnRevisionChange' -v`
- `go test ./hostbuilder -run 'TestLoadFieldAndReleaseDefaultConfigs' -v`

归档：`evidence/targeted_tests.txt`

## 5. 阻断记录

### 阻断单 #P1-BLOCK-001

- **问题**：transfer session 扩展 ack/window 控制头后，control 响应变胖，触发控制帧分片；已有生命周期测试只读最后一帧 body，导致 chunk payload 为空。
- **风险**：看起来功能新增了，但老 transfer 链路被实际破坏。
- **测试组动作**：阻断放行，要求先修协议兼容。
- **开发组修复**：压缩 transfer open/chunk 响应头到协议最小集，恢复兼容。
- **回归结果**：`TestInboundTunnelRequestHandlerTransferSessionLifecycle` 恢复 PASS。

## 6. 仍需后续 gate 的项

1. **100 路真实压测**：当前会话没有外部网络、播放器、真实上下级域环境，未生成 100 路吞吐曲线和稳定性报告。
2. **现场链路验收**：需要在真实安全边界与真实上下级设备环境中补一轮播放/下载/seek/断连压测。
3. **监控接入**：`/api/v1/ops/proxy/transfers` 已具备，但 Prometheus/Grafana 若要长期可视化，还应补 dashboard 与采集规则对齐。

## 7. 放行意见

- 对“**源码是否落地**”、“**编译是否通过**”、“**自动化测试是否通过**”、“**是否存在只对用例做假实现**”这四项，独立测试组给出 **放行** 结论。
- 对“**100 路真实性能是否已经在本会话完成压测验证**”这一项，独立测试组给出 **待现场 gate 补证** 结论。

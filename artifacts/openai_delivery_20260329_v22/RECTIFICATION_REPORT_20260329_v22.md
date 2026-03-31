# 代理映射整改报告（V22）

## 1. 结论
本次整改不再停留在 MTU 现象层，而是直接修复“**伪成功判定**”根因：

- 下游真实业务 `ResponseEnd` 可能因 `mtu_budget` 被丢弃；
- 上游此前会把普通 SIP `200 OK` 错判成业务成功；
- 结果就是日志中出现 `forward_succeeded`，但代理映射实际并未走通。

V22 将“传输层成功”和“业务层成功”彻底拆开：**只有显式业务 ACK 才能完成 waiter / forward**。

## 2. 日志根因复盘
结合本轮上下游日志，可归纳为：

1. 上游 `mapping ingress planned`、`prepare_forward`、`build_tunnel_plan` 已成立，说明 mapping 发现不是主问题。
2. 下游 `inbound_tunnel_request_received` 已收到 `RequestTransferOpen/Close`，说明代理映射控制请求已到达目标处理器。
3. 下游 `control_request_completed` 之后仍出现 `transport egress packet dropped ... mtu_budget failed`，说明真实业务回程 ACK 仍可能丢包。
4. 上游却在收到 SIP `200 OK` 后直接 `proxy tunnel plan executed` / `forward_succeeded`，这就是伪成功。

## 3. 本次整改项

### 整改项 A：移除普通 SIP 200 的默认业务成功语义
**整改内容**
- 删除 `decorateSuccessResponse()` 对普通 SIP 响应的默认 `ResponseEnd` / `StatusCode` 装饰；
- 普通 SIP `200 OK` 仅代表“对端 SIP 栈接收成功”，不再天然代表“业务控制面完成”。

**对应文件**
- `transport/gb28181/packet_processor.go`

**测试方法**
- 构造一个带有 request-id / stage / status 的普通 SIP `200 OK`，但不带 ACK 标记；
- 验证 `synthesizeControlAckFromSIPResponse()` 不再把它合成为业务 `ResponseEnd`；
- 验证 waiter 不会被这种普通 SIP 成功响应唤醒。

**测试用例**
- `TestSynthesizeControlAckFromSIPResponseRequiresExplicitAckMarker`
- `TestPacketProcessorDoesNotWakeWaiterFromGenericSIPSuccessResponse`

### 整改项 B：显式业务 ACK 必须带独立 ACK 标记
**整改内容**
- 为 inline 业务 ACK 增加显式标记头：`X-HC-A: 1`；
- 只有带此标记、且带明确 `request-id` / `stage` 的 SIP 响应，才允许完成 waiter。

**对应文件**
- `transport/gb28181/control_wire_headers.go`
- `transport/gb28181/packet_processor.go`

**测试方法**
- 构造带 ACK 标记的 SIP 响应，验证可合成为业务 `ResponseEnd`；
- 构造真实 transfer-management inline ACK 链路，验证 waiter 被正常唤醒。

**测试用例**
- `TestPacketProcessorSynthesizesControlFromSIPAckResponse`
- `TestPacketProcessorInlinesTransferManagementAckIntoSIPResponse`
- `TestSIPAckChainCompletesWaiterWithoutExtraMessagePacket`

### 整改项 C：代理映射 transfer-management 仍须优先 inline ACK
**整改内容**
- 保持 `RequestTransferOpen/Close` 优先走 `sip_response_ack`；
- 避免再次退回额外 MESSAGE 回包；
- 继续保留 compact/header-only 约束，防止控制链路再次膨胀。

**对应文件**
- `transport/proxy/inline_ack_packet_processor_integration_test.go`
- `transport/proxy/strict_boundary_wire_budget_test.go`
- `scripts/acceptance/verify_proxy_mapping_v22.sh`
- `scripts/acceptance/verify_proxy_mapping_v22.ps1`

**测试方法**
- 真实 packet processor + inbound handler 集成测试；
- 验证 open/close 均只返回一个 SIP 响应，不再附带额外 MESSAGE；
- 验证 transfer-open 仍满足 secure-boundary wire budget。

**测试用例**
- `TestPacketProcessorUsesOnlySIPResponseForTransferManagementAck`
- `TestCompactTransferManagementResponseFitsSecureBoundaryBudget`
- `TestTransferOpenRequestFitsSecureBoundaryBudget`
- `TestTransferOpenRequestUsesHeaderOnlyWirePayload`

## 4. 交付物
- 修复源码包：`httpoversip_chain_fix_v22_proxy_mapping_false_success_fix.zip`
- 整改报告：`RECTIFICATION_REPORT_20260329_v22.md`
- 验收报告：`ACCEPTANCE_REPORT_20260329_v22.md`
- 验收结果：`ACCEPTANCE_TEST_RESULTS_20260329_v22.txt`
- 差异补丁：`SOURCE_PATCH_20260329_v22.diff`

## 5. 最终判定
V22 这次整改的关键不是“让日志更好看”，而是**把成功判定条件拉正**：

- 普通 SIP `200 OK` 不再伪造业务成功；
- 只有显式业务 ACK 才能让代理映射 forward 成功；
- 代理映射链路后续若仍失败，将真实暴露为请求失败，而不是伪成功。

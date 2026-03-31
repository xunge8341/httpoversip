# 代理映射独立验收报告（V22）

## 1. 验收范围
本轮独立验收聚焦三件事：

1. **伪成功门禁**：普通 SIP `200 OK` 不能唤醒业务 waiter；
2. **显式业务 ACK 门禁**：只有带 ACK 标记的 SIP 响应才能完成 waiter；
3. **代理映射链路门禁**：transfer open/close 继续走 inline ACK，并且满足 secure-boundary wire budget。

## 2. 验收方法
统一通过 `scripts/acceptance/verify_proxy_mapping_v22.sh` 执行，环境变量限制为：

- `GOMAXPROCS=1`
- `GOGC=20`
- `GOMEMLIMIT=512MiB`

目的：在当前容器资源约束下稳定完成回归编译和执行。

## 3. 验收项与结果

| 验收项 | 测试方法 | 测试用例 / 命令 | 结果 |
|---|---|---|---|
| 普通 SIP 200 不得伪造业务成功 | 构造不带 ACK 标记的 SIP 200 | `TestSynthesizeControlAckFromSIPResponseRequiresExplicitAckMarker` | 通过 |
| 普通 SIP 200 不得唤醒 waiter | 构造带 request-id/stage/status 但无 ACK 标记的响应 | `TestPacketProcessorDoesNotWakeWaiterFromGenericSIPSuccessResponse` | 通过 |
| 显式业务 ACK 能完成 waiter | 构造带 ACK 标记的业务响应 | `TestPacketProcessorSynthesizesControlFromSIPAckResponse` | 通过 |
| transfer-management 可直接 inline ACK | packet processor 集成链路 | `TestPacketProcessorInlinesTransferManagementAckIntoSIPResponse` / `TestSIPAckChainCompletesWaiterWithoutExtraMessagePacket` | 通过 |
| open/close 只走一个 SIP 响应 | proxy + packet processor 集成 | `TestPacketProcessorUsesOnlySIPResponseForTransferManagementAck` | 通过 |
| compact management response 满足边界预算 | wire size 校验 | `TestCompactTransferManagementResponseFitsSecureBoundaryBudget` | 通过 |
| transfer-open header-only on-wire | 头部紧缩校验 | `TestTransferOpenRequestUsesHeaderOnlyWirePayload` | 通过 |
| transfer-open 请求仍满足 secure-boundary budget | wire size 校验 | `TestTransferOpenRequestFitsSecureBoundaryBudget` | 通过 |

## 4. 实际验收输出
本次脚本执行输出如下（详见同目录验收结果文本）：

- `[RUN] gb28181 false-success gate + explicit business-ack gate`
- `ok   httpoversip/transport/gb28181`
- `[RUN] proxy inline-ack integration + wire-budget gates`
- `ok   httpoversip/transport/proxy`
- `[PASS] v22 proxy mapping gates passed`

## 5. 验收结论
独立验收通过。

V22 证明了下面三点已经成立：

1. 上游不会再把普通 SIP 层成功误判为代理映射业务成功；
2. 代理映射成功必须依赖显式业务 ACK；
3. transfer-management 的 inline ACK 和 wire-budget 门禁仍然有效。

因此，本轮交付可作为后续现场联调 / 长稳验证的新基线版本。

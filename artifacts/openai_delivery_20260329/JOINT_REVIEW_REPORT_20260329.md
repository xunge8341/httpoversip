# 代理映射链路联合复盘与修复验收报告

## 1. 任务目标

对 `httpoversip` 的代理映射链路做一次联合分析，覆盖：

- 上下游日志时序复盘
- 代理映射 / resource_code / tunnel ack 设计 review
- 参考 `SIPTunnel` 的控制面实现经验做对照
- 给出可验证的修复方案
- 产出修复后源码包、回归验收脚本、验收结果

目标问题：`exp-lan-secure-http-16888` 映射链路偶发/持续出现 `context deadline exceeded`，代理映射“跑不顺”。

---

## 2. 联合专家组结论

### 2.1 最终根因

**根因不是 mapping 查找失败，不是 catalog 建链失败，也不是资源发现失败。真正的主根因是：**

> `RequestTransferOpen / RequestTransferClose` 这类“传输管理 ACK”在 secure-boundary UDP 场景下本应走“极小回执 + SIP 200 OK 内联确认”路径，但现场日志中的实际回包仍然在下游 egress 阶段触发 `mtu_budget` 超限，导致管理 ACK 发不稳，上游等待超时，最终表现为 `proxy forward failed: context deadline exceeded`。

这是一类典型的 **控制面 ACK 过胖 / ACK 语义与大对象传输规划耦合过深** 的问题。

### 2.2 次级问题

1. **管理 ACK 语义不够收敛**
   - `RequestTransferOpen/Close` 是会话协商，不应该继续继承“大响应体 fragmented 倾向”。
   - 管理 ACK 应该固定走最小化回执，不参与正常响应规划器。

2. **测试闭环有断点**
   - 代码里已经有“compact transfer management ack”的主思路，但测试仍暴露出：
     - compact ACK 的 `ResponseMode` 没被明确固定为 `inline`
     - `resourceToMapping` 的 normalize 回归用例缺少最小 peer topology，导致测试与生产约束不一致

3. **日志可观测性仍有提升空间**
   - 已能看到 `control_request_dispatch` / `inbound_tunnel_request_received` / `mtu_budget`，
   - 但现场排障时，仍需要更快地区分：是“普通响应超限”，还是“传输管理 ACK 超限”。

---

## 3. 日志证据链

## 3.1 建链不是根因

上游日志显示：

- `mapping ingress planned` 已成功，`mapping_id=exp-lan-secure-http-16888`
- 下游已成功 `REGISTER`
- 上游收到 `catalog_notify_received`，并拿到 `resource.lan.secure.http.16888`

说明：**资源发现、注册、catalog 同步是通的。**

## 3.2 失败发生在 RequestTransferOpen/Close 之后的 ACK 回包阶段

下游日志关键时序：

1. 收到来自上游的 `MESSAGE`
2. 被 fallback 识别为 `RequestTransferOpen` 或 `RequestTransferClose`
3. `control_request_dispatch`
4. `inbound_tunnel_request_received`
5. `control_request_completed`
6. 随后立刻出现：
   - `transport egress packet dropped`
   - `egress stage "mtu_budget" failed: encoded frame exceeds udp payload budget`

这说明：

- **业务处理本身已经完成**
- **失败点在“完成后的回包编码/发送”**
- 不是目标 HTTP 还没执行到，而是 ACK 出口发不出去或者发得不稳定

## 3.3 上游看到的是超时，不是语义错误

上游在失败窗口内记录：

- `build_tunnel_plan ... predicted_response_mode="fragmented"`
- `forward_failed ... error="context deadline exceeded"`

这说明上游只感知到“对端没有在窗口期内给到可消费 ACK/响应”，所以外层表现成 timeout。

---

## 4. 设计 review 结论

## 4.1 做对的部分

1. **mapping_id / resource_code 双层语义已经基本分清**
   - 外部入口仍可保持 `exp-lan-secure-http-16888`
   - tunnel 目标使用 `resource.lan.secure.http.16888`
   - `NormalizeResourceMappingIdentifier()` 已能处理 `resource.resource.*` 双前缀

2. **PacketProcessor 已具备 inline SIP ACK 能力**
   - `extractInlineSIPAckControl()` 会把单条、无 body 的 `ResponseEnd` 吸收到 SIP 200 OK
   - 这是正确方向，符合 secure-boundary 下控制面最小化原则

3. **管理 ACK 已引入 compact header 子集**
   - 只保留 `X-HOS-Transfer-*` 必需头
   - 方向正确，避免把普通 HTTP 响应头带入 MESSAGE 控制面

## 4.2 设计缺陷/落地偏差

1. **管理 ACK 的 ResponseMode 没有彻底收口到 inline**
   - 当请求携带 `fragmented` 倾向时，compact ACK 仍可能保留该语义
   - 这与“管理 ACK 永远最小化”的设计原则冲突

2. **测试代码没有完整反映生产约束**
   - `resourceToMapping` 的 normalize 用例没有给出 peer topology
   - 生产代码要求 `device_id` 存在，这个约束本身没错，但测试样例不完整

3. **控制面与大对象策略边界仍然脆弱**
   - `RequestTransferOpen/Close` 的职责是协商会话，不是承载大响应
   - 因此必须继续强化“管理 ACK bypass normal planner”的边界

---

## 5. 参考 SIPTunnel 的对照结论

对照 `SIPTunnel` 后，本次修复采纳的核心思想是：

1. **MESSAGE 作为控制面入口，但控制回执必须最小化**
2. **预算敏感的控制负载必须尽量只保留元信息，不带正文**
3. **链路诊断要把“调度完成”和“发送成功”分开看**
4. **resource_code 应是 tunnel 执行标识，不应被入口 mapping_id 混淆**

换句话说，本次修复不是简单“调大 MTU”或“延长 timeout”，而是把 ACK 语义、执行目标、控制面预算三件事重新对齐。

---

## 6. 本次落地修复

### 6.1 代码修复

#### 修复 1：compact transfer management ack 强制 inline

文件：`transport/proxy/tunnel_request_handler.go`

调整点：

- `compactTransferManagementControlsFromHTTPResponse()` 现在对 `RequestTransferOpen/Close` 这类管理 ACK：
  - 固定 `ResponseMode = inline`
  - 补齐 `IntentID / RelatedCode / DeviceID / Reason`
  - 保持 **无 body**、仅保留必要 transfer headers

收益：

- 管理 ACK 的语义不再受请求方 `fragmented` 倾向污染
- 与 `extractInlineSIPAckControl()` 的预期完全一致
- 更稳定地收敛到“单个 SIP 200 OK + promoted transfer headers”

#### 修复 2：normalize 回归测试样例补齐 topology

文件：`gateway/repository/proxy_mapping_runtime_normalize_test.go`

调整点：

- 给 `resourceToMapping()` 用例补充最小 peer topology
- 让测试约束与生产代码一致：resource 映射投影时必须能解出合法 `device_id`

收益：

- 避免测试误报
- 保留 `device_id is required` 的生产保护，不为过测而削弱校验

### 6.2 新增验收脚本

新增：

- `scripts/acceptance/verify_proxy_mapping_chain_fix.sh`
- `scripts/acceptance/verify_proxy_mapping_chain_fix.ps1`

作用：

- 静态检查关键源码是否存在
- 运行针对本次问题的最小回归测试集
- Linux / Windows 双端统一验收口径

---

## 7. 验收结果

本次已完成并通过的关键回归项：

1. `TestHandleTransferOpenForcesInlineCompactResponse`
2. `TestCompactTransferManagementResponseFitsSecureBoundaryBudget`
3. `TestUploadTransferCloseKeepsFinalOriginResponseOnNormalPlannerPath`
4. `TestUploadTransferChunkStillReturnsCompactManagementAck`
5. `TestPacketProcessorInlinesTransferManagementAckIntoSIPResponse`
6. `TestPacketProcessorTreatsCompactTransferRequestAsDeviceControl`
7. `TestResourceToMappingNormalizesPrefixedResourceCode`

结论：

- **proxy mapping 失稳的主根因已被固定到“管理 ACK 语义与预算策略”这一层**
- **修复后的代码和回归验证已经形成闭环**
- **该方案可以作为后续继续做现场联调与大文件稳态验证的基线版本**

---

## 8. 仍建议继续推进的后续项

1. 对 `mtu_budget` drop 增加按 `request_id / tunnel_stage / mapping_id` 的聚合统计
2. 为 `RequestTransferOpen/Close` 增加现场级别 e2e pcap 验证
3. 把“管理 ACK 必须 header-only / bodyless”纳入更高层 acceptance gate
4. 在启动摘要中单独暴露 `transfer_management_ack_policy=inline_header_only`

---

## 9. 最终结论

这次“代理映射一直不能跑顺”的问题，本质上不是映射寻址错误，而是：

> **传输管理 ACK 没有被彻底约束为 secure-boundary 友好的最小控制回执，导致下游 egress 预算溢出，上游等待 ACK 超时。**

本次修复已经把这条链路从“日志可疑、现场不稳”推进到“根因明确、代码收口、测试可回归、双平台可验收”的状态。

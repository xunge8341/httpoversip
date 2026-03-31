# Round19 chain separation and session-ack fix

## 你对齐的三条原则
1. 注册/心跳/目录等与代理会话无关的信令独立处理。
2. 代理/会话控制链独立处理，不依赖注册状态继续配对。
3. 会话建立后的数据传输链路独立处理，互不干扰。

## 当前到底乱在哪里
不是“请求和应答天然很难匹配”，而是 **会话控制链本身还被实现成了双腿走路**：

- 原始 `RequestTransferOpen` 走 `xo-*` MESSAGE
- 下游又额外发一条 `tx-*` MESSAGE 作为业务响应
- 同时还有 SIP `200 OK` 外层信封

于是同一个会话 open 事务被拆成：
- 原请求事务
- 外层 SIP 200
- 额外 tx-* 响应事务

这违背了“会话控制链独立闭环”的原则，也解释了为什么现场会在 `open_timeout` 和 `missing positive transfer total length` 之间来回摆。

## 直接证据（来自本轮日志）
- 上游：`open_sent -> open_timeout/open_invalid`
- 下游：`control_request_dispatch -> control_request_completed`
- 但链路上仍能看到成对出现的 `xo-*` 与 `tx-*`，说明 open-ack 还没收敛回原事务

## 本轮代码修复
- 对 `RequestTransferOpen/Close`、`RequestUploadTransferOpen/Close` 这类 control-only transfer stage 加硬门禁：
  - 只允许 inline SIP ack
  - 不允许再下发第二条 `tx-*` MESSAGE 业务响应
- 如果 handler 返回结果无法压成 inline SIP ack，则直接报错，而不是继续走双响应腿

## 预期效果
- 注册链继续独立跑，不参与 open-ack 配对
- 会话控制链在一个事务内闭环
- RTP 数据链只在 open-ack 合法闭环后启动

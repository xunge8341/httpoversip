# round26 高可靠会话建立协议重构（源码优先交付）

## 目标
- 注册/心跳/目录链与会话控制链解耦。
- 业务成功不再绑定 `SIP 200 + promoted total_length`。
- RTP 首个合法数据帧允许把会话直接推进到 established。
- `request_id + session_id` 成为业务主键，`Call-ID` 仅作为 SIP 事务标识。

## 本轮源码落点
- 新增：
  - `transport/proxy/session_control_protocol.go`
  - `transport/proxy/session_fsm.go`
  - `transport/proxy/session_retry.go`
  - `transport/proxy/session_dedup.go`
- 兼容层补丁：
  - `transport/gb28181/transfer_header_bridge.go`
  - `transport/proxy/transfer_protocol.go`

## 当前状态
- 显式 Session 控制协议骨架已入仓。
- 兼容层开始透传 Session 控制头，不再只依赖旧 promoted transfer 头。
- 源码优先交付，后续继续把 `fsm/retry/dedup` 接入主执行链。

## 第二阶段推进
- `tunnel_request_handler.go` 接入 session dedup，与 `request_id + session_id + method + path + raw_query` 对齐。
- `rtp_stream.go` 主链改为 optimistic open：先发 open，首包数据可先推进 established，open ack 改为异步补充。
- `transfer_lifecycle.go` 放宽状态机，允许 `OPEN_SENT` 直接进入 `FIRST_DATA_* / STREAMING`。
- `tunnel_runtime.go` 接受 `SessionOpenAck(status=accepted) + total-length-mode=unknown`。

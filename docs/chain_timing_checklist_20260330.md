# Chain Timing Review Checklist（Round 5）

## A. 入口与选路
- [x] 上游入口 `prepare_forward` 存在
- [x] 规划日志 `build_tunnel_plan` 存在
- [x] 实际执行链日志 `proxy_execution_chain_selected` 存在
- [x] GET 下载主链已收敛到 RTP single path
- [x] 旧 `RequestTransferChunk` 已判废

## B. open 时序
- [x] 上游 `open_sent` 存在
- [x] 下游 `control_request_dispatch` 存在
- [x] 下游 `inbound_tunnel_request_received` 存在
- [x] 下游 `origin_transfer_probe_succeeded/failed` 存在
- [x] 下游 `transfer_open_ack_built` 存在
- [x] 上游 `open_acked/open_invalid` 存在
- [x] open_timeout 已细化为阶段失败

## C. 数据面时序
- [x] 下游 `rtp_transfer_started` 存在
- [x] 上游 `first_data_ready` 存在
- [x] 上游 `body_copy_finished` 存在
- [x] 下游 `rtp_transfer_completed` 存在
- [x] 具备 `first_data_timeout`
- [x] 具备 `inter_packet_idle_timeout`
- [x] 具备 `body_copy_timeout`
- [ ] packet 级异常分型仍不够细

## D. close 时序
- [x] `close_sent` 存在
- [x] `close_acked` 存在
- [ ] `close_acked` 当前语义偏乐观，未严格校验 close 响应内容

## E. 大场景覆盖
- [x] 首包语义已进入状态机
- [x] 大响应主链已走 RTP
- [x] 大文件主链已走 RTP
- [x] 大请求（上传）已有独立 transfer 链
- [ ] 上传链日志语义还不如下载链完整
- [ ] 当前用户提供日志为旧版本，不能作为新链路完整通过证据

## F. 旧日志核对结论
- [x] 旧日志证明 RequestTransferOpen 已到下游
- [x] 旧日志证明旧版本存在 `missing positive transfer total length`
- [x] 旧日志证明旧版本存在 `open_timeout`
- [x] 旧日志证明旧版“计划层 rtp / 执行层 inline”语义混淆
- [ ] 旧日志不具备当前 `open_acked/first_data_ready/body_copy_finished` 关键事件

## G. 仍需后续整改
- [ ] `control_request_fallback_detected` 改名或拆语义
- [ ] `close_acked` 改为严格 ack 或改名
- [ ] 增加 `rtp_packet_decode/checksum/ordering` 细分失败阶段
- [ ] 用当前代码重跑现场文件并采集新日志闭环

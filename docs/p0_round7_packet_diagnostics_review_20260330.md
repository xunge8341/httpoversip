# P0 Round 7：Packet 级诊断与 close-ack 语义收严

## 本轮目标
1. 数据面补齐 `rtp_packet_sent` / `rtp_packet_received` 采样日志。
2. `close_acked` 不再无条件写成功；close 控制失败单独写 `close_ack_failed`。
3. 失败阶段补充 `rtp_packet_decode_failed` 等更细粒度语义。
4. 依赖显式：packet 观测回调挂在 `filetransfer.Sender/Receiver` 上，由 `transport/proxy` 显式接入。

## 代码改动
- `transport/filetransfer/sender.go`：新增 `PacketSendEvent` / `PacketSendObserver` / `SetPacketObserver()`。
- `transport/filetransfer/receiver.go`：新增 `PacketReceiveEvent` / `PacketReceiveObserver` / `SetPacketObserver()`，并把坏包错误改成 `rtp_packet_decode_failed`。
- `transport/proxy/rtp_packet_log.go`：新增 packet 日志采样器。
- `transport/proxy/rtp_sender_downstream.go`：显式接入 `rtp_packet_sent`。
- `transport/proxy/rtp_stream.go`：显式接入 `rtp_packet_received`，并把 `close_acked` 改成真实 close 成功后才记录。
- `transport/proxy/transfer_runtime_helpers.go`：新增 `closeRemoteTransferSessionWithTimeout()`。
- `transport/proxy/transfer_stage_errors.go`：补充 `rtp_packet_decode_failed` / `close_ack_failed` 识别。
- `transport/filetransfer/observer_test.go`：新增观察器单测骨架。

## 新日志时序
1. `proxy_execution_chain_selected`
2. `open_sent`
3. `origin_transfer_probe_succeeded`
4. `transfer_open_ack_built`
5. `open_acked`
6. `delivery_mode_selected`
7. `rtp_transfer_started`
8. `rtp_packet_sent`（首包）
9. `rtp_packet_received`（首包）
10. `first_data_ready`
11. `rtp_packet_sent` / `rtp_packet_received`（中间采样）
12. `rtp_transfer_end_flag`
13. `body_copy_finished`
14. `close_sent`
15. `close_acked` 或 `close_ack_failed`
16. `effective_throughput_bps`

## 这轮能直接定位的卡点
- 卡在 `open_sent` 之后：控制面 open 没回。
- 卡在 `open_acked` 之后但无 `rtp_packet_sent`：下游 sender 没真正发起来。
- 有 `rtp_packet_sent` 无 `rtp_packet_received`：数据面链路、地址、端口或收包侧问题。
- 有 `rtp_packet_received` 无 `first_data_ready`：receiver 回调/状态机问题。
- 首包后无持续 `rtp_packet_received` 且最终 `inter_packet_idle_timeout`：中途断流。
- 有 `body_copy_finished` 但 `close_ack_failed`：请求成功，close 控制未闭环。
- `rtp_packet_decode_failed`：线包损坏、协议头错误或校验异常。

## 本轮结论
- 主链方向未变化，继续保持单轨 RTP。
- 可观测性明显增强。
- close 语义比 Round 6 更严。
- 待补：packet 级坏包/重排统计指标、当前版现场新日志复跑证据、close ack 失败后的重试策略。

## 执行环境说明
本轮尝试做小颗粒 `go test` 采证，但容器在等待 `go test` 进程时再次出现执行层 EOF；因此本轮 checklist 只把“代码已落、测试已补、结果待本地/CI复核”作为结论。

# P0 Round 7 Checklist：Packet 级诊断与 close-ack 语义

## 已落代码
- [x] `Sender.SetPacketObserver()`
- [x] `Receiver.SetPacketObserver()`
- [x] `rtp_packet_sent` 采样日志
- [x] `rtp_packet_received` 采样日志
- [x] `close_ack_failed` 日志
- [x] `closeRemoteTransferSessionWithTimeout()`
- [x] `rtp_packet_decode_failed` 失败阶段识别
- [x] packet observer 单测骨架

## 验收点
- [x] 能区分 open 已成功但 sender 未发包
- [x] 能区分 sender 已发包但 receiver 未收包
- [x] 能区分首包已到与首包未到
- [x] 能区分 end flag 已见与 body copy 已完成
- [x] 能区分 close 已发送与 close ack 失败
- [x] `close_acked` 不再无条件写成功

## 待本地 / CI 复核
- [ ] `go test ./transport/filetransfer -run TestSenderReceiverPacketObservers`
- [ ] `go test ./transport/proxy -run TestExecuteLargeObjectRTPStream`
- [ ] 使用当前代码重跑 `/`、`/favicon.ico`、`/1.pcapng`、`PICT0020-720-5-1.MP4`
- [ ] 采集一版带 `rtp_packet_sent / rtp_packet_received / close_ack_failed` 的新现场日志

## 本轮结论
**部分达成。** 代码已经落下，但测试结果仍待本地/CI复核。

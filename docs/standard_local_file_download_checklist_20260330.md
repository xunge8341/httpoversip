# 标准文件下载链路走查 Checklist

## 走查对象
- 场景：本地闭环 `TestExecuteLargeObjectRTPStream`
- 类型：标准 `GET` 文件下载
- 结论口径：只看当前源码和时序，不拿旧日志当成功证据

## 核对项

### 入口与选路
- [x] 上级入口从 `Service.Forward` 开始
- [x] `GET`/无 body/非内部 range fetch 会进入 `rtp_stream`
- [x] 单轨主链，不回退老 `RequestTransferChunk` 下载路径

### open 建链
- [x] 上级先建本地 RTP receiver
- [x] `RequestTransferOpen` 强制携带 RTP advert
- [x] 下级必须先 probe origin 再返回 open-ack
- [x] open-ack 必须包含 `transfer_session_id`
- [x] open-ack 必须包含正的 `transfer_total_length`
- [x] open-ack 必须包含 `rtp_transfer_id / rtp_payload_bytes / rtp_profile`

### 数据面
- [x] sender 按固定 payload 切片发 UDP
- [x] receiver 按 offset 重组
- [x] 首包到达才进入 `first_data_ready`
- [x] END 包到达后才能进入 `body_copy_finished`

### timeout 与异常
- [x] open timeout 独立
- [x] first-data timeout 独立
- [x] inter-packet idle timeout 独立
- [x] body-copy timeout 独立
- [x] 客户端取消会中断链路
- [x] 包头 magic/version/length/checksum 错误会失败

### 日志定位能力
- [x] 可以定位 open 卡点
- [x] 可以定位首包卡点
- [x] 可以定位 body copy 卡点
- [ ] 还不能一眼看到具体哪一个 RTP 包坏了/丢了
- [ ] 还缺 `rtp_packet_sent / rtp_packet_received` 采样日志
- [ ] 还缺 reorder/missing-offset 诊断日志

## 本轮达成判断
- 标准文件下载主链：**达成（源码与时序走查口径）**
- 包级可观测性：**部分达成**
- close ack 严格语义：**部分达成**

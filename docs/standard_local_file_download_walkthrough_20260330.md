# 标准文件下载链路实数走查（本地闭环）

## 目的
这份走查**不拿旧运行日志当成功证据**，而是直接基于当前源码中的本地闭环集成测试
`transport/proxy/rtp_stream_integration_test.go::TestExecuteLargeObjectRTPStream`
做一条**标准 GET 文件下载**的完整时序审查。

走查目标只有一个：把“上级入口 → 下级建链 → RTP 发包/收包 → 首包 → body copy → close”
整条主链在**真实数值**下讲清楚，并指出常见异常会卡在哪个时序点。

---

## 走查场景

### 场景来源
- 集成测试：`transport/proxy/rtp_stream_integration_test.go::TestExecuteLargeObjectRTPStream`
- 请求类型：`GET`
- 路径：`/`
- 映射：`map-rtp`
- 设备：`34020000001320000001`
- 上级请求 ID：`req-rtp-1`

### 本地文件内容
测试里的文件内容并不是抽象占位，而是实际字节串：

```go
payload := []byte(strings.Repeat("rtp-main-path-", 4096))
```

对应真实数值：

| 项 | 数值 |
|---|---:|
| 单个重复片段长度 | 14 bytes |
| 重复次数 | 4096 |
| 文件总长度 | **57344 bytes** |

---

## 真实运行参数

参数来自 `transport/proxy/config.go` 的默认值 + 集成测试显式覆写 + `transfer_execution_profile.go` 的收口逻辑。

| 项 | 取值 | 来源 |
|---|---:|---|
| `TunnelDeliveryMode` | `rtp` | `DefaultOptions()` + 单轨收敛 |
| `AllowMessageChunkFallback` | `false` | `NormalizeOptions()` |
| `LocalMediaIP` | `127.0.0.1` | 集成测试显式设置 |
| 监听端口池 | `32100~32120` | 集成测试显式设置 |
| `RTPPayloadBytes` | **1200** | 集成测试显式设置 |
| `RequestTimeout` | **20000 ms** | 集成测试显式设置 |
| `RTPOpenTimeout` | **8000 ms** | 默认 8s，未被 cap |
| `RTPFirstDataTimeout` | **5000 ms** | 集成测试显式设置 |
| `RTPIdleTimeout` | **5000 ms** | 集成测试显式设置 |
| `RTPBodyCopyTimeout` | **20000 ms** | 默认 30s，被 `RequestTimeout=20s` cap 到 20s |
| `RangeFetchChunkBytes` | **65536** | 默认值 |
| 本地标准走查 `transfer_window_bytes` | **65536** | 本地闭环无 budget manager，退回默认 chunk size |
| 控制帧 budget | **1216 bytes** | `1500 - 256 - 28` |

> 说明：field 配置里下载窗口通常是 `131072`，但这份标准走查基于**本地闭环集成测试**，
> 没有挂 budget manager，因此 `resolveTransferWindowBytes()` 最终取 `65536`。

---

## 关键派生数值

### RTP 数据面切片
- 文件总长：`57344`
- 每包 payload：`1200`
- 总包数：`ceil(57344/1200) = 48`
- 前 47 包：每包 `1200` bytes payload
- 最后一包：`944` bytes payload

### RTP file 协议头
`transport/rtpfile/packet.go` 固定头长：

- `headerBytes = 36`

所以：

| 项 | 数值 |
|---|---:|
| RTP file 纯负载总字节 | 57344 |
| RTP file 头开销总字节 | `48 × 36 = 1728` |
| UDP 负载总字节（协议头 + 文件数据） | **59072** |
| 若按 IPv4+UDP 额外 28 bytes/包估算 | `+ 48 × 28 = 1344` |
| L3 总字节 | **60416** |

### 本次链路里会出现的两个关键 ID
- `rtp_transfer_id = ts-f57dd7c6259e8120`
  - 来自 `compactTransferSessionID("req-rtp-1|rtp")`
- `transfer_session_id = ts-620f1d3df1c02675`
  - 来自下游 `compactTransferSessionID("req-rtp-1-xfer-open|download")`

---

## 控制面预算核对（按当前 schema 重建）

这条标准下载链里，最关键的两个控制帧是：

1. `RequestTransferOpen`
2. `ResponseStart`（compact open-ack）

当前代码的 budget compiler 常量在 `transport/proxy/transfer_budget_compiler.go`：

- `mtu = 1500`
- `reserve = 256`
- `codecOverhead = 28`
- `effective budget = 1216`

按当前 struct 和本次真实字段值重建 XML 后，控制帧长度约为：

| 控制帧 | 重建 XML 大小 | budget | 结论 |
|---|---:|---:|---|
| `RequestTransferOpen` | **742 bytes** | 1216 | 通过 |
| `ResponseStart` | **817 bytes** | 1216 | 通过 |

也就是说，这条标准本地下载链在 open 阶段**不是卡在 MTU budget**，而是预算上安全的。

---

## 完整时序（主成功路径）

## 1）上级入口：业务 HTTP 请求进来
代码入口：

- `transport/proxy/service.go::Forward`
- `transport/proxy/service.go::PrepareForward`
- `transport/proxy/service.go::BuildProxyPlan`

判定要点：

- 方法必须是 `GET`
- 不能带 body
- 不能是内部 range fetch
- 满足时会走 `shouldUseRTPDataPlane() == true`

应该看到的日志点：

- `prepare_forward`
- `build_tunnel_plan`
- `proxy_execution_chain_selected`

其中最后一个日志应该明确：

- `selected_chain = rtp_stream`
- `single_path_enforced = true`

---

## 2）上级建 RTP 接收端，发 `RequestTransferOpen`
代码：

- `transport/proxy/rtp_stream.go::executeLargeObjectRTPStream`
- `filetransfer.NewReceiver("127.0.0.1", portPool, transferID, firstDataTimeout, idleTimeout)`

这一步的真实数值：

| 项 | 值 |
|---|---|
| receiver listen ip | `127.0.0.1` |
| receiver listen port | `32100`（测试环境中从端口池首个可用端口取得） |
| advertised payload | `1200` |
| open timeout | `8000 ms` |

上级发出的 `RequestTransferOpen` 必须携带：

- `X-HOS-Transfer-Delivery-Family=rtp`
- `X-HOS-RTP-Listen-IP=127.0.0.1`
- `X-HOS-RTP-Listen-Port=32100`
- `X-HOS-RTP-Transfer-ID=ts-f57dd7c6259e8120`
- `X-HOS-RTP-Payload-Bytes=1200`
- `X-HOS-RTP-Profile=filetransfer-v1`

应该看到的日志点：

- `open_sent`

---

## 3）下级收到 `RequestTransferOpen`，探测源站文件
代码：

- `transport/proxy/tunnel_request_handler.go::handleTransferOpen`
- `transport/proxy/origin_transfer_runtime.go::probeOriginTransfer`

处理动作：

1. 下级把 open 还原成标准 inbound request
2. 对 origin 先做 probe，拿到：
   - 总长度
   - content-type
   - accept-ranges
3. 生成 `transfer_session_id`
4. 构造 compact `ResponseStart`
5. 异步启动 `startRTPTransferSender`

这一步的关键约束：

- 如果没拿到正的总长度，open-ack 后面就会被上级判定非法
- 如果 open 里没带 RTP advert，会直接 `400`

应该看到的日志点：

- `origin_transfer_probe_succeeded`
- `transfer_open_ack_built`

本次标准走查的 open-ack 关键值：

| 项 | 值 |
|---|---|
| `transfer_session_id` | `ts-620f1d3df1c02675` |
| `transfer_total_length` | `57344` |
| `delivery_family` | `rtp` |
| `rtp_transfer_id` | `ts-f57dd7c6259e8120` |
| `rtp_payload_bytes` | `1200` |

---

## 4）上级收到 `ResponseStart`，完成 open 校验
代码：

- `transport/proxy/rtp_stream.go::openRemoteTransferSessionRTP`
- `transport/proxy/transfer_protocol.go::parseTransferSessionResponse`
- `transport/proxy/transfer_execution_profile.go::validateRTPRemoteSession`

必须同时满足：

- `transfer_session_id` 非空
- `delivery_family = rtp`
- `rtp_transfer_id` 非空
- `rtp_payload_bytes > 0`
- `rtp_profile` 非空
- `transfer_total_length > 0`

应该看到的日志点：

- `open_acked`
- `delivery_mode_selected`

这一步不是成功终点，只代表：

- 控制面 open 成功
- 数据面 receiver 已准备好
- 状态机进入 `FIRST_DATA_PENDING`

---

## 5）下级起 sender，开始按 `1200` bytes 切包发送
代码：

- `transport/proxy/rtp_sender_downstream.go::startRTPTransferSender`
- `transport/filetransfer/sender.go::Send`

发送行为：

- 通过 origin executor 再拿一次真正的 `GET /`
- 每读到一段就立刻封成 RTP file packet 发到 `127.0.0.1:32100`
- 第 0 包带 `FlagStart`
- 最后一包带 `FlagEnd`

本次标准文件下载的包序列：

| 包序号 | offset | payload | flags | wire bytes |
|---:|---:|---:|---|---:|
| 0 | 0 | 1200 | `start` | 1236 |
| 1 | 1200 | 1200 | `middle` | 1236 |
| 2 | 2400 | 1200 | `middle` | 1236 |
| ... | ... | ... | ... | ... |
| 46 | 55200 | 1200 | `middle` | 1236 |
| 47 | 56400 | 944 | `end` | 980 |

应该看到的日志点：

- `rtp_transfer_started`
- `rtp_transfer_completed`

---

## 6）上级 receiver 收到首包，进入 `FIRST_DATA_READY`
代码：

- `transport/filetransfer/receiver.go::CopyToWriter`
- `receiver.SetFirstDataCallback(...)`
- `transfers.markFirstDataReady(...)`

行为：

1. receiver 在 `5000 ms` 内等首包
2. 一旦 `ReadFromUDP()` 拿到第一包并成功 `UnmarshalPacket()`
3. 触发 `first_data_ready`
4. 状态机从 `FIRST_DATA_PENDING -> FIRST_DATA_READY -> STREAMING`

应该看到的日志点：

- `first_data_ready`

这个时序点是“流已经真正 ready”的标志。  
**不是 `open_acked`。**

---

## 7）上级连续写 body，直到 END 包
代码：

- `receiver.CopyToWriter(...)`
- `progressPipeWriter`
- `transferProgressWatchdog`

行为：

- 每个已按 offset 拼好的 packet payload 都写入 `io.Pipe`
- 每有写入就刷新 body-copy watchdog
- 如果乱序到达，会先缓存在 `pending[offset]`
- 如果缺洞迟迟补不上，最后会卡成 idle timeout

到达 END 包后：

1. 触发 `rtp_transfer_end_flag`
2. receiver 返回
3. body copy goroutine 调 `completeTransfer()`

应该看到的日志点：

- `rtp_transfer_end_flag`
- `body_copy_finished`
- `close_sent`
- `close_acked`
- `effective_throughput_bps`

---

## 标准成功链的期望日志顺序

对于这条本地标准下载，请求级日志理想顺序应该是：

1. `prepare_forward`
2. `build_tunnel_plan`
3. `proxy_execution_chain_selected`
4. `open_sent`
5. `origin_transfer_probe_succeeded`
6. `transfer_open_ack_built`
7. `open_acked`
8. `delivery_mode_selected`
9. `rtp_transfer_started`
10. `first_data_ready`
11. `rtp_transfer_end_flag`
12. `body_copy_finished`
13. `close_sent`
14. `close_acked`
15. `effective_throughput_bps`
16. `forward_succeeded`

如果停在某一步，基本就能一眼知道卡点：

| 最后看到的点 | 说明 |
|---|---|
| `proxy_execution_chain_selected` 后没 `open_sent` | 上级没真正进入 RTP 主链 |
| `open_sent` 后没 `origin_transfer_probe_succeeded` | 下级 origin probe 失败 |
| `transfer_open_ack_built` 后上级报错 | open-ack schema / total_length / RTP 字段不合法 |
| `open_acked` 后没 `first_data_ready` | sender 没发出首包，或首包没收到，或首包包头非法 |
| `first_data_ready` 后没 `body_copy_finished` | streaming 中断、idle timeout、body copy timeout、坏包 |
| `body_copy_finished` 后没 `close_acked` | close 语义没收完 |

---

## Mermaid 时序图

```mermaid
sequenceDiagram
    participant C as Client
    participant U as Upstream Service.Forward
    participant UR as Upstream RTP Receiver(127.0.0.1:32100)
    participant D as Downstream InboundTunnelHandler
    participant O as Downstream Origin Executor
    participant DS as Downstream RTP Sender

    C->>U: GET /
    U->>U: PrepareForward + BuildProxyPlan
    U->>UR: NewReceiver(payload=1200, first=5s, idle=5s)
    U->>D: RequestTransferOpen(delivery_family=rtp, listen=127.0.0.1:32100, transfer_id=ts-f57dd7c6259e8120)
    D->>O: probeOriginTransfer(HEAD/Range probe)
    O-->>D: total_length=57344
    D-->>U: ResponseStart(session_id=ts-620f1d3df1c02675, total_length=57344, family=rtp)
    D->>DS: startRTPTransferSender()
    DS->>O: GET /
    O-->>DS: body(57344 bytes)
    DS->>UR: packet#0 offset=0 payload=1200 start
    UR->>U: first_data_ready
    DS->>UR: packet#1..#46 payload=1200
    DS->>UR: packet#47 offset=56400 payload=944 end
    UR->>U: body_copy_finished
    U->>D: RequestTransferClose(session_id=ts-620f1d3df1c02675)
    D-->>U: ResponseEnd(close ack)
    U-->>C: 200 OK, Content-Length: 57344
```

---

## 常见异常：会卡在哪个时序点

## A. open 阶段异常

### 1）`RequestTransferOpen` 没带 RTP advert
下级位置：
- `requestedRTPAdvert(control)` 返回 `false`

结果：
- 下级直接 `400`
- 上级记 `open_invalid`

日志期望：
- `open_sent`
- `open_invalid(reason=missing_rtp_open_advert)`
- `request_failed_by_stage(failed_stage=open_invalid)`

### 2）下级 origin probe 拿不到正总长
下级位置：
- `probeOriginTransfer()`

结果：
- 不会建出合法 open-ack
- 旧版现场里就出现过 `missing positive transfer total length`

### 3）`ResponseStart` 缺字段
上级位置：
- `parseTransferSessionResponse()`
- `validateRTPRemoteSession()`

会被拒绝的典型字段：
- `transfer_session_id`
- `transfer_total_length`
- `rtp_transfer_id`
- `rtp_payload_bytes`
- `rtp_profile`

---

## B. 首包阶段异常

### 4）首包根本没来
上级位置：
- `Receiver.CopyToWriter()`

结果：
- 在 `5000 ms` 后报 `first_data_timeout`

日志期望：
- 有 `open_acked`
- 没有 `first_data_ready`
- 最终 `request_failed_by_stage(failed_stage=first_data_timeout)`

### 5）首包到了但包头坏了
坏包类型来自 `transport/rtpfile/packet.go`：

- `packet too short`
- `bad packet magic`
- `bad packet version`
- `packet length mismatch`
- `packet checksum mismatch`

当前代码的真实行为：
- 这类错误会直接从 `UnmarshalPacket()` 返回
- 最终大多会被归到 `failed_stage=rtp_body_copy`

### 6）首包后缺洞，乱序包一直补不上
receiver 行为：
- 允许乱序，先放进 `pending[offset]`
- 但只有 `expectedOffset` 连续时才会向上写 body

如果缺的包一直不来：
- 在 `5000 ms` 后触发 `rtp_idle_timeout`
- 失败阶段会被识别成 `inter_packet_idle_timeout`

---

## C. body copy / 收尾异常

### 7）body copy 卡死
上级位置：
- `transferProgressWatchdog`

结果：
- 在 `20000 ms` 后主动关闭 pipe
- 失败阶段：`body_copy_timeout`

### 8）client 提前取消
上级位置：
- `newAbortableReadCloser(... onAbort ...)`

结果：
- `transfers.abort(..., "client_cancel")`
- context 被取消
- 请求终止

### 9）close 语义异常
当前代码会在成功路径上记录：

- `body_copy_finished`
- `close_sent`
- `close_acked`

但要注意：
- 现在的 `close_acked` 更接近“best effort close completed”
- 不是比特级强语义的对端确认收口

---

## 对“首包 / 大响应 / 大文件 / 大请求”四类情况的结论

### 首包
**考到了。**

证据：
- receiver 先等首包，再进入 `FIRST_DATA_READY`
- 独立 `first_data_timeout`

### 大响应
**考到了。**

证据：
- 标准 `GET` 且无 body 时，主链直接归口 `executeLargeObjectRTPStream()`
- 响应 body 不走 inline chunk 主链

### 大文件
**考到了。**

证据：
- sender 固定 `1200` bytes 切片
- receiver 按 `offset` 重组
- 本次样例 `57344` bytes → `48` 包，主链数学上闭合

### 大请求
**这份文档没有把它当作本次通过证据。**

原因：
- 大请求属于 upload transfer 链
- 代码在 `executeUploadObjectTransfer()` / `RequestUploadTransfer*`
- 不属于这次“标准文件下载”主链走查范围

---

## 这次源码 review 的结论

### 结论 1：标准下载主链在源码上是顺的
只要满足这四个条件：

1. 上级进入 `rtp_stream`
2. 下级 probe 拿到正的 `transfer_total_length`
3. `ResponseStart` 带齐 RTP 字段
4. 首包和后续包在 timeout 窗口内到达

那么这条链路从源码逻辑上是闭合的。

### 结论 2：旧日志没走通，不是因为“RTP 发包模型本身不闭合”
旧日志证明的是旧版本当时没形成这条闭环时序，不足以推翻当前源码中的主链收口。

### 结论 3：当前日志已经比前面强，但还没到“一眼看到包级卡点”的程度
当前已经有：
- `open_sent`
- `open_acked`
- `first_data_ready`
- `body_copy_finished`
- `close_sent`
- `close_acked`
- `request_failed_by_stage`

但仍缺：
- `rtp_packet_sent`（至少采样）
- `rtp_packet_received`（至少采样）
- `bad_packet_magic/version/checksum/length` 的专门日志
- `pending_reorder_depth` / `missing_offset` 这类乱序诊断日志

---

## 最终判断

对于**标准本地文件下载**这条链：

- 代码主链：**闭合**
- 数值预算：**闭合**
- RTP 切片/重组：**闭合**
- 首包 / idle / body-copy timeout：**闭合**
- close 语义：**基本闭合，但 ack 语义还可更严**
- 包级诊断日志：**还不够细**

因此，这一轮可以给出的科学判断是：

> **“标准文件下载的 nominal chain 在当前源码上是顺畅的；但是要做到现场一眼定位包级卡点，还需要继续补 packet-level 诊断日志与 close-ack 严格语义。”**


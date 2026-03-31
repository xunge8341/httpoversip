# HTTPOverSIP 代理执行链全链路时序 Review（Round 5）

## 1. 评审范围

本轮只审三件事：

1. **源码真实主链**：以上游入口为起点，核到下游 open / 发包 / 收包 / 结束 / close。
2. **旧现场日志**：使用用户提供的 upstream / downstream 运行日志，只把它们当作**前序版本现场证据**，不把它们误写成当前代码版本的通过证据。
3. **时序可观测性**：判断日志是否能一眼定位“卡在链路的哪个时序点”。

本轮使用的代码基线：`httpoversip_peerfix_p0_round4_chainreview_20260330.zip`

---

## 2. 先给结论

### 2.1 当前代码主链（下载 GET）
当前代码的真实下载主链已经收敛为：

- **上游入口**：`transport/proxy/service.go::Forward`
- **执行链选择**：`resolveForwardExecutionChain()` / `shouldUseRTPDataPlane()`
- **上游 RTP 主链**：`transport/proxy/rtp_stream.go::executeLargeObjectRTPStream`
- **控制面发送**：`transport/proxy/transfer_protocol.go::executePreparedTransferControl`
- **下游入口**：`transport/proxy/tunnel_request_handler.go::HandleTunnelRequest`
- **下游 open**：`handleTransferOpen()`
- **源站探测**：`transport/proxy/origin_transfer_runtime.go::probeOriginTransfer`
- **下游 RTP 发送**：`transport/proxy/rtp_sender_downstream.go::startRTPTransferSender`
- **数据面协议**：`transport/filetransfer` + `transport/rtpfile`

也就是说，**GET 下载主链已经不是旧的 RequestTransferChunk loop 主链**，而是：

> 上游发送 `RequestTransferOpen`（携带 RTP advert） -> 下游探测源站并回 `ResponseStart` -> 下游异步 RTP 发包 -> 上游 Receiver 收包并流式吐给客户端 -> 数据面 EOF -> 上游发 `RequestTransferClose`

### 2.2 旧现场日志说明了什么
旧日志并不能证明当前代码已通过，但能明确暴露出旧版本三类关键问题：

1. **计划语义和执行语义脱节**
   - 上游 `build_tunnel_plan` 已预测 `predicted_response_mode=rtp`
   - 但旧日志仍出现 `proxy tunnel plan executed mode=inline`
   - 之后统一失败在 `missing positive transfer total length`

2. **旧日志缺关键时序点**
   现场日志里看不到：
   - `open_sent`
   - `open_acked`
   - `first_data_ready`
   - `body_copy_finished`
   - `request_failed_by_stage`

   所以当时无法一眼判断是卡在：
   - open 没回来
   - open 回来了但 ack 非法
   - 首包没到
   - 中间 idle 卡死
   - body copy 卡死

3. **存在误导性日志名**
   `control_request_fallback_detected` 在旧现场里频繁出现，但从代码看它并不等于“真的发生了 message-chunk fallback”，它也会在**紧凑控制帧识别**路径上出现，所以这个名字会误导排障。

---

## 3. 下载主链完整时序（当前代码）

> 这里梳理的是 **上级入口 -> 下级交互 -> 数据面 -> close** 的真实链路。

### 3.1 正常时序（GET / 大响应 / 大文件）

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant U as Upstream Biz API
    participant US as Upstream proxy.Service
    participant UE as Upstream GB28181TunnelExecutor
    participant DP as SIP/GB28181 Control Plane
    participant DPP as Downstream PacketProcessor
    participant DH as Downstream InboundTunnelRequestHandler
    participant O as Origin HTTP
    participant DS as Downstream RTP Sender
    participant UR as Upstream RTP Receiver

    C->>U: HTTP GET /1.pcapng
    U->>US: Forward(mapping, req)
    US->>US: PrepareForward + BuildProxyPlan
    US->>US: proxy_execution_chain_selected(selected_chain=rtp_stream)
    US->>US: executeLargeObjectRTPStream()
    US->>US: open_sent
    US->>UE: ExecutePlan(RequestTransferOpen + RTP advert)
    UE->>DP: MESSAGE(DeviceControl=RequestTransferOpen)
    DP->>DPP: SIP MESSAGE ingress
    DPP->>DH: HandleTunnelRequest(RequestTransferOpen)
    DH->>O: HEAD or Range probe
    O-->>DH: 200/206 with Content-Length/Content-Range
    DH->>DH: origin_transfer_probe_succeeded
    DH->>DH: transfer_open_ack_built(ResponseStart)
    DH-->>DS: startRTPTransferSender() async
    DH-->>DP: ResponseStart (compact control)
    DP-->>UE: SIP 200 + inline ack body/header
    UE-->>US: HTTP response carrying ResponseStart headers
    US->>US: open_acked
    DS->>O: GET full body
    O-->>DS: HTTP response body stream
    DS-->>UR: RTP packets(start..middle..end)
    UR->>US: first_data_ready
    US-->>C: stream body bytes to client
    UR->>US: body_copy_finished
    US->>UE: ExecutePlan(RequestTransferClose)
    UE->>DP: MESSAGE(DeviceControl=RequestTransferClose)
    DP->>DH: HandleTunnelRequest(RequestTransferClose)
    DH-->>DP: ResponseEnd/close ack
    DP-->>UE: SIP response
    UE-->>US: close return
    US->>US: close_acked + effective_throughput_bps
```

### 3.2 关键时序点定义

| 时序点 | 语义 | 代码入口 | 当前日志 |
|---|---|---|---|
| T0 | 上游入口收到 HTTP 请求 | `service.go::Forward` | `prepare_forward` |
| T1 | 规划控制面/响应模式 | `service.go::BuildProxyPlan` | `build_tunnel_plan` |
| T2 | 真正选定执行链 | `service.go::resolveForwardExecutionChain` | `proxy_execution_chain_selected` |
| T3 | 上游发 open | `rtp_stream.go::executeLargeObjectRTPStream` | `open_sent` |
| T4 | 下游收到 open | `tunnel_request_handler.go::HandleTunnelRequest` | `control_request_dispatch` / `inbound_tunnel_request_received` |
| T5 | 下游探测源站成功 | `probeOriginTransfer()` | `origin_transfer_probe_succeeded` |
| T6 | 下游构造 open-ack | `handleTransferOpen()` | `transfer_open_ack_built` |
| T7 | 上游收到合法 open-ack | `openRemoteTransferSessionRTP()` + `validateRTPRemoteSession()` | `open_acked` |
| T8 | 下游开始 RTP 发送 | `rtp_sender_downstream.go` | `rtp_transfer_started` |
| T9 | 上游收到首包 | `Receiver.SetFirstDataCallback()` | `first_data_ready` |
| T10 | 持续 body copy | `receiver.CopyToWriter()` | 当前仅阶段日志，无逐包日志 |
| T11 | 数据面 EOF 到达 | `Receiver.SetEndCallback()` | `rtp_transfer_end_flag` |
| T12 | body 完整写出 | `completeTransfer()` | `body_copy_finished` |
| T13 | 上游发 close | `closeRemoteTransferSessionBestEffort()` | `close_sent` |
| T14 | close 返回 | `closeRemoteTransferSession()` | `close_acked` |

---

## 4. 当前代码与旧现场日志的核对

### 4.1 旧现场日志里已经能确定的部分

#### 上游入口与计划阶段
旧日志可见：

- 上游完成启动、mapping ingress 建好。
- 对 `/`、`/1.pcapng`、`/favicon.ico` 发起了多次 GET。
- 每次 `build_tunnel_plan` 都明确写出：
  - `fragment_mode=inline`
  - `predicted_response_mode=rtp`
  - `long_transaction=true`

这说明旧版本在**计划层**已经知道“响应侧应该走 RTP”。

#### 下游确实收到了带 RTP advert 的 `RequestTransferOpen`
下游旧日志可见：

- `control_request_dispatch` 的 `tunnel_stage=RequestTransferOpen`
- `inbound_tunnel_request_received` 带有：
  - `X-HOS-Transfer-Delivery-Family`
  - `X-HOS-RTP-Listen-IP`
  - `X-HOS-RTP-Listen-Port`
  - `X-HOS-RTP-Transfer-ID`
  - `X-HOS-RTP-Payload-Bytes`
  - `X-HOS-RTP-Profile`

所以旧现场不是“open 控制面没发出去”，而是**发到了下游**。

### 4.2 旧现场失败点

旧上游日志最明确的两类失败是：

1. `missing positive transfer total length`
2. `open_timeout: context deadline exceeded`

这和当前代码核对后，可以得出两个对应结论：

#### 失败 A：`missing positive transfer total length`
对应的是 **T7（open-ack 校验阶段）失败**。

当前代码里 `parseTransferSessionResponse()` 对下载方向强制要求：

- 必须能解析出 `transfer_total_length`
- 不能误把 ack body 自己的 `Content-Length` 当成 transfer total length

旧日志中的这类错误，说明当时上游拿到的 open-ack **没有合法的 `transfer_total_length` 语义**，于是主链在 open-ack 解析阶段就失败了。

#### 失败 B：`open_timeout`
对应的是 **T3 -> T7 之间超时**。

也就是：

- 要么下游没回 open-ack
- 要么控制面返回没被上游成功识别
- 要么在老代码里没有把控制响应语义拉直

### 4.3 为什么旧日志看起来像“mode=inline”
这是旧链路最容易误判的地方。

旧上游日志里的：

- `proxy tunnel plan executed mode=inline`

描述的是**GB28181 控制响应承载方式**，不是最终数据面 body 传输方式。

这也是本轮源码里新增：

- `proxy_execution_chain_selected`
- `delivery_mode_selected`

的根本原因。否则运维会把“控制 ack 是 inline”误读成“整个响应还是 inline”。

---

## 5. 异常时序梳理（必须一眼看出卡点）

### 5.1 open 阶段异常

#### 异常 A1：下游未回 open-ack / 上游没收到

```mermaid
sequenceDiagram
    autonumber
    participant US as Upstream rtp_stream
    participant UE as TunnelExecutor
    participant DH as Downstream handler

    US->>US: open_sent
    US->>UE: RequestTransferOpen
    UE->>DH: dispatch open
    Note over DH: 无返回 / 返回未成功到达上游
    US-->>US: request_failed_by_stage(open_timeout)
```

**当前应看到的日志**
- `open_sent`
- （没有 `open_acked`）
- `request_failed_by_stage failed_stage=open_timeout`

**旧现场证据**
- 旧上游日志确实出现了 `open_timeout: context deadline exceeded`。

#### 异常 A2：open-ack 非法

触发条件：
- 缺 `transfer_session_id`
- 缺 `delivery_family=rtp`
- 缺 `rtp_transfer_id`
- 缺 `rtp_payload_bytes`
- 缺 `rtp_profile`
- 缺 `transfer_total_length`

**当前应看到的日志**
- `open_sent`
- `open_invalid`
- `request_failed_by_stage failed_stage=open_invalid`

**和旧现场的对应**
- `missing positive transfer total length` 就是典型的 open-ack 非法。

### 5.2 首包异常

#### 异常 B1：open 已成功，但首包迟迟不到

```mermaid
sequenceDiagram
    autonumber
    participant US as Upstream rtp_stream
    participant DS as Downstream sender

    US->>US: open_acked
    Note over DS: 下游 sender 未启动 / 未向 advert 地址发包
    Note over US: Receiver 超过 first_data_timeout 未收到任何 RTP 包
    US-->>US: request_failed_by_stage(first_data_timeout)
```

**当前应看到的日志**
- `open_acked`
- （没有 `first_data_ready`）
- `request_failed_by_stage failed_stage=first_data_timeout`

**价值**
这能把“open 成功”和“流 ready”严格分开。

### 5.3 收包过程中异常

#### 异常 C1：首包到了，但中间长时间没包

**当前应看到的日志**
- `open_acked`
- `first_data_ready`
- 之后 `request_failed_by_stage failed_stage=inter_packet_idle_timeout`

这对应 Receiver 的 `idleTimeout`。

#### 异常 C2：RTP 包解码失败（常见：长度错、magic 错、version 错、checksum 错）

当前 `transport/rtpfile.UnmarshalPacket()` 已能明确返回：

- `packet too short`
- `bad packet magic`
- `bad packet version`
- `packet length mismatch`
- `packet checksum mismatch`

**问题在于上游阶段归类还不够细**：
目前 `rtp_stream.go` 会把这类错误整体归到 fallback stage：
- `rtp_body_copy`

所以现在虽然错误内容还在，但**阶段名不够精确**。严格说，这一项还不够“一眼知道卡在哪个收包点”。

建议下一轮细分为：
- `rtp_packet_decode`
- `rtp_packet_checksum`
- `rtp_packet_ordering`

### 5.4 body copy 异常

#### 异常 D1：RTP 包到了，但 body copy 长时间无推进

当前已接入 `transferProgressWatchdog`，超时后会触发：
- `body_copy_timeout`

**当前应看到的日志**
- `open_acked`
- 可能已有 `first_data_ready`
- `request_failed_by_stage failed_stage=body_copy_timeout`

### 5.5 client cancel / 上游中止

当客户端提前断开时，`abortableReadCloser.Close()` 会触发：
- `transfers.abort(runtimeID, "client_cancel")`

这一项会在 transfer runtime snapshot 里有 `AbortReason=client_cancel`，但主业务日志层目前没有单独的 `client_cancel` 业务事件；如果运维想一眼看出，这是一个还可以补的点。

### 5.6 下游源站探测异常

#### 异常 E1：HEAD / Range probe 失败

下游 `handleTransferOpen()` 会先做：
- HEAD 探测
- 若不满足，再做 Range probe

失败时会有：
- `origin_transfer_probe_failed`

这对应的是 **T5** 失败，而不是 RTP 数据面失败。

### 5.7 下游 RTP sender 异常

当前下游 sender 已区分两类失败：
- `failed_stage=rtp_sender_execute`：源站 GET / body 读取侧失败
- `failed_stage=rtp_sender_send`：UDP send 侧失败

这已经能区分“源站没拉起来”还是“数据面发不出去”。

---

## 6. 大请求 / 大响应 / 大文件 / 首包覆盖情况

### 6.1 首包

**代码：已覆盖到位**
- 上游 `Receiver.SetFirstDataCallback()` 明确落 `first_data_ready`
- `firstDataTimeout` 明确存在
- 生命周期要求 `OPEN_ACKED -> FIRST_DATA_PENDING -> FIRST_DATA_READY`

**测试：基本覆盖**
- `rtp_stream_integration_test.go::TestExecuteLargeObjectRTPStream`
- lifecycle / timeout / strict test 已有基础覆盖

**现场日志：未覆盖**
- 用户给的现场日志来自前序版本，没有 `first_data_ready`
- 因此只能证明旧版本“看不出来首包是否到达”，不能证明当前代码没首包日志

### 6.2 大响应

**代码：主链已覆盖**
- GET 下载统一收敛到 `executeLargeObjectRTPStream()`
- `shouldUseRTPDataPlane()` 对 GET/no-body/no-range 直接走 RTP 主链

**测试：有直接集成验证**
- `rtp_stream_integration_test.go::TestExecuteLargeObjectRTPStream`

**现场日志：旧版本未通过**
- `/`、`/1.pcapng`、`/favicon.ico` 在旧日志里都没有走完整 RTP 成功链，而是失败在 open 阶段或 open timeout

### 6.3 大文件

**代码：与大响应同链**
- 大文件本质上就是长时间 RTP body stream
- 上游有 `first_data_timeout` / `idle_timeout` / `body_copy_timeout`
- 下游有 `rtp_transfer_started` / `rtp_transfer_completed`

**测试：有大 payload 下载验证**
- `rtp_stream_integration_test.go`
- 历史上还有旧 range-stream 大 payload 测试，但那不是主链了

**现场验证：仍需新日志复跑**
- 旧日志里 `/1.pcapng` 并未走到新语义下的 `open_acked -> first_data_ready -> body_copy_finished`

### 6.4 大请求（上传）

这里要分开讲。

**当前大请求主链不是 RTP 下载链，而是 upload transfer 链**：
- `executeUploadObjectTransfer()`
- `RequestUploadTransferOpen`
- `RequestUploadTransferChunk`
- `RequestUploadTransferClose`

**代码能力**
- 支持大 body 先 spool 到本地文件
- 支持 ack/resume/window 协商
- 支持 offset 冲突、不完整上传拒绝

**测试**
- `large_path_coverage_test.go` 有大 upload 覆盖
- `upload_stream_integration_test.go`
- `upload_transfer_test.go`
- `upload_stream_resume_test.go`

**不足**
- 上传链的日志语义还没有像 RTP 下载链这样完整，当前不够“一个 request_id 一眼看全时序”。

---

## 7. 日志是否能一眼看出“卡在哪个时序点”

### 7.1 当前代码：下载 RTP 主链已经接近可用

当前代码如果按新版本日志跑一遍，理论上应该能按下面这条“主链日志梯子”看：

1. `prepare_forward`
2. `build_tunnel_plan`
3. `proxy_execution_chain_selected`
4. `open_sent`
5. `control_request_dispatch`（下游）
6. `inbound_tunnel_request_received`（下游）
7. `origin_transfer_probe_succeeded`（下游）
8. `transfer_open_ack_built`（下游）
9. `open_acked`
10. `rtp_transfer_started`（下游）
11. `first_data_ready`
12. `body_copy_finished`
13. `close_sent`
14. `close_acked`
15. `effective_throughput_bps`

只要缺某一步，就能大概率确定卡点。

### 7.2 但还有三个明显缺口

#### 缺口 1：`control_request_fallback_detected` 命名误导
它现在不应该再作为“真的 fallback”信号使用。

建议：
- 改名为 `compact_control_request_detected`
- 或拆成：
  - `compact_control_request_detected`
  - `legacy_fallback_detected`

#### 缺口 2：`close_acked` 语义偏乐观
当前 `close_acked` 是在 `closeRemoteTransferSessionBestEffort()` 返回后就打。

但 `closeRemoteTransferSession()` 本质只是：
- 发 `RequestTransferClose`
- 若有 resp 就丢弃 body
- 不解析 close 响应语义

所以当前 `close_acked` 更准确的含义是：
- **close 请求已发出且未在本端返回错误**

而不是“已经严格验证对端 close ack 语义无误”。

#### 缺口 3：收包异常分型不够细
现在 checksum / 包长 / magic / version / 顺序问题，最终大多会落成：
- `request_failed_by_stage failed_stage=rtp_body_copy`

这对运维不够直观。

建议补充：
- `rtp_packet_decode_failed`
- `rtp_packet_checksum_failed`
- `rtp_packet_ordering_gap`
- `rtp_packet_duplicate_or_rewind`

---

## 8. 建议采用的“最终一眼定位”日志时序规范

### 8.1 下载 GET 主链必备事件

| 顺序 | 必备事件 | 作用 |
|---|---|---|
| 1 | `prepare_forward` | 入口到达 |
| 2 | `build_tunnel_plan` | 规划结果 |
| 3 | `proxy_execution_chain_selected` | 实际执行链 |
| 4 | `open_sent` | 上游 open 已发 |
| 5 | `control_request_dispatch` | 下游已收到控制请求 |
| 6 | `origin_transfer_probe_succeeded` / `origin_transfer_probe_failed` | 下游源站探测结论 |
| 7 | `transfer_open_ack_built` | 下游 open-ack 构造完成 |
| 8 | `open_acked` / `open_invalid` | 上游 open-ack 判定结果 |
| 9 | `rtp_transfer_started` | 下游 sender 已启动 |
| 10 | `first_data_ready` | 首包到达 |
| 11 | `rtp_transfer_end_flag` | 数据面 EOF 到达 |
| 12 | `body_copy_finished` | body 完整写出 |
| 13 | `close_sent` | 上游发 close |
| 14 | `close_acked` | close 返回 |
| 15 | `effective_throughput_bps` | 吞吐结果 |

### 8.2 一眼定位规则

- 有 `open_sent`，没 `control_request_dispatch`：**控制面没到下游**
- 有 `control_request_dispatch`，没 `origin_transfer_probe_succeeded`：**下游探测源站失败**
- 有 `transfer_open_ack_built`，没 `open_acked`：**ack 回来了但上游判定非法**
- 有 `open_acked`，没 `first_data_ready`：**首包没到**
- 有 `first_data_ready`，没 `body_copy_finished`：**数据面或 body copy 中段失败**
- 有 `body_copy_finished`，没 `close_acked`：**close 清理阶段异常**

---

## 9. 代码 / 日志 / 时序图三方核对结果

| 项目 | 结论 |
|---|---|
| 代码主链 | **已能明确梳理**，GET 下载单轨走 RTP 主链 |
| 旧现场日志 | **只能证明前序版本失败点**，不能证明当前代码已现场通过 |
| 时序图 | **可完整建立**，且已与代码主链对齐 |
| “一眼看卡点”能力 | **当前代码已大幅提升，但还未彻底收口** |
| 首包 / 大响应 / 大文件 | **代码已覆盖，现场旧日志未覆盖** |
| 大请求（上传） | **有单独主链，能力具备，但日志语义还不如下载链完整** |
| packet 级异常定位 | **还不够细** |
| close_acked 语义 | **当前偏乐观，需要收严或改名** |
| fallback 日志语义 | **旧名误导，应改** |

---

## 10. 本轮最终判断

### 10.1 可以签字的部分

1. **可以明确说清完整下载执行链路**
2. **可以明确区分 open / 首包 / body 完成 / close 四层语义**
3. **可以把旧现场失败点准确映射回代码时序点**
4. **可以给出完整时序图，并和代码对上**

### 10.2 还不能签“完全到位”的部分

1. **用户给的运行日志是前序版本，不具备当前主链全部关键日志**
2. **packet 级收包异常还没有做到一眼分型**
3. **close_acked 的语义还不够严格**
4. **上传大请求链路的日志规范还没有像下载 RTP 链一样收得足够直**

### 10.3 下一轮最值得继续收的点

1. 重命名 `control_request_fallback_detected`
2. 把 `close_acked` 收严为真正的 close 响应确认，或者改成 `close_returned`
3. 为 RTP 收包异常新增细分阶段：
   - `rtp_packet_decode`
   - `rtp_packet_checksum`
   - `rtp_packet_ordering`
4. 用当前代码重新跑一次 `/`、`/favicon.ico`、`/1.pcapng`、`PICT0020-720-5-1.MP4`，拿到**新语义日志**完成现场闭环


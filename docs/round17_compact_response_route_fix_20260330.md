# 代理执行链路分析报告（round17）

## 1. 本轮现场结论
本轮失败已经从“open-ack 可能丢失”进一步收敛为一个更明确的分类错误：

- 上游代理已经完成 `prepare_forward -> build_tunnel_plan -> proxy_execution_chain_selected(selected_chain=rtp_stream) -> open_sent`
- 但随后仍旧失败在 `open_timeout`
- 下游侧明确收到了 `RequestTransferOpen`，并完成了 `control_request_completed`
- 随后上游收到来自下游的 `MESSAGE`，却被重新识别成了一次新的 `RequestTransferOpen`，而不是 `ResponseEnd`

这说明核心阻塞点不是“请求没到下游”，而是**下游回来的 transfer-management 业务响应在上游被误分类，导致 waiter 一直等不到正确的 open 响应结束帧**。

## 2. 证据链

### 2.1 上游已经走到代理主链
当前现场日志显示，上游已经选中了 `rtp_stream` 并发出了 `open_sent`，随后失败在 `open_timeout`。

### 2.2 下游明确收到了 xfer-open
下游日志显示收到了 `RequestTransferOpen`，并触发：
- `control_request_dispatch`
- `inbound_tunnel_request_received`
- `control_request_completed`

说明 request 已经到达下游，并进入代理入站 tunnel handler。

### 2.3 真正故障点：响应被当成新请求
当前日志里，上游在收到来自下游的 MESSAGE 后，打点是：
- `control_request_compact_inferred`
- `request_id=...-xfer-open`
- `tunnel_stage=RequestTransferOpen`（旧故障行为）

这意味着响应包沿用了 `...-xfer-open` request_id，但由于缺少可稳定识别的 compact response 标识，上游 fallback 逻辑又按 call-id 后缀把它当成了新的 open 请求，而不是 `ResponseEnd`。

因此原始 `RegisterResponseWaiter(request_id=-xfer-open)` 一直收不到结束响应，最终超时。

## 3. 根因
根因分成两层：

1. **wire compaction 不完整**
   transfer-management 的业务响应（`ResponseEnd/ResponseStart`）此前不会稳定走 compact control-only 路径，导致依赖 XML/body 侧恢复语义。

2. **fallback 推断过强**
   当 stage header 不存在时，`inferTransferManagementStage(packet)` 会直接根据 `Call-ID`/`request_id` 后缀推断：
   - `-xfer-open` => `RequestTransferOpen`
   - `-xfer-close` => `RequestTransferClose`

   这对请求有效，但对“复用相同 request_id 的响应”是错误的。

## 4. 本轮修复

### 4.1 修复文件
- `transport/gb28181/control_wire_headers.go`
- `validation/loopback_direct_verify/common.ps1`

### 4.2 代码修复点

#### A. transfer-management 响应强制走 compact response wire
修改 `isCompactControlOnlyWireControl(...)`：
- 对 `ResponseEnd/ResponseStart` 且 request_id 属于 `-xfer-open/-xfer-close/-upload-open/-upload-close` 这一类 transfer-management 响应
- 直接判定为 compact wire control

这样下游响应会稳定带上：
- `X-HC-S: ResponseEnd`
- `X-HC-C: 200`
- 以及 promoted transfer headers（如 `X-HOS-Transfer-Session-ID`, `X-HOS-Transfer-Total-Length`）

#### B. 推断逻辑先识别“像响应”的 compact packet
新增 `looksLikeCompactTransferManagementResponse(packet)`：
- 若 request_id/call-id 命中 transfer-management
- 且 packet 带有以下任一响应特征：
  - `X-HC-C`
  - ACK marker
  - `X-HOS-Transfer-Session-ID`
  - `X-HOS-Transfer-Total-Length`
  - `X-HOS-Transfer-Ack-Offset`
  - `X-HOS-Transfer-Resume-Offset`
- 则直接判定该 packet 的 stage 为 `ResponseEnd`

也就是说：
- **先看它像不像 compact response**
- 只有不满足时，才退回到原先的 `-xfer-open => RequestTransferOpen` fallback

这一步是本轮把链路真正掰正的关键。

### 4.3 本机验证脚本同步增强
修改 `validation/loopback_direct_verify/common.ps1` 的 `Wait-PeerReady(...)`：

原逻辑只等待 register peer ready；
本轮额外要求：
- upstream 已收到 subscribe response / handled
- downstream 已完成 catalog subscription updated

作用：
- 避免同机验证在订阅/目录链路尚未稳定前就触发下载，减少“链路未热起来就打流量”的伪失败。

## 5. 本地复现验证（容器内可完成部分）
本轮在源码目录中构造了一个最小复现实验：
- 下游构造 `RequestID=...-xfer-open` 的 compact `ResponseEnd`
- 经 codec encode/decode 后送入上游 `PacketProcessor`
- 上游 waiter 成功收到：
  - `TunnelStage=ResponseEnd`
  - `StatusCode=200`

这说明“响应被误判成新请求”的核心 bug 已被修正。

## 6. 交付内容
本轮同步交付：
- 修复后的源码包
- 替换 Windows 二进制后的本机验证包
- 差异包
- 本分析报告

## 7. 诚实说明
当前执行环境无法直接启动 Windows 版验证脚本，因此**本报告不声称已经在本容器里完成 Windows 同机 E2E 全链路复跑通过**。

但是：
- 代码层故障点已经明确并完成修补
- Windows 二进制已经重编成功
- 本机验证包已经替换为新二进制并同步了 ready gate 修正

建议直接用本轮验证包在你的 Windows 现场再次执行：
- `prepare_local.cmd`
- `preflight.cmd`
- `start_all.cmd`
- `verify_standard_download.cmd`
- `verify_large_download.cmd`
- `show_key_events.cmd`

若还有残余问题，下一轮应重点观察：
- `open_acked`
- `first_data_ready`
- `rtp_transfer_started`
- `body_copy_finished`
- `close_acked`

如果 open 已过但 body 仍为 0，则问题会下沉到数据面 attach / RTP data pump，而不再是本轮的 control response 分类错误。

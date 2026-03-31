# transport 合并整改说明（阶段二）

本轮以 `httpoversip_transport_complete_20260326.zip` 为载体，把上一轮阶段代码与本轮上传包的 `transport/` 进行择优合并。

## 吸收的内容

- 保留并吸收：
  - `transport/channel/*`
  - `transport/udp/reorder_buffer.go`
  - `transport/buffer/block.go`
  - `transport/common/fec_math/*` 中 GF256 / Matrix / RS 体系
- 继续沿用并补强：
  - `transport/types.go` 的统一传输信封
  - `transport/engine.go` 的线程安全与阶段归因
  - `transport/codec-sip/*` 的多值头、Content-Length、流式拼帧
  - `transport/codec-http/*` 的标准库解析/序列化能力
  - `transport/codec-rtp/*` 的 RTP 头扩展、乱序缓冲、访问单元组装、抖动观测
  - `transport/codec/registry.go` 的 codec 注册入口

## 明确不吸收的内容

- 未吸收本轮上传包里过于简化的 `transport/engine.go` 与 `transport/types.go`，原因是：
  - trace / session / resource / codec 信息不够；
  - 线程安全与阶段归因不足；
  - 继续沿用会把 transport 抽象退回到 demo 级别。
- 未吸收本轮上传包里简化版 `codec-http/parser.go` / `serializer.go` 与 `codec-sip/parser.go` / `serializer.go`，原因是：
  - 边界处理较薄；
  - 表达能力不如上一轮版本完整；
  - 不利于后续扩展到流式场景和复杂头字段。

## 本轮目标

不是一次性收敛到“可编译可上线”，而是先把 `transport/` 的生产级骨架、接口边界和后续可继续补齐的落点整理干净。

# transport 重建报告（2026-03-26）

## 一、目标

本轮不再做“旧目录搬家式重构”，而是把 `transport/` 直接重写成可持续演进的数据面积木库，重点覆盖：

- `codec-http / codec-sip / codec-rtp`
- `buffer` 内存池、零拷贝块、环形缓冲
- `channel` 发包控制、收包控制、Pacing、ARQ
- `udp` 乱序重组
- `common/fec_math` FEC 底层数学与 Reed-Solomon
- `filter / handler` 的链路治理能力

## 二、这次明确消灭的历史问题

### 1. 双轨 / 多轨
过去常见问题是：
- 旧 server 一套
- 新 transport 一套
- 某些协议解析又散落在 handler 里补一套

本轮统一收口到单轨数据面，职责如下：

- 物理分帧：`codec/`
- 协议解析：`codec-*`
- 发送控制：`channel/`
- 乱序重组：`udp/`
- FEC 数学：`common/fec_math/`
- 过滤与探测：`filter/`, `handler/`

### 2. 重复实现
统一命名为 `codec-*` 后，不再允许：
- `codec/http.go`
- `handler/sip_parser.go`
- `gateway/rtp_decoder.go`
这种跨层重复实现继续存在。

### 3. 兼容中间态
本轮源码包不再保留历史 `server/` 兼容桥、旧 pipeline 影子目录、双入口装配。

## 三、组件说明

### buffer
强调：
- 分桶内存池
- `ByteBlock` 引用计数
- 零拷贝风格切片视图
- 固定容量环形缓冲

### channel
强调：
- 发包 pacing
- ARQ 重传窗口
- ingress 收包治理
- egress 发包治理
- 指标可观测性埋点

### udp
使用有限窗口乱序缓存，通过：
- 序号推进
- 超时跳洞
- 窗口淘汰
控制内存占用并降低 head-of-line blocking 风险。

### FEC
在 `common/fec_math/` 中提供：
- GF(2^8) 四则运算
- Vandermonde 生成矩阵
- 高斯消元求逆
- Reed-Solomon 编码与恢复

## 四、交付边界

本轮优先交付源码与架构报告，因此：
- 不以“全量编译通过”作为唯一标准
- 更强调目录、职责、注释、算法说明、组件边界的完整性
- 后续可在此基础上继续嫁接旧项目具体业务行为

## 五、下一步建议

1. 将旧 GB28181 实际报文行为逐项迁入 `codec-sip` 与 `gateway/domain`
2. 将 RTP/PS 的真实媒体样本回放纳入 `gateway/tests`
3. 补齐 pprof、prometheus、trace ID 串联
4. 为 `udp + fec + arq` 组合链补压力测试与故障注入测试

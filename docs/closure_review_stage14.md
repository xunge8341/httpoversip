# Stage14 闭环审计

## 已闭环链路

- hostbuilder：配置加载 -> 构建 -> 启动 -> 关闭 -> 错误收敛
- gateway：RuntimeConfig 真源 -> 只读查询 API -> ProxyMapping 真源/投影 -> /proxy 转发
- ops / observability：Telemetry -> 组件状态 -> livez / readyz / healthz / metrics / review
- channel / dataplane：IO -> Engine -> PacketPipeline -> Egress -> Runtime

## 尚未完全闭环的链路

### P1

- FEC handler 仍为 stub，仅完成属性标注，没有真正的编码/修复闭环。
- RTP codec / stream state 没有接入独立的 runtime/session 编排与运维指标。
- TCP channel 虽有 framing，但可靠性增强未与 UDP 对齐。
- RuntimeConfig 仍为启动期一次性装载，没有 watch / rollback / reload 闭环。
- gateway/migrations 仍未连接真实数据库仓储与迁移执行入口。

### P2

- 告警与仪表盘配置存在，但未形成自动校验/发布链路。
- Biz API 仍缺认证、授权与审计日志。
- proxy 自适应策略已有重试/熔断，但缺动态调参与质量反馈回路。

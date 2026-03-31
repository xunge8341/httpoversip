package hostbuilder

type ClosedChainReview struct {
	Closed []string `json:"closed"`
	OpenP1 []string `json:"open_p1"`
	OpenP2 []string `json:"open_p2"`
}

func CurrentClosedChainReview() ClosedChainReview {
	return ClosedChainReview{
		Closed: []string{
			"hostbuilder: 配置加载 -> guardrails 校验/可达性检查 -> 对象装配 -> runtime 启动/关闭 -> Biz/Ops API 启动/关闭 -> 错误收敛",
			"gateway: RuntimeConfig 真源 -> 只读查询 API -> ProxyMapping 真源/投影 -> /proxy 转发",
			"ops/observability: livez/readyz/healthz/metrics/status/runtime/sessions/rtp/rtp-sessions/budgets -> Telemetry -> 组件状态",
			"channel/dataplane: IO -> Engine -> PacketPipeline -> Response Egress -> ACK 批量回流 -> Runtime 错误通道",
			"rtp/runtime: codec-rtp -> sip session processor -> stream service -> maintenance -> ops snapshot",
			"RuntimeConfig 热更新: source polling -> 构建/校验 -> guardrails 检查 -> revision replace -> RTP options apply -> ops snapshot/telemetry",
			"Biz/Ops API 安全边界: Bearer Token 认证 -> health/liveness 最小豁免 -> pprof 受保护",
			"基线约束收口: 安全边界网络模式、MTU/RTP 包长要求、生产发布承载基线条件已收口到 docs/secure_boundary_baseline.md 并由 CI baseline_constraints 门禁检查",
		},
		OpenP1: []string{
			"transport/handler/fec_handler: handler 级 encode/repair 已实现，但系统级 FEC 帧发送、恢复统计与 per-stream 闭环仍未完成",
			"transport/channel/tcp_io: 已补 keepalive/失效重连骨架，但未达到与 UDP 对等的细粒度背压与多连接模型",
			"gateway/migrations 与持久化: 只有 SQL 初稿，尚未接入真正的数据库仓储与迁移执行链",
		},
		OpenP2: []string{
			"告警与仪表盘: configs/prometheus 与 configs/grafana 已存在，但未形成自动校验/发布闭环",
			"Biz API 细粒度安全: 尚无租户隔离、资源级授权、细粒度审计策略闭环",
			"Proxy/Transport 自适应策略: 已有重试/熔断/预算，但还没有基于链路质量的动态调优闭环",
		},
	}
}

package domain

// RuntimeConfig 表示启动阶段 load / normalize / validate 后得到的唯一运行时配置。
// 运行时只认这一个合成结果，不再分别读取多份原始文件。
type RuntimeConfig struct {
	Topology      Topology             `json:"topology"`
	Resources     []Resource           `json:"resources"`
	ProxyMappings []ProxyMappingConfig `json:"proxy_mappings,omitempty"`
	Transport     Transport            `json:"transport"`
	Guardrails    Guardrails           `json:"guardrails"`
}

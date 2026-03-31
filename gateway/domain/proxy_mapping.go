package domain

import (
	"strings"
	"time"
)

// ProxyRequestStrategy 描述代理请求的上行策略。
type ProxyRequestStrategy string

const (
	ProxyRequestDirect        ProxyRequestStrategy = "direct"
	ProxyRequestReverseNotify ProxyRequestStrategy = "reverse_notify"
)

// ProxyMappingEntrypoint 描述一映射一端口模式下的入口绑定。
type ProxyMappingEntrypoint struct {
	Listen string `json:"listen,omitempty"`
}

func (e *ProxyMappingEntrypoint) Normalize() {
	if e == nil {
		return
	}
	e.Listen = strings.TrimSpace(e.Listen)
}

func (e ProxyMappingEntrypoint) HasListen() bool {
	return strings.TrimSpace(e.Listen) != ""
}

// ProxyMappingConfig 表示显式代理/映射配置。
type ProxyMappingConfig struct {
	ID                      string                 `json:"id"`
	ResourceCode            string                 `json:"resource_code,omitempty"`
	Enabled                 bool                   `json:"enabled"`
	PeerNodeID              string                 `json:"peer_node_id,omitempty"`
	Entrypoint              ProxyMappingEntrypoint `json:"entrypoint,omitempty"`
	TargetURL               string                 `json:"target_url,omitempty"`
	Methods                 []string               `json:"methods,omitempty"`
	ResponseMode            ResponseMode           `json:"response_mode,omitempty"`
	RequestStrategy         ProxyRequestStrategy   `json:"request_strategy,omitempty"`
	ConnectTimeoutMS        int                    `json:"connect_timeout_ms,omitempty"`
	RequestTimeoutMS        int                    `json:"request_timeout_ms,omitempty"`
	ResponseTimeoutMS       int                    `json:"response_timeout_ms,omitempty"`
	MaxRequestBodyBytes     int64                  `json:"max_request_body_bytes,omitempty"`
	MaxResponseBodyBytes    int64                  `json:"max_response_body_bytes,omitempty"`
	MaxInlineResponseBody   int64                  `json:"max_inline_response_body,omitempty"`
	MaxRequestBodyMB        int64                  `json:"max_request_body_mb,omitempty"`
	MaxResponseBodyMB       int64                  `json:"max_response_body_mb,omitempty"`
	MaxInlineResponseBodyMB int64                  `json:"max_inline_response_body_mb,omitempty"`
	Description             string                 `json:"description,omitempty"`
	UpdatedAt               time.Time              `json:"updated_at"`
}

func (m *ProxyMappingConfig) Normalize() {
	if m == nil {
		return
	}
	m.ID = strings.TrimSpace(m.ID)
	m.ResourceCode = strings.TrimSpace(m.ResourceCode)
	m.PeerNodeID = strings.TrimSpace(m.PeerNodeID)
	m.TargetURL = strings.TrimSpace(m.TargetURL)
	m.Entrypoint.Normalize()
	m.Description = strings.TrimSpace(m.Description)
	m.ResponseMode = NormalizeResponseMode(m.ResponseMode)
	m.RequestStrategy = NormalizeProxyRequestStrategy(m.RequestStrategy)
	methods := make([]string, 0, len(m.Methods))
	seen := map[string]struct{}{}
	for _, method := range m.Methods {
		trimmed := strings.ToUpper(strings.TrimSpace(method))
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		methods = append(methods, trimmed)
	}
	m.Methods = methods
	m.ApplyMBDefaults()
}

func (m *ProxyMappingConfig) ApplyMBDefaults() {
	if m == nil {
		return
	}
	if m.MaxRequestBodyBytes <= 0 && m.MaxRequestBodyMB > 0 {
		m.MaxRequestBodyBytes = m.MaxRequestBodyMB * 1024 * 1024
	}
	if m.MaxResponseBodyBytes <= 0 && m.MaxResponseBodyMB > 0 {
		m.MaxResponseBodyBytes = m.MaxResponseBodyMB * 1024 * 1024
	}
	if m.MaxInlineResponseBody <= 0 && m.MaxInlineResponseBodyMB > 0 {
		m.MaxInlineResponseBody = m.MaxInlineResponseBodyMB * 1024 * 1024
	}
}

func (m ProxyMappingConfig) HasExecutionTarget() bool {
	return strings.TrimSpace(m.TargetURL) != ""
}

func NormalizeProxyRequestStrategy(strategy ProxyRequestStrategy) ProxyRequestStrategy {
	switch strings.ToLower(strings.TrimSpace(string(strategy))) {
	case string(ProxyRequestReverseNotify):
		return ProxyRequestReverseNotify
	case "", string(ProxyRequestDirect):
		fallthrough
	default:
		return ProxyRequestDirect
	}
}

func (m ProxyMappingConfig) HasEntrypoint() bool {
	return m.Entrypoint.HasListen()
}

func (m ProxyMappingConfig) IngressListen() string {
	return strings.TrimSpace(m.Entrypoint.Listen)
}

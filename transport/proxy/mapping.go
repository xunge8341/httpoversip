package proxy

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Mapping 描述一条代理映射规则。
// 在一映射一端口模式下，IngressListen 表示专属入口绑定；外部 URL 仅替换 IP:Port，Path/Query 原样透传。
type Mapping struct {
	MappingID             string   `json:"mapping_id"`
	DeviceID              string   `json:"device_id"`
	ResourceCode          string   `json:"resource_code,omitempty"`
	Name                  string   `json:"name"`
	Enabled               bool     `json:"enabled"`
	AllowedMethods        []string `json:"allowed_methods,omitempty"`
	TargetBaseURL         string   `json:"target_base_url"`
	ResponseMode          string   `json:"response_mode,omitempty"`
	RequestStrategy       string   `json:"request_strategy,omitempty"`
	ProjectionSource      string   `json:"projection_source,omitempty"`
	IngressListen         string   `json:"ingress_listen,omitempty"`
	TunnelTargetMappingID string   `json:"tunnel_target_mapping_id,omitempty"`
	ConnectTimeoutMS      int64    `json:"connect_timeout_ms,omitempty"`
	RequestTimeoutMS      int64    `json:"request_timeout_ms,omitempty"`
	ResponseHeaderWaitMS  int64    `json:"response_header_wait_ms,omitempty"`
	MaxRequestBodyBytes   int64    `json:"max_request_body_bytes,omitempty"`
	MaxResponseBodyBytes  int64    `json:"max_response_body_bytes,omitempty"`
	MaxInlineResponseBody int64    `json:"max_inline_response_body,omitempty"`
}

// Normalize 统一清理 Mapping 的输入形态。
func (m *Mapping) Normalize() {
	if m == nil {
		return
	}

	m.MappingID = strings.TrimSpace(m.MappingID)
	m.DeviceID = strings.TrimSpace(m.DeviceID)
	m.ResourceCode = strings.TrimSpace(m.ResourceCode)
	m.Name = strings.TrimSpace(m.Name)
	m.TargetBaseURL = strings.TrimSpace(m.TargetBaseURL)
	m.ResponseMode = normalizeProxyResponseMode(m.ResponseMode)
	m.RequestStrategy = normalizeProxyRequestStrategy(m.RequestStrategy)
	m.ProjectionSource = strings.TrimSpace(m.ProjectionSource)
	m.IngressListen = strings.TrimSpace(m.IngressListen)
	m.TunnelTargetMappingID = strings.TrimSpace(m.TunnelTargetMappingID)

	normalizedMethods := make([]string, 0, len(m.AllowedMethods))
	seen := map[string]struct{}{}
	for _, method := range m.AllowedMethods {
		trimmedMethod := strings.ToUpper(strings.TrimSpace(method))
		if trimmedMethod == "" {
			continue
		}
		if _, ok := seen[trimmedMethod]; ok {
			continue
		}
		seen[trimmedMethod] = struct{}{}
		normalizedMethods = append(normalizedMethods, trimmedMethod)
	}
	m.AllowedMethods = normalizedMethods
}

// Validate 对 Mapping 的主链必需字段执行硬校验。
func (m Mapping) Validate() error {
	m.Normalize()

	if m.MappingID == "" {
		return fmt.Errorf("mapping_id is required")
	}
	if m.DeviceID == "" {
		return fmt.Errorf("device_id is required")
	}
	if m.IngressListen != "" {
		if _, err := net.ResolveTCPAddr("tcp", m.IngressListen); err != nil {
			return fmt.Errorf("ingress_listen must be a valid tcp listen address: %w", err)
		}
	}
	if m.TargetBaseURL != "" {
		targetURL, err := url.Parse(m.TargetBaseURL)
		if err != nil {
			return fmt.Errorf("parse target_base_url: %w", err)
		}
		if targetURL.Scheme == "" || targetURL.Host == "" {
			return fmt.Errorf("target_base_url must contain scheme and host")
		}
	}

	for _, method := range m.AllowedMethods {
		if strings.TrimSpace(method) == "" {
			return fmt.Errorf("allowed_methods must not contain empty value")
		}
	}
	if normalizeProxyRequestStrategy(m.RequestStrategy) != m.RequestStrategy {
		return fmt.Errorf("request_strategy must be direct or reverse_notify")
	}
	if normalizeProxyResponseMode(m.ResponseMode) != m.ResponseMode {
		return fmt.Errorf("response_mode must be auto, inline, none or rtp")
	}

	if m.ConnectTimeoutMS < 0 {
		return fmt.Errorf("connect_timeout_ms must be non-negative")
	}
	if m.RequestTimeoutMS < 0 {
		return fmt.Errorf("request_timeout_ms must be non-negative")
	}
	if m.ResponseHeaderWaitMS < 0 {
		return fmt.Errorf("response_header_wait_ms must be non-negative")
	}
	if m.MaxRequestBodyBytes < 0 {
		return fmt.Errorf("max_request_body_bytes must be non-negative")
	}
	if m.MaxResponseBodyBytes < 0 {
		return fmt.Errorf("max_response_body_bytes must be non-negative")
	}
	if m.MaxInlineResponseBody < 0 {
		return fmt.Errorf("max_inline_response_body must be non-negative")
	}

	return nil
}

// Clone 返回 Mapping 的独立副本。
func (m Mapping) Clone() Mapping {
	cloned := m
	if len(m.AllowedMethods) > 0 {
		cloned.AllowedMethods = append([]string(nil), m.AllowedMethods...)
	}
	return cloned
}

package domain

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// ValidateRuntimeConfig 对运行时真源配置执行启动前校验。
func ValidateRuntimeConfig(cfg RuntimeConfig) error {
	if len(cfg.Resources) == 0 {
		return fmt.Errorf("runtime resources must not be empty")
	}
	if strings.TrimSpace(string(cfg.Transport.DefaultResponseMode)) == "" {
		return fmt.Errorf("runtime transport default_response_mode is required")
	}
	if cfg.Transport.BoundaryAppendReserveBytes < 0 {
		return fmt.Errorf("runtime transport boundary_append_reserve_bytes must be non-negative")
	}
	if err := validateTopology(cfg.Topology); err != nil {
		return err
	}
	resourceCodes := make(map[string]struct{}, len(cfg.Resources))
	for idx := range cfg.Resources {
		resource := &cfg.Resources[idx]
		resource.Normalize()
		code := strings.TrimSpace(resource.ResourceCode)
		if code == "" {
			return fmt.Errorf("resource code must not be empty")
		}
		if _, exists := resourceCodes[code]; exists && !cfg.Guardrails.AllowDuplicateResourceCode {
			return fmt.Errorf("duplicate resource code is not allowed: %s", code)
		}
		resourceCodes[code] = struct{}{}
		if resource.PublishMode == PublishModeReversePostOnly {
			if len(resource.Methods) != 1 || !strings.EqualFold(resource.Methods[0], "POST") {
				return fmt.Errorf("reverse_post_only resource must declare POST only: %s", code)
			}
			if !resource.HasExecutionTarget() {
				return fmt.Errorf("reverse_post_only resource must declare target_url: %s", code)
			}
		}
		if resource.HasExecutionTarget() && cfg.Guardrails.RejectLoopbackTarget && isLoopbackURL(resource.TargetURL, cfg.Guardrails.IgnoreLoopbackPlaceholderValues) {
			return fmt.Errorf("loopback target is rejected by guardrails resource=%s target=%s", code, strings.TrimSpace(resource.TargetURL))
		}
	}
	proxyMappingIDs := make(map[string]struct{}, len(cfg.ProxyMappings))
	proxyMappingListens := make(map[string]string, len(cfg.ProxyMappings))
	for idx := range cfg.ProxyMappings {
		mapping := &cfg.ProxyMappings[idx]
		mapping.Normalize()
		mappingID := strings.TrimSpace(mapping.ID)
		if mappingID == "" {
			return fmt.Errorf("proxy mapping id must not be empty")
		}
		if _, exists := proxyMappingIDs[mappingID]; exists {
			return fmt.Errorf("duplicate proxy mapping id is not allowed: %s", mappingID)
		}
		proxyMappingIDs[mappingID] = struct{}{}
		listen := strings.TrimSpace(mapping.IngressListen())
		if listen != "" {
			if err := validateTCPListenAddress(listen); err != nil {
				return fmt.Errorf("proxy mapping %s entrypoint.listen: %w", mappingID, err)
			}
			if existing, ok := proxyMappingListens[listen]; ok && !cfg.Guardrails.AllowDuplicateProxyMappingBind {
				return fmt.Errorf("duplicate proxy mapping entrypoint.listen is not allowed: %s used by %s and %s", listen, existing, mappingID)
			}
			proxyMappingListens[listen] = mappingID
		}
		if cfg.Guardrails.NormalizeRules.RequireResourceCodeExists && strings.TrimSpace(mapping.ResourceCode) != "" {
			if _, ok := resourceCodes[strings.TrimSpace(mapping.ResourceCode)]; !ok {
				return fmt.Errorf("proxy mapping %s references missing resource code %s", mappingID, strings.TrimSpace(mapping.ResourceCode))
			}
		}
		if mapping.RequestStrategy == ProxyRequestReverseNotify {
			if strings.TrimSpace(mapping.ResourceCode) == "" {
				return fmt.Errorf("reverse_notify proxy mapping must declare resource_code: %s", mappingID)
			}
			if len(mapping.Methods) != 1 || !strings.EqualFold(mapping.Methods[0], "POST") {
				return fmt.Errorf("reverse_notify proxy mapping must declare POST only: %s", mappingID)
			}
		}
		if mapping.HasExecutionTarget() && cfg.Guardrails.RejectLoopbackTarget && isLoopbackURL(mapping.TargetURL, cfg.Guardrails.IgnoreLoopbackPlaceholderValues) {
			return fmt.Errorf("loopback target is rejected by guardrails proxy_mapping=%s target=%s", mappingID, strings.TrimSpace(mapping.TargetURL))
		}
	}
	return nil
}

func validateTopology(topology Topology) error {
	localID := strings.TrimSpace(topology.LocalNodeID)
	if localID == "" {
		return fmt.Errorf("topology local_node_id is required")
	}
	nodeIDs := make(map[string]struct{}, len(topology.Nodes))
	localFound := false
	for _, node := range topology.Nodes {
		nodeID := strings.TrimSpace(node.ID)
		if nodeID == "" {
			return fmt.Errorf("topology node id must not be empty")
		}
		if _, exists := nodeIDs[nodeID]; exists {
			return fmt.Errorf("duplicate topology node id is not allowed: %s", nodeID)
		}
		nodeIDs[nodeID] = struct{}{}
		if nodeID == localID {
			localFound = true
		}
	}
	if !localFound {
		return fmt.Errorf("topology local_node_id %s does not exist", localID)
	}
	return nil
}

func isLoopbackURL(target string, placeholders []string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	for _, placeholder := range placeholders {
		if strings.EqualFold(strings.TrimSpace(placeholder), target) {
			return false
		}
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	host := strings.TrimSpace(parsed.Hostname())
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

func validateTCPListenAddress(listen string) error {
	listen = strings.TrimSpace(listen)
	if listen == "" {
		return nil
	}
	if _, err := net.ResolveTCPAddr("tcp", listen); err != nil {
		return fmt.Errorf("invalid tcp listen address %q: %w", listen, err)
	}
	return nil
}

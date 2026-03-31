package hostbuilder

import (
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"time"

	"httpoversip/gateway/domain"
)

func enforceRuntimeGuardrails(cfg domain.RuntimeConfig, logger *slog.Logger) error {
	policy := strings.ToLower(strings.TrimSpace(cfg.Guardrails.StartupReachabilityPolicy))
	if policy == "" {
		return nil
	}
	timeout := 1500 * time.Millisecond
	localNodeID := strings.TrimSpace(cfg.Topology.LocalNodeID)

	for _, resource := range cfg.Resources {
		resource.Normalize()
		if !resource.Enabled || !resource.HasExecutionTarget() {
			continue
		}
		target := strings.TrimSpace(resource.TargetURL)
		parsed, err := url.Parse(target)
		if err != nil {
			return fmt.Errorf("parse resource target %s: %w", resource.ResourceCode, err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			continue
		}
		host := parsed.Hostname()
		port := parsed.Port()
		if port == "" {
			if parsed.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		address := net.JoinHostPort(host, port)
		conn, dialErr := net.DialTimeout("tcp", address, timeout)
		if dialErr == nil {
			_ = conn.Close()
			continue
		}
		if policy == "warn" {
			if logger != nil {
				logger.Warn("startup reachability check failed", "resource_code", resource.ResourceCode, "target", target, "error", dialErr)
			}
			continue
		}
		return fmt.Errorf("startup reachability check failed resource=%s target=%s: %w", resource.ResourceCode, target, dialErr)
	}

	for _, mapping := range cfg.ProxyMappings {
		mapping.Normalize()
		if !mapping.Enabled {
			continue
		}
		peerNodeID := strings.TrimSpace(mapping.PeerNodeID)
		if peerNodeID != "" && !strings.EqualFold(peerNodeID, localNodeID) {
			continue
		}
		target := strings.TrimSpace(mapping.TargetURL)
		if target == "" {
			continue
		}
		parsed, err := url.Parse(target)
		if err != nil {
			return fmt.Errorf("parse proxy mapping target %s: %w", mapping.ID, err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			continue
		}
		host := parsed.Hostname()
		port := parsed.Port()
		if port == "" {
			if parsed.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		address := net.JoinHostPort(host, port)
		conn, dialErr := net.DialTimeout("tcp", address, timeout)
		if dialErr == nil {
			_ = conn.Close()
			continue
		}
		if policy == "warn" {
			if logger != nil {
				logger.Warn("startup reachability check failed", "proxy_mapping_id", mapping.ID, "target", target, "error", dialErr)
			}
			continue
		}
		return fmt.Errorf("startup reachability check failed proxy_mapping=%s target=%s: %w", mapping.ID, target, dialErr)
	}
	return nil
}

package hostbuilder

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"httpoversip/gateway/domain"
	transportproxy "httpoversip/transport/proxy"
)

type ProductionCheckItem struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type ProductionCheckSection struct {
	Name     string                `json:"name"`
	Status   string                `json:"status"`
	Items    []ProductionCheckItem `json:"items,omitempty"`
	Hotspots []string              `json:"hotspots,omitempty"`
}

type ProductionReadinessReport struct {
	GeneratedAt       time.Time              `json:"generated_at"`
	OverallStatus     string                 `json:"overall_status"`
	Summary           string                 `json:"summary"`
	Assembly          ProductionCheckSection `json:"assembly"`
	Runtime           ProductionCheckSection `json:"runtime"`
	Lifecycle         ProductionCheckSection `json:"lifecycle"`
	SessionManagement ProductionCheckSection `json:"session_management"`
	LargeTransfer     ProductionCheckSection `json:"large_transfer"`
	Configuration     ProductionCheckSection `json:"configuration"`
	MappingChain      ProductionCheckSection `json:"mapping_chain"`
	Performance       ProductionCheckSection `json:"performance"`
}

func BuildProductionReadinessReport(ctx context.Context, deps OpsDependencies) ProductionReadinessReport {
	report := ProductionReadinessReport{GeneratedAt: time.Now().UTC()}
	report.Assembly = buildAssemblyCheck(ctx, deps)
	report.Runtime = buildRuntimeCheck(ctx, deps)
	report.Lifecycle = buildLifecycleCheck(deps)
	report.SessionManagement = buildSessionCheck(deps)
	report.LargeTransfer = buildLargeTransferCheck(ctx, deps)
	report.Configuration = buildConfigurationCheck(ctx, deps)
	report.MappingChain = buildMappingChainCheck(ctx, deps)
	report.Performance = buildPerformanceCheck(ctx, deps)

	sections := []ProductionCheckSection{report.Assembly, report.Runtime, report.Lifecycle, report.SessionManagement, report.LargeTransfer, report.Configuration, report.MappingChain, report.Performance}
	overall := "ok"
	warnings := 0
	criticals := 0
	for _, section := range sections {
		switch section.Status {
		case "critical":
			criticals++
		case "warning":
			warnings++
		}
		overall = mergeStatus(overall, section.Status)
	}
	report.OverallStatus = overall
	switch overall {
	case "critical":
		report.Summary = fmt.Sprintf("存在 %d 个关键风险、%d 个警告项，尚未达到工业生产上线就绪。", criticals, warnings)
	case "warning":
		report.Summary = fmt.Sprintf("主链已基本闭环，但仍有 %d 个警告项需要在上线前收口。", warnings)
	default:
		report.Summary = "主链闭环、运行治理与容量基线检查通过，可进入上线联调/压测阶段。"
	}
	return report
}

func buildAssemblyCheck(ctx context.Context, deps OpsDependencies) ProductionCheckSection {
	section := ProductionCheckSection{Name: "assembly", Status: "ok"}
	if deps.RuntimeConfigRepository == nil {
		return ProductionCheckSection{Name: "assembly", Status: "critical", Items: []ProductionCheckItem{{Name: "runtime_config_repository", Status: "critical", Detail: "runtime config repository is not configured"}}}
	}
	if deps.ProxyMappingRepository == nil {
		section.Status = mergeStatus(section.Status, "critical")
		section.Items = append(section.Items, ProductionCheckItem{Name: "proxy_mapping_repository", Status: "critical", Detail: "proxy mapping repository is not configured"})
	}
	state, err := deps.RuntimeConfigRepository.GetRuntimeConfigState(ctx)
	if err != nil {
		section.Status = mergeStatus(section.Status, "critical")
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_state", Status: "critical", Detail: err.Error()})
		return section
	}
	section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_state", Status: "ok", Detail: fmt.Sprintf("revision=%d source_files=%d", state.Revision, len(state.SourceFiles))})
	if strings.TrimSpace(state.Fingerprint) == "" {
		section.Status = mergeStatus(section.Status, "warning")
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_fingerprint", Status: "warning", Detail: "runtime fingerprint is empty"})
	} else {
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_fingerprint", Status: "ok", Detail: state.Fingerprint})
	}
	cfg, err := deps.RuntimeConfigRepository.GetRuntimeConfig(ctx)
	if err != nil {
		section.Status = mergeStatus(section.Status, "critical")
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_config", Status: "critical", Detail: err.Error()})
		return section
	}
	peerCount := 0
	localNode := ""
	for _, node := range cfg.Topology.Nodes {
		if node.Role == domain.NodePeer {
			peerCount++
		}
		if strings.TrimSpace(node.ID) == strings.TrimSpace(cfg.Topology.LocalNodeID) || node.Role == domain.NodeLocal {
			localNode = strings.TrimSpace(node.ID)
		}
	}
	if localNode == "" {
		section.Status = mergeStatus(section.Status, "critical")
		section.Items = append(section.Items, ProductionCheckItem{Name: "topology_local_node", Status: "critical", Detail: "local node id is empty"})
	} else {
		section.Items = append(section.Items, ProductionCheckItem{Name: "topology_local_node", Status: "ok", Detail: localNode})
	}
	if peerCount == 0 {
		section.Status = mergeStatus(section.Status, "warning")
		section.Items = append(section.Items, ProductionCheckItem{Name: "topology_peers", Status: "warning", Detail: "no peer nodes configured"})
	} else {
		section.Items = append(section.Items, ProductionCheckItem{Name: "topology_peers", Status: "ok", Detail: fmt.Sprintf("peers=%d", peerCount)})
	}
	if deps.GB28181Service == nil {
		section.Status = mergeStatus(section.Status, "critical")
		section.Items = append(section.Items, ProductionCheckItem{Name: "gb28181_service", Status: "critical", Detail: "gb28181 service is not configured"})
	}
	return section
}

func buildRuntimeCheck(ctx context.Context, deps OpsDependencies) ProductionCheckSection {
	section := ProductionCheckSection{Name: "runtime", Status: "ok"}
	if deps.GB28181Service == nil {
		return ProductionCheckSection{Name: "runtime", Status: "critical", Items: []ProductionCheckItem{{Name: "gb28181_service", Status: "critical", Detail: "gb28181 service is not configured"}}}
	}
	governance := deps.GB28181Service.SnapshotResilienceGovernance()
	fragmentStore := deps.GB28181Service.SnapshotFragmentStore()
	peers := deps.GB28181Service.SnapshotPeers()
	section.Status = mergeStatus(section.Status, governance.Severity)
	section.Items = append(section.Items,
		ProductionCheckItem{Name: "governance", Status: normalizeSectionStatus(governance.Severity), Detail: fmt.Sprintf("mode=%s alerts=%d", governance.Mode, len(governance.Alerts))},
		ProductionCheckItem{Name: "fragment_store", Status: "ok", Detail: fmt.Sprintf("active_requests=%d fragment_bytes=%d", fragmentStore.ActiveRequests, fragmentStore.FragmentBytes)},
		ProductionCheckItem{Name: "peer_runtime", Status: statusFromCount(len(peers), false), Detail: fmt.Sprintf("peers=%d", len(peers))},
	)
	if fragmentStore.ActiveRequests >= 512 {
		section.Hotspots = append(section.Hotspots, fmt.Sprintf("fragment store active requests is high: %d", fragmentStore.ActiveRequests))
		section.Status = mergeStatus(section.Status, "warning")
	}
	if governance.PendingReverseTotal >= 16 {
		section.Hotspots = append(section.Hotspots, fmt.Sprintf("reverse pending backlog is elevated: %d", governance.PendingReverseTotal))
	}
	return section
}

func buildLifecycleCheck(deps OpsDependencies) ProductionCheckSection {
	section := ProductionCheckSection{Name: "lifecycle", Status: "ok"}
	if deps.GB28181Service == nil {
		return ProductionCheckSection{Name: "lifecycle", Status: "critical", Items: []ProductionCheckItem{{Name: "gb28181_service", Status: "critical", Detail: "gb28181 service is not configured"}}}
	}
	cfg := deps.GB28181Service.SnapshotServiceConfig()
	addDurationCheck := func(name string, v time.Duration) {
		status := "ok"
		detail := v.String()
		if v <= 0 {
			status = "critical"
			section.Status = mergeStatus(section.Status, "critical")
			detail = "must be greater than 0"
		}
		section.Items = append(section.Items, ProductionCheckItem{Name: name, Status: status, Detail: detail})
	}
	addDurationCheck("keepalive_ttl", cfg.KeepaliveTTL)
	addDurationCheck("subscription_ttl", cfg.SubscriptionTTL)
	addDurationCheck("reverse_request_ttl", cfg.ReverseRequestTTL)
	addDurationCheck("reverse_result_ttl", cfg.ReverseResultTTL)
	addDurationCheck("reassembly_ttl", cfg.Fragmentation.ReassemblyTTL)
	if strings.TrimSpace(cfg.RuntimeStatePath) == "" {
		section.Status = mergeStatus(section.Status, "critical")
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_state_path", Status: "critical", Detail: "runtime state path is empty"})
	} else {
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_state_path", Status: "ok", Detail: cfg.RuntimeStatePath})
		section.Hotspots = append(section.Hotspots, "runtime state persists to single-node local file; ensure local disk IO and backup policy are acceptable")
	}
	return section
}

func buildSessionCheck(deps OpsDependencies) ProductionCheckSection {
	section := ProductionCheckSection{Name: "session_management", Status: "ok"}
	if deps.SessionRegistry == nil {
		section.Status = "warning"
		section.Items = append(section.Items, ProductionCheckItem{Name: "session_registry", Status: "warning", Detail: "session registry is not configured"})
		return section
	}
	bindings := deps.SessionRegistry.Snapshot()
	status := "ok"
	if len(bindings) == 0 {
		status = "warning"
		section.Status = mergeStatus(section.Status, status)
	}
	section.Items = append(section.Items, ProductionCheckItem{Name: "session_bindings", Status: status, Detail: fmt.Sprintf("bindings=%d", len(bindings))})
	if deps.GB28181Service != nil {
		peers := deps.GB28181Service.SnapshotPeers()
		active := 0
		now := time.Now().UTC()
		for _, peer := range peers {
			if !peer.SubscriptionExpiresAt.IsZero() && peer.SubscriptionExpiresAt.After(now) {
				active++
			}
		}
		section.Items = append(section.Items, ProductionCheckItem{Name: "catalog_subscriptions", Status: statusFromCount(active, false), Detail: fmt.Sprintf("active=%d total_peers=%d", active, len(peers))})
	}
	return section
}

func buildLargeTransferCheck(ctx context.Context, deps OpsDependencies) ProductionCheckSection {
	section := ProductionCheckSection{Name: "large_transfer", Status: "ok"}
	if deps.RuntimeConfigRepository == nil || deps.ProxyMappingRepository == nil || deps.GB28181Service == nil {
		return ProductionCheckSection{Name: "large_transfer", Status: "critical", Items: []ProductionCheckItem{{Name: "dependencies", Status: "critical", Detail: "runtime config / mapping repo / gb28181 service must all be configured"}}}
	}
	cfg := deps.GB28181Service.SnapshotServiceConfig()
	mappings, err := deps.ProxyMappingRepository.ListMappings(ctx)
	if err != nil {
		section.Status = "critical"
		section.Items = append(section.Items, ProductionCheckItem{Name: "proxy_mappings", Status: "critical", Detail: err.Error()})
		return section
	}
	maxReq := int64(0)
	maxResp := int64(0)
	maxInline := int64(0)
	for _, item := range mappings {
		if item.MaxRequestBodyBytes > maxReq {
			maxReq = item.MaxRequestBodyBytes
		}
		if item.MaxResponseBodyBytes > maxResp {
			maxResp = item.MaxResponseBodyBytes
		}
		if item.MaxInlineResponseBody > maxInline {
			maxInline = item.MaxInlineResponseBody
		}
	}
	fragCeiling := int64(cfg.Fragmentation.MaxChunks * cfg.Fragmentation.TargetRawChunkBytes)
	if cfg.Fragmentation.MaxBodyBytes > 0 && int64(cfg.Fragmentation.MaxBodyBytes) < fragCeiling {
		fragCeiling = int64(cfg.Fragmentation.MaxBodyBytes)
	}
	section.Items = append(section.Items,
		ProductionCheckItem{Name: "fragmentation_ceiling", Status: "ok", Detail: fmt.Sprintf("estimated_bytes=%d max_body=%d max_chunks=%d target_chunk=%d", fragCeiling, cfg.Fragmentation.MaxBodyBytes, cfg.Fragmentation.MaxChunks, cfg.Fragmentation.TargetRawChunkBytes)},
		ProductionCheckItem{Name: "mapping_request_limit", Status: "ok", Detail: fmt.Sprintf("max_request_body_bytes=%d", maxReq)},
		ProductionCheckItem{Name: "mapping_response_limit", Status: "ok", Detail: fmt.Sprintf("max_response_body_bytes=%d max_inline_response_body=%d", maxResp, maxInline)},
	)
	if maxReq > fragCeiling || maxResp > fragCeiling {
		section.Status = mergeStatus(section.Status, "warning")
		section.Hotspots = append(section.Hotspots, fmt.Sprintf("mapping body limits exceed current fragment plan ceiling req=%d resp=%d ceiling=%d", maxReq, maxResp, fragCeiling))
	}
	if cfg.Fragmentation.MaxChunks < 64 {
		section.Status = mergeStatus(section.Status, "warning")
		section.Hotspots = append(section.Hotspots, fmt.Sprintf("max_chunks=%d may constrain super-large request/response bodies", cfg.Fragmentation.MaxChunks))
	}
	return section
}

func buildConfigurationCheck(ctx context.Context, deps OpsDependencies) ProductionCheckSection {
	section := ProductionCheckSection{Name: "configuration", Status: "ok"}
	if deps.RuntimeConfigRepository == nil {
		return ProductionCheckSection{Name: "configuration", Status: "critical", Items: []ProductionCheckItem{{Name: "runtime_config_repository", Status: "critical", Detail: "runtime config repository is not configured"}}}
	}
	cfg, err := deps.RuntimeConfigRepository.GetRuntimeConfig(ctx)
	if err != nil {
		section.Status = "critical"
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_config", Status: "critical", Detail: err.Error()})
		return section
	}
	if err := domain.ValidateRuntimeConfig(cfg); err != nil {
		section.Status = "critical"
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_validation", Status: "critical", Detail: err.Error()})
	} else {
		section.Items = append(section.Items, ProductionCheckItem{Name: "runtime_validation", Status: "ok", Detail: fmt.Sprintf("resources=%d proxy_mappings=%d", len(cfg.Resources), len(cfg.ProxyMappings))})
	}
	return section
}

func buildMappingChainCheck(ctx context.Context, deps OpsDependencies) ProductionCheckSection {
	section := ProductionCheckSection{Name: "mapping_chain", Status: "ok"}
	if deps.RuntimeConfigRepository == nil || deps.ProxyMappingRepository == nil {
		return ProductionCheckSection{Name: "mapping_chain", Status: "critical", Items: []ProductionCheckItem{{Name: "dependencies", Status: "critical", Detail: "runtime config repository and proxy mapping repository are required"}}}
	}
	resources, err := deps.RuntimeConfigRepository.ListResources(ctx)
	if err != nil {
		section.Status = "critical"
		section.Items = append(section.Items, ProductionCheckItem{Name: "resources", Status: "critical", Detail: err.Error()})
		return section
	}
	mappings, err := deps.ProxyMappingRepository.ListMappings(ctx)
	if err != nil {
		section.Status = "critical"
		section.Items = append(section.Items, ProductionCheckItem{Name: "proxy_mappings", Status: "critical", Detail: err.Error()})
		return section
	}
	resourceByCode := make(map[string]domain.Resource, len(resources))
	for _, resource := range resources {
		resource.Normalize()
		resourceByCode[strings.TrimSpace(resource.ResourceCode)] = resource
	}
	mappingByID := make(map[string]transportproxy.Mapping, len(mappings))
	for _, mapping := range mappings {
		mapping.Normalize()
		mappingByID[mapping.MappingID] = mapping
	}
	unresolved := make([]string, 0)
	reverseReady := 0
	for _, mapping := range mappings {
		if mapping.RequestStrategy == string(domain.ProxyRequestReverseNotify) {
			resource, ok := resourceByCode[strings.TrimSpace(mapping.ResourceCode)]
			if !ok {
				unresolved = append(unresolved, mapping.MappingID+":missing_resource")
				continue
			}
			if resource.PublishMode != domain.PublishModeReversePostOnly {
				section.Hotspots = append(section.Hotspots, fmt.Sprintf("reverse mapping %s is bound to resource %s without reverse_post_only publish_mode", mapping.MappingID, resource.ResourceCode))
				section.Status = mergeStatus(section.Status, "warning")
			}
			reverseReady++
		}
		if strings.TrimSpace(mapping.ResourceCode) != "" {
			if _, ok := resourceByCode[strings.TrimSpace(mapping.ResourceCode)]; !ok && !strings.HasPrefix(mapping.MappingID, "catalog.") {
				unresolved = append(unresolved, mapping.MappingID+":resource_ref_missing")
			}
		}
		if strings.TrimSpace(mapping.TunnelTargetMappingID) != "" && strings.HasPrefix(mapping.MappingID, "catalog.") {
			if _, ok := mappingByID[mapping.TunnelTargetMappingID]; !ok {
				section.Hotspots = append(section.Hotspots, fmt.Sprintf("catalog mapping %s references tunnel target %s not currently projected", mapping.MappingID, mapping.TunnelTargetMappingID))
			}
		}
	}
	sort.Strings(unresolved)
	status := "ok"
	if len(unresolved) > 0 {
		status = "critical"
		section.Status = mergeStatus(section.Status, status)
	}
	section.Items = append(section.Items,
		ProductionCheckItem{Name: "mapping_projection", Status: "ok", Detail: fmt.Sprintf("resources=%d projected_mappings=%d reverse_ready=%d", len(resources), len(mappings), reverseReady)},
		ProductionCheckItem{Name: "mapping_unresolved", Status: status, Detail: strings.Join(unresolved, ", ")},
	)
	return section
}

func buildPerformanceCheck(ctx context.Context, deps OpsDependencies) ProductionCheckSection {
	section := ProductionCheckSection{Name: "performance", Status: "ok"}
	if deps.GB28181Service == nil {
		return ProductionCheckSection{Name: "performance", Status: "warning", Items: []ProductionCheckItem{{Name: "gb28181_service", Status: "warning", Detail: "gb28181 service is not configured"}}}
	}
	gov := deps.GB28181Service.SnapshotResilienceGovernance()
	policy := gov.EffectivePolicy
	section.Items = append(section.Items,
		ProductionCheckItem{Name: "adaptive_policy", Status: normalizeSectionStatus(gov.Severity), Detail: fmt.Sprintf("mode=%s target_chunk=%d inline_budget=%d fec=%t", policy.Mode, policy.TargetRawChunkBytes, policy.InlineMessageBudgetBytes, policy.FECEnabled)},
		ProductionCheckItem{Name: "adaptive_window", Status: "ok", Detail: fmt.Sprintf("missing_delta=%d replay_suppressed_delta=%d reverse_pending_peak=%d", gov.AdaptiveWindow.MissingChunkDelta, gov.AdaptiveWindow.ReplaySuppressedDelta, gov.AdaptiveWindow.ReversePendingPeak)},
	)
	if gov.AdaptiveWindow.ReplaySuppressedDelta > 0 {
		section.Hotspots = append(section.Hotspots, "recent replay suppression indicates packet budget pressure or retransmission amplification")
		section.Status = mergeStatus(section.Status, "warning")
	}
	if gov.AdaptiveWindow.ActiveTransactionPeak >= 64 {
		section.Hotspots = append(section.Hotspots, fmt.Sprintf("active transaction peak is high: %d", gov.AdaptiveWindow.ActiveTransactionPeak))
		section.Status = mergeStatus(section.Status, "warning")
	}
	if deps.ProxyMappingRepository != nil {
		mappings, err := deps.ProxyMappingRepository.ListMappings(ctx)
		if err == nil {
			if len(mappings) > 0 {
				for _, item := range mappings {
					if item.MaxInlineResponseBody > 0 && item.MaxInlineResponseBody > int64(policy.InlineMessageBudgetBytes) {
						section.Hotspots = append(section.Hotspots, fmt.Sprintf("mapping %s inline response budget (%d) exceeds current adaptive inline envelope (%d)", item.MappingID, item.MaxInlineResponseBody, policy.InlineMessageBudgetBytes))
						section.Status = mergeStatus(section.Status, "warning")
						break
					}
				}
			}
		}
	}
	if len(section.Hotspots) == 0 {
		section.Items = append(section.Items, ProductionCheckItem{Name: "hotspot_scan", Status: "ok", Detail: "no immediate performance hotspot flagged by static/runtime heuristics"})
	}
	return section
}

func mergeStatus(current, next string) string {
	order := map[string]int{"ok": 0, "warning": 1, "critical": 2}
	if order[strings.TrimSpace(next)] > order[strings.TrimSpace(current)] {
		return strings.TrimSpace(next)
	}
	if strings.TrimSpace(current) == "" {
		return normalizeSectionStatus(next)
	}
	return normalizeSectionStatus(current)
}

func normalizeSectionStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "critical":
		return "critical"
	case "warning", "degraded":
		return "warning"
	default:
		return "ok"
	}
}

func statusFromCount(v int, criticalOnZero bool) string {
	if v > 0 {
		return "ok"
	}
	if criticalOnZero {
		return "critical"
	}
	return "warning"
}

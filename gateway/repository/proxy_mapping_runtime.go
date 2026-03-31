package repository

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"httpoversip/gateway/domain"
	gb28181service "httpoversip/transport/gb28181"
	transportproxy "httpoversip/transport/proxy"
)

// RuntimeProxyMappingRepository 把 resources / proxy_mappings 真源投影为只读代理映射。
// 这样可以避免 resource、mapping、runtime route 三套真源并存。
type RuntimeProxyMappingRepository struct {
	runtime               RuntimeConfigRepository
	remoteCatalogProvider func() []gb28181service.RemoteCatalogResource
	mu                    sync.RWMutex
	cache                 runtimeProxyMappingCache
}

type runtimeProxyMappingCache struct {
	revision uint64
	items    []transportproxy.Mapping
	index    map[string]transportproxy.Mapping
}

func NewRuntimeProxyMappingRepository(runtimeRepo RuntimeConfigRepository) *RuntimeProxyMappingRepository {
	return &RuntimeProxyMappingRepository{runtime: runtimeRepo}
}

func (r *RuntimeProxyMappingRepository) WithRemoteCatalogProvider(provider func() []gb28181service.RemoteCatalogResource) *RuntimeProxyMappingRepository {
	if r == nil {
		return nil
	}
	r.remoteCatalogProvider = provider
	return r
}

func (r *RuntimeProxyMappingRepository) ListMappings(ctx context.Context) ([]transportproxy.Mapping, error) {
	if r == nil || r.runtime == nil {
		return nil, nil
	}
	cache, err := r.ensureCache(ctx)
	if err != nil {
		return nil, err
	}
	return cloneProjectedMappings(cache.items), nil
}

func (r *RuntimeProxyMappingRepository) GetMapping(ctx context.Context, mappingID string) (transportproxy.Mapping, bool, error) {
	cache, err := r.ensureCache(ctx)
	if err != nil {
		return transportproxy.Mapping{}, false, err
	}
	item, ok := cache.index[strings.TrimSpace(mappingID)]
	if !ok {
		return transportproxy.Mapping{}, false, nil
	}
	return item, true, nil
}

func (r *RuntimeProxyMappingRepository) ensureCache(ctx context.Context) (runtimeProxyMappingCache, error) {
	state, err := r.runtime.GetRuntimeConfigState(ctx)
	if err != nil {
		return runtimeProxyMappingCache{}, err
	}
	revision := state.Revision
	r.mu.RLock()
	cached := r.cache
	if cached.revision == revision && cached.index != nil {
		r.mu.RUnlock()
		return cloneRuntimeProxyMappingCache(cached), nil
	}
	r.mu.RUnlock()

	cache, err := r.rebuildCache(ctx, revision)
	if err != nil {
		return runtimeProxyMappingCache{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache.revision == revision && r.cache.index != nil {
		return cloneRuntimeProxyMappingCache(r.cache), nil
	}
	r.cache = cache
	return cloneRuntimeProxyMappingCache(cache), nil
}

func (r *RuntimeProxyMappingRepository) rebuildCache(ctx context.Context, revision uint64) (runtimeProxyMappingCache, error) {
	topology, err := r.runtime.GetTopology(ctx)
	if err != nil {
		return runtimeProxyMappingCache{}, err
	}
	resources, err := r.runtime.ListResources(ctx)
	if err != nil {
		return runtimeProxyMappingCache{}, err
	}
	proxyConfigs, err := r.runtime.ListProxyMappings(ctx)
	if err != nil {
		return runtimeProxyMappingCache{}, err
	}

	resourceIndex := buildResourceIndex(resources)
	dedup := map[string]transportproxy.Mapping{}
	for _, resource := range resources {
		mapping, ok := resourceToMapping(resource, topology)
		if ok {
			dedup[mapping.MappingID] = mapping
		}
	}
	for _, cfg := range proxyConfigs {
		mapping, ok := proxyConfigToMapping(cfg, topology, resourceIndex)
		if ok {
			dedup[mapping.MappingID] = mapping
		}
	}
	if r.remoteCatalogProvider != nil {
		for _, item := range r.remoteCatalogProvider() {
			mapping, ok := remoteCatalogToMapping(item)
			if ok {
				dedup[mapping.MappingID] = mapping
			}
		}
	}

	items := make([]transportproxy.Mapping, 0, len(dedup))
	index := make(map[string]transportproxy.Mapping, len(dedup))
	for _, item := range dedup {
		items = append(items, item)
		index[strings.TrimSpace(item.MappingID)] = item
	}
	sort.Slice(items, func(i, j int) bool { return items[i].MappingID < items[j].MappingID })
	return runtimeProxyMappingCache{revision: revision, items: items, index: index}, nil
}

func cloneRuntimeProxyMappingCache(cache runtimeProxyMappingCache) runtimeProxyMappingCache {
	cloned := runtimeProxyMappingCache{revision: cache.revision, items: cloneProjectedMappings(cache.items), index: map[string]transportproxy.Mapping{}}
	for key, item := range cache.index {
		cloned.index[key] = item
	}
	return cloned
}

func cloneProjectedMappings(items []transportproxy.Mapping) []transportproxy.Mapping {
	if len(items) == 0 {
		return nil
	}
	return append([]transportproxy.Mapping(nil), items...)
}

func resourceToMapping(resource domain.Resource, topology domain.Topology) (transportproxy.Mapping, bool) {
	resource.Normalize()
	if !resource.Enabled || !resource.HasExecutionTarget() {
		return transportproxy.Mapping{}, false
	}
	mappingID := strings.TrimSpace(resource.ID)
	if mappingID == "" {
		mappingID = transportproxy.NormalizeResourceMappingIdentifier(strings.TrimSpace(resource.ResourceCode))
	}
	mapping := transportproxy.Mapping{
		MappingID:             mappingID,
		DeviceID:              resolveDefaultPeerDeviceID(topology),
		ResourceCode:          strings.TrimSpace(resource.ResourceCode),
		Name:                  firstNonEmpty(strings.TrimSpace(resource.Name), strings.TrimSpace(resource.ResourceCode), mappingID),
		Enabled:               resource.Enabled,
		AllowedMethods:        append([]string(nil), resource.Methods...),
		TargetBaseURL:         strings.TrimSpace(resource.TargetURL),
		ResponseMode:          string(resource.ResponseMode),
		ProjectionSource:      "resource_local",
		TunnelTargetMappingID: mappingID,
	}
	mapping.Normalize()
	if err := mapping.Validate(); err != nil {
		return transportproxy.Mapping{}, false
	}
	return mapping, true
}

func proxyConfigToMapping(cfg domain.ProxyMappingConfig, topology domain.Topology, resources map[string]domain.Resource) (transportproxy.Mapping, bool) {
	cfg.Normalize()
	if !cfg.Enabled {
		return transportproxy.Mapping{}, false
	}
	resourceCode := strings.TrimSpace(cfg.ResourceCode)
	targetBaseURL := strings.TrimSpace(cfg.TargetURL)
	tunnelTargetMappingID := ""
	if resourceCode != "" {
		tunnelTargetMappingID = transportproxy.NormalizeResourceMappingIdentifier(resourceCode)
		if resource, ok := resources[resourceCode]; ok && resource.HasExecutionTarget() {
			targetBaseURL = strings.TrimSpace(resource.TargetURL)
		}
	}
	mapping := transportproxy.Mapping{
		MappingID:             cfg.ID,
		DeviceID:              resolvePeerDeviceID(cfg.PeerNodeID, topology),
		ResourceCode:          resourceCode,
		Name:                  firstNonEmpty(cfg.Description, cfg.ID),
		Enabled:               cfg.Enabled,
		AllowedMethods:        append([]string(nil), cfg.Methods...),
		TargetBaseURL:         targetBaseURL,
		ResponseMode:          string(cfg.ResponseMode),
		RequestStrategy:       string(cfg.RequestStrategy),
		ProjectionSource:      "proxy_config",
		IngressListen:         cfg.IngressListen(),
		TunnelTargetMappingID: tunnelTargetMappingID,
		ConnectTimeoutMS:      int64(cfg.ConnectTimeoutMS),
		RequestTimeoutMS:      int64(cfg.RequestTimeoutMS),
		ResponseHeaderWaitMS:  int64(cfg.ResponseTimeoutMS),
		MaxRequestBodyBytes:   cfg.MaxRequestBodyBytes,
		MaxResponseBodyBytes:  cfg.MaxResponseBodyBytes,
		MaxInlineResponseBody: cfg.MaxInlineResponseBody,
	}
	mapping.Normalize()
	if err := mapping.Validate(); err != nil {
		return transportproxy.Mapping{}, false
	}
	return mapping, true
}

func remoteCatalogToMapping(item gb28181service.RemoteCatalogResource) (transportproxy.Mapping, bool) {
	resourceCode := strings.TrimSpace(item.ResourceCode)
	peerDeviceID := strings.TrimSpace(item.PeerDeviceID)
	if resourceCode == "" || peerDeviceID == "" {
		return transportproxy.Mapping{}, false
	}
	methods := parseMethodList(item.MethodList)
	strategy := "direct"
	if len(methods) == 1 && strings.EqualFold(methods[0], "POST") {
		strategy = "reverse_notify"
	}
	mapping := transportproxy.Mapping{
		MappingID:             "catalog." + resourceCode,
		DeviceID:              peerDeviceID,
		ResourceCode:          resourceCode,
		Name:                  firstNonEmpty(strings.TrimSpace(item.Name), resourceCode),
		Enabled:               true,
		AllowedMethods:        methods,
		ResponseMode:          strings.TrimSpace(item.ResponseMode),
		RequestStrategy:       strategy,
		ProjectionSource:      "remote_catalog_autogen",
		TunnelTargetMappingID: transportproxy.NormalizeResourceMappingIdentifier(resourceCode),
	}
	mapping.Normalize()
	if err := mapping.Validate(); err != nil {
		return transportproxy.Mapping{}, false
	}
	return mapping, true
}

func parseMethodList(raw string) []string {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	methods := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, part := range parts {
		method := strings.ToUpper(strings.TrimSpace(part))
		if method == "" {
			continue
		}
		if _, ok := seen[method]; ok {
			continue
		}
		seen[method] = struct{}{}
		methods = append(methods, method)
	}
	return methods
}

func resolvePeerDeviceID(peerNodeID string, topology domain.Topology) string {
	if trimmed := strings.TrimSpace(peerNodeID); trimmed != "" {
		for _, node := range topology.Nodes {
			if !strings.EqualFold(strings.TrimSpace(node.ID), trimmed) {
				continue
			}
			if !node.Enabled {
				return ""
			}
			return strings.TrimSpace(node.DeviceID)
		}
		return ""
	}
	return resolveDefaultPeerDeviceID(topology)
}

func resolveDefaultPeerDeviceID(topology domain.Topology) string {
	resolved := ""
	for _, node := range topology.Nodes {
		if !node.Enabled || node.Role != domain.NodePeer {
			continue
		}
		deviceID := strings.TrimSpace(node.DeviceID)
		if deviceID == "" {
			continue
		}
		if resolved != "" {
			return ""
		}
		resolved = deviceID
	}
	return resolved
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return fmt.Sprintf("unknown")
}

func buildResourceIndex(resources []domain.Resource) map[string]domain.Resource {
	index := make(map[string]domain.Resource, len(resources))
	for _, resource := range resources {
		resource.Normalize()
		code := strings.TrimSpace(resource.ResourceCode)
		if code == "" {
			continue
		}
		index[code] = resource
	}
	return index
}

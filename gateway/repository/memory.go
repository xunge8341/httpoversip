package repository

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"httpoversip/gateway/domain"
)

// MemoryRuntimeConfigRepository 是线程安全的运行时配置内存仓储。
//
// 设计约束：
//   - 读取路径只暴露一个真源，不允许旁路读取原始配置文件。
//   - 热更新只在校验通过后执行原子替换。
//   - 替换失败只记录状态，不污染当前生效配置。
type MemoryRuntimeConfigRepository struct {
	mu    sync.RWMutex
	state RuntimeConfigState
}

// NewMemoryRuntimeConfigRepository 创建新的内存配置仓储。
func NewMemoryRuntimeConfigRepository(config domain.RuntimeConfig, metadata RuntimeConfigMetadata) *MemoryRuntimeConfigRepository {
	loadedAt := metadata.LoadedAt
	if loadedAt.IsZero() {
		loadedAt = time.Now()
	}
	status := strings.TrimSpace(metadata.Reason)
	if status == "" {
		status = "startup"
	}
	return &MemoryRuntimeConfigRepository{
		state: RuntimeConfigState{
			Revision:         1,
			ActiveSince:      loadedAt,
			LastReloadAt:     loadedAt,
			LastReloadStatus: status,
			SourceFiles:      cloneStrings(metadata.SourceFiles),
			Fingerprint:      strings.TrimSpace(metadata.Fingerprint),
			Config:           cloneRuntimeConfig(config),
		},
	}
}

func (r *MemoryRuntimeConfigRepository) GetRuntimeConfig(_ context.Context) (domain.RuntimeConfig, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneRuntimeConfig(r.state.Config), nil
}

func (r *MemoryRuntimeConfigRepository) GetRuntimeConfigState(_ context.Context) (RuntimeConfigState, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneRuntimeConfigState(r.state), nil
}

func (r *MemoryRuntimeConfigRepository) ReplaceRuntimeConfig(_ context.Context, config domain.RuntimeConfig, metadata RuntimeConfigMetadata) (RuntimeConfigState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	loadedAt := metadata.LoadedAt
	if loadedAt.IsZero() {
		loadedAt = time.Now()
	}
	status := strings.TrimSpace(metadata.Reason)
	if status == "" {
		status = "hot-reloaded"
	}
	r.state.Revision++
	r.state.ActiveSince = loadedAt
	r.state.LastReloadAt = loadedAt
	r.state.LastReloadStatus = status
	r.state.LastReloadError = ""
	r.state.SourceFiles = cloneStrings(metadata.SourceFiles)
	r.state.Fingerprint = strings.TrimSpace(metadata.Fingerprint)
	r.state.Config = cloneRuntimeConfig(config)
	return cloneRuntimeConfigState(r.state), nil
}

func (r *MemoryRuntimeConfigRepository) MarkReloadFailure(_ context.Context, failure RuntimeConfigFailure) (RuntimeConfigState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	failedAt := failure.FailedAt
	if failedAt.IsZero() {
		failedAt = time.Now()
	}
	r.state.LastReloadAt = failedAt
	r.state.LastReloadStatus = "failed"
	if failure.Err != nil {
		r.state.LastReloadError = failure.Err.Error()
	}
	if len(failure.SourceFiles) > 0 {
		r.state.SourceFiles = cloneStrings(failure.SourceFiles)
	}
	if strings.TrimSpace(failure.Fingerprint) != "" {
		r.state.Fingerprint = strings.TrimSpace(failure.Fingerprint)
	}
	return cloneRuntimeConfigState(r.state), nil
}

func (r *MemoryRuntimeConfigRepository) GetTopology(_ context.Context) (domain.Topology, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneTopology(r.state.Config.Topology), nil
}

func (r *MemoryRuntimeConfigRepository) ListResources(_ context.Context) ([]domain.Resource, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneResources(r.state.Config.Resources), nil
}

func (r *MemoryRuntimeConfigRepository) GetResource(_ context.Context, resourceCode string) (domain.Resource, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	trimmedCode := strings.TrimSpace(resourceCode)
	for _, item := range r.state.Config.Resources {
		if strings.EqualFold(strings.TrimSpace(item.ResourceCode), trimmedCode) {
			return item, true, nil
		}
	}
	return domain.Resource{}, false, nil
}

func (r *MemoryRuntimeConfigRepository) ListProxyMappings(_ context.Context) ([]domain.ProxyMappingConfig, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneProxyMappings(r.state.Config.ProxyMappings), nil
}

func (r *MemoryRuntimeConfigRepository) GetProxyMapping(_ context.Context, mappingID string) (domain.ProxyMappingConfig, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	trimmedID := strings.TrimSpace(mappingID)
	for _, item := range r.state.Config.ProxyMappings {
		if strings.EqualFold(strings.TrimSpace(item.ID), trimmedID) {
			return item, true, nil
		}
	}
	return domain.ProxyMappingConfig{}, false, nil
}

func cloneRuntimeConfigState(state RuntimeConfigState) RuntimeConfigState {
	cloned := state
	cloned.SourceFiles = cloneStrings(state.SourceFiles)
	cloned.Config = cloneRuntimeConfig(state.Config)
	return cloned
}

func cloneRuntimeConfig(config domain.RuntimeConfig) domain.RuntimeConfig {
	cloned := config
	cloned.Topology = cloneTopology(config.Topology)
	cloned.Resources = cloneResources(config.Resources)
	cloned.ProxyMappings = cloneProxyMappings(config.ProxyMappings)
	return cloned
}

func cloneTopology(topology domain.Topology) domain.Topology {
	cloned := topology
	cloned.Nodes = append([]domain.Node(nil), topology.Nodes...)
	sort.Slice(cloned.Nodes, func(i, j int) bool {
		return cloned.Nodes[i].ID < cloned.Nodes[j].ID
	})
	return cloned
}

func cloneResources(items []domain.Resource) []domain.Resource {
	cloned := append([]domain.Resource(nil), items...)
	sort.Slice(cloned, func(i, j int) bool {
		return cloned[i].ResourceCode < cloned[j].ResourceCode
	})
	return cloned
}

func cloneProxyMappings(items []domain.ProxyMappingConfig) []domain.ProxyMappingConfig {
	cloned := append([]domain.ProxyMappingConfig(nil), items...)
	sort.Slice(cloned, func(i, j int) bool {
		return cloned[i].ID < cloned[j].ID
	})
	return cloned
}

func cloneStrings(values []string) []string {
	return append([]string(nil), values...)
}

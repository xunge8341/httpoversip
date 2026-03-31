package repository

import (
	"context"
	"errors"
	"time"

	"httpoversip/gateway/domain"
	transportproxy "httpoversip/transport/proxy"
)

var (
	// ErrProxyMappingNotFound 表示未找到对应代理映射。
	ErrProxyMappingNotFound = errors.New("proxy mapping not found")
)

// RuntimeConfigMetadata 描述一次成功装载的运行时配置元数据。
type RuntimeConfigMetadata struct {
	SourceFiles []string
	Fingerprint string
	Reason      string
	LoadedAt    time.Time
}

// RuntimeConfigFailure 描述一次失败的热更新尝试。
type RuntimeConfigFailure struct {
	SourceFiles []string
	Fingerprint string
	Err         error
	FailedAt    time.Time
}

// RuntimeConfigState 表示当前生效配置以及最近一次热更新结果。
type RuntimeConfigState struct {
	Revision         uint64               `json:"revision"`
	ActiveSince      time.Time            `json:"active_since"`
	LastReloadAt     time.Time            `json:"last_reload_at,omitempty"`
	LastReloadStatus string               `json:"last_reload_status"`
	LastReloadError  string               `json:"last_reload_error,omitempty"`
	SourceFiles      []string             `json:"source_files,omitempty"`
	Fingerprint      string               `json:"fingerprint,omitempty"`
	Config           domain.RuntimeConfig `json:"config"`
}

// RuntimeConfigRepository 定义运行时配置真源访问接口。
// gateway / hostbuilder / ops 只从这里读取合成后的 RuntimeConfig。
type RuntimeConfigRepository interface {
	GetRuntimeConfig(ctx context.Context) (domain.RuntimeConfig, error)
	GetRuntimeConfigState(ctx context.Context) (RuntimeConfigState, error)
	GetTopology(ctx context.Context) (domain.Topology, error)
	ListResources(ctx context.Context) ([]domain.Resource, error)
	GetResource(ctx context.Context, resourceCode string) (domain.Resource, bool, error)
	ListProxyMappings(ctx context.Context) ([]domain.ProxyMappingConfig, error)
	GetProxyMapping(ctx context.Context, mappingID string) (domain.ProxyMappingConfig, bool, error)
}

// MutableRuntimeConfigRepository 定义支持热更新替换的配置仓储接口。
type MutableRuntimeConfigRepository interface {
	RuntimeConfigRepository
	ReplaceRuntimeConfig(ctx context.Context, config domain.RuntimeConfig, metadata RuntimeConfigMetadata) (RuntimeConfigState, error)
	MarkReloadFailure(ctx context.Context, failure RuntimeConfigFailure) (RuntimeConfigState, error)
}

// ProxyMappingRepository 定义只读代理映射投影接口。
// 映射真源来自 RuntimeConfig.Resources / RuntimeConfig.ProxyMappings 的投影，而不是另一套独立 file repo。
type ProxyMappingRepository interface {
	ListMappings(ctx context.Context) ([]transportproxy.Mapping, error)
	GetMapping(ctx context.Context, mappingID string) (transportproxy.Mapping, bool, error)
}

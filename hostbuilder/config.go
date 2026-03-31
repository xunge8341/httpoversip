package hostbuilder

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"httpoversip/gateway/domain"
	transportproxy "httpoversip/transport/proxy"
)

// Options 是 hostbuilder 唯一启动配置真源。
//
// 约束：
//   - 启动期装配参数与 RuntimeConfig 真源统一收敛在这里。
//   - 运行时不再到处读取原始配置文件。
//   - RuntimeConfig 热更新只重建 domain.RuntimeConfig，不隐式重建整个 Runtime。
type Options struct {
	BizAPIListen            string
	OpsAPIListen            string
	TransportAuthToken      string
	TransportMaxPacketBytes int
	LogLevel                slog.Level
	RuntimeConfig           domain.RuntimeConfig
	Bootstrap               BootstrapOptions
	Channel                 ChannelOptions
	FEC                     FECOptions
	Runtime                 RuntimeOptions
	RuntimeConfigReload     RuntimeConfigReloadOptions
	Proxy                   ProxyOptions
}

type BootstrapOptions struct {
	Path              string
	BaseTopology      string
	BaseResources     string
	BaseProxyMappings string
	BaseTransport     string
	BaseGuardrails    string
	ProfileTransport  string
	ProfileGuardrails string
	ProfileName       string
}

type ChannelOptions struct {
	Network                    string
	ListenAddress              string
	RemoteAddress              string
	PaceInterval               time.Duration
	ARQWindowSize              int
	MaxInflightBytes           int
	RetransmitAfter            time.Duration
	ReorderWindowSize          int
	ReorderWait                time.Duration
	ReadBufferSize             int
	WriteBufferSize            int
	MTU                        int
	ReceiveBatchSize           int
	SendBatchSize              int
	MaxBurstBytes              int
	BoundaryAppendReserveBytes int
}

type ProxyOptions struct {
	DefaultConnectTimeout        time.Duration
	DefaultRequestTimeout        time.Duration
	DefaultResponseHeaderWait    time.Duration
	MaxRequestBodyBytes          int64
	MaxInlineResponseBody        int64
	RequestBodySpoolThreshold    int64
	RangeFetchChunkBytes         int64
	TransferSessionIdleTimeout   time.Duration
	CompactUDPHeaders            bool
	PreserveHeaders              []string
	MaxIdleConnections           int
	MaxConnectionsPerHost        int
	IdleConnectionTimeout        time.Duration
	RetryMaxAttempts             int
	RetryInitialBackoff          time.Duration
	RetryMaxBackoff              time.Duration
	CircuitBreakerFailures       int
	CircuitBreakerOpenPeriod     time.Duration
	StrictBoundaryMode           bool
	TunnelInlineBudgetBytes      int
	TunnelEnvelopeReserveBytes   int
	TunnelHeadroomPercent        int
	FragmentTargetBytes          int
	LongTransactionThreshold     time.Duration
	WaitKeepaliveInterval        time.Duration
	PendingWindowMargin          time.Duration
	TunnelDeliveryMode           string
	AllowMessageChunkFallback    bool
	SecureBoundaryBudgetEnforced bool
	LocalMediaIP                 string
	LocalMediaPortStart          int
	LocalMediaPortEnd            int
	RTPPayloadBytes              int
	RTPOpenTimeout               time.Duration
	RTPFirstDataTimeout          time.Duration
	RTPIdleTimeout               time.Duration
	RTPBodyCopyTimeout           time.Duration
}

type RuntimeOptions struct {
	ReceiveQueueSize    int
	SendQueueSize       int
	ReceiveWorkers      int
	SendWorkers         int
	Backpressure        string
	ShutdownGracePeriod time.Duration
}

type RuntimeConfigReloadOptions struct {
	Enabled        bool
	PollInterval   time.Duration
	FailureBackoff time.Duration
}

type FECOptions struct {
	Enabled      bool
	DataShards   int
	ParityShards int
}

type bootstrapFile struct {
	Server struct {
		BizAPIListen string `json:"biz_api_listen"`
		OpsAPIListen string `json:"ops_api_listen"`
	} `json:"server"`
	Logging struct {
		Level string `json:"level"`
	} `json:"logging"`
	Bootstrap struct {
		BaseTopology      string `json:"base_topology"`
		BaseResources     string `json:"base_resources"`
		BaseProxyMappings string `json:"base_proxy_mappings,omitempty"`
		BaseExposures     string `json:"base_exposures,omitempty"`
		BaseTransport     string `json:"base_transport"`
		BasePolicy        string `json:"base_policy,omitempty"`
		BaseGuardrails    string `json:"base_guardrails"`
		ProfileTransport  string `json:"profile_transport,omitempty"`
		ProfileGuardrails string `json:"profile_guardrails,omitempty"`
		ProfileName       string `json:"profile_name,omitempty"`
		HotReload         struct {
			Enabled          *bool `json:"enabled"`
			PollIntervalMS   int   `json:"poll_interval_ms"`
			FailureBackoffMS int   `json:"failure_backoff_ms"`
		} `json:"hot_reload"`
	} `json:"bootstrap"`
	Transport struct {
		AuthToken      string `json:"auth_token"`
		MaxPacketBytes int    `json:"max_packet_bytes"`
		MaxPacketMB    int    `json:"max_packet_mb,omitempty"`
		Channel        struct {
			Network           string `json:"network"`
			ListenAddress     string `json:"listen_address"`
			RemoteAddress     string `json:"remote_address"`
			PaceIntervalMS    int    `json:"pace_interval_ms"`
			ARQWindowSize     int    `json:"arq_window_size"`
			MaxInflightBytes  int    `json:"max_inflight_bytes"`
			MaxInflightMB     int    `json:"max_inflight_mb,omitempty"`
			RetransmitAfterMS int    `json:"retransmit_after_ms"`
			ReorderWindowSize int    `json:"reorder_window_size"`
			ReorderWaitMS     int    `json:"reorder_wait_ms"`
			ReadBufferSize    int    `json:"read_buffer_size"`
			ReadBufferMB      int    `json:"read_buffer_mb,omitempty"`
			WriteBufferSize   int    `json:"write_buffer_size"`
			WriteBufferMB     int    `json:"write_buffer_mb,omitempty"`
			MTU               int    `json:"mtu"`
			ReceiveBatchSize  int    `json:"receive_batch_size"`
			SendBatchSize     int    `json:"send_batch_size"`
			MaxBurstBytes     int    `json:"max_burst_bytes"`
			MaxBurstMB        int    `json:"max_burst_mb,omitempty"`
		} `json:"channel"`
		Runtime struct {
			ReceiveQueueSize int    `json:"receive_queue_size"`
			SendQueueSize    int    `json:"send_queue_size"`
			ReceiveWorkers   int    `json:"receive_workers"`
			SendWorkers      int    `json:"send_workers"`
			Backpressure     string `json:"backpressure"`
			ShutdownGraceMS  int    `json:"shutdown_grace_ms"`
		} `json:"runtime"`
		FEC struct {
			Enabled      bool `json:"enabled"`
			DataShards   int  `json:"data_shards"`
			ParityShards int  `json:"parity_shards"`
		} `json:"fec"`
		Proxy struct {
			DefaultConnectTimeoutMS        int      `json:"default_connect_timeout_ms"`
			DefaultRequestTimeoutMS        int      `json:"default_request_timeout_ms"`
			ResponseHeaderWaitMS           int      `json:"response_header_wait_ms"`
			MaxRequestBodyBytes            int64    `json:"max_request_body_bytes"`
			MaxRequestBodyMB               int64    `json:"max_request_body_mb,omitempty"`
			MaxInlineResponseBody          int64    `json:"max_inline_response_body"`
			MaxInlineResponseBodyMB        int64    `json:"max_inline_response_body_mb,omitempty"`
			RequestBodySpoolThresholdBytes int64    `json:"request_body_spool_threshold_bytes,omitempty"`
			RequestBodySpoolThresholdMB    int64    `json:"request_body_spool_threshold_mb,omitempty"`
			RangeFetchChunkBytes           int64    `json:"range_fetch_chunk_bytes,omitempty"`
			RangeFetchChunkKB              int64    `json:"range_fetch_chunk_kb,omitempty"`
			TransferSessionIdleTimeoutMS   int      `json:"transfer_session_idle_timeout_ms,omitempty"`
			CompactUDPHeaders              bool     `json:"compact_udp_headers"`
			PreserveHeaders                []string `json:"preserve_headers"`
			MaxIdleConnections             int      `json:"max_idle_connections"`
			MaxConnectionsPerHost          int      `json:"max_connections_per_host"`
			IdleConnectionTimeoutMS        int      `json:"idle_connection_timeout_ms"`
			RetryMaxAttempts               int      `json:"retry_max_attempts"`
			RetryInitialBackoffMS          int      `json:"retry_initial_backoff_ms"`
			RetryMaxBackoffMS              int      `json:"retry_max_backoff_ms"`
			CircuitBreakerFailures         int      `json:"circuit_breaker_failures"`
			CircuitBreakerOpenPeriodMS     int      `json:"circuit_breaker_open_period_ms"`
			StrictBoundaryMode             bool     `json:"strict_boundary_mode"`
			TunnelInlineBudgetBytes        int      `json:"tunnel_inline_budget_bytes"`
			TunnelEnvelopeReserveBytes     int      `json:"tunnel_envelope_reserve_bytes"`
			TunnelHeadroomPercent          int      `json:"tunnel_headroom_percent"`
			FragmentTargetBytes            int      `json:"fragment_target_bytes"`
			LongTransactionThresholdMS     int      `json:"long_transaction_threshold_ms"`
			WaitKeepaliveIntervalMS        int      `json:"wait_keepalive_interval_ms"`
			PendingWindowMarginMS          int      `json:"pending_window_margin_ms"`
			TunnelDeliveryMode             string   `json:"tunnel_delivery_mode,omitempty"`
			AllowMessageChunkFallback      *bool    `json:"allow_message_chunk_fallback,omitempty"`
			SecureBoundaryBudgetEnforced   *bool    `json:"secure_boundary_budget_enforced,omitempty"`
			LocalMediaIP                   string   `json:"local_media_ip,omitempty"`
			LocalMediaPortStart            int      `json:"local_media_port_start,omitempty"`
			LocalMediaPortEnd              int      `json:"local_media_port_end,omitempty"`
			RTPPayloadBytes                int      `json:"rtp_payload_bytes,omitempty"`
			RTPOpenTimeoutMS               int      `json:"rtp_open_timeout_ms,omitempty"`
			RTPFirstDataTimeoutMS          int      `json:"rtp_first_data_timeout_ms,omitempty"`
			RTPIdleTimeoutMS               int      `json:"rtp_idle_timeout_ms,omitempty"`
			RTPBodyCopyTimeoutMS           int      `json:"rtp_body_copy_timeout_ms,omitempty"`
		} `json:"proxy"`
	} `json:"transport"`
}

type runtimeConfigSourceSnapshot struct {
	Bootstrap   BootstrapOptions
	Config      domain.RuntimeConfig
	SourceFiles []string
	Fingerprint string
}

func LoadOptions() (Options, error) {
	return LoadOptionsFromPath(filepath.Join("configs", "bootstrap.json"))
}

func LoadOptionsFromPath(path string) (Options, error) {
	options := defaultOptions()
	if err := loadBootstrap(path, &options); err != nil {
		return Options{}, err
	}
	if err := options.Validate(); err != nil {
		return Options{}, err
	}
	return options, nil
}

func defaultOptions() Options {
	proxyDefaults := transportproxy.DefaultOptions()
	return Options{
		BizAPIListen:            ":8080",
		OpsAPIListen:            ":9090",
		TransportAuthToken:      "replace-in-production",
		TransportMaxPacketBytes: 2 * 1024 * 1024,
		LogLevel:                slog.LevelInfo,
		Channel:                 ChannelOptions{Network: "udp", ListenAddress: ":15060", PaceInterval: 2 * time.Millisecond, ARQWindowSize: 1024, MaxInflightBytes: 4 * 1024 * 1024, RetransmitAfter: 80 * time.Millisecond, ReorderWindowSize: 2048, ReorderWait: 30 * time.Millisecond, ReadBufferSize: 2 * 1024 * 1024, WriteBufferSize: 2 * 1024 * 1024, MTU: 1500, ReceiveBatchSize: 16, SendBatchSize: 16, MaxBurstBytes: 512 * 1024},
		Runtime:                 RuntimeOptions{ReceiveQueueSize: 1024, SendQueueSize: 1024, ReceiveWorkers: 1, SendWorkers: 1, Backpressure: "block", ShutdownGracePeriod: 5 * time.Second},
		RuntimeConfigReload:     RuntimeConfigReloadOptions{Enabled: true, PollInterval: 3 * time.Second, FailureBackoff: 5 * time.Second},
		FEC:                     FECOptions{Enabled: false, DataShards: 8, ParityShards: 2},
		Proxy:                   ProxyOptions{DefaultConnectTimeout: proxyDefaults.DefaultConnectTimeout, DefaultRequestTimeout: proxyDefaults.DefaultRequestTimeout, DefaultResponseHeaderWait: proxyDefaults.DefaultResponseHeaderWait, MaxRequestBodyBytes: proxyDefaults.MaxRequestBodyBytes, MaxInlineResponseBody: proxyDefaults.MaxInlineResponseBody, RequestBodySpoolThreshold: proxyDefaults.RequestBodySpoolThreshold, RangeFetchChunkBytes: proxyDefaults.RangeFetchChunkBytes, TransferSessionIdleTimeout: proxyDefaults.TransferSessionIdleTimeout, CompactUDPHeaders: proxyDefaults.CompactUDPHeaders, PreserveHeaders: append([]string(nil), proxyDefaults.PreserveHeaders...), MaxIdleConnections: proxyDefaults.MaxIdleConnections, MaxConnectionsPerHost: proxyDefaults.MaxConnectionsPerHost, IdleConnectionTimeout: proxyDefaults.IdleConnectionTimeout, RetryMaxAttempts: proxyDefaults.RetryMaxAttempts, RetryInitialBackoff: proxyDefaults.RetryInitialBackoff, RetryMaxBackoff: proxyDefaults.RetryMaxBackoff, CircuitBreakerFailures: proxyDefaults.CircuitBreakerFailures, CircuitBreakerOpenPeriod: proxyDefaults.CircuitBreakerOpenPeriod, StrictBoundaryMode: proxyDefaults.StrictBoundaryMode, TunnelInlineBudgetBytes: proxyDefaults.TunnelInlineBudgetBytes, TunnelEnvelopeReserveBytes: proxyDefaults.TunnelEnvelopeReserveBytes, TunnelHeadroomPercent: proxyDefaults.TunnelHeadroomPercent, FragmentTargetBytes: proxyDefaults.FragmentTargetBytes, LongTransactionThreshold: proxyDefaults.LongTransactionThreshold, WaitKeepaliveInterval: proxyDefaults.WaitKeepaliveInterval, PendingWindowMargin: proxyDefaults.PendingWindowMargin, TunnelDeliveryMode: proxyDefaults.TunnelDeliveryMode, AllowMessageChunkFallback: proxyDefaults.AllowMessageChunkFallback, SecureBoundaryBudgetEnforced: proxyDefaults.SecureBoundaryBudgetEnforced, LocalMediaIP: proxyDefaults.LocalMediaIP, LocalMediaPortStart: proxyDefaults.LocalMediaPortStart, LocalMediaPortEnd: proxyDefaults.LocalMediaPortEnd, RTPPayloadBytes: proxyDefaults.RTPPayloadBytes, RTPOpenTimeout: proxyDefaults.RTPOpenTimeout, RTPFirstDataTimeout: proxyDefaults.RTPFirstDataTimeout, RTPIdleTimeout: proxyDefaults.RTPIdleTimeout, RTPBodyCopyTimeout: proxyDefaults.RTPBodyCopyTimeout},
	}
}

func loadBootstrap(path string, options *Options) error {
	parsed, err := readBootstrapFile(path)
	if err != nil {
		return err
	}
	if strings.TrimSpace(parsed.Bootstrap.BaseExposures) != "" {
		return fmt.Errorf("bootstrap %s: base_exposures has been removed; use base_proxy_mappings", path)
	}
	options.Bootstrap = buildBootstrapOptions(path, parsed)
	mergeBootstrapOptions(options, parsed)
	if err := mergeProxyOptionsFromTransportFiles(&options.Proxy, options.Bootstrap.BaseTransport, options.Bootstrap.ProfileTransport); err != nil {
		return err
	}
	runtimeConfig, err := buildRuntimeConfig(options.Bootstrap)
	if err != nil {
		return err
	}
	reconcileTopologyAndChannel(options, runtimeConfig.Topology)
	if err := validateRuntimeConfig(runtimeConfig); err != nil {
		return err
	}
	options.RuntimeConfig = runtimeConfig
	return nil
}

func readBootstrapFile(path string) (bootstrapFile, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return bootstrapFile{}, fmt.Errorf("read bootstrap %s: %w", path, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var parsed bootstrapFile
	if err := decoder.Decode(&parsed); err != nil {
		return bootstrapFile{}, fmt.Errorf("parse bootstrap %s: %w", path, err)
	}
	return parsed, nil
}

func buildBootstrapOptions(path string, parsed bootstrapFile) BootstrapOptions {
	baseDir := filepath.Dir(path)
	baseTransport := strings.TrimSpace(parsed.Bootstrap.BaseTransport)
	if baseTransport == "" {
		baseTransport = strings.TrimSpace(parsed.Bootstrap.BasePolicy)
	}
	profileName := strings.TrimSpace(parsed.Bootstrap.ProfileName)
	profileTransport := resolveConfigPath(baseDir, parsed.Bootstrap.ProfileTransport)
	profileGuardrails := resolveConfigPath(baseDir, parsed.Bootstrap.ProfileGuardrails)
	if profileName != "" {
		resolvedTransport, resolvedGuardrails := resolveProfileFiles(baseDir, profileName)
		if profileTransport == "" {
			profileTransport = resolvedTransport
		}
		if profileGuardrails == "" {
			profileGuardrails = resolvedGuardrails
		}
	}
	return BootstrapOptions{Path: path, BaseTopology: resolveConfigPath(baseDir, parsed.Bootstrap.BaseTopology), BaseResources: resolveConfigPath(baseDir, parsed.Bootstrap.BaseResources), BaseProxyMappings: resolveConfigPath(baseDir, parsed.Bootstrap.BaseProxyMappings), BaseTransport: resolveConfigPath(baseDir, baseTransport), BaseGuardrails: resolveConfigPath(baseDir, parsed.Bootstrap.BaseGuardrails), ProfileTransport: profileTransport, ProfileGuardrails: profileGuardrails, ProfileName: profileName}
}

func mergeBootstrapOptions(options *Options, parsed bootstrapFile) {
	if trimmed := strings.TrimSpace(parsed.Server.BizAPIListen); trimmed != "" {
		options.BizAPIListen = trimmed
	}
	if trimmed := strings.TrimSpace(parsed.Server.OpsAPIListen); trimmed != "" {
		options.OpsAPIListen = trimmed
	}
	if trimmed := strings.TrimSpace(parsed.Logging.Level); trimmed != "" {
		options.LogLevel = parseLogLevel(trimmed)
	}
	if trimmed := strings.TrimSpace(parsed.Transport.AuthToken); trimmed != "" {
		options.TransportAuthToken = trimmed
	}
	if parsed.Transport.MaxPacketBytes > 0 {
		options.TransportMaxPacketBytes = parsed.Transport.MaxPacketBytes
	} else if parsed.Transport.MaxPacketMB > 0 {
		options.TransportMaxPacketBytes = parsed.Transport.MaxPacketMB * 1024 * 1024
	}
	mergeChannelOptions(&options.Channel, parsed)
	mergeRuntimeOptions(&options.Runtime, parsed)
	mergeRuntimeConfigReloadOptions(&options.RuntimeConfigReload, parsed)
	mergeFECOptions(&options.FEC, parsed)
	mergeProxyOptions(&options.Proxy, parsed)
}

func buildRuntimeConfig(bootstrap BootstrapOptions) (domain.RuntimeConfig, error) {
	var cfg domain.RuntimeConfig
	if err := readJSON(bootstrap.BaseTopology, &cfg.Topology); err != nil {
		return domain.RuntimeConfig{}, err
	}
	if err := readJSON(bootstrap.BaseResources, &cfg.Resources); err != nil {
		return domain.RuntimeConfig{}, err
	}
	if strings.TrimSpace(bootstrap.BaseProxyMappings) != "" {
		if err := readJSON(bootstrap.BaseProxyMappings, &cfg.ProxyMappings); err != nil {
			return domain.RuntimeConfig{}, err
		}
	}
	if err := readDomainTransportJSON(bootstrap.BaseTransport, &cfg.Transport); err != nil {
		return domain.RuntimeConfig{}, err
	}
	if err := readJSON(bootstrap.BaseGuardrails, &cfg.Guardrails); err != nil {
		return domain.RuntimeConfig{}, err
	}
	if bootstrap.ProfileTransport != "" {
		if err := overlayDomainTransportJSON(bootstrap.ProfileTransport, &cfg.Transport); err != nil {
			return domain.RuntimeConfig{}, err
		}
	}
	if bootstrap.ProfileGuardrails != "" {
		if err := overlayJSON(bootstrap.ProfileGuardrails, &cfg.Guardrails); err != nil {
			return domain.RuntimeConfig{}, err
		}
	}
	return cfg, nil
}

func readDomainTransportJSON(path string, out *domain.Transport) error {
	payload, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(payload, &raw); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	delete(raw, "proxy")
	filtered, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("marshal config %s: %w", path, err)
	}
	return readJSONBytes(filtered, out)
}

func overlayDomainTransportJSON(path string, out *domain.Transport) error {
	payload, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(payload, &raw); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	delete(raw, "proxy")
	filtered, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("marshal config %s: %w", path, err)
	}
	return overlayJSONBytes(path, filtered, out)
}

func overlayJSONBytes(path string, body []byte, out any) error {
	merged, err := mergeJSONOverlay(out, body)
	if err != nil {
		return fmt.Errorf("merge config %s: %w", path, err)
	}
	if err := readJSONBytes(merged, out); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	return nil
}

func mergeProxyOptionsFromTransportFiles(options *ProxyOptions, paths ...string) error {
	for _, path := range paths {
		trimmed := strings.TrimSpace(path)
		if trimmed == "" {
			continue
		}
		if err := mergeProxyOptionsFromTransportFile(options, trimmed); err != nil {
			return err
		}
	}
	return nil
}

func mergeProxyOptionsFromTransportFile(options *ProxyOptions, path string) error {
	payload, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	var raw struct {
		Proxy struct {
			DefaultConnectTimeoutMS        int      `json:"default_connect_timeout_ms"`
			DefaultRequestTimeoutMS        int      `json:"default_request_timeout_ms"`
			ResponseHeaderWaitMS           int      `json:"response_header_wait_ms"`
			MaxRequestBodyBytes            int64    `json:"max_request_body_bytes,omitempty"`
			MaxRequestBodyMB               int64    `json:"max_request_body_mb,omitempty"`
			MaxInlineResponseBody          int64    `json:"max_inline_response_body,omitempty"`
			MaxInlineResponseBodyMB        int64    `json:"max_inline_response_body_mb,omitempty"`
			RequestBodySpoolThresholdBytes int64    `json:"request_body_spool_threshold_bytes,omitempty"`
			RequestBodySpoolThresholdMB    int64    `json:"request_body_spool_threshold_mb,omitempty"`
			RangeFetchChunkBytes           int64    `json:"range_fetch_chunk_bytes,omitempty"`
			RangeFetchChunkKB              int64    `json:"range_fetch_chunk_kb,omitempty"`
			TransferSessionIdleTimeoutMS   int      `json:"transfer_session_idle_timeout_ms,omitempty"`
			CompactUDPHeaders              *bool    `json:"compact_udp_headers,omitempty"`
			PreserveHeaders                []string `json:"preserve_headers,omitempty"`
			MaxIdleConnections             int      `json:"max_idle_connections,omitempty"`
			MaxConnectionsPerHost          int      `json:"max_connections_per_host,omitempty"`
			IdleConnectionTimeoutMS        int      `json:"idle_connection_timeout_ms,omitempty"`
			RetryMaxAttempts               int      `json:"retry_max_attempts,omitempty"`
			RetryInitialBackoffMS          int      `json:"retry_initial_backoff_ms,omitempty"`
			RetryMaxBackoffMS              int      `json:"retry_max_backoff_ms,omitempty"`
			CircuitBreakerFailures         int      `json:"circuit_breaker_failures,omitempty"`
			CircuitBreakerOpenPeriodMS     int      `json:"circuit_breaker_open_period_ms,omitempty"`
			StrictBoundaryMode             *bool    `json:"strict_boundary_mode,omitempty"`
			TunnelInlineBudgetBytes        int      `json:"tunnel_inline_budget_bytes,omitempty"`
			TunnelEnvelopeReserveBytes     int      `json:"tunnel_envelope_reserve_bytes,omitempty"`
			TunnelHeadroomPercent          int      `json:"tunnel_headroom_percent,omitempty"`
			FragmentTargetBytes            int      `json:"fragment_target_bytes,omitempty"`
			LongTransactionThresholdMS     int      `json:"long_transaction_threshold_ms,omitempty"`
			WaitKeepaliveIntervalMS        int      `json:"wait_keepalive_interval_ms,omitempty"`
			PendingWindowMarginMS          int      `json:"pending_window_margin_ms,omitempty"`
			TunnelDeliveryMode             string   `json:"tunnel_delivery_mode,omitempty"`
			AllowMessageChunkFallback      *bool    `json:"allow_message_chunk_fallback,omitempty"`
			SecureBoundaryBudgetEnforced   *bool    `json:"secure_boundary_budget_enforced,omitempty"`
			LocalMediaIP                   string   `json:"local_media_ip,omitempty"`
			LocalMediaPortStart            int      `json:"local_media_port_start,omitempty"`
			LocalMediaPortEnd              int      `json:"local_media_port_end,omitempty"`
			RTPPayloadBytes                int      `json:"rtp_payload_bytes,omitempty"`
			RTPOpenTimeoutMS               int      `json:"rtp_open_timeout_ms,omitempty"`
			RTPFirstDataTimeoutMS          int      `json:"rtp_first_data_timeout_ms,omitempty"`
			RTPIdleTimeoutMS               int      `json:"rtp_idle_timeout_ms,omitempty"`
			RTPBodyCopyTimeoutMS           int      `json:"rtp_body_copy_timeout_ms,omitempty"`
		} `json:"proxy"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg := raw.Proxy
	if cfg.DefaultConnectTimeoutMS > 0 {
		options.DefaultConnectTimeout = time.Duration(cfg.DefaultConnectTimeoutMS) * time.Millisecond
	}
	if cfg.DefaultRequestTimeoutMS > 0 {
		options.DefaultRequestTimeout = time.Duration(cfg.DefaultRequestTimeoutMS) * time.Millisecond
	}
	if cfg.ResponseHeaderWaitMS > 0 {
		options.DefaultResponseHeaderWait = time.Duration(cfg.ResponseHeaderWaitMS) * time.Millisecond
	}
	if cfg.MaxRequestBodyBytes > 0 {
		options.MaxRequestBodyBytes = cfg.MaxRequestBodyBytes
	}
	if cfg.MaxRequestBodyMB > 0 {
		options.MaxRequestBodyBytes = cfg.MaxRequestBodyMB * 1024 * 1024
	}
	if cfg.MaxInlineResponseBody > 0 {
		options.MaxInlineResponseBody = cfg.MaxInlineResponseBody
	}
	if cfg.MaxInlineResponseBodyMB > 0 {
		options.MaxInlineResponseBody = cfg.MaxInlineResponseBodyMB * 1024 * 1024
	}
	if cfg.RequestBodySpoolThresholdBytes > 0 {
		options.RequestBodySpoolThreshold = cfg.RequestBodySpoolThresholdBytes
	}
	if cfg.RequestBodySpoolThresholdMB > 0 {
		options.RequestBodySpoolThreshold = cfg.RequestBodySpoolThresholdMB * 1024 * 1024
	}
	if cfg.RangeFetchChunkBytes > 0 {
		options.RangeFetchChunkBytes = cfg.RangeFetchChunkBytes
	}
	if cfg.RangeFetchChunkKB > 0 {
		options.RangeFetchChunkBytes = cfg.RangeFetchChunkKB * 1024
	}
	if cfg.TransferSessionIdleTimeoutMS > 0 {
		options.TransferSessionIdleTimeout = time.Duration(cfg.TransferSessionIdleTimeoutMS) * time.Millisecond
	}
	if cfg.CompactUDPHeaders != nil {
		options.CompactUDPHeaders = *cfg.CompactUDPHeaders
	}
	if len(cfg.PreserveHeaders) > 0 {
		options.PreserveHeaders = append([]string(nil), cfg.PreserveHeaders...)
	}
	if cfg.MaxIdleConnections > 0 {
		options.MaxIdleConnections = cfg.MaxIdleConnections
	}
	if cfg.MaxConnectionsPerHost > 0 {
		options.MaxConnectionsPerHost = cfg.MaxConnectionsPerHost
	}
	if cfg.IdleConnectionTimeoutMS > 0 {
		options.IdleConnectionTimeout = time.Duration(cfg.IdleConnectionTimeoutMS) * time.Millisecond
	}
	if cfg.RetryMaxAttempts > 0 {
		options.RetryMaxAttempts = cfg.RetryMaxAttempts
	}
	if cfg.RetryInitialBackoffMS > 0 {
		options.RetryInitialBackoff = time.Duration(cfg.RetryInitialBackoffMS) * time.Millisecond
	}
	if cfg.RetryMaxBackoffMS > 0 {
		options.RetryMaxBackoff = time.Duration(cfg.RetryMaxBackoffMS) * time.Millisecond
	}
	if cfg.CircuitBreakerFailures > 0 {
		options.CircuitBreakerFailures = cfg.CircuitBreakerFailures
	}
	if cfg.CircuitBreakerOpenPeriodMS > 0 {
		options.CircuitBreakerOpenPeriod = time.Duration(cfg.CircuitBreakerOpenPeriodMS) * time.Millisecond
	}
	if cfg.StrictBoundaryMode != nil {
		options.StrictBoundaryMode = *cfg.StrictBoundaryMode
	}
	if cfg.TunnelInlineBudgetBytes > 0 {
		options.TunnelInlineBudgetBytes = cfg.TunnelInlineBudgetBytes
	}
	if cfg.TunnelEnvelopeReserveBytes > 0 {
		options.TunnelEnvelopeReserveBytes = cfg.TunnelEnvelopeReserveBytes
	}
	if cfg.TunnelHeadroomPercent > 0 {
		options.TunnelHeadroomPercent = cfg.TunnelHeadroomPercent
	}
	if cfg.FragmentTargetBytes > 0 {
		options.FragmentTargetBytes = cfg.FragmentTargetBytes
	}
	if cfg.LongTransactionThresholdMS > 0 {
		options.LongTransactionThreshold = time.Duration(cfg.LongTransactionThresholdMS) * time.Millisecond
	}
	if cfg.WaitKeepaliveIntervalMS > 0 {
		options.WaitKeepaliveInterval = time.Duration(cfg.WaitKeepaliveIntervalMS) * time.Millisecond
	}
	if cfg.PendingWindowMarginMS > 0 {
		options.PendingWindowMargin = time.Duration(cfg.PendingWindowMarginMS) * time.Millisecond
	}
	if strings.TrimSpace(cfg.TunnelDeliveryMode) != "" {
		options.TunnelDeliveryMode = strings.TrimSpace(cfg.TunnelDeliveryMode)
	}
	if cfg.AllowMessageChunkFallback != nil {
		options.AllowMessageChunkFallback = *cfg.AllowMessageChunkFallback
	}
	if cfg.SecureBoundaryBudgetEnforced != nil {
		options.SecureBoundaryBudgetEnforced = *cfg.SecureBoundaryBudgetEnforced
	}
	if strings.TrimSpace(cfg.LocalMediaIP) != "" {
		options.LocalMediaIP = strings.TrimSpace(cfg.LocalMediaIP)
	}
	if cfg.LocalMediaPortStart > 0 {
		options.LocalMediaPortStart = cfg.LocalMediaPortStart
	}
	if cfg.LocalMediaPortEnd > 0 {
		options.LocalMediaPortEnd = cfg.LocalMediaPortEnd
	}
	if cfg.RTPPayloadBytes > 0 {
		options.RTPPayloadBytes = cfg.RTPPayloadBytes
	}
	if cfg.RTPOpenTimeoutMS > 0 {
		options.RTPOpenTimeout = time.Duration(cfg.RTPOpenTimeoutMS) * time.Millisecond
	}
	if cfg.RTPFirstDataTimeoutMS > 0 {
		options.RTPFirstDataTimeout = time.Duration(cfg.RTPFirstDataTimeoutMS) * time.Millisecond
	}
	if cfg.RTPIdleTimeoutMS > 0 {
		options.RTPIdleTimeout = time.Duration(cfg.RTPIdleTimeoutMS) * time.Millisecond
	}
	if cfg.RTPBodyCopyTimeoutMS > 0 {
		options.RTPBodyCopyTimeout = time.Duration(cfg.RTPBodyCopyTimeoutMS) * time.Millisecond
	}
	return nil
}

func validateRuntimeConfig(cfg domain.RuntimeConfig) error {
	return domain.ValidateRuntimeConfig(cfg)
}

func loadRuntimeConfigSourceSnapshot(bootstrapPath string) (runtimeConfigSourceSnapshot, error) {
	parsed, err := readBootstrapFile(bootstrapPath)
	if err != nil {
		return runtimeConfigSourceSnapshot{}, err
	}
	bootstrap := buildBootstrapOptions(bootstrapPath, parsed)
	cfg, err := buildRuntimeConfig(bootstrap)
	if err != nil {
		return runtimeConfigSourceSnapshot{}, err
	}
	if err := validateRuntimeConfig(cfg); err != nil {
		return runtimeConfigSourceSnapshot{}, err
	}
	sourceFiles := runtimeConfigSourceFiles(bootstrap)
	fingerprint, err := fingerprintFiles(sourceFiles)
	if err != nil {
		return runtimeConfigSourceSnapshot{}, err
	}
	return runtimeConfigSourceSnapshot{Bootstrap: bootstrap, Config: cfg, SourceFiles: sourceFiles, Fingerprint: fingerprint}, nil
}

func runtimeConfigSourceFiles(bootstrap BootstrapOptions) []string {
	files := make([]string, 0, 6)
	seen := make(map[string]struct{}, 6)
	appendFile := func(path string) {
		trimmed := strings.TrimSpace(path)
		if trimmed == "" {
			return
		}
		if _, ok := seen[trimmed]; ok {
			return
		}
		seen[trimmed] = struct{}{}
		files = append(files, trimmed)
	}
	appendFile(bootstrap.BaseTopology)
	appendFile(bootstrap.BaseResources)
	appendFile(bootstrap.BaseProxyMappings)
	appendFile(bootstrap.BaseTransport)
	appendFile(bootstrap.BaseGuardrails)
	appendFile(bootstrap.ProfileTransport)
	appendFile(bootstrap.ProfileGuardrails)
	sort.Strings(files)
	return files
}

func fingerprintFiles(files []string) (string, error) {
	hasher := sha256.New()
	for _, file := range files {
		trimmed := strings.TrimSpace(file)
		if trimmed == "" {
			continue
		}
		if _, err := io.WriteString(hasher, trimmed+"\n"); err != nil {
			return "", err
		}
		body, err := os.ReadFile(trimmed)
		if err != nil {
			return "", fmt.Errorf("read config %s: %w", trimmed, err)
		}
		if _, err := hasher.Write(body); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func readJSON(path string, dest any) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	return nil
}

func overlayJSON(path string, dest any) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	merged, err := mergeJSONOverlay(dest, body)
	if err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := readJSONBytes(merged, dest); err != nil {
		return fmt.Errorf("parse config %s: %w", path, err)
	}
	return nil
}

func mergeJSONOverlay(dest any, overlay []byte) ([]byte, error) {
	base, err := json.Marshal(dest)
	if err != nil {
		return nil, err
	}
	var baseValue map[string]any
	if err := json.Unmarshal(base, &baseValue); err != nil {
		return nil, err
	}
	var overlayValue map[string]any
	if err := json.Unmarshal(overlay, &overlayValue); err != nil {
		return nil, err
	}
	mergeJSONObject(baseValue, overlayValue)
	return json.Marshal(baseValue)
}

func mergeJSONObject(base, overlay map[string]any) {
	for key, value := range overlay {
		overlayMap, overlayIsMap := value.(map[string]any)
		baseMap, baseIsMap := base[key].(map[string]any)
		if overlayIsMap && baseIsMap {
			mergeJSONObject(baseMap, overlayMap)
			base[key] = baseMap
			continue
		}
		base[key] = value
	}
}

func readJSONBytes(body []byte, dest any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return err
	}
	return nil
}

func resolveConfigPath(baseDir, value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if filepath.IsAbs(trimmed) {
		return trimmed
	}
	return filepath.Clean(filepath.Join(baseDir, trimmed))
}

func resolveProfileFiles(baseDir, profileName string) (transportPath, guardrailsPath string) {
	trimmed := strings.TrimSpace(profileName)
	if trimmed == "" {
		return "", ""
	}
	transportCandidates := []string{
		filepath.Join(baseDir, "profiles", trimmed, "transport.json"),
		filepath.Join("configs", "profiles", trimmed, "transport.json"),
	}
	guardrailsCandidates := []string{
		filepath.Join(baseDir, "profiles", trimmed, "guardrails.json"),
		filepath.Join("configs", "profiles", trimmed, "guardrails.json"),
	}
	return firstExistingPath(transportCandidates...), firstExistingPath(guardrailsCandidates...)
}

func firstExistingPath(paths ...string) string {
	for _, candidate := range paths {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			continue
		}
		if _, err := os.Stat(trimmed); err == nil {
			return filepath.Clean(trimmed)
		}
	}
	return ""
}

func mergeChannelOptions(options *ChannelOptions, parsed bootstrapFile) {
	cfg := parsed.Transport.Channel
	if trimmed := strings.TrimSpace(cfg.Network); trimmed != "" {
		options.Network = trimmed
	}
	if trimmed := strings.TrimSpace(cfg.ListenAddress); trimmed != "" {
		options.ListenAddress = trimmed
	}
	options.RemoteAddress = strings.TrimSpace(cfg.RemoteAddress)
	if cfg.PaceIntervalMS > 0 {
		options.PaceInterval = time.Duration(cfg.PaceIntervalMS) * time.Millisecond
	}
	if cfg.ARQWindowSize > 0 {
		options.ARQWindowSize = cfg.ARQWindowSize
	}
	if cfg.MaxInflightBytes > 0 {
		options.MaxInflightBytes = cfg.MaxInflightBytes
	} else if cfg.MaxInflightMB > 0 {
		options.MaxInflightBytes = cfg.MaxInflightMB * 1024 * 1024
	}
	if cfg.RetransmitAfterMS > 0 {
		options.RetransmitAfter = time.Duration(cfg.RetransmitAfterMS) * time.Millisecond
	}
	if cfg.ReorderWindowSize > 0 {
		options.ReorderWindowSize = cfg.ReorderWindowSize
	}
	if cfg.ReorderWaitMS > 0 {
		options.ReorderWait = time.Duration(cfg.ReorderWaitMS) * time.Millisecond
	}
	if cfg.ReadBufferSize > 0 {
		options.ReadBufferSize = cfg.ReadBufferSize
	} else if cfg.ReadBufferMB > 0 {
		options.ReadBufferSize = cfg.ReadBufferMB * 1024 * 1024
	}
	if cfg.WriteBufferSize > 0 {
		options.WriteBufferSize = cfg.WriteBufferSize
	} else if cfg.WriteBufferMB > 0 {
		options.WriteBufferSize = cfg.WriteBufferMB * 1024 * 1024
	}
	if cfg.MTU > 0 {
		options.MTU = cfg.MTU
	}
	if cfg.ReceiveBatchSize > 0 {
		options.ReceiveBatchSize = cfg.ReceiveBatchSize
	}
	if cfg.SendBatchSize > 0 {
		options.SendBatchSize = cfg.SendBatchSize
	}
	if cfg.MaxBurstBytes > 0 {
		options.MaxBurstBytes = cfg.MaxBurstBytes
	} else if cfg.MaxBurstMB > 0 {
		options.MaxBurstBytes = cfg.MaxBurstMB * 1024 * 1024
	}
}

func mergeRuntimeOptions(options *RuntimeOptions, parsed bootstrapFile) {
	cfg := parsed.Transport.Runtime
	if cfg.ReceiveQueueSize > 0 {
		options.ReceiveQueueSize = cfg.ReceiveQueueSize
	}
	if cfg.SendQueueSize > 0 {
		options.SendQueueSize = cfg.SendQueueSize
	}
	if cfg.ReceiveWorkers > 0 {
		options.ReceiveWorkers = cfg.ReceiveWorkers
	}
	if cfg.SendWorkers > 0 {
		options.SendWorkers = cfg.SendWorkers
	}
	if trimmed := strings.TrimSpace(cfg.Backpressure); trimmed != "" {
		options.Backpressure = trimmed
	}
	if cfg.ShutdownGraceMS > 0 {
		options.ShutdownGracePeriod = time.Duration(cfg.ShutdownGraceMS) * time.Millisecond
	}
}

func mergeRuntimeConfigReloadOptions(options *RuntimeConfigReloadOptions, parsed bootstrapFile) {
	cfg := parsed.Bootstrap.HotReload
	if cfg.Enabled != nil {
		options.Enabled = *cfg.Enabled
	}
	if cfg.PollIntervalMS > 0 {
		options.PollInterval = time.Duration(cfg.PollIntervalMS) * time.Millisecond
	}
	if cfg.FailureBackoffMS > 0 {
		options.FailureBackoff = time.Duration(cfg.FailureBackoffMS) * time.Millisecond
	}
}

func mergeFECOptions(options *FECOptions, parsed bootstrapFile) {
	cfg := parsed.Transport.FEC
	options.Enabled = cfg.Enabled
	if cfg.DataShards > 0 {
		options.DataShards = cfg.DataShards
	}
	if cfg.ParityShards > 0 {
		options.ParityShards = cfg.ParityShards
	}
}

func mergeProxyOptions(options *ProxyOptions, parsed bootstrapFile) {
	cfg := parsed.Transport.Proxy
	if cfg.DefaultConnectTimeoutMS > 0 {
		options.DefaultConnectTimeout = time.Duration(cfg.DefaultConnectTimeoutMS) * time.Millisecond
	}
	if cfg.DefaultRequestTimeoutMS > 0 {
		options.DefaultRequestTimeout = time.Duration(cfg.DefaultRequestTimeoutMS) * time.Millisecond
	}
	if cfg.ResponseHeaderWaitMS > 0 {
		options.DefaultResponseHeaderWait = time.Duration(cfg.ResponseHeaderWaitMS) * time.Millisecond
	}
	if cfg.MaxRequestBodyBytes > 0 {
		options.MaxRequestBodyBytes = cfg.MaxRequestBodyBytes
	} else if cfg.MaxRequestBodyMB > 0 {
		options.MaxRequestBodyBytes = cfg.MaxRequestBodyMB * 1024 * 1024
	}
	if cfg.MaxInlineResponseBody > 0 {
		options.MaxInlineResponseBody = cfg.MaxInlineResponseBody
	} else if cfg.MaxInlineResponseBodyMB > 0 {
		options.MaxInlineResponseBody = cfg.MaxInlineResponseBodyMB * 1024 * 1024
	}
	if cfg.RequestBodySpoolThresholdBytes > 0 {
		options.RequestBodySpoolThreshold = cfg.RequestBodySpoolThresholdBytes
	} else if cfg.RequestBodySpoolThresholdMB > 0 {
		options.RequestBodySpoolThreshold = cfg.RequestBodySpoolThresholdMB * 1024 * 1024
	}
	if cfg.RangeFetchChunkBytes > 0 {
		options.RangeFetchChunkBytes = cfg.RangeFetchChunkBytes
	} else if cfg.RangeFetchChunkKB > 0 {
		options.RangeFetchChunkBytes = cfg.RangeFetchChunkKB * 1024
	}
	if cfg.TransferSessionIdleTimeoutMS > 0 {
		options.TransferSessionIdleTimeout = time.Duration(cfg.TransferSessionIdleTimeoutMS) * time.Millisecond
	}
	options.CompactUDPHeaders = cfg.CompactUDPHeaders
	if len(cfg.PreserveHeaders) > 0 {
		options.PreserveHeaders = append([]string(nil), cfg.PreserveHeaders...)
	}
	if cfg.MaxIdleConnections > 0 {
		options.MaxIdleConnections = cfg.MaxIdleConnections
	}
	if cfg.MaxConnectionsPerHost > 0 {
		options.MaxConnectionsPerHost = cfg.MaxConnectionsPerHost
	}
	if cfg.IdleConnectionTimeoutMS > 0 {
		options.IdleConnectionTimeout = time.Duration(cfg.IdleConnectionTimeoutMS) * time.Millisecond
	}
	if cfg.RetryMaxAttempts > 0 {
		options.RetryMaxAttempts = cfg.RetryMaxAttempts
	}
	if cfg.RetryInitialBackoffMS > 0 {
		options.RetryInitialBackoff = time.Duration(cfg.RetryInitialBackoffMS) * time.Millisecond
	}
	if cfg.RetryMaxBackoffMS > 0 {
		options.RetryMaxBackoff = time.Duration(cfg.RetryMaxBackoffMS) * time.Millisecond
	}
	if cfg.CircuitBreakerFailures > 0 {
		options.CircuitBreakerFailures = cfg.CircuitBreakerFailures
	}
	if cfg.CircuitBreakerOpenPeriodMS > 0 {
		options.CircuitBreakerOpenPeriod = time.Duration(cfg.CircuitBreakerOpenPeriodMS) * time.Millisecond
	}
	if cfg.TunnelInlineBudgetBytes > 0 {
		options.TunnelInlineBudgetBytes = cfg.TunnelInlineBudgetBytes
	}
	if cfg.TunnelEnvelopeReserveBytes > 0 {
		options.TunnelEnvelopeReserveBytes = cfg.TunnelEnvelopeReserveBytes
	}
	if cfg.TunnelHeadroomPercent >= 0 {
		options.TunnelHeadroomPercent = cfg.TunnelHeadroomPercent
	}
	if cfg.FragmentTargetBytes > 0 {
		options.FragmentTargetBytes = cfg.FragmentTargetBytes
	}
	if cfg.LongTransactionThresholdMS > 0 {
		options.LongTransactionThreshold = time.Duration(cfg.LongTransactionThresholdMS) * time.Millisecond
	}
	if cfg.WaitKeepaliveIntervalMS > 0 {
		options.WaitKeepaliveInterval = time.Duration(cfg.WaitKeepaliveIntervalMS) * time.Millisecond
	}
	if cfg.PendingWindowMarginMS > 0 {
		options.PendingWindowMargin = time.Duration(cfg.PendingWindowMarginMS) * time.Millisecond
	}
	options.StrictBoundaryMode = cfg.StrictBoundaryMode
	if strings.TrimSpace(cfg.TunnelDeliveryMode) != "" {
		options.TunnelDeliveryMode = strings.TrimSpace(cfg.TunnelDeliveryMode)
	}
	if cfg.AllowMessageChunkFallback != nil {
		options.AllowMessageChunkFallback = *cfg.AllowMessageChunkFallback
	}
	if cfg.SecureBoundaryBudgetEnforced != nil {
		options.SecureBoundaryBudgetEnforced = *cfg.SecureBoundaryBudgetEnforced
	}
	if strings.TrimSpace(cfg.LocalMediaIP) != "" {
		options.LocalMediaIP = strings.TrimSpace(cfg.LocalMediaIP)
	}
	if cfg.LocalMediaPortStart > 0 {
		options.LocalMediaPortStart = cfg.LocalMediaPortStart
	}
	if cfg.LocalMediaPortEnd > 0 {
		options.LocalMediaPortEnd = cfg.LocalMediaPortEnd
	}
	if cfg.RTPPayloadBytes > 0 {
		options.RTPPayloadBytes = cfg.RTPPayloadBytes
	}
	if cfg.RTPOpenTimeoutMS > 0 {
		options.RTPOpenTimeout = time.Duration(cfg.RTPOpenTimeoutMS) * time.Millisecond
	}
	if cfg.RTPFirstDataTimeoutMS > 0 {
		options.RTPFirstDataTimeout = time.Duration(cfg.RTPFirstDataTimeoutMS) * time.Millisecond
	}
	if cfg.RTPIdleTimeoutMS > 0 {
		options.RTPIdleTimeout = time.Duration(cfg.RTPIdleTimeoutMS) * time.Millisecond
	}
	if cfg.RTPBodyCopyTimeoutMS > 0 {
		options.RTPBodyCopyTimeout = time.Duration(cfg.RTPBodyCopyTimeoutMS) * time.Millisecond
	}
}

func reconcileTopologyAndChannel(options *Options, topology domain.Topology) {
	if options == nil {
		return
	}
	localID := strings.TrimSpace(topology.LocalNodeID)
	var localNode *domain.Node
	var peerNode *domain.Node
	for i := range topology.Nodes {
		node := &topology.Nodes[i]
		if !node.Enabled {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(node.ID), localID) || node.Role == domain.NodeLocal {
			localNode = node
			continue
		}
		if peerNode == nil && node.Role == domain.NodePeer {
			peerNode = node
		}
	}
	if localNode != nil {
		if addr := buildTopologySIPAddr(*localNode); addr != "" && strings.TrimSpace(options.Channel.ListenAddress) == "" {
			options.Channel.ListenAddress = addr
		}
	}
	if peerNode != nil {
		if addr := buildTopologySIPAddr(*peerNode); addr != "" && strings.TrimSpace(options.Channel.RemoteAddress) == "" {
			options.Channel.RemoteAddress = addr
		}
	}
}

func buildTopologySIPAddr(node domain.Node) string {
	host := strings.TrimSpace(node.SIPIP)
	if host == "" || node.SIPPort <= 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d", host, node.SIPPort)
}

func (o Options) Validate() error {
	if strings.TrimSpace(o.BizAPIListen) == "" {
		return fmt.Errorf("biz api listen is required")
	}
	if strings.TrimSpace(o.OpsAPIListen) == "" {
		return fmt.Errorf("ops api listen is required")
	}
	if strings.TrimSpace(o.Channel.Network) == "" {
		return fmt.Errorf("channel network is required")
	}
	if strings.TrimSpace(o.Channel.ListenAddress) == "" && strings.TrimSpace(o.Channel.RemoteAddress) == "" {
		return fmt.Errorf("channel listen or remote address is required")
	}
	if o.Runtime.ReceiveWorkers <= 0 || o.Runtime.SendWorkers <= 0 {
		return fmt.Errorf("runtime workers must be positive")
	}
	if o.TransportMaxPacketBytes <= 0 {
		return fmt.Errorf("transport max packet bytes must be positive")
	}
	if err := validateRuntimeConfig(o.RuntimeConfig); err != nil {
		return err
	}
	if o.Proxy.StrictBoundaryMode || o.RuntimeConfig.Transport.SecureBoundary {
		token := strings.TrimSpace(o.TransportAuthToken)
		if token == "" {
			return fmt.Errorf("strict/secure boundary requires a non-empty transport auth token")
		}
		if token == "replace-in-production" {
			return fmt.Errorf("strict/secure boundary rejects placeholder transport auth token")
		}
	}
	if o.RuntimeConfigReload.Enabled {
		if o.RuntimeConfigReload.PollInterval <= 0 {
			return fmt.Errorf("runtime config reload poll_interval must be positive")
		}
		if o.RuntimeConfigReload.FailureBackoff <= 0 {
			return fmt.Errorf("runtime config reload failure_backoff must be positive")
		}
	}
	return nil
}

func parseLogLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func normalizeBackpressure(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "drop_newest", "drop-newest":
		return "drop_newest"
	case "drop_oldest", "drop-oldest":
		return "drop_oldest"
	default:
		return "block"
	}
}

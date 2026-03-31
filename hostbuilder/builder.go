package hostbuilder

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"httpoversip/gateway/api"
	"httpoversip/gateway/domain"
	"httpoversip/gateway/repository"
	"httpoversip/gateway/session"
	"httpoversip/transport"
	"httpoversip/transport/budget"
	"httpoversip/transport/buffer"
	"httpoversip/transport/channel"
	"httpoversip/transport/filter"
	gb28181service "httpoversip/transport/gb28181"
	"httpoversip/transport/handler"
	transportproxy "httpoversip/transport/proxy"
	transportrtp "httpoversip/transport/rtp"
)

type Builder struct {
	options         Options
	logger          *slog.Logger
	telemetry       *Telemetry
	bufferAllocator buffer.Allocator
}

func NewBuilder(options Options) *Builder {
	return &Builder{options: options}
}

func (b *Builder) WithLogger(logger *slog.Logger) *Builder {
	b.logger = logger
	return b
}

func (b *Builder) WithTelemetry(telemetry *Telemetry) *Builder {
	b.telemetry = telemetry
	return b
}

func (b *Builder) WithBufferAllocator(allocator buffer.Allocator) *Builder {
	b.bufferAllocator = allocator
	return b
}

func (b *Builder) Build() (*Runtime, error) {
	if err := b.options.Validate(); err != nil {
		return nil, err
	}
	logger := b.resolveLogger()
	telemetry := b.resolveTelemetry()
	allocator := b.resolveAllocator()

	if err := enforceRuntimeGuardrails(b.options.RuntimeConfig, logger.With("component", "runtime-guardrails")); err != nil {
		return nil, err
	}

	runtimeConfigMetadata, err := buildRuntimeConfigMetadata(b.options.Bootstrap)
	if err != nil {
		return nil, err
	}

	runtimeConfigRepository := repository.NewMemoryRuntimeConfigRepository(b.options.RuntimeConfig, runtimeConfigMetadata)
	proxyMappingRepository := repository.NewRuntimeProxyMappingRepository(runtimeConfigRepository)
	sessionRegistry := session.NewRegistry()
	transportBudgets := budget.NewManager(b.options.RuntimeConfig.Transport)

	telemetry.SetComponentState("runtime-config", ComponentReady, true, fmt.Sprintf("revision=%d profile=%s", 1, b.options.Bootstrap.ProfileName))
	if b.options.RuntimeConfigReload.Enabled {
		telemetry.SetComponentState("runtime-config-reloader", ComponentStarting, false, fmt.Sprintf("poll_interval=%s", b.options.RuntimeConfigReload.PollInterval))
	} else {
		telemetry.SetComponentState("runtime-config-reloader", ComponentStopped, false, "disabled")
	}

	channelOptions := buildChannelOptions(b.options)
	transportEngine := buildTransportEngine(b.options, logger, telemetry)
	transportEngine.SetChannelOptions(channelOptions)

	channelIO, err := channel.NewTransportIO(channelOptions, allocator, logger.With("component", "channel-io"))
	if err != nil {
		return nil, fmt.Errorf("build channel io: %w", err)
	}

	dataplane := transport.NewIORuntime(transportEngine, channelIO, logger.With("component", "dataplane")).WithOptions(buildIORuntimeOptions(b.options))

	gb28181Svc := gb28181service.NewService(buildGB28181ServiceConfig(b.options), logger.With("component", "gb28181-service"))
	proxyMappingRepository.WithRemoteCatalogProvider(gb28181Svc.SnapshotRemoteCatalogResources)
	configureGB28181ServiceFromRuntime(gb28181Svc, runtimeConfigRepository)
	gb28181Svc.AddObserver(newSessionBindingObserver(sessionRegistry))

	rtpSessionSvc := transportrtp.NewSessionService(logger.With("component", "rtp-session-service"))
	rtpSvc := transportrtp.NewService(buildRTPOptionsFromTransport(b.options.RuntimeConfig.Transport), logger.With("component", "rtp-service")).WithBudgetManager(transportBudgets).WithSessionService(rtpSessionSvc)

	packetPipeline := transport.NewPacketProcessorChain(logger.With("component", "packet-pipeline"))

	proxyOptions := buildProxyOptions(b.options)
	proxyExecutor := transportproxy.NewHTTPExecutor(proxyOptions, logger.With("component", "proxy-executor"))
	tunnelExecutor := transportproxy.NewGB28181TunnelExecutor(gb28181Svc, dataplane, logger.With("component", "proxy-tunnel-executor"))
	gb28181Svc.AddObserver(newCatalogSubscriptionObserver(gb28181Svc, dataplane, logger.With("component", "gb28181-catalog-subscribe")))
	proxySvc := transportproxy.NewService(proxyOptions, gb28181Svc, proxyExecutor, logger.With("component", "proxy-service")).WithBudgetManager(transportBudgets).WithTunnelExecutor(tunnelExecutor)
	inboundTunnelHandler := transportproxy.NewInboundTunnelRequestHandler(proxyMappingRepository, proxyExecutor, gb28181Svc, proxyOptions, logger.With("component", "proxy-inbound-tunnel-handler"))

	packetPipeline.Add(transportrtp.NewSIPPacketProcessor(rtpSessionSvc, logger.With("component", "rtp-sip-session-processor")))
	packetPipeline.Add(gb28181service.NewPacketProcessor(gb28181Svc, logger.With("component", "gb28181-packet-processor")).WithTunnelExecution(inboundTunnelHandler, dataplane))
	packetPipeline.Add(transportrtp.NewPacketProcessor(rtpSvc, logger.With("component", "rtp-packet-processor")))

	apiDeps := api.Dependencies{
		RuntimeConfigRepository: runtimeConfigRepository,
		SessionRegistry:         sessionRegistry,
		ProxyMappingRepository:  proxyMappingRepository,
		ProxyService:            proxySvc,
		GB28181Service:          gb28181Svc,
		Logger:                  logger.With("component", "biz-api"),
		ProxyMetrics:            telemetry,
		AuthToken:               b.options.TransportAuthToken,
	}
	bizAPIServer := api.NewServer(b.options.BizAPIListen, apiDeps)
	mappingIngressServers, err := buildMappingIngressServers(runtimeConfigRepository, apiDeps, logger.With("component", "mapping-ingress-builder"))
	if err != nil {
		return nil, err
	}

	opsAPIServer := NewOpsAPIServer(b.options.OpsAPIListen, OpsDependencies{
		Telemetry:               telemetry,
		RuntimeConfigRepository: runtimeConfigRepository,
		SessionRegistry:         sessionRegistry,
		ProxyMappingRepository:  proxyMappingRepository,
		GB28181Service:          gb28181Svc,
		ProxyService:            proxySvc,
		RTPService:              rtpSvc,
		RTPSessionService:       rtpSessionSvc,
		BudgetManager:           transportBudgets,
		AuthToken:               b.options.TransportAuthToken,
		Logger:                  logger.With("component", "ops-api"),
	})

	runtime := &Runtime{
		Logger:                  logger,
		Options:                 b.options,
		Telemetry:               telemetry,
		TransportEngine:         transportEngine,
		ChannelIO:               channelIO,
		Dataplane:               dataplane,
		BufferAllocator:         allocator,
		RuntimeConfigRepository: runtimeConfigRepository,
		SessionRegistry:         sessionRegistry,
		GB28181Service:          gb28181Svc,
		GB28181SessionManager:   gb28181service.NewSessionManager(gb28181Svc, dataplane, logger.With("component", "gb28181-session-manager")),
		RTPService:              rtpSvc,
		RTPSessionService:       rtpSessionSvc,
		ProxyService:            proxySvc,
		ProxyMappingRepository:  proxyMappingRepository,
		PacketPipeline:          packetPipeline,
		BizAPIServer:            bizAPIServer,
		OpsAPIServer:            opsAPIServer,
		MappingIngressServers:   mappingIngressServers,
		BudgetManager:           transportBudgets,
	}
	if b.options.RuntimeConfigReload.Enabled {
		runtime.runtimeConfigReloader = newRuntimeConfigReloader(b.options, runtimeConfigRepository, rtpSvc, telemetry, logger.With("component", "runtime-config-reloader"), runtime)
	}

	logger.Info("hostbuilder build completed", "build_version", BuildVersion, "network", b.options.Channel.Network, "listen", b.options.Channel.ListenAddress, "remote", b.options.Channel.RemoteAddress, "processors", packetPipeline.Names(), "mapping_ingress", len(mappingIngressServers))
	return runtime, nil
}

func buildGB28181ServiceConfig(options Options) gb28181service.ServiceConfig {
	cfg := gb28181service.DefaultServiceConfig()
	cfg.FECEnabled = options.FEC.Enabled
	cfg.FECDataShards = options.FEC.DataShards
	cfg.FECParityShards = options.FEC.ParityShards
	baseDir := "."
	if trimmed := options.Bootstrap.Path; trimmed != "" {
		baseDir = filepath.Dir(trimmed)
	}
	cfg.RuntimeStatePath = filepath.Join(baseDir, "runtime", "gb28181_runtime_state.json")
	cfg.AuthToken = strings.TrimSpace(options.TransportAuthToken)
	boundaryReserve := effectiveBoundaryAppendReserveBytes(options)
	cfg.Fragmentation.SIPMessageBudgetBytes = options.Proxy.TunnelInlineBudgetBytes + options.Proxy.TunnelEnvelopeReserveBytes
	cfg.Fragmentation.EnvelopeReserveBytes = options.Proxy.TunnelEnvelopeReserveBytes + boundaryReserve
	cfg.Fragmentation.TargetRawChunkBytes = options.Proxy.FragmentTargetBytes
	return cfg
}

func buildRuntimeConfigMetadata(bootstrap BootstrapOptions) (repository.RuntimeConfigMetadata, error) {
	sourceFiles := runtimeConfigSourceFiles(bootstrap)
	fingerprint, err := fingerprintFiles(sourceFiles)
	if err != nil {
		return repository.RuntimeConfigMetadata{}, err
	}
	return repository.RuntimeConfigMetadata{SourceFiles: sourceFiles, Fingerprint: fingerprint, Reason: "startup", LoadedAt: time.Now()}, nil
}

func buildTransportEngine(options Options, logger *slog.Logger, telemetry *Telemetry) *transport.Engine {
	engine := transport.NewEngine()
	engine.SetLogger(logger.With("component", "transport-engine"))
	engine.SetMetricsSink(telemetry)
	engine.UseFilter(filter.NewLimitFilter(options.TransportMaxPacketBytes))
	authToken := strings.TrimSpace(options.TransportAuthToken)
	authEnabled := authToken != "" && (options.Proxy.StrictBoundaryMode || options.RuntimeConfig.Transport.SecureBoundary)
	if authEnabled {
		logger.Info("transport auth filter enabled", "transport_auth_token_present", true, "strict_boundary_mode", options.Proxy.StrictBoundaryMode, "secure_boundary", options.RuntimeConfig.Transport.SecureBoundary)
		engine.UseFilter(filter.NewAuthFilter(authToken))
	} else {
		logger.Info("transport auth filter disabled by config", "transport_auth_token_present", authToken != "", "strict_boundary_mode", options.Proxy.StrictBoundaryMode, "secure_boundary", options.RuntimeConfig.Transport.SecureBoundary)
	}
	engine.UseHandler(handler.NewMonitorHandler())
	engine.UseHandler(handler.NewQoSHandler())
	if options.FEC.Enabled {
		engine.UseHandler(handler.NewFECHandler(options.FEC.DataShards, options.FEC.ParityShards))
	}
	return engine
}

func effectiveBoundaryAppendReserveBytes(options Options) int {
	reserve := options.RuntimeConfig.Transport.BoundaryAppendReserveBytes
	if reserve < 0 {
		return 0
	}
	return reserve
}

func buildChannelOptions(options Options) channel.Options {
	return channel.Options{
		PaceInterval:               options.Channel.PaceInterval,
		ARQWindowSize:              options.Channel.ARQWindowSize,
		MaxInflightBytes:           options.Channel.MaxInflightBytes,
		RetransmitAfter:            options.Channel.RetransmitAfter,
		ReorderWindowSize:          options.Channel.ReorderWindowSize,
		ReorderWait:                options.Channel.ReorderWait,
		Network:                    options.Channel.Network,
		ListenAddress:              options.Channel.ListenAddress,
		RemoteAddress:              options.Channel.RemoteAddress,
		ReadBufferSize:             options.Channel.ReadBufferSize,
		WriteBufferSize:            options.Channel.WriteBufferSize,
		MTU:                        options.Channel.MTU,
		ReceiveBatchSize:           options.Channel.ReceiveBatchSize,
		SendBatchSize:              options.Channel.SendBatchSize,
		MaxBurstBytes:              options.Channel.MaxBurstBytes,
		BoundaryAppendReserveBytes: effectiveBoundaryAppendReserveBytes(options),
	}
}

func buildRTPOptions(options Options) transportrtp.Options {
	return buildRTPOptionsFromTransport(options.RuntimeConfig.Transport)
}

func buildRTPOptionsFromTransport(transportOptions domain.Transport) transportrtp.Options {
	return transportrtp.NormalizeOptions(transportrtp.Options{
		ClockRate:            90000,
		ReorderWindow:        transportOptions.PlaybackReorderWindow,
		JitterBuffer:         time.Duration(transportOptions.PlaybackJitterBufferMS) * time.Millisecond,
		GapTimeout:           time.Duration(transportOptions.PlaybackGapTimeoutMS) * time.Millisecond,
		IdleStreamTimeout:    30 * time.Second,
		MaxUnitsPerStream:    256,
		MaxPacketsPerPoll:    64,
		MaxParallelPerSource: transportOptions.PlaybackMaxParallelPerDevice,
	})
}

func buildProxyOptions(options Options) transportproxy.Options {
	localMediaIP := strings.TrimSpace(options.Proxy.LocalMediaIP)
	localMediaPortStart := options.Proxy.LocalMediaPortStart
	localMediaPortEnd := options.Proxy.LocalMediaPortEnd
	localID := strings.TrimSpace(options.RuntimeConfig.Topology.LocalNodeID)
	for _, node := range options.RuntimeConfig.Topology.Nodes {
		if !node.Enabled {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(node.ID), localID) || node.Role == domain.NodeLocal {
			if strings.TrimSpace(node.MediaIP) != "" {
				localMediaIP = strings.TrimSpace(node.MediaIP)
			}
			if node.MediaPortStart > 0 {
				localMediaPortStart = node.MediaPortStart
			}
			if node.MediaPortEnd > 0 {
				localMediaPortEnd = node.MediaPortEnd
			}
			break
		}
	}
	return transportproxy.Options{
		DefaultConnectTimeout:        options.Proxy.DefaultConnectTimeout,
		DefaultRequestTimeout:        options.Proxy.DefaultRequestTimeout,
		DefaultResponseHeaderWait:    options.Proxy.DefaultResponseHeaderWait,
		MaxRequestBodyBytes:          options.Proxy.MaxRequestBodyBytes,
		MaxInlineResponseBody:        options.Proxy.MaxInlineResponseBody,
		CompactUDPHeaders:            options.Proxy.CompactUDPHeaders,
		PreserveHeaders:              append([]string(nil), options.Proxy.PreserveHeaders...),
		MaxIdleConnections:           options.Proxy.MaxIdleConnections,
		MaxConnectionsPerHost:        options.Proxy.MaxConnectionsPerHost,
		IdleConnectionTimeout:        options.Proxy.IdleConnectionTimeout,
		RetryMaxAttempts:             options.Proxy.RetryMaxAttempts,
		RetryInitialBackoff:          options.Proxy.RetryInitialBackoff,
		RetryMaxBackoff:              options.Proxy.RetryMaxBackoff,
		CircuitBreakerFailures:       options.Proxy.CircuitBreakerFailures,
		CircuitBreakerOpenPeriod:     options.Proxy.CircuitBreakerOpenPeriod,
		StrictBoundaryMode:           options.Proxy.StrictBoundaryMode || options.RuntimeConfig.Transport.SecureBoundary,
		TunnelInlineBudgetBytes:      options.Proxy.TunnelInlineBudgetBytes,
		TunnelEnvelopeReserveBytes:   options.Proxy.TunnelEnvelopeReserveBytes,
		TunnelHeadroomPercent:        options.Proxy.TunnelHeadroomPercent,
		FragmentTargetBytes:          options.Proxy.FragmentTargetBytes,
		LongTransactionThreshold:     options.Proxy.LongTransactionThreshold,
		WaitKeepaliveInterval:        options.Proxy.WaitKeepaliveInterval,
		PendingWindowMargin:          options.Proxy.PendingWindowMargin,
		TransferSessionIdleTimeout:   options.Proxy.TransferSessionIdleTimeout,
		RequestBodySpoolThreshold:    options.Proxy.RequestBodySpoolThreshold,
		RangeFetchChunkBytes:         options.Proxy.RangeFetchChunkBytes,
		TunnelDeliveryMode:           options.Proxy.TunnelDeliveryMode,
		AllowMessageChunkFallback:    options.Proxy.AllowMessageChunkFallback,
		SecureBoundaryBudgetEnforced: options.Proxy.SecureBoundaryBudgetEnforced,
		LocalMediaIP:                 localMediaIP,
		LocalMediaPortStart:          localMediaPortStart,
		LocalMediaPortEnd:            localMediaPortEnd,
		RTPPayloadBytes:              options.Proxy.RTPPayloadBytes,
		RTPOpenTimeout:               options.Proxy.RTPOpenTimeout,
		RTPFirstDataTimeout:          options.Proxy.RTPFirstDataTimeout,
		RTPIdleTimeout:               options.Proxy.RTPIdleTimeout,
		RTPBodyCopyTimeout:           options.Proxy.RTPBodyCopyTimeout,
	}
}

func buildIORuntimeOptions(options Options) transport.IORuntimeOptions {
	return transport.IORuntimeOptions{
		ReceiveQueueCapacity: options.Runtime.ReceiveQueueSize,
		SendQueueCapacity:    options.Runtime.SendQueueSize,
		ReceiveWorkers:       options.Runtime.ReceiveWorkers,
		SendWorkers:          options.Runtime.SendWorkers,
		Backpressure:         transport.BackpressureMode(normalizeBackpressure(options.Runtime.Backpressure)),
		ShutdownGracePeriod:  options.Runtime.ShutdownGracePeriod,
	}
}

func (b *Builder) resolveLogger() *slog.Logger {
	if b.logger != nil {
		return b.logger
	}
	return NewLogger(b.options.LogLevel)
}

func (b *Builder) resolveTelemetry() *Telemetry {
	if b.telemetry != nil {
		return b.telemetry
	}
	return NewTelemetry()
}

func (b *Builder) resolveAllocator() buffer.Allocator {
	if b.bufferAllocator != nil {
		return b.bufferAllocator
	}
	return buffer.NewPoolAllocator()
}

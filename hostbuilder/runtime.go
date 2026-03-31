package hostbuilder

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"httpoversip/gateway/repository"
	"httpoversip/gateway/session"
	"httpoversip/transport"
	"httpoversip/transport/budget"
	"httpoversip/transport/buffer"
	"httpoversip/transport/channel"
	gb28181service "httpoversip/transport/gb28181"
	transportproxy "httpoversip/transport/proxy"
	transportrtp "httpoversip/transport/rtp"
)

type Runtime struct {
	Logger                  *slog.Logger
	Options                 Options
	Telemetry               *Telemetry
	TransportEngine         *transport.Engine
	ChannelIO               channel.TransportIO
	Dataplane               *transport.IORuntime
	BufferAllocator         buffer.Allocator
	RuntimeConfigRepository repository.MutableRuntimeConfigRepository
	SessionRegistry         *session.Registry
	GB28181Service          *gb28181service.Service
	GB28181SessionManager   *gb28181service.SessionManager
	RTPService              *transportrtp.Service
	RTPSessionService       *transportrtp.SessionService
	ProxyService            *transportproxy.Service
	ProxyMappingRepository  repository.ProxyMappingRepository
	BudgetManager           *budget.Manager
	PacketPipeline          *transport.PacketProcessorChain
	BizAPIServer            *http.Server
	OpsAPIServer            *http.Server
	MappingIngressServers   []*http.Server

	runtimeConfigReloader *runtimeConfigReloader
	startOnce             sync.Once
	stopOnce              sync.Once
	mu                    sync.RWMutex
	started               bool
	cancel                context.CancelFunc
	wg                    sync.WaitGroup
	errCh                 chan error
	bizListener           net.Listener
	opsListener           net.Listener
}

func (r *Runtime) Start(parent context.Context) error {
	if r == nil {
		return fmt.Errorf("nil runtime")
	}
	if err := r.validate(); err != nil {
		return err
	}
	var startErr error
	r.Logger.Info("runtime starting", "biz_api", serverAddr(r.BizAPIServer), "ops_api", serverAddr(r.OpsAPIServer), "mapping_ingress", serverAddrs(r.MappingIngressServers), "channel_network", r.ChannelIO.Network())
	r.startOnce.Do(func() {
		runtimeCtx, cancel := context.WithCancel(parent)
		r.cancel = cancel
		r.errCh = make(chan error, 64)
		r.Telemetry.SetComponentState("dataplane", ComponentStarting, true, "opening")
		if err := r.startDataplane(runtimeCtx); err != nil {
			startErr = err
			cancel()
			return
		}
		r.Telemetry.SetComponentState("dataplane", ComponentReady, true, r.ChannelIO.Network())
		r.Telemetry.SetComponentState("biz-api", ComponentStarting, true, serverAddr(r.BizAPIServer))
		r.Telemetry.SetComponentState("ops-api", ComponentStarting, true, serverAddr(r.OpsAPIServer))
		if len(r.MappingIngressServers) > 0 {
			r.Telemetry.SetComponentState("mapping-ingress", ComponentStarting, true, fmt.Sprint(serverAddrs(r.MappingIngressServers)))
		}
		if err := r.startHTTPServers(runtimeCtx); err != nil {
			_ = r.shutdownComponents(context.Background())
			startErr = err
			cancel()
			return
		}
		r.Telemetry.SetComponentState("biz-api", ComponentReady, true, serverAddr(r.BizAPIServer))
		r.Telemetry.SetComponentState("ops-api", ComponentReady, true, serverAddr(r.OpsAPIServer))
		if len(r.MappingIngressServers) > 0 {
			r.Telemetry.SetComponentState("mapping-ingress", ComponentReady, true, fmt.Sprint(serverAddrs(r.MappingIngressServers)))
		}
		r.startWorkers(runtimeCtx)
		r.Telemetry.SetComponentState("packet-pipeline", ComponentReady, true, fmt.Sprintf("processors=%d", len(r.PacketPipeline.Names())))
		if r.GB28181Service != nil {
			r.Telemetry.SetComponentState("gb28181-service", ComponentReady, false, "maintenance enabled")
		}
		if r.RTPService != nil {
			r.Telemetry.SetComponentState("rtp-service", ComponentReady, false, "stream assembly enabled")
		}
		if r.RTPSessionService != nil {
			r.Telemetry.SetComponentState("rtp-session-service", ComponentReady, false, "sip session tracking enabled")
		}
		if r.ProxyService != nil {
			r.Telemetry.SetComponentState("proxy-service", ComponentReady, true, "http executor attached")
		}
		r.mu.Lock()
		r.started = true
		r.mu.Unlock()
		r.Logger.Info("runtime started", "build_version", BuildVersion, "biz_api", serverAddr(r.BizAPIServer), "ops_api", serverAddr(r.OpsAPIServer), "mapping_ingress", serverAddrs(r.MappingIngressServers), "channel_network", r.ChannelIO.Network())
	})
	return startErr
}

func (r *Runtime) Shutdown(ctx context.Context) error {
	if r == nil {
		return nil
	}
	var shutdownErr error
	r.Logger.Info("runtime stopping")
	r.stopOnce.Do(func() { shutdownErr = r.shutdownComponents(ctx) })
	return shutdownErr
}

func (r *Runtime) Errors() <-chan error {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.errCh
}

func (r *Runtime) validate() error {
	switch {
	case r.Logger == nil:
		return fmt.Errorf("runtime logger is nil")
	case r.Telemetry == nil:
		return fmt.Errorf("runtime telemetry is nil")
	case r.Dataplane == nil:
		return fmt.Errorf("runtime dataplane is nil")
	case r.ChannelIO == nil:
		return fmt.Errorf("runtime channel io is nil")
	case r.PacketPipeline == nil:
		return fmt.Errorf("runtime packet pipeline is nil")
	case r.RuntimeConfigRepository == nil:
		return fmt.Errorf("runtime config repository is nil")
	default:
		return nil
	}
}

func (r *Runtime) startDataplane(ctx context.Context) error {
	if err := r.Dataplane.Start(ctx); err != nil {
		return fmt.Errorf("start dataplane: %w", err)
	}
	return nil
}
func (r *Runtime) startHTTPServers(ctx context.Context) error {
	if err := r.startHTTPServer(ctx, "biz-api", r.BizAPIServer, &r.bizListener); err != nil {
		return err
	}
	if err := r.startHTTPServer(ctx, "ops-api", r.OpsAPIServer, &r.opsListener); err != nil {
		return err
	}
	for idx, server := range r.MappingIngressServers {
		if err := r.startHTTPServer(ctx, fmt.Sprintf("mapping-ingress-%d", idx), server, nil); err != nil {
			return err
		}
	}
	return nil
}
func (r *Runtime) startHTTPServer(ctx context.Context, name string, server *http.Server, listener *net.Listener) error {
	if server == nil {
		return nil
	}
	listenAddr := server.Addr
	if listenAddr == "" {
		listenAddr = ":0"
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen %s on %s: %w", name, listenAddr, err)
	}
	if listener != nil {
		*listener = ln
	}
	server.Addr = ln.Addr().String()
	r.wg.Add(1)
	go r.serveHTTP(name, server, ln)
	return nil
}
func (r *Runtime) startWorkers(ctx context.Context) {
	r.wg.Add(1)
	go r.runIngressDispatch(ctx)
	if r.GB28181Service != nil {
		r.wg.Add(1)
		go r.runGB28181Maintenance(ctx)
		r.wg.Add(1)
		go r.runResilienceGovernanceMonitor(ctx)
	}
	if r.GB28181SessionManager != nil {
		r.wg.Add(1)
		go r.runGB28181SessionManager(ctx)
	}
	if r.RTPService != nil {
		r.wg.Add(1)
		go r.runRTPMaintenance(ctx)
	}
	if r.RTPSessionService != nil {
		r.wg.Add(1)
		go r.runRTPSessionMaintenance(ctx)
	}
	if r.runtimeConfigReloader != nil {
		r.wg.Add(1)
		go r.runRuntimeConfigReload(ctx)
	}
	r.wg.Add(1)
	go r.logDataplaneErrors(ctx)
}
func (r *Runtime) shutdownComponents(ctx context.Context) error {
	if r.cancel != nil {
		r.cancel()
	}
	var errs []error
	if err := r.shutdownHTTPServers(ctx); err != nil {
		errs = append(errs, err)
	}
	if r.Dataplane != nil {
		if err := r.Dataplane.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown dataplane: %w", err))
		}
	}
	waitDone := make(chan struct{})
	go func() { defer close(waitDone); r.wg.Wait() }()
	select {
	case <-waitDone:
	case <-ctx.Done():
		errs = append(errs, ctx.Err())
	}
	r.Telemetry.SetComponentState("dataplane", ComponentStopped, true, "stopped")
	r.Telemetry.SetComponentState("biz-api", ComponentStopped, true, "stopped")
	r.Telemetry.SetComponentState("ops-api", ComponentStopped, true, "stopped")
	if len(r.MappingIngressServers) > 0 {
		r.Telemetry.SetComponentState("mapping-ingress", ComponentStopped, true, "stopped")
	}
	if r.RTPService != nil {
		r.Telemetry.SetComponentState("rtp-service", ComponentStopped, false, "stopped")
	}
	if r.RTPSessionService != nil {
		r.Telemetry.SetComponentState("rtp-session-service", ComponentStopped, false, "stopped")
	}
	if r.runtimeConfigReloader != nil {
		r.Telemetry.SetComponentState("runtime-config-reloader", ComponentStopped, false, "stopped")
	}
	r.mu.Lock()
	if r.errCh != nil {
		close(r.errCh)
		r.errCh = nil
	}
	r.bizListener = nil
	r.opsListener = nil
	r.started = false
	r.cancel = nil
	r.mu.Unlock()
	if len(errs) == 0 {
		r.Logger.Info("runtime stopped")
		return nil
	}
	return errors.Join(errs...)
}
func (r *Runtime) shutdownHTTPServers(ctx context.Context) error {
	var errs []error
	if r.BizAPIServer != nil {
		if err := r.BizAPIServer.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown biz api: %w", err))
		}
	}
	if r.OpsAPIServer != nil {
		if err := r.OpsAPIServer.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown ops api: %w", err))
		}
	}
	for idx, server := range r.MappingIngressServers {
		if server == nil {
			continue
		}
		if err := server.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown mapping ingress %d: %w", idx, err))
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return errors.Join(errs...)
}

func (r *Runtime) runIngressDispatch(ctx context.Context) {
	defer r.wg.Done()
	packets := r.Dataplane.Packets()
	if packets == nil {
		r.reportRuntimeError("packet-pipeline", true, fmt.Errorf("dataplane packet channel is not available"))
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case packet, ok := <-packets:
			if !ok {
				return
			}
			if packet == nil {
				continue
			}
			if err := r.dispatchPacket(ctx, packet); err != nil {
				r.reportRuntimeError("packet-pipeline", true, err)
			}
		}
	}
}

func (r *Runtime) dispatchPacket(ctx context.Context, packet *transport.Packet) error {
	responses, err := r.PacketPipeline.Process(ctx, packet)
	if err != nil {
		return fmt.Errorf("dispatch ingress packet protocol=%s profile=%s: %w", packet.Protocol, packet.Profile, err)
	}
	for _, response := range responses {
		if response == nil {
			continue
		}
		if err := r.Dataplane.EnqueueSend(ctx, response); err != nil {
			return fmt.Errorf("enqueue response packet: %w", err)
		}
	}
	return nil
}

func (r *Runtime) runGB28181Maintenance(ctx context.Context) {
	defer r.wg.Done()
	r.GB28181Service.RunMaintenanceLoop(ctx, 5*time.Second)
}

func (r *Runtime) runResilienceGovernanceMonitor(ctx context.Context) {
	defer r.wg.Done()
	if r.GB28181Service == nil || r.Telemetry == nil {
		return
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			governance := r.GB28181Service.SnapshotResilienceGovernance()
			detail := fmt.Sprintf("mode=%s alerts=%d", governance.Mode, len(governance.Alerts))
			switch governance.Severity {
			case "critical":
				r.Telemetry.SetComponentState("gb28181-service", ComponentDegraded, false, detail)
			case "warning":
				r.Telemetry.SetComponentState("gb28181-service", ComponentDegraded, false, detail)
			default:
				r.Telemetry.SetComponentState("gb28181-service", ComponentReady, false, detail)
			}
		}
	}
}

func (r *Runtime) runRTPMaintenance(ctx context.Context) {
	defer r.wg.Done()
	r.RTPService.RunMaintenanceLoop(ctx, 5*time.Second)
}

func (r *Runtime) runRTPSessionMaintenance(ctx context.Context) {
	defer r.wg.Done()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.RTPSessionService.PruneIdle(30 * time.Second)
		}
	}
}
func (r *Runtime) runRuntimeConfigReload(ctx context.Context) {
	defer r.wg.Done()
	r.runtimeConfigReloader.Run(ctx)
}
func (r *Runtime) logDataplaneErrors(ctx context.Context) {
	defer r.wg.Done()
	errorsCh := r.Dataplane.Errors()
	if errorsCh == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case err, ok := <-errorsCh:
			if !ok {
				return
			}
			if err == nil {
				continue
			}
			r.reportRuntimeError("dataplane", true, fmt.Errorf("dataplane runtime error: %w", err))
		}
	}
}
func (r *Runtime) serveHTTP(name string, server *http.Server, listener net.Listener) {
	defer r.wg.Done()
	err := server.Serve(listener)
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return
	}
	r.reportRuntimeError(name, true, fmt.Errorf("%s serve failed: %w", name, err))
	if r.cancel != nil {
		r.cancel()
	}
}
func (r *Runtime) reportRuntimeError(component string, required bool, err error) {
	if err == nil {
		return
	}
	r.Logger.Error("runtime error", "component", component, "error", err)
	r.Telemetry.SetComponentError(component, required, err)
	r.mu.RLock()
	errCh := r.errCh
	r.mu.RUnlock()
	if errCh == nil {
		return
	}
	select {
	case errCh <- err:
	default:
		r.Logger.Warn("runtime error channel is full", "error", err)
	}
}
func (r *Runtime) applyRuntimeConfigSnapshot(snapshot runtimeConfigSourceSnapshot) {
	r.mu.Lock()
	r.Options.RuntimeConfig = snapshot.Config
	r.Options.Bootstrap = snapshot.Bootstrap
	budgetManager := r.BudgetManager
	r.mu.Unlock()
	if budgetManager != nil {
		budgetManager.UpdateLimits(snapshot.Config.Transport)
	}
	if r.RTPService != nil {
		r.RTPService.UpdateOptions(buildRTPOptionsFromTransport(snapshot.Config.Transport))
	}
}
func serverAddr(server *http.Server) string {
	if server == nil {
		return ""
	}
	return server.Addr
}

func serverAddrs(servers []*http.Server) []string {
	items := make([]string, 0, len(servers))
	for _, server := range servers {
		if server == nil || strings.TrimSpace(server.Addr) == "" {
			continue
		}
		items = append(items, server.Addr)
	}
	if len(items) == 0 {
		return nil
	}
	return items
}

func (r *Runtime) runGB28181SessionManager(ctx context.Context) {
	defer r.wg.Done()
	if r.GB28181SessionManager == nil {
		return
	}
	r.GB28181SessionManager.Run(ctx)
}

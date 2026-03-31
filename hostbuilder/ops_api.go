package hostbuilder

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"strings"

	gatewayapi "httpoversip/gateway/api"
	"httpoversip/gateway/repository"
	"httpoversip/gateway/session"
	"httpoversip/transport/budget"
	gb28181service "httpoversip/transport/gb28181"
	transportproxy "httpoversip/transport/proxy"
	transportrtp "httpoversip/transport/rtp"
)

type OpsDependencies struct {
	Telemetry               *Telemetry
	RuntimeConfigRepository repository.RuntimeConfigRepository
	SessionRegistry         *session.Registry
	ProxyMappingRepository  repository.ProxyMappingRepository
	GB28181Service          *gb28181service.Service
	ProxyService            *transportproxy.Service
	RTPService              *transportrtp.Service
	RTPSessionService       *transportrtp.SessionService
	BudgetManager           *budget.Manager
	AuthToken               string
	Logger                  *slog.Logger
}

func NewOpsAPIServer(listen string, deps OpsDependencies) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/livez", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "alive"})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		statusCode := http.StatusOK
		status := "degraded"
		ready := false
		if deps.Telemetry != nil {
			ready = deps.Telemetry.Ready()
			status = deps.Telemetry.Status()
		}
		if !ready {
			statusCode = http.StatusServiceUnavailable
		}
		writeJSON(w, statusCode, map[string]any{"status": status, "ready": ready})
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		if deps.Telemetry == nil {
			writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
			return
		}
		writeJSON(w, http.StatusOK, deps.Telemetry.Snapshot())
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		if deps.Telemetry != nil {
			_, _ = w.Write([]byte(deps.Telemetry.Prometheus()))
		}
		appendRepositoryMetrics(w, r, deps)
	})
	mux.HandleFunc("/api/v1/ops/status", func(w http.ResponseWriter, _ *http.Request) {
		if deps.Telemetry == nil {
			writeJSON(w, http.StatusOK, map[string]any{"status": "unknown"})
			return
		}
		writeJSON(w, http.StatusOK, deps.Telemetry.Snapshot())
	})
	mux.HandleFunc("/api/v1/ops/review", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, CurrentClosedChainReview())
	})
	mux.HandleFunc("/api/v1/ops/checkup/production", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, BuildProductionReadinessReport(r.Context(), deps))
	})
	mux.HandleFunc("/api/v1/ops/runtime", func(w http.ResponseWriter, r *http.Request) {
		if deps.RuntimeConfigRepository == nil {
			http.Error(w, "runtime config repository is not configured", http.StatusServiceUnavailable)
			return
		}
		state, err := deps.RuntimeConfigRepository.GetRuntimeConfigState(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("/api/v1/ops/sessions", func(w http.ResponseWriter, _ *http.Request) {
		if deps.SessionRegistry == nil {
			http.Error(w, "session registry is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.SessionRegistry.Snapshot())
	})
	mux.HandleFunc("/api/v1/ops/rtp", func(w http.ResponseWriter, _ *http.Request) {
		if deps.RTPService == nil {
			http.Error(w, "rtp service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.RTPService.Snapshot())
	})
	mux.HandleFunc("/api/v1/ops/rtp/sessions", func(w http.ResponseWriter, _ *http.Request) {
		if deps.RTPSessionService == nil {
			http.Error(w, "rtp session service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.RTPSessionService.Snapshot())
	})
	mux.HandleFunc("/api/v1/ops/catalog/remote", func(w http.ResponseWriter, _ *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.GB28181Service.SnapshotRemoteCatalogResources())
	})
	mux.HandleFunc("/api/v1/ops/reverse/intents", func(w http.ResponseWriter, _ *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.GB28181Service.SnapshotReverseProxyIntents())
	})
	mux.HandleFunc("/api/v1/ops/reverse/pending", func(w http.ResponseWriter, _ *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.GB28181Service.SnapshotPendingReverseRequests())
	})
	mux.HandleFunc("/api/v1/ops/reverse/results", func(w http.ResponseWriter, _ *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.GB28181Service.SnapshotReverseProxyResults())
	})
	mux.HandleFunc("/api/v1/ops/governance/resilience", func(w http.ResponseWriter, _ *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.GB28181Service.SnapshotResilienceGovernance())
	})
	mux.HandleFunc("/api/v1/ops/trace/", func(w http.ResponseWriter, r *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		lookup := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/ops/trace/"))
		if lookup == "" {
			http.NotFound(w, r)
			return
		}
		item, ok := deps.GB28181Service.FindTraceBundle(lookup)
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, http.StatusOK, item)
	})
	mux.HandleFunc("/api/v1/ops/proxy/resilience", func(w http.ResponseWriter, _ *http.Request) {
		if deps.ProxyService == nil {
			http.Error(w, "proxy service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.ProxyService.SnapshotResilience())
	})
	mux.HandleFunc("/api/v1/ops/proxy/transfers", func(w http.ResponseWriter, _ *http.Request) {
		if deps.ProxyService == nil {
			http.Error(w, "proxy service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.ProxyService.SnapshotTransfers())
	})
	mux.HandleFunc("/api/v1/ops/tunnel/transactions", func(w http.ResponseWriter, _ *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.GB28181Service.SnapshotTunnelTransactions())
	})
	mux.HandleFunc("/api/v1/ops/tunnel/reliability", func(w http.ResponseWriter, _ *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.GB28181Service.SnapshotReliability())
	})
	mux.HandleFunc("/api/v1/ops/tunnel/fragments", func(w http.ResponseWriter, _ *http.Request) {
		if deps.GB28181Service == nil {
			http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"store": deps.GB28181Service.SnapshotFragmentStore(), "assemblies": deps.GB28181Service.SnapshotFragmentAssemblies()})
	})
	mux.HandleFunc("/api/v1/ops/budgets", func(w http.ResponseWriter, _ *http.Request) {
		if deps.BudgetManager == nil {
			http.Error(w, "budget manager is not configured", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, deps.BudgetManager.Snapshot())
	})
	mux.HandleFunc("/api/v1/ops/validation/capacity", func(w http.ResponseWriter, _ *http.Request) {
		response := map[string]any{
			"loadtest_command_linux":      "./scripts/validate_capacity.sh ./configs/validation/download_100_1080p.json",
			"loadtest_command_powershell": "./scripts/validate_capacity.ps1 -ScenarioPath ./configs/validation/download_100_1080p.json",
			"playback_command_linux":      "./scripts/validate_gateway_playback.sh ./configs/validation/playback_100_1080p.json",
			"playback_command_powershell": "./scripts/validate_gateway_playback.ps1 -ScenarioPath ./configs/validation/playback_100_1080p.json",
			"recommended_requests":        512,
			"recommended_concurrency":     32,
		}
		if deps.BudgetManager != nil {
			response["budget_snapshot"] = deps.BudgetManager.Snapshot()
		}
		writeJSON(w, http.StatusOK, response)
	})
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	handler := gatewayapi.WrapHandler(mux, gatewayapi.SecurityOptions{
		BearerToken: strings.TrimSpace(deps.AuthToken),
		Scope:       "ops",
		Logger:      deps.Logger,
		PublicPaths: []string{"/livez", "/readyz", "/healthz"},
	})
	return &http.Server{Addr: listen, Handler: handler}
}

func appendRepositoryMetrics(w http.ResponseWriter, r *http.Request, deps OpsDependencies) {
	if deps.RuntimeConfigRepository != nil {
		state, err := deps.RuntimeConfigRepository.GetRuntimeConfigState(r.Context())
		if err == nil {
			_, _ = fmt.Fprintf(w, "httpoversip_runtime_config_revision %d\n", state.Revision)
		}
		resources, err := deps.RuntimeConfigRepository.ListResources(r.Context())
		if err == nil {
			_, _ = fmt.Fprintf(w, "httpoversip_runtime_resources_total %d\n", len(resources))
		}
		proxyConfigs, err := deps.RuntimeConfigRepository.ListProxyMappings(r.Context())
		if err == nil {
			_, _ = fmt.Fprintf(w, "httpoversip_runtime_proxy_configs_total %d\n", len(proxyConfigs))
		}
	}
	if deps.SessionRegistry != nil {
		_, _ = fmt.Fprintf(w, "httpoversip_sessions_total %d\n", len(deps.SessionRegistry.Snapshot()))
	}
	if deps.ProxyMappingRepository != nil {
		mappings, err := deps.ProxyMappingRepository.ListMappings(r.Context())
		if err == nil {
			_, _ = fmt.Fprintf(w, "httpoversip_proxy_mappings_total %d\n", len(mappings))
			_, _ = fmt.Fprintf(w, "runtime_proxy_mappings_total %d\n", len(mappings))
		}
	}
	if deps.RTPService != nil {
		snapshot := deps.RTPService.Snapshot()
		_, _ = fmt.Fprintf(w, "httpoversip_rtp_streams_total %d\n", snapshot.StreamCount)
		_, _ = fmt.Fprintf(w, "httpoversip_rtp_packets_total %d\n", snapshot.Packets)
		_, _ = fmt.Fprintf(w, "httpoversip_rtp_access_units_total %d\n", snapshot.Units)
	}
	if deps.RTPSessionService != nil {
		_, _ = fmt.Fprintf(w, "httpoversip_rtp_sessions_total %d\n", len(deps.RTPSessionService.Snapshot()))
	}
	if deps.BudgetManager != nil {
		snapshot := deps.BudgetManager.Snapshot()
		_, _ = fmt.Fprintf(w, "httpoversip_download_budget_bitrate_active %d\n", snapshot.ActiveDownloadBitrateBPS)
		_, _ = fmt.Fprintf(w, "httpoversip_playback_budget_active %d\n", snapshot.ActivePlaybackCount)
	}
	if deps.ProxyService != nil {
		snapshot := deps.ProxyService.SnapshotResilience()
		_, _ = fmt.Fprintf(w, "httpoversip_proxy_resilience_prepared_total %d\n", snapshot.PreparedTotal)
		_, _ = fmt.Fprintf(w, "httpoversip_proxy_resilience_long_transaction_total %d\n", snapshot.LongTransactionTotal)
		_, _ = fmt.Fprintf(w, "httpoversip_proxy_resilience_wait_keepalive_total %d\n", snapshot.WaitKeepaliveTotal)
	}
	if deps.GB28181Service != nil {
		remoteCatalog := deps.GB28181Service.SnapshotRemoteCatalogResources()
		reverseIntents := deps.GB28181Service.SnapshotReverseProxyIntents()
		pendingReverse := deps.GB28181Service.SnapshotPendingReverseRequests()
		_, _ = fmt.Fprintf(w, "catalog_remote_total %d\n", len(remoteCatalog))
		_, _ = fmt.Fprintf(w, "reverse_intents_total %d\n", len(reverseIntents))
		_, _ = fmt.Fprintf(w, "reverse_pending_total %d\n", len(pendingReverse))
		reverseResults := deps.GB28181Service.SnapshotReverseProxyResults()
		_, _ = fmt.Fprintf(w, "reverse_results_total %d\n", len(reverseResults))
		governance := deps.GB28181Service.SnapshotResilienceGovernance()
		severityValue := 0
		switch governance.Severity {
		case "warning":
			severityValue = 1
		case "critical":
			severityValue = 2
		}
		_, _ = fmt.Fprintf(w, "httpoversip_resilience_governance_severity %d\n", severityValue)
		_, _ = fmt.Fprintf(w, "httpoversip_resilience_governance_alerts_total %d\n", len(governance.Alerts))
		reliability := deps.GB28181Service.SnapshotReliability()
		_, _ = fmt.Fprintf(w, "httpoversip_tunnel_fragment_gap_detected_total %d\n", reliability.FragmentGapDetectedTotal)
		_, _ = fmt.Fprintf(w, "httpoversip_tunnel_missing_chunk_total %d\n", reliability.MissingChunkTotal)
		_, _ = fmt.Fprintf(w, "httpoversip_tunnel_repair_hint_sent_total %d\n", reliability.RequestRepairHintSentTotal+reliability.ResponseRepairHintSentTotal)
		_, _ = fmt.Fprintf(w, "httpoversip_tunnel_repair_hint_received_total %d\n", reliability.RepairHintReceivedTotal)
		_, _ = fmt.Fprintf(w, "httpoversip_tunnel_repair_resend_total %d\n", reliability.RepairResendTotal)
	}
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

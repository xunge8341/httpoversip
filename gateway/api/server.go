package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"httpoversip/gateway/repository"
	"httpoversip/gateway/session"
	gb28181service "httpoversip/transport/gb28181"
	transportproxy "httpoversip/transport/proxy"
)

// ProxyMetricsRecorder 用于记录代理转发结果。
type ProxyMetricsRecorder interface {
	ObserveProxyRequest(ok bool)
}

// Dependencies 是业务 API 的统一依赖入口。
type Dependencies struct {
	RuntimeConfigRepository repository.RuntimeConfigRepository
	SessionRegistry         *session.Registry
	ProxyMappingRepository  repository.ProxyMappingRepository
	ProxyService            *transportproxy.Service
	GB28181Service          *gb28181service.Service
	Logger                  *slog.Logger
	ProxyMetrics            ProxyMetricsRecorder
	AuthToken               string
}

type handler struct {
	deps Dependencies
}

// NewServer 创建业务 API 服务器。
func NewServer(listen string, deps Dependencies) *http.Server {
	h := newHandler(deps)
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", h.handleHealthz)
	mux.HandleFunc("/api/v1/runtime", h.handleRuntime)
	mux.HandleFunc("/api/v1/topology", h.handleTopology)
	mux.HandleFunc("/api/v1/resources", h.handleResources)
	mux.HandleFunc("/api/v1/resources/", h.handleResourceByCode)
	mux.HandleFunc("/api/v1/exposures", h.handleLegacyExposuresRemoved)
	mux.HandleFunc("/api/v1/exposures/", h.handleLegacyExposuresRemoved)
	mux.HandleFunc("/api/v1/proxy/configs", h.handleProxyConfigs)
	mux.HandleFunc("/api/v1/proxy/configs/", h.handleProxyConfigByID)
	mux.HandleFunc("/api/v1/sessions", h.handleSessions)
	mux.HandleFunc("/api/v1/sessions/device/", h.handleSessionByDevice)
	mux.HandleFunc("/api/v1/sessions/channel/", h.handleSessionByChannel)
	mux.HandleFunc("/api/v1/proxy/mappings", h.handleProxyMappings)
	mux.HandleFunc("/api/v1/proxy/mappings/", h.handleProxyMappingByID)
	mux.HandleFunc("/api/v1/reverse/operations/", h.handleReverseOperationByID)
	mux.HandleFunc("/proxy/", h.handleProxyForward)
	handler := WrapHandler(mux, SecurityOptions{
		BearerToken: strings.TrimSpace(deps.AuthToken),
		Scope:       "biz",
		Logger:      h.deps.Logger.With("component", "biz-api-audit"),
		PublicPaths: []string{"/healthz"},
	})
	return &http.Server{Addr: listen, Handler: handler}
}

func newHandler(deps Dependencies) *handler {
	h := &handler{deps: deps}
	if h.deps.Logger == nil {
		h.deps.Logger = slog.Default()
	}
	return h
}

// NewMappingIngressServer 创建一映射一端口模式下的专属入口监听。
// 当前主干链路优先跑通，不在 mapping ingress 上强制 Bearer Token。
func NewMappingIngressServer(listen string, mappingID string, deps Dependencies) *http.Server {
	h := newHandler(deps)
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", h.handleHealthz)
	mux.HandleFunc("/", h.handleFixedProxyForward(strings.TrimSpace(mappingID)))
	return &http.Server{Addr: listen, Handler: mux}
}

func (h *handler) handleHealthz(w http.ResponseWriter, _ *http.Request) {

	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *handler) handleRuntime(w http.ResponseWriter, r *http.Request) {
	if h.deps.RuntimeConfigRepository == nil {
		http.Error(w, "runtime config repository is not configured", http.StatusServiceUnavailable)
		return
	}
	cfg, err := h.deps.RuntimeConfigRepository.GetRuntimeConfig(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (h *handler) handleTopology(w http.ResponseWriter, r *http.Request) {
	if h.deps.RuntimeConfigRepository == nil {
		http.Error(w, "runtime config repository is not configured", http.StatusServiceUnavailable)
		return
	}
	topology, err := h.deps.RuntimeConfigRepository.GetTopology(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, topology)
}

func (h *handler) handleResources(w http.ResponseWriter, r *http.Request) {
	if h.deps.RuntimeConfigRepository == nil {
		http.Error(w, "runtime config repository is not configured", http.StatusServiceUnavailable)
		return
	}
	items, err := h.deps.RuntimeConfigRepository.ListResources(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *handler) handleResourceByCode(w http.ResponseWriter, r *http.Request) {
	if h.deps.RuntimeConfigRepository == nil {
		http.Error(w, "runtime config repository is not configured", http.StatusServiceUnavailable)
		return
	}
	resourceCode := strings.TrimPrefix(r.URL.Path, "/api/v1/resources/")
	item, ok, err := h.deps.RuntimeConfigRepository.GetResource(r.Context(), resourceCode)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *handler) handleLegacyExposuresRemoved(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "exposure model has been removed; use /api/v1/proxy/configs or /api/v1/proxy/mappings", http.StatusGone)
}

func (h *handler) handleProxyConfigs(w http.ResponseWriter, r *http.Request) {
	if h.deps.RuntimeConfigRepository == nil {
		http.Error(w, "runtime config repository is not configured", http.StatusServiceUnavailable)
		return
	}
	items, err := h.deps.RuntimeConfigRepository.ListProxyMappings(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *handler) handleProxyConfigByID(w http.ResponseWriter, r *http.Request) {
	if h.deps.RuntimeConfigRepository == nil {
		http.Error(w, "runtime config repository is not configured", http.StatusServiceUnavailable)
		return
	}
	mappingID := strings.TrimPrefix(r.URL.Path, "/api/v1/proxy/configs/")
	item, ok, err := h.deps.RuntimeConfigRepository.GetProxyMapping(r.Context(), mappingID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *handler) handleSessions(w http.ResponseWriter, _ *http.Request) {
	if h.deps.SessionRegistry == nil {
		http.Error(w, "session registry is not configured", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, h.deps.SessionRegistry.Snapshot())
}

func (h *handler) handleSessionByDevice(w http.ResponseWriter, r *http.Request) {
	if h.deps.SessionRegistry == nil {
		http.Error(w, "session registry is not configured", http.StatusServiceUnavailable)
		return
	}
	deviceID := strings.TrimPrefix(r.URL.Path, "/api/v1/sessions/device/")
	binding, ok := h.deps.SessionRegistry.FindByDevice(deviceID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, binding)
}

func (h *handler) handleSessionByChannel(w http.ResponseWriter, r *http.Request) {
	if h.deps.SessionRegistry == nil {
		http.Error(w, "session registry is not configured", http.StatusServiceUnavailable)
		return
	}
	transportID := strings.TrimPrefix(r.URL.Path, "/api/v1/sessions/channel/")
	binding, ok := h.deps.SessionRegistry.FindByChannel(transportID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, binding)
}

func (h *handler) handleProxyMappings(w http.ResponseWriter, r *http.Request) {
	if h.deps.ProxyMappingRepository == nil {
		http.Error(w, "proxy mapping repository is not configured", http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	items, err := h.deps.ProxyMappingRepository.ListMappings(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *handler) handleProxyMappingByID(w http.ResponseWriter, r *http.Request) {
	if h.deps.ProxyMappingRepository == nil {
		http.Error(w, "proxy mapping repository is not configured", http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	mappingID := strings.TrimPrefix(r.URL.Path, "/api/v1/proxy/mappings/")
	mapping, ok, err := h.deps.ProxyMappingRepository.GetMapping(r.Context(), mappingID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, mapping)
}

func (h *handler) handleProxyForward(w http.ResponseWriter, r *http.Request) {
	mappingID, suffixPath := splitProxyPath(r.URL.Path)
	if mappingID == "" {
		http.NotFound(w, r)
		return
	}
	h.forwardProxyRequest(w, r, mappingID, suffixPath)
}

func (h *handler) handleFixedProxyForward(mappingID string) http.HandlerFunc {
	mappingID = strings.TrimSpace(mappingID)
	return func(w http.ResponseWriter, r *http.Request) {
		if mappingID == "" {
			http.NotFound(w, r)
			return
		}
		h.forwardProxyRequest(w, r, mappingID, r.URL.Path)
	}
}

func (h *handler) forwardProxyRequest(w http.ResponseWriter, r *http.Request, mappingID string, forwardPath string) {
	if h.deps.ProxyMappingRepository == nil || h.deps.ProxyService == nil {
		http.Error(w, "proxy service is not configured", http.StatusServiceUnavailable)
		return
	}
	mapping, ok, err := h.deps.ProxyMappingRepository.GetMapping(r.Context(), mappingID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	forwardRequest := cloneRequestForProxy(r, forwardPath)
	result, err := h.deps.ProxyService.Forward(r.Context(), mapping, forwardRequest)
	if err != nil {
		if h.deps.ProxyMetrics != nil {
			h.deps.ProxyMetrics.ObserveProxyRequest(false)
		}
		h.deps.Logger.Warn("proxy forward failed", "mapping_id", mappingID, "error", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if h.deps.ProxyMetrics != nil {
		h.deps.ProxyMetrics.ObserveProxyRequest(true)
	}
	if err := transportproxy.WriteHTTPResponse(w, result); err != nil {
		attrs := []any{"mapping_id", mappingID, "error", err}
		if ctxErr := r.Context().Err(); ctxErr != nil {
			attrs = append(attrs, "cancel_reason", ctxErr)
		}
		h.deps.Logger.Warn("proxy write response failed", attrs...)
	}
}

func splitProxyPath(path string) (string, string) {
	trimmed := strings.TrimPrefix(path, "/proxy/")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) == 0 {
		return "", "/"
	}
	mappingID := strings.TrimSpace(parts[0])
	if mappingID == "" {
		return "", "/"
	}
	if len(parts) == 1 || strings.TrimSpace(parts[1]) == "" {
		return mappingID, "/"
	}
	return mappingID, "/" + parts[1]
}

func cloneRequestForProxy(r *http.Request, path string) *http.Request {
	cloned := r.Clone(r.Context())
	if cloned.URL != nil {
		urlCopy := *cloned.URL
		cloned.URL = &urlCopy
		cloned.URL.Path = path
		cloned.URL.RawPath = ""
	}
	cloned.RequestURI = ""
	return cloned
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeMapping(body io.ReadCloser) (transportproxy.Mapping, error) {
	defer body.Close()
	var mapping transportproxy.Mapping
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&mapping); err != nil {
		return transportproxy.Mapping{}, err
	}
	return mapping, nil
}

func (h *handler) handleReverseOperationByID(w http.ResponseWriter, r *http.Request) {
	if h.deps.GB28181Service == nil {
		http.Error(w, "gb28181 service is not configured", http.StatusServiceUnavailable)
		return
	}
	operationID := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/reverse/operations/"))
	if operationID == "" {
		http.NotFound(w, r)
		return
	}
	item, ok := h.deps.GB28181Service.FindReverseProxyOperation(operationID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	statusCode := http.StatusOK
	if !item.Done {
		statusCode = http.StatusAccepted
	}
	writeJSON(w, statusCode, item)
}

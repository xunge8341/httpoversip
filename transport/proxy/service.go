package proxy

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"httpoversip/transport"
	"httpoversip/transport/budget"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	"httpoversip/transport/filetransfer"
	gb28181service "httpoversip/transport/gb28181"
)

type Service struct {
	options        Options
	logger         *slog.Logger
	relay          TunnelRelay
	executor       Executor
	tunnelExecutor TunnelExecutor
	policy         HeaderPreservationPolicy
	budgets        *budget.Manager
	runtime        *resilienceRuntime
	transfers      *transferRuntime
	inboundUploads *inboundUploadTransferRuntime
	rtpPortPool    *filetransfer.MemoryRTPPortPool
	fallbacks      *requestFallbackRuntime
}

func NewService(options Options, relay TunnelRelay, executor Executor, logger *slog.Logger) *Service {
	options = NormalizeOptions(options)
	if logger == nil {
		logger = slog.Default()
	}
	var pool *filetransfer.MemoryRTPPortPool
	if options.LocalMediaPortStart > 0 && options.LocalMediaPortEnd >= options.LocalMediaPortStart {
		pool, _ = filetransfer.NewMemoryRTPPortPool(options.LocalMediaPortStart, options.LocalMediaPortEnd)
	}
	return &Service{options: options, logger: logger, relay: relay, executor: executor, policy: NewHeaderPreservationPolicy(options.PreserveHeaders), runtime: newResilienceRuntime(), transfers: newTransferRuntime(), inboundUploads: newInboundUploadTransferRuntime(options.RangeFetchChunkBytes), rtpPortPool: pool, fallbacks: newRequestFallbackRuntime()}
}
func (s *Service) WithBudgetManager(manager *budget.Manager) *Service {
	if s == nil {
		return nil
	}
	s.budgets = manager
	return s
}
func (s *Service) WithTunnelExecutor(executor TunnelExecutor) *Service {
	if s == nil {
		return nil
	}
	s.tunnelExecutor = executor
	return s
}

func (s *Service) PrepareForward(mapping Mapping, req *http.Request) (*PreparedRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("nil request")
	}
	mapping.Normalize()
	if err := mapping.Validate(); err != nil {
		return nil, err
	}
	if !mapping.Enabled {
		return nil, fmt.Errorf("mapping %s is disabled", mapping.MappingID)
	}
	if !methodAllowed(mapping.AllowedMethods, req.Method) {
		return nil, fmt.Errorf("method %s is not allowed", req.Method)
	}
	targetURL, err := resolveTargetURL(mapping, req.URL)
	if err != nil {
		return nil, err
	}
	forwardHeaders := make(http.Header)
	copyHeaders(forwardHeaders, req.Header)
	stripHopByHopHeaders(forwardHeaders)
	if trimmedHost := strings.TrimSpace(req.Host); trimmedHost != "" {
		forwardHeaders.Set("X-Forwarded-Host", trimmedHost)
	}
	forwardHeaders.Set("X-Forwarded-Proto", normalizeScheme(req))
	forwardHeaders.Set("X-SIPTunnel-Mapping-ID", mapping.MappingID)
	forwardHeaders.Del("Host")
	prepared := &PreparedRequest{RequestID: requestIDFromHTTPRequest(mapping, req), TraceID: requestTraceID(req), MappingID: mapping.MappingID, Mapping: mapping, Method: req.Method, TargetURL: targetURL, Headers: forwardHeaders, BodyContentLength: req.ContentLength, ConnectTimeout: firstPositive(durationFromMilliseconds(mapping.ConnectTimeoutMS), s.options.DefaultConnectTimeout), RequestTimeout: firstPositive(durationFromMilliseconds(mapping.RequestTimeoutMS), s.options.DefaultRequestTimeout), ResponseHeaderTimeout: firstPositive(durationFromMilliseconds(mapping.ResponseHeaderWaitMS), s.options.DefaultResponseHeaderWait), MaxResponseBodyBytes: firstPositiveInt64(mapping.MaxResponseBodyBytes, s.options.MaxInlineResponseBody), RetryEnabled: req.ContentLength >= 0 && req.ContentLength <= 256*1024, RetryAttempts: maxInt(1, s.options.RetryMaxAttempts)}
	transport.LogBusinessEvent(s.logger, "prepare_forward", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "method", req.Method, "target", targetURL.String())
	maxBody := firstPositiveInt64(mapping.MaxRequestBodyBytes, s.options.MaxRequestBodyBytes)
	if maxBody > 0 && req.Body != nil && req.Body != http.NoBody {
		body, tempFile, bodyLen, err := capturePreparedBody(req.Body, req.ContentLength, maxBody, s.options.RequestBodySpoolThreshold)
		if err != nil {
			return nil, err
		}
		prepared.Body = body
		prepared.BodyTempFile = tempFile
		prepared.BodyContentLength = bodyLen
	}
	if s.options.CompactUDPHeaders {
		prepared.CompactedHeaders = s.policy.Apply(prepared.Headers)
		preserveCompactedTunnelHeaders(prepared.CompactedHeaders, prepared.Headers)
	} else {
		prepared.CompactedHeaders = prepared.Headers.Clone()
	}
	s.applyDeliveryDecision(prepared)
	return prepared, nil
}

func (s *Service) BuildProxyPlan(mapping Mapping, req *http.Request) (*ProxyPlan, error) {
	prepared, err := s.PrepareForward(mapping, req)
	if err != nil {
		return nil, err
	}
	result := &ProxyPlan{Prepared: prepared}
	if s.relay == nil {
		return result, nil
	}
	if err := s.ensureTunnelControl(prepared); err != nil {
		return nil, err
	}
	if prepared.BodyTempFile != "" {
		result.Plan = &gb28181service.FragmentPlan{Mode: "transfer_upload"}
		transport.LogBusinessEvent(s.logger, "build_upload_transfer", "mapping_id", prepared.MappingID, "device_id", mapping.DeviceID, "method", prepared.Method, "path", prepared.TargetURL.Path, "body_bytes", prepared.BodyContentLength)
		return result, nil
	}
	plan, err := s.relay.PlanRequest(prepared.TunnelControl)
	if err != nil {
		return nil, err
	}
	result.Plan = plan
	transport.LogBusinessEvent(s.logger, "build_tunnel_plan", "mapping_id", prepared.MappingID, "device_id", mapping.DeviceID, "method", prepared.Method, "path", prepared.TargetURL.Path, "body_bytes", prepared.BodyContentLength, "headers", headerKeySummary(prepared.CompactedHeaders), "fragment_mode", plan.Mode, "predicted_request_mode", prepared.DeliveryDecision.RequestControlMode, "predicted_response_mode", prepared.DeliveryDecision.ResponseControlMode, "long_transaction", prepared.DeliveryDecision.LongTransaction)
	return result, nil
}

func (s *Service) Forward(ctx context.Context, mapping Mapping, req *http.Request) (*ForwardResult, error) {
	if s.executor == nil && s.tunnelExecutor == nil {
		return nil, fmt.Errorf("proxy executors are not configured")
	}
	if isReverseNotifyMapping(mapping) {
		if s.tunnelExecutor == nil {
			return nil, fmt.Errorf("proxy tunnel executor is not configured")
		}
		prepared, err := s.PrepareForward(mapping, req)
		if err != nil {
			return nil, err
		}
		releaseBudget, err := s.acquireBudget(prepared)
		if err != nil {
			return nil, err
		}
		if err := s.ensureTunnelControl(prepared); err != nil {
			releaseBudget()
			_ = prepared.CleanupBody()
			return nil, err
		}
		execCtx, cancel := bindPreparedContext(ctx, prepared)
		defer cancel()
		response, err := s.tunnelExecutor.ExecuteIntent(execCtx, prepared)
		if err != nil {
			transport.LogBusinessEvent(s.logger, "reverse_notify_failed", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "method", req.Method, "error", err)
			releaseBudget()
			return nil, err
		}
		response.Body = wrapLifecycleBody(response.Body, releaseBudget, func() { _ = prepared.CleanupBody() })
		transport.LogBusinessEvent(s.logger, "reverse_notify_succeeded", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "method", req.Method, "resource_code", mapping.ResourceCode, "status", response.StatusCode)
		return &ForwardResult{Prepared: prepared, Response: response}, nil
	}
	plan, err := s.BuildProxyPlan(mapping, req)
	if err != nil {
		return nil, err
	}
	if plan != nil && plan.Prepared != nil {
		transport.LogBusinessEvent(s.logger, "proxy_execution_chain_selected",
			"request_id", strings.TrimSpace(plan.Prepared.RequestID),
			"mapping_id", mapping.MappingID,
			"device_id", mapping.DeviceID,
			"method", req.Method,
			"control_plan_mode", proxyPlanMode(plan),
			"predicted_request_mode", strings.TrimSpace(plan.Prepared.DeliveryDecision.RequestControlMode),
			"predicted_response_mode", strings.TrimSpace(plan.Prepared.DeliveryDecision.ResponseControlMode),
			"selected_chain", s.resolveForwardExecutionChain(plan),
			"single_path_enforced", true,
			"secure_boundary", s.options.StrictBoundaryMode,
		)
	}
	if s.fallbacks != nil && plan.Prepared != nil {
		defer s.fallbacks.release(strings.TrimSpace(plan.Prepared.RequestID))
	}
	releaseBudget, err := s.acquireBudget(plan.Prepared)
	if err != nil {
		return nil, err
	}
	var response *http.Response
	chain := s.resolveForwardExecutionChain(plan)
	execCtx, cancel := bindPreparedContext(ctx, plan.Prepared)
	if plan.Prepared != nil && plan.Prepared.BodyTempFile != "" && s.tunnelExecutor != nil && s.relay != nil {
		response, err = s.executeUploadObjectTransfer(execCtx, plan.Prepared)
	} else if plan.Plan != nil && s.tunnelExecutor != nil {
		if s.shouldUseRTPDataPlane(plan.Prepared) {
			response, err = s.executeLargeObjectRTPStream(execCtx, plan.Prepared)
		} else {
			response, err = s.tunnelExecutor.ExecutePlan(execCtx, TunnelExecutionPlan{Prepared: plan.Prepared, Plan: plan.Plan})
		}
	} else {
		if s.executor == nil {
			cancel()
			releaseBudget()
			_ = plan.Prepared.CleanupBody()
			return nil, fmt.Errorf("proxy http executor is not configured")
		}
		response, err = s.executor.Execute(execCtx, plan.Prepared)
	}
	if err != nil {
		cancel()
		transport.LogBusinessEvent(s.logger, "forward_failed", "request_id", strings.TrimSpace(plan.Prepared.RequestID), "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "method", req.Method, "error", err)
		releaseBudget()
		_ = plan.Prepared.CleanupBody()
		return nil, err
	}
	response.Body = wrapLifecycleBody(response.Body, cancel, releaseBudget, func() { _ = plan.Prepared.CleanupBody() })
	if !strings.EqualFold(strings.TrimSpace(chain), "rtp_stream") {
		transport.LogBusinessEvent(s.logger, "forward_succeeded", "request_id", strings.TrimSpace(plan.Prepared.RequestID), "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "method", req.Method, "status", response.StatusCode)
	}
	return &ForwardResult{Prepared: plan.Prepared, Plan: plan.Plan, Response: response}, nil
}

func (s *Service) resolveForwardExecutionChain(plan *ProxyPlan) string {
	if s == nil || plan == nil || plan.Prepared == nil {
		return "invalid"
	}
	if plan.Prepared.BodyTempFile != "" && s.tunnelExecutor != nil && s.relay != nil {
		return "upload_transfer"
	}
	if plan.Plan != nil && s.tunnelExecutor != nil {
		if s.shouldUseRTPDataPlane(plan.Prepared) {
			return "rtp_stream"
		}
		return "tunnel_plan"
	}
	if s.executor != nil {
		return "http_direct"
	}
	return "invalid"
}

func proxyPlanMode(plan *ProxyPlan) string {
	if plan == nil || plan.Plan == nil {
		return "none"
	}
	return strings.TrimSpace(plan.Plan.Mode)
}

func isRTPInitializationFallbackEligible(err error) bool {
	_ = err
	return false
}

func isRangeStreamMetadataFallbackError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	if msg == "" {
		return false
	}
	return strings.Contains(msg, "missing positive transfer total length") ||
		strings.Contains(msg, "transfer open response missing positive total length") ||
		strings.Contains(msg, "missing positive total length")
}

func isReverseNotifyMapping(mapping Mapping) bool {
	return normalizeProxyRequestStrategy(mapping.RequestStrategy) == proxyRequestStrategyReverseNotify
}

func WriteHTTPResponse(w http.ResponseWriter, result *ForwardResult) error {
	if w == nil {
		return fmt.Errorf("nil response writer")
	}
	if result == nil || result.Response == nil {
		return fmt.Errorf("nil forward result")
	}
	defer result.Response.Body.Close()
	copyResponseHeaders(w.Header(), result.Response.Header)
	if result.Prepared != nil {
		w.Header().Set(ProxyMappingIDHeader, result.Prepared.MappingID)
	}
	if result.Plan != nil {
		w.Header().Set(ProxyPlanModeHeader, result.Plan.Mode)
	}
	w.WriteHeader(result.Response.StatusCode)
	bodyReader := io.Reader(result.Response.Body)
	if result.Prepared != nil && result.Prepared.MaxResponseBodyBytes > 0 {
		bodyReader = io.LimitReader(result.Response.Body, result.Prepared.MaxResponseBodyBytes)
	}
	if _, err := io.Copy(w, bodyReader); err != nil {
		return fmt.Errorf("copy proxy response body: %w", err)
	}
	return nil
}

func (s *Service) ensureTunnelControl(prepared *PreparedRequest) error {
	if prepared == nil {
		return fmt.Errorf("nil prepared request")
	}
	if strings.TrimSpace(prepared.TunnelControl.RequestID) != "" {
		return nil
	}
	if prepared.BodyTempFile != "" {
		prepared.TunnelControl = buildUploadTransferOpenControl(prepared)
		return nil
	}
	control, err := s.buildTunnelControl(prepared)
	if err != nil {
		return err
	}
	prepared.TunnelControl = control
	return nil
}

func (s *Service) buildTunnelControl(prepared *PreparedRequest) (gb28181profile.DeviceControl, error) {
	if s != nil && s.options.StrictBoundaryMode {
		return buildStrictBoundaryRequestControl(prepared)
	}
	responseMode := preparedResponseControlMode(prepared)
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: gb28181service.TunnelStageRequest, RequestID: buildRequestID(prepared), IntentID: strings.TrimSpace(prepared.TraceID), RelatedCode: preparedTunnelRelatedCode(prepared), Method: prepared.Method, RequestPath: safePath(prepared), RawQuery: safeRawQuery(prepared), ResponseMode: responseMode, BodyContentType: firstString(prepared.Headers.Get("Content-Type"), "application/octet-stream"), ContentLength: prepared.BodyContentLength, BodyLength: prepared.BodyContentLength, PendingWindowMS: int(prepared.PendingWindow.Milliseconds()), Headers: flattenHeaders(prepared.CompactedHeaders)}
	body, err := prepared.ReadBody()
	if err != nil {
		return gb28181profile.DeviceControl{}, err
	}
	if len(body) > 0 {
		control.BodyBase64 = base64.StdEncoding.EncodeToString(body)
	}
	return control, nil
}

func (s *Service) SnapshotResilience() ResilienceSnapshot {
	if s == nil || s.runtime == nil {
		return ResilienceSnapshot{}
	}
	return s.runtime.Snapshot()
}

func (s *Service) SnapshotTransfers() TransferSnapshot {
	if s == nil {
		return TransferSnapshot{}
	}
	var out TransferSnapshot
	if s.transfers != nil {
		out = s.transfers.snapshot()
	}
	out.RangeFetchChunkBytes = s.options.RangeFetchChunkBytes
	out.TransferSessionIdleTimeoutMS = durationMilliseconds(s.options.TransferSessionIdleTimeout)
	if s.inboundUploads != nil {
		out.ActiveUploadSessions = s.inboundUploads.snapshot()
		out.ActiveUploadCount = len(out.ActiveUploadSessions)
		for _, item := range out.ActiveUploadSessions {
			out.ActiveUploadBytesReceived += item.BytesReceived
		}
	}
	return out
}

func (s *Service) acquireBudget(prepared *PreparedRequest) (func(), error) {
	if s == nil || s.budgets == nil || prepared == nil {
		return func() {}, nil
	}
	spec := budget.ReservationSpec{Category: classifyBudgetCategory(prepared), DeviceID: strings.TrimSpace(prepared.Mapping.DeviceID), MappingID: strings.TrimSpace(prepared.Mapping.MappingID), Owner: strings.TrimSpace(prepared.Mapping.MappingID)}
	if spec.Category == budget.CategoryDownload {
		spec.Segments = estimateSegmentParallelism(prepared)
	}
	return s.budgets.Acquire(spec)
}
func classifyBudgetCategory(prepared *PreparedRequest) budget.Category {
	if isPlaybackPreparedRequest(prepared) {
		return budget.CategoryPlayback
	}
	return budget.CategoryDownload
}
func estimateSegmentParallelism(prepared *PreparedRequest) int {
	if prepared == nil {
		return 1
	}
	if strings.TrimSpace(prepared.Headers.Get("Range")) != "" {
		return 2
	}
	return 1
}

type budgetReleaseBody struct {
	body    io.ReadCloser
	release func()
	once    bool
}

func newBudgetReleaseBody(body io.ReadCloser, release func()) io.ReadCloser {
	if body == nil {
		if release != nil {
			release()
		}
		return http.NoBody
	}
	if release == nil {
		return body
	}
	return &budgetReleaseBody{body: body, release: release}
}
func (b *budgetReleaseBody) Read(p []byte) (int, error) {
	if b == nil || b.body == nil {
		return 0, io.EOF
	}
	n, err := b.body.Read(p)
	if err == io.EOF {
		b.releaseOnce()
	}
	return n, err
}
func (b *budgetReleaseBody) Close() error {
	if b == nil || b.body == nil {
		return nil
	}
	err := b.body.Close()
	b.releaseOnce()
	return err
}
func (b *budgetReleaseBody) releaseOnce() {
	if b == nil || b.once {
		return
	}
	b.once = true
	if b.release != nil {
		b.release()
	}
}

var requestSequence uint64

func buildRequestID(prepared *PreparedRequest) string {
	if prepared == nil {
		return nextSyntheticRequestID("unknown", "request")
	}
	if strings.TrimSpace(prepared.RequestID) != "" {
		return strings.TrimSpace(prepared.RequestID)
	}
	base := strings.TrimSpace(prepared.MappingID)
	if base == "" {
		base = "mapping"
	}
	method := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(prepared.Method), " ", "-"))
	if method == "" {
		method = "request"
	}
	prepared.RequestID = nextSyntheticRequestID(base, method)
	return prepared.RequestID
}

func requestTraceID(req *http.Request) string {
	if req == nil {
		return ""
	}
	for _, key := range []string{"X-Request-ID", "X-Correlation-ID", "Traceparent"} {
		if value := strings.TrimSpace(req.Header.Get(key)); value != "" {
			return value
		}
	}
	return ""
}

func requestIDFromHTTPRequest(mapping Mapping, req *http.Request) string {
	base := strings.TrimSpace(mapping.MappingID)
	if base == "" {
		base = "mapping"
	}
	method := "request"
	if req != nil && strings.TrimSpace(req.Method) != "" {
		method = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(req.Method), " ", "-"))
	}
	if req != nil {
		for _, key := range []string{"X-Idempotency-Key", "X-Request-ID", "X-Correlation-ID"} {
			if value := sanitizeRequestKey(req.Header.Get(key)); value != "" {
				return fmt.Sprintf("%s-%s-%s", base, method, value)
			}
		}
	}
	return nextSyntheticRequestID(base, method)
}

func sanitizeRequestKey(value string) string {
	trimmed := strings.TrimSpace(strings.ToLower(value))
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	for _, ch := range trimmed {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9':
			b.WriteRune(ch)
		case ch == '-', ch == '_', ch == '.':
			b.WriteRune(ch)
		default:
			b.WriteRune('-')
		}
		if b.Len() >= 96 {
			break
		}
	}
	return strings.Trim(b.String(), "-._")
}

func nextSyntheticRequestID(base string, method string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "mapping"
	}
	method = strings.TrimSpace(method)
	if method == "" {
		method = "request"
	}
	sequence := atomic.AddUint64(&requestSequence, 1)
	return fmt.Sprintf("%s-%s-%d-%d", base, method, time.Now().UTC().UnixNano(), sequence)
}
func safePath(prepared *PreparedRequest) string {
	if prepared == nil || prepared.TargetURL == nil {
		return "/"
	}
	if strings.TrimSpace(prepared.TargetURL.Path) == "" {
		return "/"
	}
	return prepared.TargetURL.EscapedPath()
}
func safeRawQuery(prepared *PreparedRequest) string {
	if prepared == nil || prepared.TargetURL == nil {
		return ""
	}
	return prepared.TargetURL.RawQuery
}
func tunnelTargetMappingID(prepared *PreparedRequest) string {
	return preparedTunnelRelatedCode(prepared)
}

func resolveTargetURL(mapping Mapping, requestURL *url.URL) (*url.URL, error) {
	trimmedTarget := strings.TrimSpace(mapping.TargetBaseURL)
	if trimmedTarget == "" {
		if requestURL == nil {
			return &url.URL{}, nil
		}
		return &url.URL{Path: requestURL.Path, RawQuery: requestURL.RawQuery}, nil
	}
	baseURL, err := url.Parse(trimmedTarget)
	if err != nil {
		return nil, fmt.Errorf("parse mapping target_base_url: %w", err)
	}
	if requestURL == nil {
		return baseURL, nil
	}
	resolved := *baseURL
	requestPath := strings.TrimPrefix(requestURL.Path, "/")
	if requestPath != "" {
		resolved.Path = strings.TrimRight(baseURL.Path, "/") + "/" + requestPath
	}
	resolved.RawQuery = requestURL.RawQuery
	return &resolved, nil
}
func methodAllowed(allowed []string, method string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, item := range allowed {
		if strings.EqualFold(strings.TrimSpace(item), strings.TrimSpace(method)) {
			return true
		}
	}
	return false
}
func normalizeScheme(req *http.Request) string {
	if req == nil {
		return "http"
	}
	if req.TLS != nil {
		return "https"
	}
	if strings.TrimSpace(req.Header.Get("X-Forwarded-Proto")) != "" {
		return strings.TrimSpace(req.Header.Get("X-Forwarded-Proto"))
	}
	return "http"
}
func copyHeaders(dst http.Header, src http.Header) {
	for key, values := range src {
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}
func stripHopByHopHeaders(headers http.Header) {
	for _, key := range []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade"} {
		headers.Del(key)
	}
}
func preserveCompactedTunnelHeaders(dst http.Header, src http.Header) {
	if dst == nil || src == nil {
		return
	}
	for _, key := range []string{
		"Content-Type",
		DownloadTransferIDHeader,
		DownloadProfileHeader,
		PlaybackIntentHeader,
		InternalRangeFetchHeader,
		"Range",
		"Authorization",
		"Cookie",
	} {
		preserveHeaderValues(dst, src, key)
	}
	for key, values := range src {
		canonicalKey := http.CanonicalHeaderKey(key)
		if !strings.HasPrefix(canonicalKey, "X-Siptunnel-") {
			continue
		}
		if len(values) == 0 || len(dst.Values(canonicalKey)) > 0 {
			continue
		}
		dst[canonicalKey] = append([]string(nil), values...)
	}
}

func preserveHeaderValues(dst http.Header, src http.Header, key string) {
	if dst == nil || src == nil {
		return
	}
	canonicalKey := http.CanonicalHeaderKey(key)
	if len(dst.Values(canonicalKey)) > 0 {
		return
	}
	values := src.Values(canonicalKey)
	if len(values) == 0 {
		return
	}
	dst[canonicalKey] = append([]string(nil), values...)
}

func flattenHeaders(headers http.Header) []gb28181profile.HeaderKV {
	items := make([]gb28181profile.HeaderKV, 0, len(headers))
	for key, values := range headers {
		for _, value := range values {
			items = append(items, gb28181profile.HeaderKV{Key: key, Value: value})
		}
	}
	return items
}
func durationFromMilliseconds(value int64) time.Duration {
	if value <= 0 {
		return 0
	}
	return time.Duration(value) * time.Millisecond
}
func firstPositive(values ...time.Duration) time.Duration {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}
func firstPositiveInt64(values ...int64) int64 {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}
func firstString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
func maxInt(values ...int) int {
	max := 0
	for _, value := range values {
		if value > max {
			max = value
		}
	}
	return max
}

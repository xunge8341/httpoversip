package proxy

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

type InboundTunnelRequestHandler struct {
	mappings           MappingLookup
	executor           Executor
	relay              TunnelRelay
	options            Options
	strictBoundaryMode bool
	logger             *slog.Logger
	transfers          *originTransferRuntime
	uploads            *inboundUploadTransferRuntime
	sessionDedup       *sessionOpenDedupRuntime
}

func NewInboundTunnelRequestHandler(mappings MappingLookup, executor Executor, relay TunnelRelay, options Options, logger *slog.Logger) *InboundTunnelRequestHandler {
	if logger == nil {
		logger = slog.Default()
	}
	normalized := NormalizeOptions(options)
	return (&InboundTunnelRequestHandler{mappings: mappings, executor: executor, relay: relay, options: normalized, strictBoundaryMode: normalized.StrictBoundaryMode, logger: logger, transfers: newOriginTransferRuntime(), uploads: newInboundUploadTransferRuntime(normalized.RangeFetchChunkBytes), sessionDedup: newSessionOpenDedupRuntime()}).WithTransferRuntimeOptions(normalized)
}

func (h *InboundTunnelRequestHandler) WithTransferRuntimeOptions(options Options) *InboundTunnelRequestHandler {
	if h == nil {
		return nil
	}
	normalized := NormalizeOptions(options)
	h.options = normalized
	h.strictBoundaryMode = normalized.StrictBoundaryMode
	if h.uploads == nil {
		h.uploads = newInboundUploadTransferRuntime(normalized.RangeFetchChunkBytes)
	} else {
		h.uploads.setDefaultWindowBytes(normalized.RangeFetchChunkBytes)
	}
	return h
}

func (h *InboundTunnelRequestHandler) HandleTunnelRequest(ctx context.Context, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	if h == nil || h.mappings == nil || h.executor == nil || h.relay == nil {
		return nil, fmt.Errorf("inbound tunnel request handler is not configured")
	}
	if h.transfers != nil {
		h.transfers.pruneExpired(time.Now().UTC(), h.options.TransferSessionIdleTimeout)
	}
	if h.uploads != nil {
		h.uploads.pruneExpired(time.Now().UTC(), h.options.TransferSessionIdleTimeout)
	}
	mappingID := inboundMappingIdentifier(control)
	if h.logger != nil {
		transport.LogBusinessEvent(h.logger, "inbound_tunnel_request_received", "mapping_id", mappingID, "device_id", strings.TrimSpace(control.DeviceID), "request_id", control.RequestID, "tunnel_stage", strings.TrimSpace(control.TunnelStage), "method", firstNonEmpty(strings.TrimSpace(control.Method), http.MethodPost), "path", strings.TrimSpace(control.RequestPath), "raw_query", strings.TrimSpace(control.RawQuery), "body_length", control.BodyLength, "content_length", control.ContentLength, "headers", headerKVSummary(control.Headers), "request_metadata", headerKVSummary(control.RequestMetadata))
	}
	if mappingID == "" {
		return h.planErrorResponse(control, http.StatusBadRequest, "missing mapping identifier")
	}
	mapping, ok, err := h.mappings.GetMapping(ctx, mappingID)
	if err != nil {
		return h.planErrorResponse(control, http.StatusBadGateway, fmt.Sprintf("load mapping failed: %v", err))
	}
	if !ok {
		return h.planErrorResponse(control, http.StatusNotFound, fmt.Sprintf("mapping %s is not found", mappingID))
	}
	switch strings.TrimSpace(control.TunnelStage) {
	case tunnelStageRequestTransferOpen:
		return h.handleTransferOpen(ctx, mapping, control)
	case tunnelStageRequestTransferChunk:
		transport.LogBusinessEvent(h.logger, "open_invalid", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(control.RequestID), "reason", "request_transfer_chunk_deprecated_single_path_rtp_required")
		return h.planErrorResponse(control, http.StatusGone, "RequestTransferChunk is deprecated; single-path RTP transfer is required")
	case tunnelStageRequestTransferClose:
		return h.handleTransferClose(control)
	case tunnelStageRequestUploadTransferOpen:
		return h.handleUploadTransferOpen(mapping, control)
	case tunnelStageRequestUploadTransferChunk:
		return h.handleUploadTransferChunk(control)
	case tunnelStageRequestUploadTransferClose:
		return h.handleUploadTransferClose(ctx, control)
	}
	prepared, err := h.prepareInbound(mapping, control)
	if err != nil {
		return h.planErrorResponse(control, http.StatusBadRequest, err.Error())
	}
	execCtx, cancel := bindPreparedContext(ctx, prepared)
	defer cancel()
	response, err := h.executor.Execute(execCtx, prepared)
	if err != nil {
		return h.planErrorResponse(control, classifyTunnelExecutionStatus(err), err.Error())
	}
	defer response.Body.Close()
	controls, err := h.planHTTPResponse(control, prepared, response)
	if err != nil {
		return h.planErrorResponse(control, http.StatusBadGateway, err.Error())
	}
	if h.logger != nil {
		h.logger.Info("inbound tunnel request executed", "mapping_id", mappingID, "request_id", control.RequestID, "status", response.StatusCode)
	}
	return controls, nil
}

func (h *InboundTunnelRequestHandler) handleTransferOpen(ctx context.Context, mapping Mapping, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	prepared, err := h.prepareInbound(mapping, control)
	if err != nil {
		return h.planErrorResponse(control, http.StatusBadRequest, err.Error())
	}
	windowBytes := requestedTransferWindowBytes(control, normalizedRangeFetchChunkSize(h.options.RangeFetchChunkBytes))
	sessionMsg := sessionControlFromControl(control)
	sessionID := firstNonEmpty(strings.TrimSpace(sessionMsg.SessionID), derivedReliableSessionID(control.RequestID), compactTransferSessionID(strings.TrimSpace(control.RequestID)+"|download"))
	dedupKey := buildSessionOpenDedupKey(control, sessionID)
	if entry, ok := h.sessionDedup.Find(dedupKey); ok {
		transport.LogBusinessEvent(h.logger, "transfer_open_dedup_hit", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(control.RequestID), "transfer_session_id", sessionID)
		return compactTransferManagementControlsFromHTTPResponse(control, prepared, entry.CloneHTTPResponse())
	}
	execCtx, cancel := bindPreparedContext(ctx, prepared)
	defer cancel()
	session, err := probeOriginTransfer(execCtx, h.executor, prepared, windowBytes)
	if err != nil {
		transport.LogBusinessEvent(h.logger, "origin_transfer_probe_failed", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(control.RequestID), "path", strings.TrimSpace(control.RequestPath), "window_bytes", windowBytes, "error", err.Error())
		return h.planErrorResponse(control, classifyTunnelExecutionStatus(err), err.Error())
	}
	if session != nil {
		session.ID = sessionID
	}
	sessionID = h.transfers.put(session)
	advert, ok := requestedRTPAdvert(control)
	if !ok {
		transport.LogBusinessEvent(h.logger, "open_invalid", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(control.RequestID), "reason", "missing_rtp_open_advert")
		if session != nil && strings.TrimSpace(sessionID) != "" {
			h.transfers.delete(sessionID)
		}
		return h.planErrorResponse(control, http.StatusBadRequest, "RequestTransferOpen must advertise RTP delivery; message-chunk is deprecated")
	}
	response := buildOriginTransferOpenResponse(control.RequestID, mapping.MappingID, sessionID, session)
	applySessionControlToHTTPHeader(response.Header, buildSessionOpenAck(control.RequestID, sessionID, session.TotalLength))
	response.Header.Set(transferAckOffsetHeader, "0")
	response.Header.Set(transferWindowBytesHeader, strconv.FormatInt(windowBytes, 10))
	response.Header.Set(transferDeliveryFamilyHeader, "rtp")
	response.Header.Set(transferRTPTransferIDHeader, advert.TransferID)
	response.Header.Set(transferRTPPayloadBytesHeader, strconv.Itoa(advert.PayloadBytes))
	response.Header.Set(transferRTPProfileHeader, advert.Profile)
	transport.LogBusinessEvent(h.logger, "origin_transfer_probe_succeeded", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(control.RequestID), "path", strings.TrimSpace(control.RequestPath), "transfer_session_id", sessionID, "transfer_total_length", session.TotalLength, "content_type", strings.TrimSpace(session.ContentType), "accept_ranges", session.AcceptRanges, "window_bytes", windowBytes)
	transport.LogBusinessEvent(h.logger, "transfer_open_ack_built", "mapping_id", mapping.MappingID, "device_id", mapping.DeviceID, "request_id", strings.TrimSpace(control.RequestID), "transfer_session_id", sessionID, "transfer_total_length", session.TotalLength, "delivery_family", "rtp", "rtp_transfer_id", advert.TransferID, "rtp_payload_bytes", advert.PayloadBytes, "session_control_type", sessionControlTypeOpenAck, "session_status", sessionControlStatusAccepted)
	h.sessionDedup.Store(dedupKey, response)
	go h.startRTPTransferSender(mapping, sessionID, session, advert)
	return compactTransferManagementControlsFromHTTPResponse(control, prepared, response)
}

func (h *InboundTunnelRequestHandler) handleTransferChunk(ctx context.Context, mapping Mapping, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	sessionID := requestMetadataValue(control, transferSessionIDHeader)
	session, ok := h.transfers.get(sessionID)
	if !ok {
		return h.planErrorResponse(control, http.StatusGone, "transfer session not found")
	}
	offset, err := strconv.ParseInt(firstNonEmpty(requestMetadataValue(control, transferOffsetHeader), "0"), 10, 64)
	if err != nil || offset < 0 {
		return h.planErrorResponse(control, http.StatusBadRequest, "invalid transfer offset")
	}
	length, err := strconv.ParseInt(firstNonEmpty(requestMetadataValue(control, transferLengthHeader), "0"), 10, 64)
	if err != nil || length <= 0 {
		return h.planErrorResponse(control, http.StatusBadRequest, "invalid transfer length")
	}
	prepared := session.Prepared.CloneShallow()
	prepared.Mapping = mapping
	prepared.MappingID = mapping.MappingID
	prepared.Method = http.MethodGet
	prepared.Headers.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+length-1))
	prepared.CompactedHeaders.Set("Range", prepared.Headers.Get("Range"))
	prepared.Headers.Set(InternalRangeFetchHeader, "true")
	prepared.CompactedHeaders.Set(InternalRangeFetchHeader, "true")
	prepared.MaxResponseBodyBytes = length + 4096
	execCtx, cancel := bindPreparedContext(ctx, prepared)
	defer cancel()
	response, err := h.executor.Execute(execCtx, prepared)
	if err != nil {
		return h.planErrorResponse(control, classifyTunnelExecutionStatus(err), err.Error())
	}
	defer response.Body.Close()
	response.Header.Set(transferSessionIDHeader, sessionID)
	response.Header.Set(transferOffsetHeader, strconv.FormatInt(offset, 10))
	response.Header.Set(transferLengthHeader, strconv.FormatInt(length, 10))
	response.Header.Set(transferTotalLengthHeader, strconv.FormatInt(session.TotalLength, 10))
	response.Header.Set(transferAckOffsetHeader, strconv.FormatInt(offset+maxInt64(0, response.ContentLength), 10))
	response.Header.Set(transferWindowBytesHeader, strconv.FormatInt(requestedTransferWindowBytes(control, normalizedRangeFetchChunkSize(h.options.RangeFetchChunkBytes)), 10))
	response.Header = compactTransferResponseHeaders(response.Header)
	return h.planHTTPResponse(control, prepared, response)
}

func (h *InboundTunnelRequestHandler) handleTransferClose(control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	if session, ok := h.transfers.get(requestMetadataValue(control, transferSessionIDHeader)); ok && session != nil && session.DataPlaneCancel != nil {
		session.DataPlaneCancel()
	}
	h.transfers.delete(requestMetadataValue(control, transferSessionIDHeader))
	response := buildOriginTransferCloseResponse(control.RequestID, requestMetadataValue(control, transferSessionIDHeader))
	prepared := &PreparedRequest{MappingID: inboundMappingIdentifier(control), PendingWindow: durationFromMilliseconds(int64(control.PendingWindowMS)), Mapping: Mapping{ResponseMode: proxyResponseModeInline}}
	return compactTransferManagementControlsFromHTTPResponse(control, prepared, response)
}

func (h *InboundTunnelRequestHandler) prepareInbound(mapping Mapping, control gb28181profile.DeviceControl) (*PreparedRequest, error) {
	mapping.Normalize()
	if err := mapping.Validate(); err != nil {
		return nil, err
	}
	baseURL, err := url.Parse(strings.TrimSpace(mapping.TargetBaseURL))
	if err != nil {
		return nil, fmt.Errorf("parse target_base_url: %w", err)
	}
	resolved := *baseURL
	requestPath := strings.TrimSpace(control.RequestPath)
	if requestPath == "" {
		requestPath = "/"
	}
	if requestPath != "/" {
		requestPath = strings.TrimPrefix(requestPath, "/")
		resolved.Path = strings.TrimRight(baseURL.Path, "/") + "/" + requestPath
	}
	resolved.RawQuery = strings.TrimSpace(control.RawQuery)
	headers := expandHeaders(control.Headers)
	body, err := decodeTunnelBody(control)
	if err != nil {
		return nil, err
	}
	method := firstNonEmpty(strings.TrimSpace(control.Method), http.MethodPost)
	if usesStrictBoundaryRequest(control) {
		envelope, err := gb28181profile.DecodeOpaqueRequest(control)
		if err != nil {
			return nil, fmt.Errorf("decode strict-boundary request envelope: %w", err)
		}
		method = firstNonEmpty(strings.TrimSpace(envelope.Method), http.MethodPost)
		requestPath = firstNonEmpty(strings.TrimSpace(envelope.RequestPath), "/")
		resolved = *baseURL
		if requestPath != "/" {
			requestPath = strings.TrimPrefix(requestPath, "/")
			resolved.Path = strings.TrimRight(baseURL.Path, "/") + "/" + requestPath
		}
		resolved.RawQuery = strings.TrimSpace(envelope.RawQuery)
		headers = http.Header(envelope.Headers)
		body = append([]byte(nil), envelope.Body...)
		if strings.TrimSpace(envelope.BodyContentType) != "" && headers.Get("Content-Type") == "" {
			headers.Set("Content-Type", strings.TrimSpace(envelope.BodyContentType))
		}
	}
	prepared := &PreparedRequest{RequestID: strings.TrimSpace(control.RequestID), TraceID: strings.TrimSpace(control.IntentID), MappingID: mapping.MappingID, Mapping: mapping, Method: method, TargetURL: &resolved, Headers: headers, CompactedHeaders: headers.Clone(), Body: body, BodyContentLength: int64(len(body)), ConnectTimeout: durationFromMilliseconds(mapping.ConnectTimeoutMS), RequestTimeout: durationFromMilliseconds(mapping.RequestTimeoutMS), ResponseHeaderTimeout: durationFromMilliseconds(mapping.ResponseHeaderWaitMS), MaxResponseBodyBytes: firstPositiveInt64(mapping.MaxResponseBodyBytes, mapping.MaxInlineResponseBody), RetryEnabled: len(body) <= 256*1024, RetryAttempts: 1, PendingWindow: durationFromMilliseconds(int64(control.PendingWindowMS))}
	if h.logger != nil {
		transport.LogBusinessEvent(h.logger, "inbound_tunnel_request_prepared", "mapping_id", mapping.MappingID, "device_id", strings.TrimSpace(control.DeviceID), "request_id", prepared.RequestID, "method", prepared.Method, "request_path", requestPath, "target_url", resolved.String(), "strict_boundary", h.strictBoundaryMode || usesStrictBoundaryRequest(control), "body_bytes", len(body), "pending_window_ms", control.PendingWindowMS)
	}
	if prepared.ConnectTimeout <= 0 {
		prepared.ConnectTimeout = h.options.DefaultConnectTimeout
	}
	if prepared.RequestTimeout <= 0 {
		prepared.RequestTimeout = h.options.DefaultRequestTimeout
	}
	if prepared.ResponseHeaderTimeout <= 0 {
		prepared.ResponseHeaderTimeout = h.options.DefaultResponseHeaderWait
	}
	stripHopByHopHeaders(prepared.Headers)
	stripHopByHopHeaders(prepared.CompactedHeaders)
	prepared.Headers.Del("Host")
	prepared.CompactedHeaders.Del("Host")
	return prepared, nil
}

func (h *InboundTunnelRequestHandler) planHTTPResponse(requestControl gb28181profile.DeviceControl, prepared *PreparedRequest, response *http.Response) ([]gb28181profile.DeviceControl, error) {
	bodyReader := io.Reader(response.Body)
	maxBytes := prepared.MaxResponseBodyBytes
	if maxBytes > 0 {
		bodyReader = io.LimitReader(response.Body, maxBytes)
	}
	body, err := io.ReadAll(bodyReader)
	if err != nil {
		return nil, fmt.Errorf("read tunnel response body: %w", err)
	}
	strict := h.strictBoundaryMode || usesStrictBoundaryRequest(requestControl)
	compactTransferResponse := shouldForceInlineTunnelResponse(requestControl)
	var control gb28181profile.DeviceControl
	if strict && !compactTransferResponse {
		strictControl, err := buildStrictBoundaryResponseControl(requestControl, prepared, response, body)
		if err != nil {
			return nil, err
		}
		control = strictControl
	} else {
		control = gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: gb28181service.TunnelStageResponseEnd, RequestID: strings.TrimSpace(requestControl.RequestID), IntentID: strings.TrimSpace(requestControl.IntentID), RelatedCode: responseRelatedCode(requestControl, prepared), DeviceID: strings.TrimSpace(requestControl.DeviceID), StatusCode: response.StatusCode, Reason: firstNonEmpty(strings.TrimSpace(response.Status), http.StatusText(response.StatusCode)), ResponseMode: explicitControlResponseMode(requestControl.ResponseMode, prepared, preparedResponseControlMode(prepared)), BodyContentType: strings.TrimSpace(response.Header.Get("Content-Type")), ContentLength: int64(len(body)), BodyLength: int64(len(body)), Headers: flattenHeaders(response.Header)}
		if compactTransferResponse {
			control.Headers = flattenHeaders(compactTransferResponseHeaders(response.Header))
			control.ContentLength = 0
			control.BodyLength = 0
			control.BodyBase64 = ""
			control.BodyContentType = ""
		} else if len(body) > 0 {
			control.BodyBase64 = base64.StdEncoding.EncodeToString(body)
		}
	}
	control.ResponseMode = decideInboundResponseControlMode(h.options, requestControl, prepared, len(body))
	if control.PendingWindowMS <= 0 && prepared.PendingWindow > 0 {
		control.PendingWindowMS = int(prepared.PendingWindow.Milliseconds())
	}
	if control.PendingWindowMS <= 0 && requestControl.PendingWindowMS > 0 {
		control.PendingWindowMS = requestControl.PendingWindowMS
	}
	if shouldBypassResponsePlanner(requestControl) {
		control.ResponseMode = proxyResponseModeInline
		return []gb28181profile.DeviceControl{control}, nil
	}
	plan, err := h.relay.PlanResponse(control)
	if err != nil {
		return nil, err
	}
	return controlsFromPlan(plan), nil
}

func (h *InboundTunnelRequestHandler) planErrorResponse(requestControl gb28181profile.DeviceControl, statusCode int, reason string) ([]gb28181profile.DeviceControl, error) {
	strict := h.strictBoundaryMode || usesStrictBoundaryRequest(requestControl)
	payload := []byte(fmt.Sprintf(`{"request_id":%q,"status":%d,"reason":%q}`+"\n", requestControl.RequestID, statusCode, firstNonEmpty(strings.TrimSpace(reason), http.StatusText(statusCode))))
	var control gb28181profile.DeviceControl
	if strict {
		bodyBase64, encodedLen, err := gb28181profile.EncodeOpaqueBodyBase64(gb28181profile.OpaqueTunnelResponse{Version: 1, StatusCode: statusCode, Reason: firstNonEmpty(strings.TrimSpace(reason), http.StatusText(statusCode)), Headers: map[string][]string{"Content-Type": {"application/json"}}, Body: payload, BodyContentType: "application/json"})
		if err != nil {
			return nil, err
		}
		control = gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: gb28181service.TunnelStageResponseEnd, RequestID: strings.TrimSpace(requestControl.RequestID), IntentID: strings.TrimSpace(requestControl.IntentID), RelatedCode: responseRelatedCode(requestControl, nil), DeviceID: strings.TrimSpace(requestControl.DeviceID), ResponseMode: explicitControlResponseMode(requestControl.ResponseMode, nil, proxyResponseModeInline), BodyContentType: gb28181profile.OpaqueResponseContentType, BodyEncoding: "gzip", ContentLength: int64(len(payload)), BodyLength: int64(encodedLen), BodyBase64: bodyBase64}
	} else {
		control = gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: gb28181service.TunnelStageResponseEnd, RequestID: strings.TrimSpace(requestControl.RequestID), IntentID: strings.TrimSpace(requestControl.IntentID), RelatedCode: responseRelatedCode(requestControl, nil), DeviceID: strings.TrimSpace(requestControl.DeviceID), StatusCode: statusCode, Reason: firstNonEmpty(strings.TrimSpace(reason), http.StatusText(statusCode)), ResponseMode: explicitControlResponseMode(requestControl.ResponseMode, nil, proxyResponseModeInline), BodyContentType: "application/json", ContentLength: int64(len(payload)), BodyLength: int64(len(payload)), BodyBase64: base64.StdEncoding.EncodeToString(payload)}
	}
	if control.PendingWindowMS <= 0 && requestControl.PendingWindowMS > 0 {
		control.PendingWindowMS = requestControl.PendingWindowMS
	}
	if shouldBypassResponsePlanner(requestControl) {
		control.ResponseMode = proxyResponseModeInline
		return []gb28181profile.DeviceControl{control}, nil
	}
	plan, err := h.relay.PlanResponse(control)
	if err != nil {
		return nil, err
	}
	return controlsFromPlan(plan), nil
}

func decodeTunnelBody(control gb28181profile.DeviceControl) ([]byte, error) {
	if strings.TrimSpace(control.BodyBase64) == "" {
		return nil, nil
	}
	encoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(control.BodyBase64))
	if err != nil {
		return nil, fmt.Errorf("decode tunnel request body: %w", err)
	}
	decoded, err := gb28181profile.DecodeTransportBody(encoded, strings.TrimSpace(control.BodyEncoding))
	if err != nil {
		return nil, fmt.Errorf("decode tunnel request transport body: %w", err)
	}
	return decoded, nil
}

func requestedTransferWindowBytes(control gb28181profile.DeviceControl, fallback int64) int64 {
	requested := parseContentLength(requestMetadataValue(control, transferWindowBytesHeader))
	if requested <= 0 {
		requested = fallback
	}
	return normalizedRangeFetchChunkSize(requested)
}

func compactTransferResponseHeaders(headers http.Header) http.Header {
	return compactHeaderSubset(headers,
		transferSessionIDHeader,
		transferTotalLengthHeader,
		transferAckOffsetHeader,
		transferWindowBytesHeader,
		transferResumeOffsetHeader,
		transferOffsetHeader,
		transferLengthHeader,
		transferDirectionHeader,
		transferDeliveryFamilyHeader,
		transferRTPTransferIDHeader,
		transferRTPPayloadBytesHeader,
		transferRTPProfileHeader,
	)
}

func compactTransferManagementControlsFromHTTPResponse(requestControl gb28181profile.DeviceControl, prepared *PreparedRequest, response *http.Response) ([]gb28181profile.DeviceControl, error) {
	if response == nil {
		return nil, fmt.Errorf("nil transfer management response")
	}
	statusCode := response.StatusCode
	if statusCode <= 0 {
		statusCode = http.StatusOK
	}
	reason := strings.TrimSpace(response.Status)
	if reason == "" {
		reason = http.StatusText(statusCode)
	}
	// Control-only transfer management responses are single-packet acknowledgements.
	// They must complete the waiter on the caller side, so they must be emitted as
	// ResponseEnd rather than a standalone ResponseStart.
	responseStage := gb28181service.TunnelStageResponseEnd
	control := gb28181profile.DeviceControl{
		CmdType:      "DeviceControl",
		TunnelStage:  responseStage,
		RequestID:    strings.TrimSpace(requestControl.RequestID),
		IntentID:     strings.TrimSpace(requestControl.IntentID),
		RelatedCode:  responseRelatedCode(requestControl, prepared),
		DeviceID:     strings.TrimSpace(requestControl.DeviceID),
		StatusCode:   statusCode,
		Reason:       reason,
		ResponseMode: proxyResponseModeInline,
		Headers:      flattenHeaders(compactTransferResponseHeaders(response.Header)),
	}
	if err := validateTransferControlSchema(control); err != nil {
		return nil, err
	}
	if result := compileTransferControlBudget(control, defaultTransferControlMTU, defaultTransferControlReserve, defaultTransferControlCodecOverhead); !result.Allowed {
		return nil, fmt.Errorf("%w stage=%s request_id=%s encoded_size=%d budget=%d reject_reason=%s", ErrTransferBudgetRejected, strings.TrimSpace(control.TunnelStage), strings.TrimSpace(control.RequestID), result.EncodedSize, result.Budget, result.RejectReason)
	}
	return []gb28181profile.DeviceControl{control}, nil
}

func compactTransferManagementErrorControls(requestControl gb28181profile.DeviceControl, prepared *PreparedRequest, statusCode int, headers http.Header) ([]gb28181profile.DeviceControl, error) {
	statusText := http.StatusText(statusCode)
	if statusText == "" {
		statusText = "Error"
	}
	return compactTransferManagementControlsFromHTTPResponse(requestControl, prepared, &http.Response{StatusCode: statusCode, Status: fmt.Sprintf("%d %s", statusCode, statusText), Header: headers})
}

func shouldBypassResponsePlanner(control gb28181profile.DeviceControl) bool {
	switch strings.TrimSpace(control.TunnelStage) {
	case tunnelStageRequestTransferOpen,
		tunnelStageRequestTransferClose:
		return true
	default:
		return false
	}
}

func compactHeaderSubset(headers http.Header, allowed ...string) http.Header {
	compact := make(http.Header)
	if len(allowed) == 0 {
		return compact
	}
	for _, key := range allowed {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" || headers == nil {
			continue
		}
		values := headers.Values(trimmed)
		for _, value := range values {
			compact.Add(trimmed, value)
		}
	}
	return compact
}

func expandHeaders(items []gb28181profile.HeaderKV) http.Header {
	headers := make(http.Header)
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			continue
		}
		headers.Add(key, item.Value)
	}
	return headers
}

func controlsFromPlan(plan *gb28181service.FragmentPlan) []gb28181profile.DeviceControl {
	if plan == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(plan.Mode), "fragmented") {
		controls := make([]gb28181profile.DeviceControl, 0, len(plan.Chunks)+2)
		controls = append(controls, plan.Start)
		controls = append(controls, plan.Chunks...)
		controls = append(controls, plan.Commit)
		return controls
	}
	return []gb28181profile.DeviceControl{plan.Control}
}

func classifyTunnelExecutionStatus(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return http.StatusGatewayTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return http.StatusGatewayTimeout
	}
	return http.StatusBadGateway
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (h *InboundTunnelRequestHandler) handleUploadTransferOpen(mapping Mapping, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	session, err := newInboundUploadSession(mapping, control, h.options.RangeFetchChunkBytes)
	if err != nil {
		return compactTransferManagementErrorControls(control, nil, http.StatusBadRequest, nil)
	}
	if h.uploads == nil {
		h.uploads = newInboundUploadTransferRuntime(h.options.RangeFetchChunkBytes)
	}
	if session != nil && strings.TrimSpace(session.ID) == "" {
		session.ID = compactTransferSessionID(strings.TrimSpace(control.RequestID) + "|upload")
	}
	sessionID := h.uploads.put(session)
	response := buildTransferProgressResponse(http.StatusOK, `{"stage":"upload_open"}`, sessionID, transferDirectionUpload, 0, 0, session.WindowBytes, session.TotalLength, http.Header{"Content-Type": {"application/json"}})
	return compactTransferManagementControlsFromHTTPResponse(control, session.Prepared, response)
}

func (h *InboundTunnelRequestHandler) handleUploadTransferChunk(control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	sessionID := requestMetadataValue(control, transferSessionIDHeader)
	session, ok := h.uploads.get(sessionID)
	if !ok {
		return compactTransferManagementErrorControls(control, nil, http.StatusGone, nil)
	}
	offset, err := strconv.ParseInt(firstNonEmpty(requestMetadataValue(control, transferOffsetHeader), "0"), 10, 64)
	if err != nil || offset < 0 {
		return compactTransferManagementErrorControls(control, session.Prepared, http.StatusBadRequest, nil)
	}
	payload, err := decodeTunnelBody(control)
	if err != nil {
		return compactTransferManagementErrorControls(control, session.Prepared, http.StatusBadRequest, nil)
	}
	if err := appendUploadChunk(session, offset, payload); err != nil {
		response := buildTransferProgressResponse(http.StatusConflict, `{"stage":"upload_chunk","reason":"resume_required"}`, session.ID, transferDirectionUpload, session.AckOffset, session.AckOffset, session.WindowBytes, session.TotalLength, http.Header{"Content-Type": {"application/json"}})
		return compactTransferManagementControlsFromHTTPResponse(control, session.Prepared, response)
	}
	h.uploads.update(session)
	response := buildTransferProgressResponse(http.StatusOK, `{"stage":"upload_chunk"}`, session.ID, transferDirectionUpload, session.AckOffset, session.AckOffset, session.WindowBytes, session.TotalLength, http.Header{"Content-Type": {"application/json"}})
	return compactTransferManagementControlsFromHTTPResponse(control, session.Prepared, response)
}

func (h *InboundTunnelRequestHandler) handleUploadTransferClose(ctx context.Context, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error) {
	sessionID := requestMetadataValue(control, transferSessionIDHeader)
	session, ok := h.uploads.get(sessionID)
	if !ok {
		return compactTransferManagementErrorControls(control, nil, http.StatusGone, nil)
	}
	defer h.uploads.cleanup(session)
	if session.TotalLength > 0 && session.BytesReceived < session.TotalLength {
		response := buildTransferProgressResponse(http.StatusConflict, `{"stage":"upload_close","reason":"incomplete_body"}`, session.ID, transferDirectionUpload, session.AckOffset, session.AckOffset, session.WindowBytes, session.TotalLength, http.Header{"Content-Type": {"application/json"}})
		return compactTransferManagementControlsFromHTTPResponse(control, session.Prepared, response)
	}
	prepared := session.Prepared.CloneShallow()
	prepared.Body = nil
	prepared.BodyTempFile = session.BodyPath
	prepared.BodyContentLength = session.BytesReceived
	execCtx, cancel := bindPreparedContext(ctx, prepared)
	defer cancel()
	response, err := h.executor.Execute(execCtx, prepared)
	if err != nil {
		return h.planErrorResponse(control, classifyTunnelExecutionStatus(err), err.Error())
	}
	defer response.Body.Close()
	return h.planHTTPResponse(control, prepared, response)
}

func headerKVSummary(values []gb28181profile.HeaderKV) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, item := range values {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	return strings.Join(keys, ",")
}

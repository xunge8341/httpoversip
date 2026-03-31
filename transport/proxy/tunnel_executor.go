package proxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

type PacketSender interface {
	EnqueueSend(ctx context.Context, packet *transport.Packet) error
}

type GB28181TunnelExecutor struct {
	service *gb28181service.Service
	sender  PacketSender
	logger  *slog.Logger
}

func (e *GB28181TunnelExecutor) waitPeer(ctx context.Context, deviceID string, timeout time.Duration) (gb28181service.PeerState, bool) {
	if e == nil || e.service == nil {
		return gb28181service.PeerState{}, false
	}
	if peer, ok := e.service.ResolvePeerForTunnel(deviceID); ok {
		return peer, true
	}
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return gb28181service.PeerState{}, false
		case <-deadline.C:
			return gb28181service.PeerState{}, false
		case <-ticker.C:
			if peer, ok := e.service.ResolvePeerForTunnel(deviceID); ok {
				return peer, true
			}
		}
	}
}

func (e *GB28181TunnelExecutor) waitPeerReady(ctx context.Context, prepared *PreparedRequest) (gb28181service.PeerState, bool) {
	if e == nil || e.service == nil || prepared == nil {
		return gb28181service.PeerState{}, false
	}
	deviceID := strings.TrimSpace(prepared.Mapping.DeviceID)
	if deviceID == "" {
		return gb28181service.PeerState{}, false
	}
	peer, ok := e.waitPeer(ctx, deviceID, tunnelPeerWaitTimeout(prepared))
	if !ok {
		return gb28181service.PeerState{}, false
	}
	if !shouldWaitCatalogReadiness(prepared) {
		return peer, true
	}
	if readyPeer, ok := e.service.IsPeerResponseRouteReady(deviceID, strings.TrimSpace(prepared.Mapping.ResourceCode), time.Now().UTC()); ok {
		return readyPeer, true
	}
	if e.logger != nil {
		e.logger.Info("proxy tunnel peer route warmup bypassed", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "device_id", deviceID, "resource_code", strings.TrimSpace(prepared.Mapping.ResourceCode))
	}
	return peer, true
}

func shouldWaitCatalogReadiness(prepared *PreparedRequest) bool {
	if prepared == nil {
		return false
	}
	if strings.TrimSpace(prepared.Mapping.ResourceCode) == "" {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(prepared.Method), http.MethodGet) {
		return false
	}
	mode := normalizeProxyResponseMode(prepared.Mapping.ResponseMode)
	return mode != proxyResponseModeNone
}

func tunnelPeerWaitTimeout(prepared *PreparedRequest) time.Duration {
	if prepared == nil {
		return 3 * time.Second
	}
	base := minPositiveDuration(prepared.ConnectTimeout, prepared.ResponseHeaderTimeout, prepared.RequestTimeout)
	if base <= 0 {
		return 3 * time.Second
	}
	if base < 3*time.Second {
		return base
	}
	if base > 8*time.Second {
		return 8 * time.Second
	}
	return base
}

func tunnelCatalogReadyWaitTimeout(prepared *PreparedRequest) time.Duration {
	if prepared == nil {
		return 0
	}
	base := minPositiveDuration(prepared.PendingWindow, prepared.RequestTimeout)
	if base <= 0 {
		base = 20 * time.Second
	}
	wait := base - 5*time.Second
	if wait < 3*time.Second {
		wait = 3 * time.Second
	}
	if wait > 20*time.Second {
		wait = 20 * time.Second
	}
	return wait
}

func NewGB28181TunnelExecutor(service *gb28181service.Service, sender PacketSender, logger *slog.Logger) *GB28181TunnelExecutor {
	if logger == nil {
		logger = slog.Default()
	}
	return &GB28181TunnelExecutor{service: service, sender: sender, logger: logger}
}

func (e *GB28181TunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	if e == nil || e.service == nil {
		return nil, fmt.Errorf("gb28181 tunnel executor is not configured")
	}
	if e.sender == nil {
		return nil, fmt.Errorf("gb28181 tunnel sender is not configured")
	}
	if plan.Prepared == nil {
		return nil, fmt.Errorf("prepared request is nil")
	}
	if plan.Plan == nil {
		return nil, fmt.Errorf("fragment plan is nil")
	}
	deviceID := strings.TrimSpace(plan.Prepared.Mapping.DeviceID)
	if deviceID == "" {
		return nil, fmt.Errorf("mapping device_id is empty")
	}
	peer, ok := e.waitPeerReady(ctx, plan.Prepared)
	if !ok {
		return nil, fmt.Errorf("gb28181 peer is not available for device=%s", deviceID)
	}
	expectInline := !strings.EqualFold(strings.TrimSpace(plan.Prepared.Mapping.ResponseMode), "none")
	response, err := e.service.ExecuteTunnelPlan(ctx, e.sender, peer, plan.Plan, expectInline, tunnelPlanWaitTimeout(plan.Prepared))
	if err != nil {
		return nil, err
	}
	if e.logger != nil {
		e.logger.Info("proxy tunnel plan executed", "request_id", strings.TrimSpace(plan.Prepared.RequestID), "mapping_id", plan.Prepared.MappingID, "device_id", deviceID, "mode", plan.Plan.Mode, "inline", expectInline)
	}
	return response, nil
}

func (e *GB28181TunnelExecutor) ExecuteIntent(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	if e == nil || e.service == nil {
		return nil, fmt.Errorf("gb28181 tunnel executor is not configured")
	}
	if e.sender == nil {
		return nil, fmt.Errorf("gb28181 tunnel sender is not configured")
	}
	if prepared == nil {
		return nil, fmt.Errorf("prepared request is nil")
	}
	deviceID := strings.TrimSpace(prepared.Mapping.DeviceID)
	if deviceID == "" {
		return nil, fmt.Errorf("mapping device_id is empty")
	}
	peer, ok := e.waitPeer(ctx, deviceID, tunnelPeerWaitTimeout(prepared))
	if !ok {
		return nil, fmt.Errorf("gb28181 peer is not available for device=%s", deviceID)
	}
	control := buildReverseIntentControl(prepared)
	reversePlan, err := e.service.PlanRequest(buildReversePullRequestControl(prepared))
	if err != nil {
		return nil, err
	}
	pending, state, err := e.service.StorePendingReverseRequestIdempotent(gb28181service.PendingReverseRequest{
		IntentID:      strings.TrimSpace(control.IntentID),
		RequestID:     strings.TrimSpace(control.RequestID),
		PeerDeviceID:  deviceID,
		ResourceCode:  strings.TrimSpace(prepared.Mapping.ResourceCode),
		Controls:      controlsFromTunnelPlan(reversePlan),
		RequestDigest: reverseRequestDigest(prepared),
	})
	if err != nil {
		return conflictReverseNotifyResponse(prepared, err.Error()), nil
	}
	packet, err := e.service.BuildTunnelPacket(peer, control)
	if err != nil {
		return nil, err
	}
	if err := e.sender.EnqueueSend(ctx, packet); err != nil {
		return nil, err
	}
	if e.logger != nil {
		e.logger.Info("proxy reverse intent notify sent", "request_id", strings.TrimSpace(prepared.RequestID), "mapping_id", prepared.MappingID, "resource_code", prepared.Mapping.ResourceCode, "device_id", deviceID)
	}
	return acceptedReverseNotifyResponse(prepared, strings.TrimSpace(state), strings.TrimSpace(pending.RequestID)), nil
}

func buildReverseIntentControl(prepared *PreparedRequest) gb28181profile.DeviceControl {
	resourceCode := firstString(strings.TrimSpace(prepared.Mapping.ResourceCode), strings.TrimSpace(prepared.Mapping.MappingID))
	control := gb28181profile.DeviceControl{
		CmdType:         "DeviceControl",
		TunnelStage:     gb28181service.TunnelStageRequestIntentNotify,
		RequestID:       buildRequestID(prepared),
		IntentID:        strings.TrimSpace(prepared.TraceID),
		RelatedCode:     resourceCode,
		DeviceID:        strings.TrimSpace(prepared.Mapping.DeviceID),
		Method:          firstString(strings.TrimSpace(prepared.Method), http.MethodPost),
		RequestPath:     safePath(prepared),
		RawQuery:        safeRawQuery(prepared),
		ResponseMode:    "none",
		PendingWindowMS: int(prepared.PendingWindow.Milliseconds()),
	}
	return control
}

func acceptedReverseNotifyResponse(prepared *PreparedRequest, state string, requestID string) *http.Response {
	requestID = firstString(strings.TrimSpace(requestID), buildRequestID(prepared))
	statusURL := "/api/v1/reverse/operations/" + requestID
	payload := fmt.Sprintf("{\"status\":\"accepted\",\"strategy\":\"reverse_notify\",\"mapping_id\":%q,\"resource_code\":%q,\"request_id\":%q,\"state\":%q,\"status_url\":%q}\n", strings.TrimSpace(prepared.MappingID), strings.TrimSpace(prepared.Mapping.ResourceCode), requestID, firstString(strings.TrimSpace(state), "accepted"), statusURL)
	return &http.Response{
		StatusCode: http.StatusAccepted,
		Status:     fmt.Sprintf("%d %s", http.StatusAccepted, http.StatusText(http.StatusAccepted)),
		Header: http.Header{
			"Content-Type":         {"application/json"},
			"X-Proxy-Strategy":     {"reverse_notify"},
			"X-Async-Operation-ID": {requestID},
			"Location":             {statusURL},
			"Retry-After":          {"2"},
		},
		Body:          io.NopCloser(bytes.NewBufferString(payload)),
		ContentLength: int64(len(payload)),
	}
}

func conflictReverseNotifyResponse(prepared *PreparedRequest, reason string) *http.Response {
	requestID := buildRequestID(prepared)
	payload := fmt.Sprintf("{\"status\":\"conflict\",\"strategy\":\"reverse_notify\",\"mapping_id\":%q,\"resource_code\":%q,\"request_id\":%q,\"reason\":%q}\n", strings.TrimSpace(prepared.MappingID), strings.TrimSpace(prepared.Mapping.ResourceCode), requestID, strings.TrimSpace(reason))
	return &http.Response{
		StatusCode: http.StatusConflict,
		Status:     fmt.Sprintf("%d %s", http.StatusConflict, http.StatusText(http.StatusConflict)),
		Header: http.Header{
			"Content-Type":         {"application/json"},
			"X-Proxy-Strategy":     {"reverse_notify"},
			"X-Async-Operation-ID": {requestID},
		},
		Body:          io.NopCloser(bytes.NewBufferString(payload)),
		ContentLength: int64(len(payload)),
	}
}

func reverseRequestDigest(prepared *PreparedRequest) string {
	if prepared == nil {
		return ""
	}
	h := sha256.New()
	_, _ = h.Write([]byte(strings.TrimSpace(prepared.Method)))
	_, _ = h.Write([]byte("\n" + safePath(prepared) + "?" + safeRawQuery(prepared) + "\n"))
	if body, err := prepared.ReadBody(); err == nil && len(body) > 0 {
		_, _ = h.Write(body)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func buildReversePullRequestControl(prepared *PreparedRequest) gb28181profile.DeviceControl {
	control := prepared.TunnelControl
	control.CmdType = "DeviceControl"
	control.TunnelStage = gb28181service.TunnelStageRequest
	control.RequestID = buildRequestID(prepared)
	control.IntentID = strings.TrimSpace(prepared.TraceID)
	control.RelatedCode = preparedTunnelRelatedCode(prepared)
	control.DeviceID = strings.TrimSpace(prepared.Mapping.DeviceID)
	control.Method = firstString(strings.TrimSpace(prepared.Method), http.MethodPost)
	control.RequestPath = safePath(prepared)
	control.RawQuery = safeRawQuery(prepared)
	control.ResponseMode = explicitControlResponseMode("", prepared, proxyResponseModeInline)
	control.PendingWindowMS = int(prepared.PendingWindow.Milliseconds())
	return control
}

func controlsFromTunnelPlan(plan *gb28181service.FragmentPlan) []gb28181profile.DeviceControl {
	if plan == nil {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(plan.Mode), "fragmented") {
		out := make([]gb28181profile.DeviceControl, 0, len(plan.Chunks)+2)
		out = append(out, plan.Start)
		out = append(out, plan.Chunks...)
		out = append(out, plan.Commit)
		return out
	}
	return []gb28181profile.DeviceControl{plan.Control}
}

func tunnelPlanWaitTimeout(prepared *PreparedRequest) time.Duration {
	if prepared == nil {
		return 30 * time.Second
	}
	base := prepared.ResponseHeaderTimeout
	if base <= 0 {
		base = 5 * time.Second
	}
	if prepared.DeliveryDecision.LongTransaction && base < 15*time.Second {
		base = 15 * time.Second
	}
	wait := base + 2*time.Second
	if wait <= 0 {
		wait = base
	}
	if cap := minPositiveDuration(prepared.PendingWindow, prepared.RequestTimeout); cap > 0 && wait > cap {
		wait = cap
	}
	if wait <= 0 {
		if prepared.RequestTimeout > 0 {
			return prepared.RequestTimeout
		}
		return 30 * time.Second
	}
	return wait
}

func minPositiveDuration(values ...time.Duration) time.Duration {
	var out time.Duration
	for _, value := range values {
		if value <= 0 {
			continue
		}
		if out <= 0 || value < out {
			out = value
		}
	}
	return out
}

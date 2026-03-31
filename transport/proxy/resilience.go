package proxy

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

const (
	defaultTunnelInlineBudgetBytes    = 1200
	defaultTunnelEnvelopeReserveBytes = 320
	defaultTunnelHeadroomPercent      = 12
	defaultFragmentTargetBytes        = 640
	defaultLongTransactionThreshold   = 15 * time.Second
	defaultWaitKeepaliveInterval      = 5 * time.Second
	defaultPendingWindowMargin        = 1500 * time.Millisecond
	recommendedSIPHeadersBytes        = 180
	recommendedXMLWrapBytes           = 96
)

type DeliveryDecision struct {
	RequestControlMode  string `json:"request_control_mode"`
	ResponseControlMode string `json:"response_control_mode"`
	Reason              string `json:"reason"`
	InlineBudgetBytes   int    `json:"inline_budget_bytes"`
	EnvelopeBytes       int    `json:"envelope_bytes"`
	LongTransaction     bool   `json:"long_transaction"`
	WaitKeepalive       bool   `json:"wait_keepalive"`
}

type ResilienceSnapshot struct {
	PreparedTotal            uint64 `json:"prepared_total"`
	PredictedInlineTotal     uint64 `json:"predicted_inline_total"`
	PredictedFragmentedTotal uint64 `json:"predicted_fragmented_total"`
	LongTransactionTotal     uint64 `json:"long_transaction_total"`
	WaitKeepaliveTotal       uint64 `json:"wait_keepalive_total"`
}

type resilienceRuntime struct {
	mu       sync.Mutex
	snapshot ResilienceSnapshot
}

func newResilienceRuntime() *resilienceRuntime {
	return &resilienceRuntime{}
}

func (r *resilienceRuntime) observe(decision DeliveryDecision) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot.PreparedTotal++
	if strings.EqualFold(strings.TrimSpace(decision.RequestControlMode), "fragmented") {
		r.snapshot.PredictedFragmentedTotal++
	} else {
		r.snapshot.PredictedInlineTotal++
	}
	if decision.LongTransaction {
		r.snapshot.LongTransactionTotal++
	}
	if decision.WaitKeepalive {
		r.snapshot.WaitKeepaliveTotal++
	}
}

func (r *resilienceRuntime) Snapshot() ResilienceSnapshot {
	if r == nil {
		return ResilienceSnapshot{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot
}

func normalizeResilienceOptions(options Options) Options {
	if options.TunnelInlineBudgetBytes <= 0 {
		options.TunnelInlineBudgetBytes = defaultTunnelInlineBudgetBytes
	}
	if options.TunnelEnvelopeReserveBytes <= 0 {
		options.TunnelEnvelopeReserveBytes = defaultTunnelEnvelopeReserveBytes
	}
	if options.TunnelHeadroomPercent < 0 {
		options.TunnelHeadroomPercent = 0
	}
	if options.TunnelHeadroomPercent > 50 {
		options.TunnelHeadroomPercent = 50
	}
	if options.FragmentTargetBytes <= 0 {
		options.FragmentTargetBytes = defaultFragmentTargetBytes
	}
	if options.LongTransactionThreshold <= 0 {
		options.LongTransactionThreshold = defaultLongTransactionThreshold
	}
	if options.WaitKeepaliveInterval <= 0 {
		options.WaitKeepaliveInterval = defaultWaitKeepaliveInterval
	}
	if options.PendingWindowMargin <= 0 {
		options.PendingWindowMargin = defaultPendingWindowMargin
	}
	return options
}

func recommendedInlineBudgetBytes(options Options) int {
	options = normalizeResilienceOptions(options)
	budget := int64(options.TunnelInlineBudgetBytes)
	reserve := int64(options.TunnelEnvelopeReserveBytes)
	headroom := budget * int64(options.TunnelHeadroomPercent) / 100
	effective := budget - reserve - recommendedSIPHeadersBytes - recommendedXMLWrapBytes - headroom
	if effective < 256 {
		effective = 256
	}
	return int((effective * 3) / 4)
}

func estimatePreparedEnvelopeBytes(prepared *PreparedRequest) int {
	if prepared == nil {
		return 0
	}
	headersBytes := 0
	for key, values := range prepared.CompactedHeaders {
		headersBytes += len(key) + 4
		for _, value := range values {
			headersBytes += len(value)
		}
	}
	pathBytes := 0
	if prepared.TargetURL != nil {
		pathBytes = len(prepared.TargetURL.Path) + len(prepared.TargetURL.RawQuery)
	}
	return len(prepared.Method) + pathBytes + headersBytes + int(prepared.BodyContentLength)
}

func (s *Service) decideDelivery(prepared *PreparedRequest) DeliveryDecision {
	decision := DeliveryDecision{RequestControlMode: "inline", ResponseControlMode: "inline"}
	if s == nil || prepared == nil {
		return decision
	}
	inlineBudget := recommendedInlineBudgetBytes(s.options)
	envelopeBytes := estimatePreparedEnvelopeBytes(prepared)
	decision.InlineBudgetBytes = inlineBudget
	decision.EnvelopeBytes = envelopeBytes
	decision.Reason = "small_transaction"
	responseMode := normalizeProxyResponseMode(prepared.Mapping.ResponseMode)
	if responseMode == proxyResponseModeAuto {
		if envelopeBytes > inlineBudget || prepared.BodyContentLength > int64(inlineBudget) {
			decision.RequestControlMode = "fragmented"
			decision.ResponseControlMode = "fragmented"
			decision.Reason = fmt.Sprintf("envelope_exceeds_inline_budget:%d>%d", envelopeBytes, inlineBudget)
		}
		if strings.EqualFold(prepared.Method, http.MethodGet) && strings.TrimSpace(prepared.Headers.Get("Range")) != "" {
			decision.ResponseControlMode = "fragmented"
			decision.Reason = "range_request_prefers_fragmented_response"
		}
		if prepared.MaxResponseBodyBytes > 0 && prepared.MaxResponseBodyBytes > int64(inlineBudget) {
			decision.ResponseControlMode = "fragmented"
			if decision.Reason == "small_transaction" {
				decision.Reason = "max_response_body_exceeds_inline_budget"
			}
		}
	} else {
		decision.ResponseControlMode = responseMode
		decision.Reason = "mapping_response_mode_override"
	}
	decision.LongTransaction = prepared.RequestTimeout >= s.options.LongTransactionThreshold || prepared.ResponseHeaderTimeout >= s.options.LongTransactionThreshold
	if prepared.MaxResponseBodyBytes > int64(inlineBudget)*4 {
		decision.LongTransaction = true
	}
	decision.WaitKeepalive = decision.LongTransaction
	return decision
}

func (s *Service) applyDeliveryDecision(prepared *PreparedRequest) {
	if s == nil || prepared == nil {
		return
	}
	decision := s.decideDelivery(prepared)
	prepared.DeliveryDecision = decision
	if prepared.PendingWindow <= 0 && decision.LongTransaction {
		prepared.PendingWindow = prepared.RequestTimeout + s.options.PendingWindowMargin
	}
	method := strings.ToUpper(strings.TrimSpace(prepared.Method))
	idempotent := method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions || method == http.MethodDelete || method == http.MethodPut
	if !idempotent {
		prepared.RetryEnabled = false
		prepared.RetryAttempts = 1
	}
	if decision.RequestControlMode == "fragmented" && prepared.BodyContentLength > 0 {
		prepared.RetryEnabled = false
		prepared.RetryAttempts = 1
	}
	if s.runtime != nil {
		s.runtime.observe(decision)
	}
}

func decideInboundResponseControlMode(options Options, requestControl gb28181profile.DeviceControl, prepared *PreparedRequest, bodyLen int) string {
	if shouldForceInlineTunnelResponse(requestControl) {
		return proxyResponseModeInline
	}
	requested := normalizeControlResponseMode(requestControl.ResponseMode)
	if requested != proxyResponseModeAuto {
		return requested
	}
	inlineBudget := recommendedInlineBudgetBytes(NormalizeOptions(options))
	if prepared != nil && prepared.MaxResponseBodyBytes > 0 && prepared.MaxResponseBodyBytes < int64(bodyLen) {
		return proxyResponseModeFragmented
	}
	if bodyLen > inlineBudget {
		return proxyResponseModeFragmented
	}
	return proxyResponseModeInline
}

func shouldForceInlineTunnelResponse(control gb28181profile.DeviceControl) bool {
	switch strings.TrimSpace(control.TunnelStage) {
	case tunnelStageRequestTransferOpen,
		tunnelStageRequestTransferClose:
		return true
	default:
		return false
	}
}

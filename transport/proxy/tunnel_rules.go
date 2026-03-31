package proxy

import (
	"strings"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

const (
	proxyResponseModeAuto       = "auto"
	proxyResponseModeInline     = "inline"
	proxyResponseModeNone       = "none"
	proxyResponseModeRTP        = "rtp"
	proxyResponseModeFragmented = "fragmented"

	proxyRequestStrategyDirect        = "direct"
	proxyRequestStrategyReverseNotify = "reverse_notify"
)

func normalizeProxyResponseMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case proxyResponseModeInline:
		return proxyResponseModeInline
	case proxyResponseModeNone:
		return proxyResponseModeNone
	case proxyResponseModeRTP:
		return proxyResponseModeRTP
	case "", proxyResponseModeAuto:
		fallthrough
	default:
		return proxyResponseModeAuto
	}
}

func normalizeControlResponseMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case proxyResponseModeInline:
		return proxyResponseModeInline
	case proxyResponseModeNone:
		return proxyResponseModeNone
	case proxyResponseModeRTP:
		return proxyResponseModeRTP
	case proxyResponseModeFragmented:
		return proxyResponseModeFragmented
	case "", proxyResponseModeAuto:
		fallthrough
	default:
		return proxyResponseModeAuto
	}
}

func normalizeProxyRequestStrategy(strategy string) string {
	switch strings.ToLower(strings.TrimSpace(strategy)) {
	case proxyRequestStrategyReverseNotify:
		return proxyRequestStrategyReverseNotify
	case "", proxyRequestStrategyDirect:
		fallthrough
	default:
		return proxyRequestStrategyDirect
	}
}

func NormalizeResourceMappingIdentifier(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for strings.HasPrefix(trimmed, "resource.resource.") {
		trimmed = "resource." + strings.TrimPrefix(trimmed, "resource.resource.")
	}
	if strings.HasPrefix(trimmed, "resource.") {
		return trimmed
	}
	return "resource." + trimmed
}

func preparedTunnelRelatedCode(prepared *PreparedRequest) string {
	if prepared == nil {
		return ""
	}
	if trimmed := strings.TrimSpace(prepared.Mapping.TunnelTargetMappingID); trimmed != "" {
		if strings.HasPrefix(trimmed, "resource.") || strings.TrimSpace(prepared.Mapping.ResourceCode) != "" {
			return NormalizeResourceMappingIdentifier(trimmed)
		}
		return trimmed
	}
	if trimmed := strings.TrimSpace(prepared.Mapping.ResourceCode); trimmed != "" {
		return NormalizeResourceMappingIdentifier(trimmed)
	}
	return strings.TrimSpace(prepared.MappingID)
}

func responseRelatedCode(requestControl gb28181profile.DeviceControl, prepared *PreparedRequest) string {
	if trimmed := strings.TrimSpace(requestControl.RelatedCode); trimmed != "" {
		if strings.HasPrefix(trimmed, "resource.") {
			return NormalizeResourceMappingIdentifier(trimmed)
		}
		return trimmed
	}
	return preparedTunnelRelatedCode(prepared)
}

func inboundMappingIdentifier(control gb28181profile.DeviceControl) string {
	raw := firstNonEmpty(strings.TrimSpace(control.RelatedCode), strings.TrimSpace(control.IntentID))
	if strings.HasPrefix(raw, "resource.") {
		return NormalizeResourceMappingIdentifier(raw)
	}
	return raw
}

func usesStrictBoundaryRequest(control gb28181profile.DeviceControl) bool {
	return strings.EqualFold(strings.TrimSpace(control.BodyContentType), gb28181profile.OpaqueRequestContentType)
}

func preparedResponseControlMode(prepared *PreparedRequest) string {
	if prepared == nil {
		return proxyResponseModeAuto
	}
	mappingMode := normalizeProxyResponseMode(prepared.Mapping.ResponseMode)
	if mappingMode != proxyResponseModeAuto {
		return mappingMode
	}
	decisionMode := normalizeControlResponseMode(prepared.DeliveryDecision.ResponseControlMode)
	if decisionMode != proxyResponseModeAuto {
		return decisionMode
	}
	return proxyResponseModeAuto
}

func explicitControlResponseMode(requestMode string, prepared *PreparedRequest, fallback string) string {
	normalizedRequestMode := normalizeControlResponseMode(requestMode)
	if normalizedRequestMode != proxyResponseModeAuto {
		return normalizedRequestMode
	}
	normalizedFallback := normalizeControlResponseMode(fallback)
	if normalizedFallback != proxyResponseModeAuto {
		return normalizedFallback
	}
	return normalizeControlResponseMode(preparedResponseControlMode(prepared))
}

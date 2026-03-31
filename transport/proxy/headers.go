package proxy

import (
	"net/http"
	"sort"
	"strings"
)

const (
	InternalRangeFetchHeader = "X-SIPTunnel-Internal-Range-Fetch"
	DownloadProfileHeader    = "X-SIPTunnel-Download-Profile"
	PlaybackIntentHeader     = "X-SIPTunnel-Playback-Intent"
	DownloadTransferIDHeader = "X-SIPTunnel-Download-Transfer-ID"

	ProxyMappingIDHeader = "X-SIPTunnel-Proxy-Mapping-ID"
	ProxyPlanModeHeader  = "X-SIPTunnel-Proxy-Plan-Mode"
)

var defaultPreserveHeaders = []string{
	"Content-Type",
	"Authorization",
	"Cookie",
	"If-None-Match",
	"If-Modified-Since",
	"Range",
	"If-Range",
	"Cache-Control",
	"Accept",
	InternalRangeFetchHeader,
	DownloadProfileHeader,
	DownloadTransferIDHeader,
}

// DefaultPreserveHeaders 返回默认头保留列表的独立副本。
func DefaultPreserveHeaders() []string {
	return append([]string(nil), defaultPreserveHeaders...)
}

// HeaderPreservationPolicy 是代理头保留规则的单点真源。
type HeaderPreservationPolicy struct {
	PreserveOrder []string
}

// NewHeaderPreservationPolicy 创建头保留策略。
func NewHeaderPreservationPolicy(preserveOrder []string) HeaderPreservationPolicy {
	if len(preserveOrder) == 0 {
		preserveOrder = DefaultPreserveHeaders()
	} else {
		preserveOrder = append([]string(nil), preserveOrder...)
	}

	return HeaderPreservationPolicy{PreserveOrder: preserveOrder}
}

// Apply 只保留允许透传的请求头，并保留配置声明的顺序。
func (p HeaderPreservationPolicy) Apply(h http.Header) http.Header {
	out := make(http.Header)
	for _, key := range p.PreserveOrder {
		values := h.Values(key)
		if len(values) == 0 {
			continue
		}

		copied := make([]string, len(values))
		copy(copied, values)
		out[key] = copied
	}

	return out
}

func headerKeySummary(h http.Header) string {
	keys := make([]string, 0, len(h))
	for key := range h {
		keys = append(keys, key)
	}

	sort.Strings(keys)
	return strings.Join(keys, ",")
}

func copyResponseHeaders(dst http.Header, src http.Header) {
	for key, values := range src {
		if isHopByHopHeader(key) {
			continue
		}

		copied := make([]string, len(values))
		copy(copied, values)
		dst[key] = copied
	}
}

func isHopByHopHeader(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "connection", "proxy-connection", "keep-alive", "transfer-encoding", "te", "trailer", "upgrade":
		return true
	default:
		return false
	}
}

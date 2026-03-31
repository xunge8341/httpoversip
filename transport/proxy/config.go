package proxy

import (
	"strings"
	"time"
)

const (
	defaultConnectTimeout       = 3 * time.Second
	defaultRequestTimeout       = 30 * time.Second
	defaultResponseHeaderWait   = 15 * time.Second
	defaultMaxRequestBody       = 2 * 1024 * 1024
	defaultMaxInlineResponse    = 256 * 1024
	defaultRangeFetchChunkBytes = 64 * 1024
	defaultTransferSessionIdle  = 2 * time.Minute
	defaultRTPPayloadBytes      = 1200
)

func DefaultOptions() Options {
	return Options{
		DefaultConnectTimeout:        defaultConnectTimeout,
		DefaultRequestTimeout:        defaultRequestTimeout,
		DefaultResponseHeaderWait:    defaultResponseHeaderWait,
		MaxRequestBodyBytes:          defaultMaxRequestBody,
		MaxInlineResponseBody:        defaultMaxInlineResponse,
		CompactUDPHeaders:            true,
		PreserveHeaders:              DefaultPreserveHeaders(),
		MaxIdleConnections:           256,
		MaxConnectionsPerHost:        64,
		IdleConnectionTimeout:        90 * time.Second,
		RetryMaxAttempts:             3,
		RetryInitialBackoff:          200 * time.Millisecond,
		RetryMaxBackoff:              2 * time.Second,
		CircuitBreakerFailures:       8,
		CircuitBreakerOpenPeriod:     5 * time.Second,
		StrictBoundaryMode:           false,
		TunnelInlineBudgetBytes:      defaultTunnelInlineBudgetBytes,
		TunnelEnvelopeReserveBytes:   defaultTunnelEnvelopeReserveBytes,
		TunnelHeadroomPercent:        defaultTunnelHeadroomPercent,
		FragmentTargetBytes:          defaultFragmentTargetBytes,
		LongTransactionThreshold:     defaultLongTransactionThreshold,
		WaitKeepaliveInterval:        defaultWaitKeepaliveInterval,
		PendingWindowMargin:          defaultPendingWindowMargin,
		RequestBodySpoolThreshold:    defaultRequestBodySpoolThreshold,
		RangeFetchChunkBytes:         defaultRangeFetchChunkBytes,
		TransferSessionIdleTimeout:   defaultTransferSessionIdle,
		TunnelDeliveryMode:           "rtp",
		AllowMessageChunkFallback:    false,
		SecureBoundaryBudgetEnforced: true,
		LocalMediaIP:                 "0.0.0.0",
		LocalMediaPortStart:          20000,
		LocalMediaPortEnd:            20999,
		RTPPayloadBytes:              defaultRTPPayloadBytes,
		RTPOpenTimeout:               8 * time.Second,
		RTPFirstDataTimeout:          10 * time.Second,
		RTPIdleTimeout:               15 * time.Second,
		RTPBodyCopyTimeout:           30 * time.Second,
	}
}

func NormalizeOptions(options Options) Options {
	defaults := DefaultOptions()
	if options.DefaultConnectTimeout <= 0 {
		options.DefaultConnectTimeout = defaults.DefaultConnectTimeout
	}
	if options.DefaultRequestTimeout <= 0 {
		options.DefaultRequestTimeout = defaults.DefaultRequestTimeout
	}
	if options.DefaultResponseHeaderWait <= 0 {
		options.DefaultResponseHeaderWait = defaults.DefaultResponseHeaderWait
	}
	if options.MaxRequestBodyBytes <= 0 {
		options.MaxRequestBodyBytes = defaults.MaxRequestBodyBytes
	}
	if options.MaxInlineResponseBody <= 0 {
		options.MaxInlineResponseBody = defaults.MaxInlineResponseBody
	}
	if len(options.PreserveHeaders) == 0 {
		options.PreserveHeaders = DefaultPreserveHeaders()
	} else {
		options.PreserveHeaders = append([]string(nil), options.PreserveHeaders...)
	}
	if options.MaxIdleConnections <= 0 {
		options.MaxIdleConnections = defaults.MaxIdleConnections
	}
	if options.MaxConnectionsPerHost <= 0 {
		options.MaxConnectionsPerHost = defaults.MaxConnectionsPerHost
	}
	if options.IdleConnectionTimeout <= 0 {
		options.IdleConnectionTimeout = defaults.IdleConnectionTimeout
	}
	if options.RetryMaxAttempts <= 0 {
		options.RetryMaxAttempts = defaults.RetryMaxAttempts
	}
	if options.RetryInitialBackoff <= 0 {
		options.RetryInitialBackoff = defaults.RetryInitialBackoff
	}
	if options.RetryMaxBackoff <= 0 {
		options.RetryMaxBackoff = defaults.RetryMaxBackoff
	}
	if options.CircuitBreakerFailures <= 0 {
		options.CircuitBreakerFailures = defaults.CircuitBreakerFailures
	}
	if options.CircuitBreakerOpenPeriod <= 0 {
		options.CircuitBreakerOpenPeriod = defaults.CircuitBreakerOpenPeriod
	}
	if options.TransferSessionIdleTimeout <= 0 {
		options.TransferSessionIdleTimeout = defaults.TransferSessionIdleTimeout
	}
	if options.RequestBodySpoolThreshold <= 0 {
		options.RequestBodySpoolThreshold = defaults.RequestBodySpoolThreshold
	}
	if options.RangeFetchChunkBytes <= 0 {
		options.RangeFetchChunkBytes = defaults.RangeFetchChunkBytes
	}
	mode := strings.ToLower(strings.TrimSpace(options.TunnelDeliveryMode))
	switch mode {
	case "", "rtp":
		options.TunnelDeliveryMode = defaults.TunnelDeliveryMode
	default:
		options.TunnelDeliveryMode = "rtp"
	}
	options.AllowMessageChunkFallback = false
	if options.LocalMediaPortStart <= 0 {
		options.LocalMediaPortStart = defaults.LocalMediaPortStart
	}
	if options.LocalMediaPortEnd <= 0 {
		options.LocalMediaPortEnd = defaults.LocalMediaPortEnd
	}
	if options.LocalMediaPortEnd < options.LocalMediaPortStart {
		options.LocalMediaPortEnd = options.LocalMediaPortStart
	}
	if strings.TrimSpace(options.LocalMediaIP) == "" {
		options.LocalMediaIP = defaults.LocalMediaIP
	}
	if options.RTPPayloadBytes <= 0 {
		options.RTPPayloadBytes = defaults.RTPPayloadBytes
	}
	if options.RTPPayloadBytes > 1200 {
		options.RTPPayloadBytes = 1200
	}
	if options.RTPPayloadBytes < 512 {
		options.RTPPayloadBytes = 512
	}
	if options.RTPOpenTimeout <= 0 {
		options.RTPOpenTimeout = defaults.RTPOpenTimeout
	}
	if options.RTPFirstDataTimeout <= 0 {
		options.RTPFirstDataTimeout = defaults.RTPFirstDataTimeout
	}
	if options.RTPIdleTimeout <= 0 {
		options.RTPIdleTimeout = defaults.RTPIdleTimeout
	}
	if options.RTPBodyCopyTimeout <= 0 {
		options.RTPBodyCopyTimeout = defaults.RTPBodyCopyTimeout
	}
	return normalizeResilienceOptions(options)
}

func normalizedRangeFetchChunkSize(value int64) int64 {
	if value <= 0 {
		return defaultRangeFetchChunkBytes
	}
	if value < 8*1024 {
		return 8 * 1024
	}
	return value
}

func durationMilliseconds(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	return d.Milliseconds()
}

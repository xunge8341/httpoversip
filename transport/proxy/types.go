package proxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

type PreparedRequest struct {
	RequestID             string
	TraceID               string
	MappingID             string
	Mapping               Mapping
	Method                string
	TargetURL             *url.URL
	Headers               http.Header
	Body                  []byte
	BodyTempFile          string
	BodyContentLength     int64
	ConnectTimeout        time.Duration
	RequestTimeout        time.Duration
	ResponseHeaderTimeout time.Duration
	MaxResponseBodyBytes  int64
	RetryEnabled          bool
	RetryAttempts         int
	CompactedHeaders      http.Header
	PendingWindow         time.Duration
	DeliveryDecision      DeliveryDecision
	TunnelControl         gb28181profile.DeviceControl
}

func (p *PreparedRequest) HasBody() bool {
	return p != nil && (len(p.Body) > 0 || p.BodyTempFile != "" || p.BodyContentLength > 0)
}

func (p *PreparedRequest) TargetPath() string {
	if p == nil || p.TargetURL == nil {
		return ""
	}
	return p.TargetURL.Path
}

func (p *PreparedRequest) ReadBody() ([]byte, error) {
	if p == nil || !p.HasBody() {
		return nil, nil
	}
	if len(p.Body) > 0 {
		return append([]byte(nil), p.Body...), nil
	}
	if p.BodyTempFile == "" {
		return nil, nil
	}
	body, err := os.ReadFile(p.BodyTempFile)
	if err != nil {
		return nil, fmt.Errorf("read prepared body file: %w", err)
	}
	return body, nil
}

func (p *PreparedRequest) OpenBody() (io.ReadCloser, error) {
	if p == nil || !p.HasBody() {
		return http.NoBody, nil
	}
	if len(p.Body) > 0 {
		return io.NopCloser(bytes.NewReader(p.Body)), nil
	}
	file, err := os.Open(p.BodyTempFile)
	if err != nil {
		return nil, fmt.Errorf("open prepared body file: %w", err)
	}
	return file, nil
}

func (p *PreparedRequest) CleanupBody() error {
	if p == nil || p.BodyTempFile == "" {
		return nil
	}
	path := p.BodyTempFile
	p.BodyTempFile = ""
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove prepared body file: %w", err)
	}
	return nil
}

func (p *PreparedRequest) CloneShallow() *PreparedRequest {
	if p == nil {
		return nil
	}
	cloned := *p
	if p.TargetURL != nil {
		u := *p.TargetURL
		cloned.TargetURL = &u
	}
	if p.Headers != nil {
		cloned.Headers = p.Headers.Clone()
	}
	if p.CompactedHeaders != nil {
		cloned.CompactedHeaders = p.CompactedHeaders.Clone()
	}
	if len(p.Body) > 0 {
		cloned.Body = append([]byte(nil), p.Body...)
	}
	return &cloned
}

type ProxyPlan struct {
	Prepared *PreparedRequest
	Plan     *gb28181service.FragmentPlan
}

type ForwardResult struct {
	Prepared *PreparedRequest
	Plan     *gb28181service.FragmentPlan
	Response *http.Response
}

type Options struct {
	DefaultConnectTimeout        time.Duration
	DefaultRequestTimeout        time.Duration
	DefaultResponseHeaderWait    time.Duration
	MaxRequestBodyBytes          int64
	MaxInlineResponseBody        int64
	CompactUDPHeaders            bool
	PreserveHeaders              []string
	MaxIdleConnections           int
	MaxConnectionsPerHost        int
	IdleConnectionTimeout        time.Duration
	RetryMaxAttempts             int
	RetryInitialBackoff          time.Duration
	RetryMaxBackoff              time.Duration
	CircuitBreakerFailures       int
	CircuitBreakerOpenPeriod     time.Duration
	StrictBoundaryMode           bool
	TunnelInlineBudgetBytes      int
	TunnelEnvelopeReserveBytes   int
	TunnelHeadroomPercent        int
	FragmentTargetBytes          int
	LongTransactionThreshold     time.Duration
	WaitKeepaliveInterval        time.Duration
	PendingWindowMargin          time.Duration
	TransferSessionIdleTimeout   time.Duration
	RequestBodySpoolThreshold    int64
	RangeFetchChunkBytes         int64
	TunnelDeliveryMode           string
	AllowMessageChunkFallback    bool
	SecureBoundaryBudgetEnforced bool
	LocalMediaIP                 string
	LocalMediaPortStart          int
	LocalMediaPortEnd            int
	RTPPayloadBytes              int
	RTPOpenTimeout               time.Duration
	RTPFirstDataTimeout          time.Duration
	RTPIdleTimeout               time.Duration
	RTPBodyCopyTimeout           time.Duration
}

type TunnelRelay interface {
	PlanRequest(control gb28181profile.DeviceControl) (*gb28181service.FragmentPlan, error)
	PlanResponse(control gb28181profile.DeviceControl) (*gb28181service.FragmentPlan, error)
}

type MappingLookup interface {
	GetMapping(ctx context.Context, mappingID string) (Mapping, bool, error)
}

type TunnelRequestHandler interface {
	HandleTunnelRequest(ctx context.Context, control gb28181profile.DeviceControl) ([]gb28181profile.DeviceControl, error)
}

type TunnelExecutionPlan struct {
	Prepared *PreparedRequest
	Plan     *gb28181service.FragmentPlan
}

type TunnelExecutor interface {
	ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error)
	ExecuteIntent(ctx context.Context, prepared *PreparedRequest) (*http.Response, error)
}

type Executor interface {
	Execute(ctx context.Context, prepared *PreparedRequest) (*http.Response, error)
}

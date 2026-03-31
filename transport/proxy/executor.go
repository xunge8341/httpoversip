package proxy

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// HTTPExecutor 负责把 PreparedRequest 执行到目标 HTTP 服务。
//
// 设计要求：
//   - 连接池、超时、重试和熔断由执行器统一收口。
//   - 连接池为进程级共享，不为每个请求重复创建 Transport/Client。
//   - 熔断按目标维度隔离，避免单个坏后端拖垮整个执行面。
//   - 在安全边界场景下，隧道请求与直连请求共用同一执行器语义。
type HTTPExecutor struct {
	options Options
	logger  *slog.Logger
	client  *http.Client

	mu       sync.Mutex
	breakers map[string]*breakerState
}

type breakerState struct {
	consecutiveErrors int
	openedAt          time.Time
}

func NewHTTPExecutor(options Options, logger *slog.Logger) *HTTPExecutor {
	options = NormalizeOptions(options)
	if logger == nil {
		logger = slog.Default()
	}
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: options.DefaultConnectTimeout}).DialContext,
		MaxIdleConns:          options.MaxIdleConnections,
		MaxIdleConnsPerHost:   options.MaxConnectionsPerHost,
		MaxConnsPerHost:       options.MaxConnectionsPerHost,
		IdleConnTimeout:       options.IdleConnectionTimeout,
		ResponseHeaderTimeout: options.DefaultResponseHeaderWait,
		ForceAttemptHTTP2:     true,
	}
	client := &http.Client{Timeout: options.DefaultRequestTimeout, Transport: transport}
	return &HTTPExecutor{options: options, logger: logger, client: client, breakers: make(map[string]*breakerState, 32)}
}

func (e *HTTPExecutor) Execute(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	if prepared == nil {
		return nil, fmt.Errorf("nil prepared request")
	}
	if prepared.TargetURL == nil {
		return nil, fmt.Errorf("prepared request target url is nil")
	}
	targetKey := targetBreakerKey(prepared)
	if err := e.beforeExecute(targetKey); err != nil {
		return nil, err
	}
	attempts := e.resolveAttempts(prepared)
	backoff := e.options.RetryInitialBackoff
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		request, err := newOutboundRequest(ctx, prepared)
		if err != nil {
			return nil, err
		}
		e.applyRequestOptions(request, prepared)
		response, err := e.clientForPrepared(prepared).Do(request)
		if err == nil {
			e.onSuccess(targetKey)
			e.logger.Info("proxy execute succeeded", "mapping_id", prepared.MappingID, "method", prepared.Method, "target", prepared.TargetURL.String(), "attempt", attempt, "status", response.StatusCode)
			return response, nil
		}
		lastErr = err
		e.onFailure(targetKey, err)
		e.logger.Warn("proxy execute failed", "mapping_id", prepared.MappingID, "method", prepared.Method, "target", prepared.TargetURL.String(), "attempt", attempt, "error", err)
		if !shouldRetry(prepared, attempt, attempts, err) {
			break
		}
		if waitErr := sleepWithContext(ctx, backoff); waitErr != nil {
			return nil, waitErr
		}
		backoff = minDuration(e.options.RetryMaxBackoff, backoff*2)
	}
	return nil, fmt.Errorf("execute proxy request: %w", lastErr)
}

func (e *HTTPExecutor) clientForPrepared(prepared *PreparedRequest) *http.Client {
	if e == nil || e.client == nil || prepared == nil {
		return e.client
	}
	baseTransport, _ := e.client.Transport.(*http.Transport)
	if baseTransport == nil {
		return e.client
	}
	if (prepared.ConnectTimeout <= 0 || prepared.ConnectTimeout == e.options.DefaultConnectTimeout) && (prepared.ResponseHeaderTimeout <= 0 || prepared.ResponseHeaderTimeout == e.options.DefaultResponseHeaderWait) {
		return e.client
	}
	clonedTransport := baseTransport.Clone()
	connectTimeout := prepared.ConnectTimeout
	if connectTimeout <= 0 {
		connectTimeout = e.options.DefaultConnectTimeout
	}
	clonedTransport.DialContext = (&net.Dialer{Timeout: connectTimeout}).DialContext
	if prepared.ResponseHeaderTimeout > 0 {
		clonedTransport.ResponseHeaderTimeout = prepared.ResponseHeaderTimeout
	}
	cloned := *e.client
	cloned.Transport = clonedTransport
	return &cloned
}

func (e *HTTPExecutor) resolveAttempts(prepared *PreparedRequest) int {
	attempts := e.options.RetryMaxAttempts
	if prepared.RetryAttempts > attempts {
		attempts = prepared.RetryAttempts
	}
	if attempts <= 0 {
		attempts = 1
	}
	return attempts
}

func (e *HTTPExecutor) applyRequestOptions(request *http.Request, prepared *PreparedRequest) {
	if prepared == nil || request == nil {
		return
	}
	request.Header = prepared.Headers.Clone()
	request.ContentLength = prepared.BodyContentLength
}

func (e *HTTPExecutor) beforeExecute(targetKey string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	state := e.ensureBreakerLocked(targetKey)
	if state.openedAt.IsZero() {
		return nil
	}
	if time.Since(state.openedAt) >= e.options.CircuitBreakerOpenPeriod {
		state.openedAt = time.Time{}
		state.consecutiveErrors = 0
		return nil
	}
	return fmt.Errorf("proxy executor circuit breaker is open target=%s", targetKey)
}

func (e *HTTPExecutor) onSuccess(targetKey string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	state := e.ensureBreakerLocked(targetKey)
	state.consecutiveErrors = 0
	state.openedAt = time.Time{}
}

func (e *HTTPExecutor) onFailure(targetKey string, err error) {
	if err == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	state := e.ensureBreakerLocked(targetKey)
	state.consecutiveErrors++
	if state.consecutiveErrors >= e.options.CircuitBreakerFailures {
		state.openedAt = time.Now()
	}
}

func (e *HTTPExecutor) ensureBreakerLocked(targetKey string) *breakerState {
	if e.breakers == nil {
		e.breakers = make(map[string]*breakerState, 32)
	}
	state := e.breakers[targetKey]
	if state == nil {
		state = &breakerState{}
		e.breakers[targetKey] = state
	}
	return state
}

func targetBreakerKey(prepared *PreparedRequest) string {
	if prepared == nil || prepared.TargetURL == nil {
		return "unknown"
	}
	if host := strings.TrimSpace(prepared.TargetURL.Host); host != "" {
		return host
	}
	return strings.TrimSpace(prepared.MappingID)
}

func newOutboundRequest(ctx context.Context, prepared *PreparedRequest) (*http.Request, error) {
	bodyReader, err := prepared.OpenBody()
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, prepared.Method, prepared.TargetURL.String(), bodyReader)
	if err != nil {
		_ = bodyReader.Close()
		return nil, fmt.Errorf("build outbound request: %w", err)
	}
	request.Header = prepared.Headers.Clone()
	request.ContentLength = prepared.BodyContentLength
	if prepared.HasBody() {
		request.GetBody = func() (io.ReadCloser, error) { return prepared.OpenBody() }
	}
	return request, nil
}

func shouldRetry(prepared *PreparedRequest, attempt, maxAttempts int, err error) bool {
	if prepared == nil || err == nil || !prepared.RetryEnabled || attempt >= maxAttempts || prepared.RequestTimeout <= 0 {
		return false
	}
	method := strings.ToUpper(strings.TrimSpace(prepared.Method))
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodPut, http.MethodDelete:
		return true
	case http.MethodPost, http.MethodPatch:
		return prepared.HasBody() && prepared.BodyContentLength <= 256*1024
	default:
		return false
	}
}

func sleepWithContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func minDuration(limit, value time.Duration) time.Duration {
	if limit <= 0 {
		return value
	}
	if value <= 0 {
		return time.Duration(math.Max(float64(limit/4), 1))
	}
	if value > limit {
		return limit
	}
	return value
}

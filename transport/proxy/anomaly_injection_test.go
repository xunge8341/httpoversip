package proxy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type latencyInjectedHandlerTunnelExecutor struct {
	handler *InboundTunnelRequestHandler
	plans   atomic.Int64
}

func (e *latencyInjectedHandlerTunnelExecutor) ExecuteIntent(context.Context, *PreparedRequest) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected ExecuteIntent call")
}

func (e *latencyInjectedHandlerTunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	requestID := strings.TrimSpace(firstString(plan.Prepared.RequestID, plan.Prepared.TunnelControl.RequestID))
	stage := strings.TrimSpace(plan.Prepared.TunnelControl.TunnelStage)
	seq := e.plans.Add(1)

	delay := 2 * time.Millisecond
	if strings.Contains(requestID, "timeout") && stage == tunnelStageRequestTransferOpen {
		delay = 70 * time.Millisecond
	} else if stage == tunnelStageRequestTransferChunk {
		delay += time.Duration(seq%4) * time.Millisecond
	}

	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return handlerTunnelExecutor{handler: e.handler}.ExecutePlan(ctx, plan)
}

func TestServiceExecuteLargeObjectRangeStreamHundredConcurrentTransfersWithLatencyInjection(t *testing.T) {
	t.Parallel()

	payload := bytesRepeat("frame-0123456789", 7000) // ~98KB, large enough to force transfer chunks
	options := DefaultOptions()
	options.RangeFetchChunkBytes = 32 * 1024
	options.DefaultRequestTimeout = 2 * time.Second
	options.DefaultResponseHeaderWait = 250 * time.Millisecond
	relay := passthroughRelay{}
	handler := NewInboundTunnelRequestHandler(
		fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}},
		transferLifecycleExecutor{payload: payload},
		relay,
		options,
		nil,
	)
	exec := &latencyInjectedHandlerTunnelExecutor{handler: handler}
	svc := NewService(options, relay, nil, nil).
		WithTunnelExecutor(exec)

	mapping := Mapping{
		MappingID:            "map-1",
		DeviceID:             "34020000001320000001",
		Enabled:              true,
		TargetBaseURL:        "http://local.service/base",
		ResponseMode:         "auto",
		RequestTimeoutMS:     2000,
		ResponseHeaderWaitMS: 250,
		MaxResponseBodyBytes: int64(len(payload)) + 1024,
	}

	const total = 100
	var successCount atomic.Int64
	var timeoutCount atomic.Int64
	errCh := make(chan error, total)
	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			requestID := fmt.Sprintf("req-%03d", i)
			timeoutRequest := i%10 == 0
			if timeoutRequest {
				requestID = fmt.Sprintf("timeout-%03d", i)
			}
			prepared := &PreparedRequest{
				RequestID:             requestID,
				TraceID:               fmt.Sprintf("trace-%03d", i),
				MappingID:             mapping.MappingID,
				Mapping:               mapping,
				Method:                http.MethodGet,
				Headers:               http.Header{},
				CompactedHeaders:      http.Header{},
				MaxResponseBodyBytes:  int64(len(payload)) + 1024,
				RequestTimeout:        2 * time.Second,
				ResponseHeaderTimeout: 250 * time.Millisecond,
			}
			prepared.TargetURL = mustTargetURL(t, fmt.Sprintf("http://gateway/video/demo-%03d.mp4", i))

			ctx := context.Background()
			var cancel context.CancelFunc
			if timeoutRequest {
				ctx, cancel = context.WithTimeout(ctx, 25*time.Millisecond)
			} else {
				ctx, cancel = context.WithTimeout(ctx, 3*time.Second)
			}
			defer cancel()

			resp, err := svc.executeLargeObjectRangeStream(ctx, prepared)
			if timeoutRequest {
				if err == nil {
					if resp != nil && resp.Body != nil {
						resp.Body.Close()
					}
					errCh <- fmt.Errorf("request %d expected timeout but succeeded", i)
					return
				}
				if !strings.Contains(err.Error(), "deadline exceeded") && !strings.Contains(err.Error(), "context canceled") {
					errCh <- fmt.Errorf("request %d expected timeout/cancel, got %v", i, err)
					return
				}
				timeoutCount.Add(1)
				return
			}
			if err != nil {
				errCh <- fmt.Errorf("request %d unexpected error: %v", i, err)
				return
			}
			defer resp.Body.Close()
			body, readErr := io.ReadAll(resp.Body)
			if readErr != nil {
				errCh <- fmt.Errorf("request %d read body: %v", i, readErr)
				return
			}
			if len(body) != len(payload) {
				errCh <- fmt.Errorf("request %d body length=%d want=%d", i, len(body), len(payload))
				return
			}
			successCount.Add(1)
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}

	if got, want := timeoutCount.Load(), int64(10); got != want {
		t.Fatalf("timeoutCount=%d want=%d", got, want)
	}
	if got, want := successCount.Load(), int64(90); got != want {
		t.Fatalf("successCount=%d want=%d", got, want)
	}
	if got := exec.plans.Load(); got < total {
		t.Fatalf("expected at least %d control plan executions, got %d", total, got)
	}
}

func mustTargetURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse target url %q: %v", raw, err)
	}
	return u
}

func bytesRepeat(unit string, n int) []byte {
	return []byte(strings.Repeat(unit, n))
}

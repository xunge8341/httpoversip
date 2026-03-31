package proxy

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"httpoversip/gateway/domain"
	"httpoversip/transport/budget"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestServiceResolveTransferWindowUsesBudgetCapacity(t *testing.T) {
	options := DefaultOptions()
	options.RangeFetchChunkBytes = 48 * 1024
	svc := NewService(options, nil, nil, nil).WithBudgetManager(budget.NewManager(domain.Transport{
		DownloadTotalBitrateBPS:        1 << 30,
		DownloadSingleBitrateBPS:       4 << 20,
		DownloadMaxParallelPerDevice:   4,
		DownloadMaxSegmentParallel:     4,
		DownloadPerTransferWindowBytes: 96 * 1024,
		DownloadPerDeviceWindowBytes:   4 * 96 * 1024,
		DownloadRateShapeBPS:           1 << 30,
	}))
	prepared := &PreparedRequest{Method: http.MethodGet, Mapping: Mapping{DeviceID: "d1"}, Headers: http.Header{}, CompactedHeaders: http.Header{}}

	if got, want := svc.resolveTransferWindowBytes(prepared), int64(96*1024); got != want {
		t.Fatalf("resolveTransferWindowBytes() = %d, want %d", got, want)
	}
	if got, want := svc.resolveRangeStreamChunkBytes(prepared, 200*1024), int64(96*1024); got != want {
		t.Fatalf("resolveRangeStreamChunkBytes() = %d, want %d", got, want)
	}
}

func TestInboundTunnelRequestHandlerHonorsRequestedTransferWindow(t *testing.T) {
	options := DefaultOptions()
	options.RangeFetchChunkBytes = 48 * 1024
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferLifecycleExecutor{payload: []byte("abcdefghijklmnopqrstuvwxyz")}, passthroughRelay{}, options, nil)
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{
		RequestID:       "req-open",
		RelatedCode:     "map-1",
		Method:          http.MethodGet,
		TunnelStage:     tunnelStageRequestTransferOpen,
		RequestPath:     "/video/demo.mp4",
		RequestMetadata: []gb28181profile.HeaderKV{{Key: transferWindowBytesHeader, Value: "131072"}},
	})
	if err != nil {
		t.Fatalf("HandleTunnelRequest: %v", err)
	}
	last := controls[len(controls)-1]
	if got, want := findControlHeader(last, transferWindowBytesHeader), "131072"; got != want {
		t.Fatalf("transfer window = %s, want %s", got, want)
	}
}

type recordingHandlerTunnelExecutor struct {
	handler  *InboundTunnelRequestHandler
	controls []gb28181profile.DeviceControl
}

func (e *recordingHandlerTunnelExecutor) ExecuteIntent(context.Context, *PreparedRequest) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected ExecuteIntent call")
}

func (e *recordingHandlerTunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	e.controls = append(e.controls, plan.Prepared.TunnelControl)
	controls, err := e.handler.HandleTunnelRequest(ctx, plan.Prepared.TunnelControl)
	if err != nil {
		return nil, err
	}
	last := controls[len(controls)-1]
	headers := make(http.Header)
	for _, item := range last.Headers {
		if strings.TrimSpace(item.Key) != "" {
			headers.Add(item.Key, item.Value)
		}
	}
	for _, key := range []string{transferSessionIDHeader, transferAckOffsetHeader, transferResumeOffsetHeader, transferWindowBytesHeader, transferTotalLengthHeader, transferDirectionHeader} {
		if value := findControlHeader(last, key); value != "" {
			headers.Set(key, value)
		}
	}
	body := ""
	if strings.TrimSpace(last.BodyBase64) != "" {
		decoded, err := decodeBase64Body(last.BodyBase64)
		if err != nil {
			return nil, err
		}
		body = string(decoded)
	}
	statusCode := last.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	if headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", firstString(last.BodyContentType, "application/json"))
	}
	return &http.Response{StatusCode: statusCode, Status: fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)), Header: headers, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
}

func decodeBase64Body(value string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.TrimSpace(value))
}

func TestServiceExecuteLargeObjectRangeStreamUsesExpandedChunkLength(t *testing.T) {
	payload := strings.Repeat("a", 200*1024)
	options := DefaultOptions()
	options.RangeFetchChunkBytes = 48 * 1024
	relay := passthroughRelay{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferLifecycleExecutor{payload: []byte(payload)}, relay, options, nil)
	exec := &recordingHandlerTunnelExecutor{handler: handler}
	svc := NewService(options, relay, nil, nil).WithTunnelExecutor(exec).WithBudgetManager(budget.NewManager(domain.Transport{
		DownloadTotalBitrateBPS:        1 << 30,
		DownloadSingleBitrateBPS:       4 << 20,
		DownloadMaxParallelPerDevice:   4,
		DownloadMaxSegmentParallel:     4,
		DownloadPerTransferWindowBytes: 96 * 1024,
		DownloadPerDeviceWindowBytes:   4 * 96 * 1024,
		DownloadRateShapeBPS:           1 << 30,
	}))
	prepared := &PreparedRequest{RequestID: "req-large", TraceID: "trace-large", MappingID: "map-1", Mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base", ResponseMode: "auto"}, Method: http.MethodGet, Headers: http.Header{}, CompactedHeaders: http.Header{}, MaxResponseBodyBytes: int64(len(payload)) + 1024}

	resp, err := svc.executeLargeObjectRangeStream(context.Background(), prepared)
	if err != nil {
		t.Fatalf("executeLargeObjectRangeStream: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if len(body) != len(payload) {
		t.Fatalf("body length = %d, want %d", len(body), len(payload))
	}
	var chunkLengths []string
	for _, control := range exec.controls {
		if control.TunnelStage != tunnelStageRequestTransferChunk {
			continue
		}
		chunkLengths = append(chunkLengths, requestMetadataValue(control, transferLengthHeader))
	}
	if len(chunkLengths) < 2 {
		t.Fatalf("expected multiple transfer chunk controls, got %v", chunkLengths)
	}
	if got, want := chunkLengths[0], "98304"; got != want {
		t.Fatalf("first chunk length = %s, want %s", got, want)
	}
}

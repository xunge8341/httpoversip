package proxy

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"httpoversip/gateway/domain"
	"httpoversip/transport/budget"
)

type delayedCaptureUploadExecutor struct {
	delay time.Duration
	body  []byte
}

func (e *delayedCaptureUploadExecutor) Execute(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	select {
	case <-time.After(e.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	body, err := prepared.ReadBody()
	if err != nil {
		return nil, err
	}
	e.body = append([]byte(nil), body...)
	return &http.Response{StatusCode: http.StatusCreated, Status: "201 Created", Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"uploaded":true}`))}, nil
}

type delayedRecordingHandlerTunnelExecutor struct {
	delay    time.Duration
	handler  *InboundTunnelRequestHandler
	controls []controlRecord
}

type controlRecord struct {
	stage string
	meta  string
}

func (e *delayedRecordingHandlerTunnelExecutor) ExecuteIntent(context.Context, *PreparedRequest) (*http.Response, error) {
	return nil, context.Canceled
}

func (e *delayedRecordingHandlerTunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	select {
	case <-time.After(e.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	e.controls = append(e.controls, controlRecord{stage: plan.Prepared.TunnelControl.TunnelStage, meta: requestMetadataValue(plan.Prepared.TunnelControl, transferLengthHeader)})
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
	return &http.Response{StatusCode: statusCode, Status: http.StatusText(statusCode), Header: headers, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
}

func TestServiceExecuteUploadObjectTransferLargeBodyWithLatency(t *testing.T) {
	relay := passthroughRelay{}
	capture := &delayedCaptureUploadExecutor{delay: 120 * time.Millisecond}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload"}}, capture, relay, DefaultOptions(), nil)
	svc := NewService(DefaultOptions(), relay, nil, nil)
	svc.tunnelExecutor = handlerTunnelExecutor{handler: handler}

	payload := bytes.Repeat([]byte("x"), 3*1024*1024+257)
	bodyPath := t.TempDir() + "/large-upload.bin"
	if err := os.WriteFile(bodyPath, payload, 0o600); err != nil {
		t.Fatalf("write body: %v", err)
	}
	prepared := &PreparedRequest{RequestID: "req-upload-large", TraceID: "trace-upload-large", MappingID: "map-up", Mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload", ResponseMode: "auto"}, Method: http.MethodPost, Headers: http.Header{"Content-Type": {"application/octet-stream"}}, CompactedHeaders: http.Header{"Content-Type": {"application/octet-stream"}}, BodyTempFile: bodyPath, BodyContentLength: int64(len(payload))}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := svc.executeUploadObjectTransfer(ctx, prepared)
	if err != nil {
		t.Fatalf("executeUploadObjectTransfer: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 created, got %d", resp.StatusCode)
	}
	if len(capture.body) != len(payload) {
		t.Fatalf("captured large upload length = %d, want %d", len(capture.body), len(payload))
	}
	if !bytes.Equal(capture.body[:128], payload[:128]) || !bytes.Equal(capture.body[len(capture.body)-128:], payload[len(payload)-128:]) {
		t.Fatalf("captured large upload body mismatch at edges")
	}
}

func TestServiceExecuteLargeObjectRangeStreamLargePayloadWithLatency(t *testing.T) {
	payload := bytes.Repeat([]byte("z0123456789"), 200000) // ~2.2MB
	options := DefaultOptions()
	options.RangeFetchChunkBytes = 64 * 1024
	relay := passthroughRelay{}
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base"}}, transferLifecycleExecutor{payload: payload}, relay, options, nil)
	exec := &delayedRecordingHandlerTunnelExecutor{delay: 80 * time.Millisecond, handler: handler}
	svc := NewService(options, relay, nil, nil).WithTunnelExecutor(exec).WithBudgetManager(budget.NewManager(domain.Transport{
		DownloadTotalBitrateBPS:        1 << 30,
		DownloadSingleBitrateBPS:       4 << 20,
		DownloadMaxParallelPerDevice:   4,
		DownloadMaxSegmentParallel:     4,
		DownloadPerTransferWindowBytes: 128 * 1024,
		DownloadPerDeviceWindowBytes:   4 * 128 * 1024,
		DownloadRateShapeBPS:           1 << 30,
	}))
	prepared := &PreparedRequest{RequestID: "req-large-latency", TraceID: "trace-large-latency", MappingID: "map-1", Mapping: Mapping{MappingID: "map-1", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/base", ResponseMode: "auto"}, Method: http.MethodGet, Headers: http.Header{}, CompactedHeaders: http.Header{}, MaxResponseBodyBytes: int64(len(payload)) + 1024}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := svc.executeLargeObjectRangeStream(ctx, prepared)
	if err != nil {
		t.Fatalf("executeLargeObjectRangeStream: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !bytes.Equal(body, payload) {
		t.Fatalf("large response payload mismatch: got %d bytes want %d", len(body), len(payload))
	}
	var chunkControls int
	for _, control := range exec.controls {
		if control.stage == tunnelStageRequestTransferChunk {
			chunkControls++
		}
	}
	if chunkControls < 8 {
		t.Fatalf("expected multiple delayed transfer chunks for large payload, got %d", chunkControls)
	}
}
